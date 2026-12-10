package mihomo

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
)

// Server exposes a read-only local API for the agent.
type Server struct {
	agent *Agent
	addr  string
	token string
	srv   *http.Server
}

// NewServer creates a local API server. The address must be loopback and a token
// is required.
func NewServer(agent *Agent, addr, token string) (*Server, error) {
	if agent == nil {
		return nil, errors.New("agent is required")
	}
	if addr == "" {
		return nil, errors.New("listen address is required")
	}
	if token == "" {
		return nil, errors.New("token is required")
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if host != "localhost" {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return nil, errors.New("local API must bind to loopback")
		}
	}
	s := &Server{agent: agent, addr: addr, token: token}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/health", s.auth(s.health))
	mux.HandleFunc("/v1/paths", s.auth(s.paths))
	mux.HandleFunc("/v1/recommend", s.auth(s.recommend))
	s.srv = &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	return s, nil
}

// Start runs the server until ctx is canceled.
func (s *Server) Start(ctx context.Context) error {
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.srv.Shutdown(shutdown)
	}()
	err := s.srv.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		provided := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(provided), []byte(s.token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	status := s.agent.Status()
	writeJSON(w, map[string]any{
		"status": "ok", "api_version": "v1",
		"capabilities": []string{"paths", "recommend", "health"},
		"agent":        status,
	})
}

func (s *Server) paths(w http.ResponseWriter, _ *http.Request) {
	paths := s.agent.Paths()
	if paths == nil {
		paths = []domain.PathInstance{}
	}
	writeJSON(w, map[string]any{"paths": paths})
}

func (s *Server) recommend(w http.ResponseWriter, _ *http.Request) {
	rec := s.agent.Recommendation()
	if rec == nil {
		http.Error(w, "no recommendation yet", http.StatusNotFound)
		return
	}
	writeJSON(w, rec)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// domainPath is an alias used only to keep an empty JSON array instead of null.
type domainPath = struct{}

var _ = context.Background
