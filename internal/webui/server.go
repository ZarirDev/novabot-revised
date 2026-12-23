package webui

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"sync"
)

//go:embed all:web
var webFS embed.FS

type Server struct {
	mu     sync.RWMutex
	status map[string]any
}

func NewServer() *Server {
	return &Server{status: map[string]any{"status": "running"}}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	mux.Handle("/", http.FileServer(http.FS(sub)))
	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/command", s.handleCommand)
	return mux
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s.status)
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"note": "config endpoint placeholder"})
}

func (s *Server) handleCommand(w http.ResponseWriter, r *http.Request) {
	b := make([]byte, 1024)
	n, _ := r.Body.Read(b)
	text := string(b[:n])
	fmt.Fprintf(w, "received: %s", text)
}

func (s *Server) SetStatus(key string, val any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status[key] = val
}

func (s *Server) ListenAndServe(addr string) error {
	return http.ListenAndServe(addr, s.Handler())
}