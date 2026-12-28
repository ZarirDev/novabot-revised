// Package grub provides GRUB/EFI boot entry listing and next-boot control
// for the novabot client. It reads grub.cfg directly and uses grub-reboot
// or efibootmgr to set the next boot entry.
package grub

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Entry is a boot entry discovered from GRUB or EFI firmware.
type Entry struct {
	Index   int    `json:"index"`
	ID      string `json:"id"`
	Title   string `json:"title"`
	Source  string `json:"source"` // "grub" or "efi"
	Active  bool   `json:"active,omitempty"`
	Current bool   `json:"current,omitempty"`
}

var menuentryRe = regexp.MustCompile(`^\s*menuentry\s+['"]([^'"]+)['"]`)
var efiBootRe = regexp.MustCompile(`^Boot([0-9A-Fa-f]{4})(\*?)\s+(.*)$`)

var fallbackPaths = []string{
	"/boot/grub/grub.cfg",
	"/boot/grub2/grub.cfg",
	"/boot/efi/EFI/grub/grub.cfg",
	"/boot/efi/EFI/BOOT/grub.cfg",
	"/boot/efi/EFI/arch/grub.cfg",
	"/boot/efi/EFI/ubuntu/grub.cfg",
	"/boot/efi/EFI/fedora/grub.cfg",
	"/boot/efi/EFI/debian/grub.cfg",
	"/boot/EFI/GRUB/grub.cfg",
	"/boot/EFI/BOOT/grub.cfg",
	"/boot/EFI/arch/grub.cfg",
}

var searchRoots = []string{"/boot", "/efi"}

// ListAll returns all boot entries found on the system.
func ListAll() []Entry {
	var out []Entry
	seen := make(map[string]bool)

	for _, e := range listGRUB() {
		out = append(out, e)
		seen[strings.ToLower(e.Title)] = true
	}

	if hasEFI() {
		for _, e := range listEFI() {
			if !seen[strings.ToLower(e.Title)] {
				out = append(out, e)
				seen[strings.ToLower(e.Title)] = true
			}
		}
	}

	for i := range out {
		out[i].Index = i
	}
	return out
}

// listGRUB parses grub.cfg for menuentry lines.
func listGRUB() []Entry {
	cfgPath := findGrubCfg()
	if cfgPath == "" {
		return nil
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil
	}
	return parseGrubEntries(string(data))
}

func parseGrubEntries(content string) []Entry {
	var entries []Entry
	sc := bufio.NewScanner(strings.NewReader(content))
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	idx := 0
	for sc.Scan() {
		line := sc.Text()
		m := menuentryRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		entries = append(entries, Entry{
			Index:  idx,
			ID:     m[1],
			Title:  m[1],
			Source: "grub",
		})
		idx++
	}
	return entries
}

// listEFI runs efibootmgr and parses its output.
func listEFI() []Entry {
	out, err := exec.Command("efibootmgr").Output()
	if err != nil {
		return nil
	}
	return parseEFIOutput(string(out))
}

func parseEFIOutput(out string) []Entry {
	var entries []Entry
	sc := bufio.NewScanner(strings.NewReader(out))
	current := ""
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r\n")
		if strings.HasPrefix(line, "BootCurrent:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				current = strings.ToUpper(fields[1])
			}
			continue
		}
		m := efiBootRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		id := strings.ToUpper(m[1])
		active := m[2] == "*"
		label := m[3]

		if i := strings.IndexByte(label, '\t'); i >= 0 {
			label = label[:i]
		}
		label = strings.TrimSpace(label)
		if label == "" {
			label = id
		}

		entries = append(entries, Entry{
			ID:      id,
			Title:   label,
			Source:  "efi",
			Active:  active,
			Current: id == current,
		})
	}
	return entries
}

// findGrubCfg searches common locations for grub.cfg.
func findGrubCfg() string {
	for _, p := range fallbackPaths {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return scanFor("grub.cfg")
}

func scanFor(name string) string {
	for _, root := range searchRoots {
		if _, err := os.Stat(root); err != nil {
			continue
		}
		var hit string
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			if strings.Count(rel, string(filepath.Separator)) > 5 {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if d.Name() == name {
				hit = path
				return errors.New("stop")
			}
			return nil
		})
		if hit != "" {
			return hit
		}
	}
	return ""
}

// Default returns the default boot entry title from /etc/default/grub.
func Default() string {
	data, err := os.ReadFile("/etc/default/grub")
	if err != nil {
		return ""
	}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "GRUB_DEFAULT=") {
			v := strings.TrimPrefix(line, "GRUB_DEFAULT=")
			return strings.Trim(v, `"'`)
		}
	}
	return ""
}

// CanList returns true if boot entries can be enumerated.
func CanList() bool {
	return findGrubCfg() != "" || hasEFI()
}

// CanSetNext returns true if the next boot entry can be set.
func CanSetNext() bool {
	if hasEFI() {
		return true
	}
	if _, err := exec.LookPath("grub-reboot"); err == nil {
		return true
	}
	if _, err := exec.LookPath("grub-editenv"); err == nil {
		return true
	}
	return false
}

func hasEFI() bool {
	if _, err := os.Stat("/sys/firmware/efi"); err == nil {
		return true
	}
	_, err := exec.LookPath("efibootmgr")
	return err == nil
}

// SetNext sets the next boot entry by title (one-shot, cleared after boot).
func SetNext(title string) error {
	return SetEntry(Entry{ID: title, Title: title, Source: "grub"})
}

// SetEntry sets the next boot entry. Source "grub" uses grub-reboot;
// source "efi" uses efibootmgr --bootnext.
func SetEntry(e Entry) error {
	switch e.Source {
	case "efi":
		return setEFINext(e.ID)
	case "grub":
		id := e.ID
		if id == "" {
			id = e.Title
		}
		return setGRUBNext(id)
	default:
		return fmt.Errorf("unknown boot source %q", e.Source)
	}
}

func setEFINext(id string) error {
	if id == "" {
		return errors.New("efi boot id is required")
	}
	if _, err := exec.LookPath("efibootmgr"); err != nil {
		return errors.New("efibootmgr not installed")
	}

	for _, viaSudo := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := runEFIBootNext(ctx, id, viaSudo); err == nil {
			return nil
		}
	}
	return fmt.Errorf("efibootmgr --bootnext %s failed", id)
}

func runEFIBootNext(ctx context.Context, id string, viaSudo bool) error {
	var cmd *exec.Cmd
	if viaSudo {
		cmd = exec.CommandContext(ctx, "sudo", "-n", "efibootmgr", "--bootnext", id)
	} else {
		cmd = exec.CommandContext(ctx, "efibootmgr", "--bootnext", id)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func setGRUBNext(title string) error {
	if title == "" {
		return errors.New("title is required")
	}

	for _, viaSudo := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := tryReboot(ctx, title, viaSudo); err == nil {
			return nil
		}
	}

	if err := tryEditEnv(context.Background(), "", title, false); err == nil {
		return nil
	}
	if err := tryEditEnv(context.Background(), "", title, true); err == nil {
		return nil
	}

	return fmt.Errorf("set next boot failed")
}

func tryReboot(ctx context.Context, title string, viaSudo bool) error {
	if _, err := exec.LookPath("grub-reboot"); err != nil {
		return errors.New("grub-reboot not installed")
	}
	var cmd *exec.Cmd
	if viaSudo {
		cmd = exec.CommandContext(ctx, "sudo", "-n", "grub-reboot", title)
	} else {
		cmd = exec.CommandContext(ctx, "grub-reboot", title)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func tryEditEnv(ctx context.Context, env, title string, viaSudo bool) error {
	if _, err := exec.LookPath("grub-editenv"); err != nil {
		return errors.New("grub-editenv not installed")
	}
	var cmd *exec.Cmd
	if viaSudo {
		cmd = exec.CommandContext(ctx, "sudo", "-n", "grub-editenv", env, "set", "next_entry="+title)
	} else {
		cmd = exec.CommandContext(ctx, "grub-editenv", env, "set", "next_entry="+title)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Reboot triggers a system reboot. Requires a sudoers rule for
// `systemctl reboot`.
func Reboot() error {
	log.Printf("[GRUB] requesting reboot via systemctl")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "sudo", "-n", "systemctl", "reboot")
	out, err := cmd.CombinedOutput()
	if err != nil {
		log.Printf("[GRUB] reboot failed: %v (output=%q)", err, strings.TrimSpace(string(out)))
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	log.Printf("[GRUB] reboot signal sent")
	return nil
}

// Diagnose returns a human-readable diagnostic string about boot control.
func Diagnose() string {
	var b strings.Builder
	b.WriteString("grub diagnostics:\n\n")

	cfgPath := findGrubCfg()
	if cfgPath != "" {
		if data, err := os.ReadFile(cfgPath); err == nil {
			fmt.Fprintf(&b, "  ✓ config      %s (%d bytes)\n", cfgPath, len(data))
		}
	} else {
		b.WriteString("  ✗ no grub.cfg found\n")
	}

	b.WriteString("\n  tools:\n")
	for _, tool := range []string{"grub-reboot", "grub-editenv", "grub-mkconfig", "sudo", "efibootmgr"} {
		if path, err := exec.LookPath(tool); err == nil {
			fmt.Fprintf(&b, "    ✓ %-14s %s\n", tool, path)
		} else {
			fmt.Fprintf(&b, "    ✗ %-14s not in PATH\n", tool)
		}
	}

	if _, err := os.Stat("/sys/firmware/efi"); err == nil {
		b.WriteString("  firmware: UEFI\n")
	} else {
		b.WriteString("  firmware: BIOS\n")
	}

	all := ListAll()
	b.WriteString(fmt.Sprintf("\n  effective boot targets (%d):\n", len(all)))
	for _, e := range all {
		marker := " "
		if e.Current {
			marker = "●"
		}
		fmt.Fprintf(&b, "    %s %-4s  %s  (%s)\n", marker, e.ID, e.Title, e.Source)
	}

	b.WriteString("\n  verdict: ")
	switch {
	case len(all) > 0:
		b.WriteString("boot control available.\n")
	case hasEFI():
		b.WriteString("UEFI only, no GRUB entries.\n")
	default:
		b.WriteString("no bootable targets found.\n")
	}
	return b.String()
}
