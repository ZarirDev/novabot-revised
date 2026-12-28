package webui

import (
	"context"
	"embed"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"novabot/internal/audio"
	"novabot/internal/config"
	"novabot/internal/music"
	"novabot/internal/stats"
	"novabot/internal/wol"
)

//go:embed all:web
var webFS embed.FS

type Server struct {
	mu     sync.RWMutex
	status map[string]any
	logger *slog.Logger

	music     *music.Player
	wol       *wol.Store
	logBuf    *LogBuffer
	cfg       *config.Config
	statsColl *stats.Collector
}

func NewServer(mp *music.Player, ws *wol.Store, lb *LogBuffer, cfg *config.Config) *Server {
	s := &Server{
		status:    map[string]any{"status": "running"},
		logger:    slog.Default(),
		music:     mp,
		wol:       ws,
		logBuf:    lb,
		cfg:       cfg,
		statsColl: stats.NewCollector(),
	}
	s.statsColl.Start()
	return s
}

func (s *Server) SetLogger(l *slog.Logger) { s.logger = l }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, _ := fs.Sub(webFS, "web")
	mux.Handle("/", http.FileServer(http.FS(sub)))

	// Per-page HTML endpoints serve the SPA shell so direct navigation
	// and refresh work at /settings, /music, /wol, /logs, /dashboard.
	// The JS reads window.location.pathname and loads the matching fragment.
	for _, pg := range []string{"dashboard", "music", "wol", "settings", "logs"} {
		name := pg
		mux.HandleFunc("/"+name, func(w http.ResponseWriter, r *http.Request) {
			data, err := fs.ReadFile(sub, "index.html")
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(data)
		})
	}

	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/command", s.handleCommand)
	mux.HandleFunc("/api/music/status", s.handleMusicStatus)
	mux.HandleFunc("/api/music/search", s.handleMusicSearch)
	mux.HandleFunc("/api/music/play", s.handleMusicPlay)
	mux.HandleFunc("/api/music/pause", s.handleMusicPause)
	mux.HandleFunc("/api/music/stop", s.handleMusicStop)
	mux.HandleFunc("/api/music/volume", s.handleMusicVolume)
	mux.HandleFunc("/api/wol/devices", s.handleWolDevices)
	mux.HandleFunc("/api/wol/devices/", s.handleWolDevice)
	mux.HandleFunc("/api/wol/scan", s.handleWolScan)
	mux.HandleFunc("/api/wol/wake", s.handleWolWake)
	mux.HandleFunc("/api/wol/add", s.handleWolAdd)
	mux.HandleFunc("/api/wol/boot/", s.handleWolBoot)
	mux.HandleFunc("/api/wol/boot-register", s.handleWolBootRegister)
	mux.HandleFunc("/api/wol/boot-checkin", s.handleWolBootCheckin)
	mux.HandleFunc("/api/logs", s.handleLogs)
	mux.HandleFunc("/api/settings", s.handleSettings)

	// System stats (dashboard).
	mux.HandleFunc("/api/stats", s.handleStats)

	// Audio management (settings page).
	mux.HandleFunc("/api/audio/volume", s.handleAudioVolume)
	mux.HandleFunc("/api/audio/devices", s.handleAudioDevices)

	// Runtime logging toggles (settings page).
	mux.HandleFunc("/api/logging", s.handleLogging)

	return mux
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	s.logger.Info("api status")
	s.mu.RLock()
	defer s.mu.RUnlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s.status)
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	s.logger.Info("api config")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"note": "config endpoint placeholder"})
}

func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	b := make([]byte, 1024)
	n, _ := r.Body.Read(b)
	text := string(b[:n])
	s.logger.Info("api command", "text", text)
	w.Write([]byte("received: " + text))
}

func (s *Server) handleMusicStatus(w http.ResponseWriter, r *http.Request) {
	s.logger.Info("api music status")
	w.Header().Set("Content-Type", "application/json")
	if s.music == nil {
		s.logger.Warn("music player nil")
		json.NewEncoder(w).Encode(map[string]string{"error": "music disabled (mpv not installed)"})
		return
	}
	json.NewEncoder(w).Encode(s.music.Status())
}

func (s *Server) handleMusicSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	s.logger.Info("api music search", "q", q)
	tracks, err := music.Search(q, 10)
	if err != nil {
		s.logger.Error("music search failed", "err", err)
		http.Error(w, err.Error(), 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(tracks)
}

func (s *Server) handleMusicPlay(w http.ResponseWriter, r *http.Request) {
	url := r.URL.Query().Get("url")
	s.logger.Info("api music play", "url", url)
	if s.music == nil {
		s.logger.Warn("music player nil, cannot play")
		http.Error(w, "music disabled (mpv not installed)", 500)
		return
	}
	if err := s.music.Load(url); err != nil {
		s.logger.Error("music play failed", "err", err)
		http.Error(w, err.Error(), 500)
		return
	}
	s.logger.Info("music play ok")
	w.Write([]byte("ok"))
}

func (s *Server) handleMusicPause(w http.ResponseWriter, r *http.Request) {
	s.logger.Info("api music pause")
	if s.music != nil {
		s.music.TogglePause()
	}
	w.Write([]byte("ok"))
}

func (s *Server) handleMusicStop(w http.ResponseWriter, r *http.Request) {
	s.logger.Info("api music stop")
	if s.music != nil {
		s.music.StopPlayback()
	}
	w.Write([]byte("ok"))
}

func (s *Server) handleMusicVolume(w http.ResponseWriter, r *http.Request) {
	var v float64
	json.NewDecoder(r.Body).Decode(&v)
	s.logger.Info("api music volume", "v", v)
	if s.music != nil {
		s.music.SetVolume(v)
	}
	w.Write([]byte("ok"))
}

func (s *Server) handleWolDevices(w http.ResponseWriter, r *http.Request) {
	s.logger.Info("api wol devices")
	w.Header().Set("Content-Type", "application/json")
	if s.wol == nil {
		json.NewEncoder(w).Encode([]wol.Device{})
		return
	}
	json.NewEncoder(w).Encode(s.wol.List())
}

func (s *Server) handleWolScan(w http.ResponseWriter, r *http.Request) {
	s.logger.Info("api wol scan start")
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	devs := wol.ScanLAN(ctx)
	s.logger.Info("api wol scan done", "count", len(devs))
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(devs)
}

func (s *Server) handleWolWake(w http.ResponseWriter, r *http.Request) {
	mac := r.URL.Query().Get("mac")
	ip := r.URL.Query().Get("ip")
	s.logger.Info("api wol wake", "mac", mac, "ip", ip)
	if err := wol.SendToAll(mac, ip, "", 9); err != nil {
		s.logger.Error("wol wake failed", "err", err)
		http.Error(w, err.Error(), 500)
		return
	}
	w.Write([]byte("ok"))
}

func (s *Server) handleWolAdd(w http.ResponseWriter, r *http.Request) {
	if s.wol == nil {
		http.Error(w, "wol store disabled", 500)
		return
	}
	var d wol.Device
	json.NewDecoder(r.Body).Decode(&d)
	s.logger.Info("api wol add", "name", d.Name, "mac", d.MAC)
	if err := s.wol.Add(d); err != nil {
		s.logger.Error("wol add failed", "err", err)
		http.Error(w, err.Error(), 500)
		return
	}
	w.Write([]byte("ok"))
}

func (s *Server) handleWolDevice(w http.ResponseWriter, r *http.Request) {
	if s.wol == nil {
		http.Error(w, "wol store disabled", 500)
		return
	}
	mac := strings.TrimPrefix(r.URL.Path, "/api/wol/devices/")
	if mac == "" {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodDelete:
		s.logger.Info("api wol remove", "mac", mac)
		if err := s.wol.Remove(mac); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

// handleWolBoot queues or cancels a pending boot for a device, matching the
// original NovaBot boot-to interaction. POST queues a boot target; DELETE
// cancels a pending boot.
func (s *Server) handleWolBoot(w http.ResponseWriter, r *http.Request) {
	if s.wol == nil {
		http.Error(w, "wol store disabled", 500)
		return
	}
	mac := strings.TrimPrefix(r.URL.Path, "/api/wol/boot/")
	if mac == "" {
		http.NotFound(w, r)
		return
	}

	d, ok := s.wol.Get(mac)
	if !ok {
		http.Error(w, "unknown device", http.StatusNotFound)
		return
	}

	switch r.Method {
	case http.MethodPost:
		var req struct {
			ID     string `json:"id"`
			Source string `json:"source"`
			Title  string `json:"title"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request"}`, http.StatusBadRequest)
			return
		}
		if req.Source == "" {
			req.Source = "grub"
			if req.ID == "" {
				req.ID = req.Title
			}
		}

		// Default (wake-only): send WoL, no boot change.
		isDefault := req.Source == "default" ||
			req.ID == "default" ||
			req.ID == "__default__"
		if isDefault {
			if err := wol.SendToAll(d.MAC, d.IP, d.Broadcast, d.Port); err != nil {
				http.Error(w, "wol send failed: "+err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{
				"status": "woke",
				"mode":   "wol-only",
				"mac":    d.MAC,
			})
			return
		}

		// Queue + WoL. The revised architecture runs on a single machine;
		// there is no separate boot agent to probe. The pending boot is
		// stored so a future client check-in can consume it.
		pb := &wol.PendingBoot{
			ID:     req.ID,
			Source: req.Source,
			Title:  req.Title,
			SetAt:  time.Now(),
		}
		if err := s.wol.SetPendingBoot(mac, pb); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := wol.SendToAll(d.MAC, d.IP, d.Broadcast, d.Port); err != nil {
			http.Error(w, "wol send failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status": "queued",
			"mode":   "wol",
			"mac":    d.MAC,
			"id":     req.ID,
			"source": req.Source,
		})

	case http.MethodDelete:
		if d.PendingBoot == nil {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{
				"status": "no-pending",
				"mac":    d.MAC,
			})
			return
		}
		was := d.PendingBoot
		if err := s.wol.SetPendingBoot(mac, nil); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status": "cancelled",
			"mac":    d.MAC,
			"was":    was.Title,
		})

	default:
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleLogs(w http.ResponseWriter, r *http.Request) {
	n := 100
	if v := r.URL.Query().Get("n"); v != "" {
		if parsed, err := strconv.Atoi(v); err == nil && parsed > 0 {
			n = parsed
		}
	}
	s.logger.Info("api logs", "n", n)
	if s.logBuf == nil {
		http.Error(w, "no log buffer", 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"lines": s.logBuf.Last(n)})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if s.cfg == nil {
		json.NewEncoder(w).Encode(map[string]string{"error": "no config"})
		return
	}
	if r.Method == "GET" {
		json.NewEncoder(w).Encode(flattenConfig(s.cfg))
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid json", 400)
		return
	}
	applyFlattened(s.cfg, body)
	s.logger.Info("settings updated live", "count", len(body))
	w.Write([]byte("ok"))
}

// handleStats returns a snapshot of system statistics for the dashboard.
func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(s.statsColl.Snapshot())
}

// handleAudioVolume gets or sets the master output volume (0-200).
func (s *Server) handleAudioVolume(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")

	switch r.Method {
	case http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]int{"percent": audio.Volume()})
	case http.MethodPost:
		var req struct {
			Percent *int `json:"percent"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Percent == nil {
			http.Error(w, `{"error":"invalid body"}`, http.StatusBadRequest)
			return
		}
		applied := audio.SetVolume(*req.Percent)
		_ = json.NewEncoder(w).Encode(map[string]int{"percent": applied})
	default:
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

// handleAudioDevices lists or sets the default audio sink/source.
func (s *Server) handleAudioDevices(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")

	switch r.Method {
	case http.MethodGet:
		sinks, sinkErr := audio.ListSinks()
		sources, sourceErr := audio.ListSources()
		resp := map[string]interface{}{
			"sinks":   sinks,
			"sources": sources,
		}
		if sinkErr != nil {
			resp["sinks_error"] = sinkErr.Error()
		}
		if sourceErr != nil {
			resp["sources_error"] = sourceErr.Error()
		}
		_ = json.NewEncoder(w).Encode(resp)
	case http.MethodPost:
		var req struct {
			Kind string `json:"kind"` // "sink" or "source"
			Name string `json:"name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid body"}`, http.StatusBadRequest)
			return
		}
		if req.Name == "" {
			http.Error(w, `{"error":"missing name"}`, http.StatusBadRequest)
			return
		}
		var err error
		switch req.Kind {
		case "sink":
			err = audio.SetDefaultSink(req.Name, audio.Volume())
		case "source":
			err = audio.SetDefaultSource(req.Name)
		default:
			http.Error(w, `{"error":"kind must be sink or source"}`, http.StatusBadRequest)
			return
		}
		if err != nil {
			http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusInternalServerError)
			return
		}
		s.writeDevicesOK(w)
	default:
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

func (s *Server) writeDevicesOK(w http.ResponseWriter) {
	sinks, sinkErr := audio.ListSinks()
	sources, sourceErr := audio.ListSources()
	resp := map[string]interface{}{
		"sinks":   sinks,
		"sources": sources,
	}
	if sinkErr != nil {
		resp["sinks_error"] = sinkErr.Error()
	}
	if sourceErr != nil {
		resp["sources_error"] = sourceErr.Error()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

// handleLogging gets or sets the runtime logging toggles.
func (s *Server) handleLogging(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")

	switch r.Method {
	case http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]bool{
			"audio_stats": audio.StatsLogEnabled(),
			"wakeword":    audio.WakewordLogEnabled(),
		})
	case http.MethodPost:
		var req struct {
			AudioStats *bool `json:"audio_stats"`
			Wakeword   *bool `json:"wakeword"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid JSON"}`, http.StatusBadRequest)
			return
		}
		if req.AudioStats != nil {
			audio.SetStatsLog(*req.AudioStats)
		}
		if req.Wakeword != nil {
			audio.SetWakewordLog(*req.Wakeword)
		}
		_ = json.NewEncoder(w).Encode(map[string]bool{
			"audio_stats": audio.StatsLogEnabled(),
			"wakeword":    audio.WakewordLogEnabled(),
		})
	default:
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
	}
}

// handleWolBootRegister registers a client device with its boot entries.
// The server upserts the WoL device whose MAC matches, storing boot address,
// token, entries, and default for the pending-boot flow.
func (s *Server) handleWolBootRegister(w http.ResponseWriter, r *http.Request) {
	if s.wol == nil {
		http.Error(w, "wol store disabled", http.StatusInternalServerError)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	var reg struct {
		Hostname  string          `json:"hostname"`
		MAC       string          `json:"mac"`
		IP        string          `json:"ip"`
		BootAddr  string          `json:"boot_addr"`
		BootToken string          `json:"boot_token"`
		Entries   []wol.BootEntry `json:"entries"`
		Default   string          `json:"default"`
	}
	if err := json.NewDecoder(r.Body).Decode(&reg); err != nil {
		http.Error(w, `{"error":"invalid JSON"}`, http.StatusBadRequest)
		return
	}
	if reg.MAC == "" {
		http.Error(w, `{"error":"mac is required"}`, http.StatusBadRequest)
		return
	}

	prior, exists := s.wol.Get(reg.MAC)
	d := prior
	if !exists {
		d = wol.Device{
			Name: reg.Hostname,
			MAC:  reg.MAC,
			IP:   reg.IP,
		}
		if d.Name == "" {
			d.Name = reg.IP
		}
	}
	if reg.Hostname != "" && (d.Name == "" || d.Name == d.IP) {
		d.Name = reg.Hostname
	}
	d.IP = reg.IP
	d.BootAddr = reg.BootAddr
	d.BootToken = reg.BootToken
	d.BootEntries = reg.Entries
	d.BootDefault = reg.Default

	if err := s.wol.Add(d); err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadRequest)
		return
	}
	s.logger.Info("api wol boot-register", "mac", reg.MAC, "hostname", reg.Hostname, "entries", len(reg.Entries))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(d)
}

// handleWolBootCheckin is called by a client on startup. It asks: "I just
// booted, do you have a pending boot for me?". The pending boot is cleared
// after the response is flushed so a lost response doesn't silently swallow
// the request.
func (s *Server) handleWolBootCheckin(w http.ResponseWriter, r *http.Request) {
	if s.wol == nil {
		http.Error(w, "wol store disabled", http.StatusInternalServerError)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		MAC      string `json:"mac"`
		Hostname string `json:"hostname"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.MAC == "" {
		http.Error(w, `{"error":"mac required"}`, http.StatusBadRequest)
		return
	}

	d, ok := s.wol.Get(req.MAC)
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"action": "none",
			"reason": "unknown-device",
		})
		return
	}

	if d.PendingBoot == nil {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"action": "none"})
		return
	}

	if time.Since(d.PendingBoot.SetAt) > 10*time.Minute {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"action": "none",
			"reason": "expired",
		})
		d.PendingBoot = nil
		_ = s.wol.Add(d)
		return
	}

	pb := d.PendingBoot
	s.logger.Info("api wol boot-checkin", "mac", req.MAC, "pending", pb.ID)

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"action": "set-and-reboot",
		"id":     pb.ID,
		"source": pb.Source,
		"title":  pb.Title,
	})

	// Only clear after the response has been encoded.
	d.PendingBoot = nil
	_ = s.wol.Add(d)
}

// flattenConfig walks the config struct and returns a flat map of path->value.
func flattenConfig(v any) map[string]any {
	out := make(map[string]any)
	rv := reflect.ValueOf(v)
	if rv.Kind() == reflect.Ptr {
		rv = rv.Elem()
	}
	flattenValue(rv, "", out)
	return out
}

func flattenValue(v reflect.Value, prefix string, out map[string]any) {
	t := v.Type()
	for i := 0; i < v.NumField(); i++ {
		field := t.Field(i)
		if field.PkgPath != "" {
			continue // unexported
		}
		name := field.Tag.Get("yaml")
		if name == "" {
			name = field.Name
		}
		path := name
		if prefix != "" {
			path = prefix + "." + name
		}
		fv := v.Field(i)
		switch fv.Kind() {
		case reflect.Struct:
			flattenValue(fv, path, out)
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			out[path] = fv.Int()
		case reflect.Float32, reflect.Float64:
			out[path] = fv.Float()
		case reflect.Bool:
			out[path] = fv.Bool()
		case reflect.String:
			out[path] = fv.String()
		case reflect.Slice:
			if fv.Type().Elem().Kind() == reflect.Uint8 {
				out[path] = string(fv.Bytes())
			} else {
				out[path] = fv.Interface()
			}
		default:
			out[path] = fv.Interface()
		}
	}
}

// applyFlattened applies flat key->value updates (e.g. "recording.end_silence_timeout_ms")
// to the config struct by walking the dotted path.
func applyFlattened(v any, updates map[string]any) {
	val := reflect.ValueOf(v).Elem()
	for key, raw := range updates {
		parts := strings.Split(key, ".")
		setNested(val, parts, raw)
	}
}

func setNested(v reflect.Value, parts []string, raw any) {
	if len(parts) == 1 {
		t := v.Type()
		for i := 0; i < v.NumField(); i++ {
			field := t.Field(i)
			if field.PkgPath != "" {
				continue
			}
			name := field.Tag.Get("yaml")
			if name == "" {
				name = field.Name
			}
			if name == parts[0] {
				fv := v.Field(i)
				if fv.CanSet() {
					setField(fv, raw)
				}
				return
			}
		}
		return
	}
	t := v.Type()
	for i := 0; i < v.NumField(); i++ {
		field := t.Field(i)
		if field.PkgPath != "" {
			continue
		}
		name := field.Tag.Get("yaml")
		if name == "" {
			name = field.Name
		}
		if name == parts[0] {
			fv := v.Field(i)
			if fv.Kind() == reflect.Struct && fv.CanSet() {
				setNested(fv, parts[1:], raw)
			}
			return
		}
	}
}

func setField(fv reflect.Value, raw any) {
	switch fv.Kind() {
	case reflect.Int, reflect.Int32, reflect.Int64:
		switch v := raw.(type) {
		case float64:
			fv.SetInt(int64(v))
		case string:
			if iv, err := strconv.Atoi(v); err == nil {
				fv.SetInt(int64(iv))
			}
		}
	case reflect.Float32, reflect.Float64:
		switch v := raw.(type) {
		case float64:
			fv.SetFloat(v)
		case string:
			if parsed, err := strconv.ParseFloat(v, 64); err == nil {
				fv.SetFloat(parsed)
			}
		}
	case reflect.Bool:
		switch v := raw.(type) {
		case bool:
			fv.SetBool(v)
		case string:
			if bv, err := strconv.ParseBool(v); err == nil {
				fv.SetBool(bv)
			}
		}
	case reflect.String:
		switch v := raw.(type) {
		case string:
			fv.SetString(v)
		}
	}
}

func (s *Server) SetStatus(key string, val any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status[key] = val
}

func (s *Server) ListenAndServe(addr string) error {
	return http.ListenAndServe(addr, s.Handler())
}
