package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"novabot/internal/client/bootserver"
	"novabot/internal/client/config"
	"novabot/internal/client/grub"
	"novabot/internal/client/register"
	"novabot/internal/client/tui"
	"novabot/internal/wol"
)

const usage = `novabot-client — novabot client for boot control and registration

usage:
  novabot-client run          start registration + check-in + boot agent
  novabot-client tui          interactive menu
  novabot-client boot <name>  set the next GRUB boot entry (one-shot)
  novabot-client entries      list boot entries
  novabot-client grub-diag    show boot diagnostics
  novabot-client register     push boot entries to the server
  novabot-client checkin      ask the server for a pending boot
  novabot-client install      install as a system service (requires root)
  novabot-client uninstall    remove the system service (root)
  novabot-client config       print the resolved config path and values

flags:
  --config <path>    override config path
  --server <addr>    server hostname or IP
  --port <n>         server HTTP port (default 8080)
  --quiet            suppress periodic stats logs
`

func main() {
	log.SetFlags(log.Ltime)

	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Print(usage)
		os.Exit(2)
	}
	cmd, rest := args[0], args[1:]

	switch cmd {
	case "run":
		cmdRun(rest)
	case "tui", "menu":
		cmdTUI(rest)
	case "boot":
		cmdBoot(rest)
	case "entries":
		cmdEntries(rest)
	case "grub-diag":
		cmdGrubDiag(rest)
	case "register":
		cmdRegister(rest)
	case "checkin":
		cmdCheckin(rest)
	case "install":
		cmdInstall(rest)
	case "uninstall":
		cmdUninstall(rest)
	case "config":
		cmdConfig(rest)
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		fmt.Print(usage)
		os.Exit(2)
	}
}

type commonFlags struct {
	config   string
	server   string
	httpPort int
	quiet    bool
	source   string
}

func parseCommon(name string, args []string) commonFlags {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	var cf commonFlags
	fs.StringVar(&cf.config, "config", "", "config file path")
	fs.StringVar(&cf.server, "server", "", "server address")
	fs.IntVar(&cf.httpPort, "http-port", 0, "server HTTP port")
	fs.BoolVar(&cf.quiet, "quiet", false, "suppress periodic logs")
	fs.StringVar(&cf.source, "source", "", "source checkout (install/update)")
	_ = fs.Parse(args)
	return cf
}

func loadConfig(cf commonFlags) (*config.Config, string, error) {
	path := config.ResolvePath(cf.config)
	cfg, err := config.Load(path)
	if err != nil {
		if !os.IsNotExist(err) {
			return nil, path, err
		}
		cfg = &config.Config{}
	}
	if cf.server != "" {
		cfg.Server = cf.server
	}
	if cf.httpPort > 0 {
		cfg.HTTPPort = cf.httpPort
	}
	if cf.quiet {
		cfg.Quiet = true
	}
	if err := cfg.Validate(); err != nil {
		return nil, path, err
	}
	return cfg, path, nil
}

// ── run ────────────────────────────────────────────────

func cmdRun(args []string) {
	cf := parseCommon("run", args)
	cfg, _, err := loadConfig(cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}

	log.Printf("[CLIENT] starting: server=%s httpPort=%d",
		cfg.Server, cfg.HTTPPort)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		s := <-sig
		log.Printf("[CLIENT] received %v — shutting down", s)
		cancel()
	}()

	var wg sync.WaitGroup

	// Start the boot agent HTTP server if GRUB/EFI control is available.
	if grub.CanSetNext() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			srv := bootserver.New(cfg.BootListen, cfg.BootToken)
			if err := srv.Start(ctx); err != nil {
				log.Printf("[BOOT] server stopped: %v", err)
			} else {
				log.Printf("[BOOT] server stopped cleanly")
			}
		}()
	} else {
		log.Printf("[BOOT] agent disabled — GRUB/efibootmgr not usable")
		log.Printf("[BOOT] run `novabot-client grub-diag` for details")
	}

	// Run the startup sequence: wait for network, register, checkin loop.
	wg.Add(1)
	go func() {
		defer wg.Done()
		startupSequence(ctx, cfg)
	}()

	// Block until context is cancelled.
	<-ctx.Done()
	wg.Wait()
	log.Printf("[CLIENT] all workers exited")
}

func startupSequence(ctx context.Context, cfg *config.Config) {
	log.Printf("[STARTUP] === begin ===")

	var mac, ip string
	for attempt := 1; attempt <= 60; attempt++ {
		if ctx.Err() != nil {
			return
		}
		ip = register.LocalIP()
		mac = register.LocalMAC()
		if ip != "" && mac != "" {
			log.Printf("[STARTUP] network up (attempt %d): ip=%s mac=%s", attempt, ip, mac)
			break
		}
		if attempt == 1 || attempt%5 == 0 {
			log.Printf("[STARTUP] waiting for network (attempt %d/60)", attempt)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
	if ip == "" || mac == "" {
		log.Printf("[STARTUP] network never came up — aborting")
		return
	}

	log.Printf("[STARTUP] === register ===")
	if err := registerWithRetry(ctx, cfg, mac, ip); err != nil {
		log.Printf("[STARTUP] registration failed: %v", err)
	}

	log.Printf("[STARTUP] === checkin loop ===")
	checkinLoop(ctx, cfg, mac)

	log.Printf("[STARTUP] === complete ===")
}

func registerWithRetry(ctx context.Context, cfg *config.Config, mac, ip string) error {
	_, port, _ := splitListen(cfg.BootListen)
	bootAddr := fmt.Sprintf("http://%s:%s", ip, port)

	entries := grubEntriesToWOL(grub.ListAll())

	reg := register.Registration{
		Hostname:  register.Hostname(),
		MAC:       mac,
		IP:        ip,
		BootAddr:  bootAddr,
		BootToken: cfg.BootToken,
		Entries:   entries,
		Default:   grub.Default(),
	}

	var lastErr error
	for attempt := 1; attempt <= 10; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		log.Printf("[REGISTER] attempt %d/10 → %s:%d (entries=%d bootAddr=%s)",
			attempt, cfg.Server, cfg.HTTPPort, len(entries), bootAddr)
		if err := register.Register(cfg.Server, cfg.HTTPPort, reg); err == nil {
			log.Printf("[REGISTER] OK")
			return nil
		} else {
			lastErr = err
			log.Printf("[REGISTER] attempt %d failed: %v", attempt, err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
	return lastErr
}

type checkinReply struct {
	Action string `json:"action"`
	ID     string `json:"id"`
	Source string `json:"source"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

func checkinLoop(ctx context.Context, cfg *config.Config, mac string) {
	deadline := time.Now().Add(120 * time.Second)
	attempt := 0
	consecutiveErr := 0

	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return
		}
		attempt++
		reply, err := doCheckin(ctx, cfg, mac)
		if err != nil {
			consecutiveErr++
			if consecutiveErr == 1 || consecutiveErr%10 == 0 {
				log.Printf("[CHECKIN] attempt %d error (%d consecutive): %v",
					attempt, consecutiveErr, err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(1 * time.Second):
			}
			continue
		}
		consecutiveErr = 0

		log.Printf("[CHECKIN] attempt %d action=%q id=%q source=%q reason=%q",
			attempt, reply.Action, reply.ID, reply.Source, reply.Reason)

		switch reply.Action {
		case "set-and-reboot":
			log.Printf("[CHECKIN] got pending boot: %s/%s — acting", reply.Source, reply.ID)
			if err := actOnPending(ctx, reply); err != nil {
				log.Printf("[CHECKIN] act failed: %v", err)
				select {
				case <-ctx.Done():
					return
				case <-time.After(2 * time.Second):
				}
				continue
			}
			return

		case "", "none":
			if reply.Reason == "unknown-device" {
				log.Printf("[CHECKIN] server doesn't know us yet — retrying")
				select {
				case <-ctx.Done():
					return
				case <-time.After(1 * time.Second):
				}
				continue
			}
			log.Printf("[CHECKIN] nothing to do — stopping")
			return

		default:
			log.Printf("[CHECKIN] unknown action %q — stopping", reply.Action)
			return
		}
	}
	log.Printf("[CHECKIN] loop timed out")
}

func doCheckin(ctx context.Context, cfg *config.Config, mac string) (*checkinReply, error) {
	url := fmt.Sprintf("http://%s:%d/api/wol/boot-checkin", cfg.Server, cfg.HTTPPort)
	body, _ := json.Marshal(map[string]string{
		"mac":      mac,
		"hostname": register.Hostname(),
	})

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}

	var reply checkinReply
	if err := json.NewDecoder(resp.Body).Decode(&reply); err != nil {
		return nil, err
	}
	return &reply, nil
}

func actOnPending(ctx context.Context, reply *checkinReply) error {
	if alreadyBooted(reply.ID, reply.Source) {
		log.Printf("[CHECKIN] already booted into %s/%s — no action", reply.Source, reply.ID)
		return nil
	}

	log.Printf("[CHECKIN] setting next boot to %s/%s and rebooting", reply.Source, reply.ID)
	if err := grub.SetEntry(grub.Entry{
		ID:     reply.ID,
		Source: reply.Source,
		Title:  reply.Title,
	}); err != nil {
		return fmt.Errorf("SetEntry: %w", err)
	}
	log.Printf("[CHECKIN] SetEntry OK")

	select {
	case <-ctx.Done():
		return nil
	case <-time.After(2 * time.Second):
	}

	log.Printf("[CHECKIN] executing sudo systemctl reboot")
	if err := grub.Reboot(); err != nil {
		return fmt.Errorf("reboot: %w", err)
	}
	return nil
}

func alreadyBooted(id, source string) bool {
	if source != "efi" {
		return false
	}
	for _, e := range grub.ListAll() {
		if e.ID == id && e.Source == "efi" && e.Current {
			return true
		}
	}
	return false
}

// splitListen splits "host:port" into host and port, defaulting port to 9753.
func splitListen(addr string) (host, port string, err error) {
	if addr == "" {
		return "", "9753", nil
	}
	for i := len(addr) - 1; i >= 0; i-- {
		if addr[i] == ':' {
			return addr[:i], addr[i+1:], nil
		}
	}
	return addr, "9753", nil
}

// grubEntriesToWOL converts []grub.Entry to []wol.BootEntry.
func grubEntriesToWOL(entries []grub.Entry) []wol.BootEntry {
	out := make([]wol.BootEntry, len(entries))
	for i, e := range entries {
		out[i] = wol.BootEntry{
			Index:   e.Index,
			ID:      e.ID,
			Title:   e.Title,
			Source:  e.Source,
			Active:  e.Active,
			Current: e.Current,
		}
	}
	return out
}

// ── tui ────────────────────────────────────────────────

func cmdTUI(args []string) {
	cf := parseCommon("tui", args)
	cfg, _, err := loadConfig(cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}

	_, cancel := context.WithCancel(context.Background())
	defer cancel()

	started := time.Now()

	snap := func() tui.State {
		s := tui.State{
			Server:      fmt.Sprintf("%s:%d", cfg.Server, cfg.HTTPPort),
			Connected:   true,
			Quality:     "standard",
			Uptime:      time.Since(started).Round(time.Second).String(),
			CanListGRUB: grub.CanList(),
			CanSetNext:  grub.CanSetNext(),
		}
		if s.CanListGRUB {
			s.GRUBEntries = grub.ListAll()
			s.GRUBDefault = grub.Default()
		}
		return s
	}

	actions := tui.Actions{
		SetQuality: func(name string) error {
			return nil // quality sync handled by server
		},
		RegisterBoot: func() error {
			return registerNow(cfg)
		},
		Quit: cancel,
	}

	if err := tui.Run(snap, actions); err != nil {
		fmt.Fprintf(os.Stderr, "tui: %v\n", err)
		os.Exit(1)
	}
}

func registerNow(cfg *config.Config) error {
	entries := grubEntriesToWOL(grub.ListAll())
	ip := register.LocalIP()
	mac := register.LocalMAC()
	if ip == "" {
		return fmt.Errorf("could not determine local IP")
	}
	if mac == "" {
		return fmt.Errorf("could not determine local MAC")
	}
	_, port, _ := splitListen(cfg.BootListen)
	bootAddr := fmt.Sprintf("http://%s:%s", ip, port)

	reg := register.Registration{
		Hostname:  register.Hostname(),
		MAC:       mac,
		IP:        ip,
		BootAddr:  bootAddr,
		BootToken: cfg.BootToken,
		Entries:   entries,
		Default:   grub.Default(),
	}
	log.Printf("[REGISTER] manual: mac=%s ip=%s entries=%d", mac, ip, len(entries))
	return register.Register(cfg.Server, cfg.HTTPPort, reg)
}

// ── boot / entries / diag / register / checkin ─────────

func cmdBoot(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: novabot-client boot <entry-title>")
		os.Exit(2)
	}
	title := args[0]
	if err := grub.SetNext(title); err != nil {
		fmt.Fprintf(os.Stderr, "boot: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("next boot → %q\n", title)
}

func cmdEntries(args []string) {
	_ = args
	entries := grub.ListAll()
	if len(entries) == 0 {
		fmt.Fprintln(os.Stderr, "no boot entries found")
		os.Exit(1)
	}
	def := grub.Default()
	for _, e := range entries {
		marker := " "
		if e.Current {
			marker = "●"
		} else if e.Title == def {
			marker = "·"
		}
		fmt.Printf("  %s %-4s  %s  (%s)\n", marker, e.ID, e.Title, e.Source)
	}
}

func cmdGrubDiag(args []string) {
	_ = args
	fmt.Print(grub.Diagnose())
}

func cmdRegister(args []string) {
	cf := parseCommon("register", args)
	cfg, _, err := loadConfig(cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}
	if err := registerNow(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "register: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("✓ boot entries registered with the server")
}

func cmdCheckin(args []string) {
	cf := parseCommon("checkin", args)
	cfg, _, err := loadConfig(cf)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		os.Exit(1)
	}
	mac := register.LocalMAC()
	if mac == "" {
		fmt.Fprintln(os.Stderr, "checkin: could not determine local MAC")
		os.Exit(1)
	}
	reply, err := register.Checkin(cfg.Server, cfg.HTTPPort, mac, register.Hostname())
	if err != nil {
		fmt.Fprintf(os.Stderr, "checkin: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("✓ checkin: action=%q id=%q source=%q reason=%q\n",
		reply.Action, reply.ID, reply.Source, reply.Reason)
}

func cmdConfig(args []string) {
	cf := parseCommon("config", args)
	path := config.ResolvePath(cf.config)

	cfg, err := config.Load(path)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Printf("path:        %s\n", path)
			fmt.Printf("(no config file at this path yet)\n\n")
			fmt.Println("a config is only needed if you want to skip flags on every run.")
			fmt.Println("create one with any of:")
			fmt.Println()
			fmt.Println("  # minimum — sets just the server address")
			fmt.Printf("  #   %s\n", path)
			fmt.Println("  {")
			fmt.Println("    \"server\": \"192.168.68.58\",")
			fmt.Println("    \"http_port\": 8080,")
			fmt.Println("    \"quiet\": true")
			fmt.Println("  }")
			fmt.Println()
			fmt.Println("or just pass --server on the command line:")
			fmt.Println("  novabot-client run --server 192.168.68.58")
			return
		}
		fmt.Fprintf(os.Stderr, "failed to read %s: %v\n", path, err)
		os.Exit(1)
	}

	fmt.Printf("path:        %s\n", path)
	fmt.Printf("server:      %s\n", cfg.Server)
	fmt.Printf("port:        %d\n", cfg.Port)
	fmt.Printf("httpPort:    %d\n", cfg.HTTPPort)
	fmt.Printf("quiet:       %v\n", cfg.Quiet)
	fmt.Printf("bootListen:  %s\n", cfg.BootListen)
	fmt.Printf("bootToken:   %s\n", maskToken(cfg.BootToken))
}

func maskToken(t string) string {
	if len(t) <= 8 {
		return t
	}
	return t[:8] + "…"
}
