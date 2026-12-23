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

	"novabot/internal/config"
	"novabot/internal/music"
	"novabot/internal/wol"
)

//go:embed all:web
var webFS embed.FS

type Server struct {
	mu     sync.RWMutex
	status map[string]any
	logger *slog.Logger

	music  *music.Player
	wol    *wol.Store
	logBuf *LogBuffer
	cfg    *config.Config
}

func NewServer(mp *music.Player, ws *wol.Store, lb *LogBuffer, cfg *config.Config) *Server {
	return &Server{
		status: map[string]any{"status": "running"},
		logger: slog.Default(),
		music:  mp,
		wol:    ws,
		logBuf: lb,
		cfg:    cfg,
	}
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
	mux.HandleFunc("/api/wol/scan", s.handleWolScan)
	mux.HandleFunc("/api/wol/wake", s.handleWolWake)
	mux.HandleFunc("/api/wol/add", s.handleWolAdd)
	mux.HandleFunc("/api/wol/remove", s.handleWolRemove)
	mux.HandleFunc("/api/logs", s.handleLogs)
	mux.HandleFunc("/api/settings", s.handleSettings)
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

func (s *Server) handleWolRemove(w http.ResponseWriter, r *http.Request) {
	if s.wol == nil {
		http.Error(w, "wol store disabled", 500)
		return
	}
	mac := r.URL.Query().Get("mac")
	s.logger.Info("api wol remove", "mac", mac)
	s.wol.Remove(mac)
	w.Write([]byte("ok"))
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