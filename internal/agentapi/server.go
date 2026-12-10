// Package agentapi implements the loopback-only local API shared by the
// production selection agents. It is deliberately small: read health/paths/
// recommendation and accept host observations. It never forwards traffic.
package agentapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/selection"
)

// Provider is the agent surface exposed by the local API.
type Provider interface {
	Health() map[string]any
	Paths() []domain.PathInstance
	Recommendation() *selection.Recommendation
}

// Observer optionally accepts host-pushed observations and passive samples.
type Observer interface {
	Observe(observations []domain.Observation, passive []domain.PassiveSample) error
}

// Server is the loopback HTTP API.
type Server struct {
	provider Provider
	addr     string
	token    string
	srv      *http.Server
}

// NewServer creates a local API server. The address must be loopback and a token
// is required.
func NewServer(provider Provider, addr, token string) (*Server, error) {
	if provider == nil {
		return nil, errors.New("agentapi: provider is required")
	}
	if addr == "" {
		return nil, errors.New("agentapi: listen address is required")
	}
	if token == "" {
		return nil, errors.New("agentapi: token is required")
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if host != "localhost" {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return nil, errors.New("agentapi: local API must bind to loopback")
		}
	}
	s := &Server{provider: provider, addr: addr, token: token}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/health", s.auth(http.MethodGet, s.health))
	mux.HandleFunc("/v1/paths", s.auth(http.MethodGet, s.paths))
	mux.HandleFunc("/v1/recommend", s.auth(http.MethodGet, s.recommend))
	mux.HandleFunc("/v1/observe", s.auth(http.MethodPost, s.observe))
	s.srv = &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	return s, nil
}

// Handler returns the HTTP handler (used by tests and embedding).
func (s *Server) Handler() http.Handler { return s.srv.Handler }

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

func (s *Server) auth(method string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			w.Header().Set("Allow", method)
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
	writeJSON(w, s.provider.Health())
}

func (s *Server) paths(w http.ResponseWriter, _ *http.Request) {
	paths := s.provider.Paths()
	if paths == nil {
		paths = []domain.PathInstance{}
	}
	writeJSON(w, map[string]any{"paths": paths})
}

func (s *Server) recommend(w http.ResponseWriter, _ *http.Request) {
	rec := s.provider.Recommendation()
	if rec == nil {
		http.Error(w, "no recommendation yet", http.StatusNotFound)
		return
	}
	writeJSON(w, rec)
}

type observeRequest struct {
	Observations   []domain.Observation   `json:"observations"`
	PassiveSamples []domain.PassiveSample `json:"passive_samples"`
}

func (s *Server) observe(w http.ResponseWriter, r *http.Request) {
	observer, ok := s.provider.(Observer)
	if !ok {
		http.Error(w, "observe is not supported by this agent", http.StatusNotImplemented)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		http.Error(w, "cannot read body", http.StatusBadRequest)
		return
	}
	var req observeRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if len(req.Observations) == 0 && len(req.PassiveSamples) == 0 {
		http.Error(w, "empty observation batch", http.StatusBadRequest)
		return
	}
	if err := observer.Observe(req.Observations, req.PassiveSamples); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"accepted": len(req.Observations) + len(req.PassiveSamples)})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
