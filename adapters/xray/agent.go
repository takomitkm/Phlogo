package xray

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/takomitkm/PhlogoGnosis/adapters/generic"
	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/internal/socks"
	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/measurement/defaults"
	"github.com/takomitkm/PhlogoGnosis/security"
	"github.com/takomitkm/PhlogoGnosis/selection"
	"github.com/takomitkm/PhlogoGnosis/storage"
)

// Status is the observable agent state.
type Status struct {
	Version       string    `json:"version"`
	Balancer      string    `json:"balancer"`
	Manage        bool      `json:"manage"`
	LastStep      time.Time `json:"last_step,omitempty"`
	LastError     string    `json:"last_error,omitempty"`
	SelectedLabel string    `json:"selected_label,omitempty"`
	SelectedTag   string    `json:"selected_tag,omitempty"`
	Applied       bool      `json:"applied"`
	NodeCount     int       `json:"node_count"`
	LiveExit      string    `json:"live_exit,omitempty"`
	LiveError     string    `json:"live_error,omitempty"`
}

// Agent measures per-node SOCKS inbounds and applies the recommendation to an
// Xray balancer via `xray api bo`.
type Agent struct {
	cfg       Config
	decisions *selection.DecisionEngine
	workload  domain.Workload
	store     *storage.Store
	target    domain.TargetScope

	mu     sync.RWMutex
	status Status
	rec    *selection.Recommendation
	paths  []domain.PathInstance

	externalMu      sync.Mutex
	externalObs     []domain.Observation
	externalPassive []domain.PassiveSample
}

// New builds an Xray agent.
func New(cfg Config) (*Agent, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	workload, err := domain.ParseWorkload(cfg.Workload)
	if err != nil {
		return nil, err
	}
	target, err := TargetFromURL(cfg.Target)
	if err != nil {
		return nil, err
	}
	if !strings.ContainsAny(cfg.XrayBinary, `/\\`) {
		cfg.XrayBinary, _ = exec.LookPath(cfg.XrayBinary)
	}
	if cfg.XrayBinary == "" {
		return nil, fmt.Errorf("xray binary %q not found", cfg.XrayBinary)
	}
	decisionCfg := selection.DefaultDecisionConfig()
	decisionCfg.SwitchMargin = cfg.SwitchMargin
	decisionCfg.MinDwell = time.Duration(cfg.MinDwellSeconds) * time.Second
	decisionCfg.Cooldown = time.Duration(cfg.CooldownSeconds) * time.Second
	decisionCfg.Confirmations = cfg.Confirmations
	decisionCfg.FailureThreshold = cfg.FailureThreshold
	decisionCfg.RecoveryThreshold = cfg.RecoveryThreshold
	decisionCfg.TopN = cfg.TopN
	decisionCfg.MaxAge = time.Duration(cfg.MaxAgeSeconds) * time.Second
	decisionCfg.DecisionTTL = time.Duration(cfg.DecisionTTLSeconds) * time.Second
	var store *storage.Store
	if cfg.DataPath != "" {
		store, err = storage.Open(cfg.DataPath, 0, 0)
		if err != nil {
			return nil, err
		}
	}
	a := &Agent{cfg: cfg, decisions: selection.NewDecisionEngine(selection.NewPolicyRegistry(), decisionCfg), workload: workload, store: store, target: target}
	a.status = Status{Version: "1", Balancer: cfg.Balancer, Manage: cfg.Manage}
	return a, nil
}

// Step measures all mapped nodes, recommends and optionally overrides the
// balancer. Errors leave the override untouched (fail-open).
func (a *Agent) Step(ctx context.Context) (selection.Recommendation, error) {
	raw, err := os.ReadFile(a.cfg.MapPath)
	if err != nil {
		return selection.Recommendation{}, a.fail(err)
	}
	var mf MapFile
	if err := json.Unmarshal(raw, &mf); err != nil {
		return selection.Recommendation{}, a.fail(fmt.Errorf("decode map: %w", err))
	}
	if len(mf.Nodes) == 0 {
		return selection.Recommendation{}, a.fail(fmt.Errorf("map %s has no nodes", a.cfg.MapPath))
	}
	paths, byID, err := BuildPaths(mf.Nodes, mf.Core, a.target, 1, time.Now().UTC())
	if err != nil {
		return selection.Recommendation{}, a.fail(err)
	}
	host := NewHost(paths, byID, a.cfg.Timeout())
	policy := security.DefaultPolicy()
	if a.cfg.AllowLocal {
		policy.AllowLoopback = true
		policy.AllowPrivate = true
	}
	guard, err := security.NewGuard(policy)
	if err != nil {
		return selection.Recommendation{}, a.fail(err)
	}
	registry, err := defaults.New(nil)
	if err != nil {
		return selection.Recommendation{}, a.fail(err)
	}
	adapter, err := generic.New(host)
	if err != nil {
		return selection.Recommendation{}, a.fail(err)
	}
	session, err := generic.NewSession(adapter, measurement.NewExecutor(registry), a.decisions, generic.SessionOptions{
		TargetID: "xray-live", Store: a.store, Guard: guard,
	})
	if err != nil {
		return selection.Recommendation{}, a.fail(err)
	}
	obs, passive := a.drainExternal()
	if len(obs) > 0 || len(passive) > 0 {
		known := make(map[domain.PathID]bool, len(paths))
		for _, p := range paths {
			known[p.ID] = true
		}
		obs = filterObservations(obs, known)
		passive = filterPassive(passive, known)
		if err := session.IngestObservations(obs...); err != nil {
			slog.Warn("external observations rejected", "err", err)
		}
		if err := session.IngestPassive(passive...); err != nil {
			slog.Warn("external passive samples rejected", "err", err)
		}
	}
	matrices := []string{"TEST_PING_P50_RTT", "TEST_PING_P95_RTT", "TEST_PING_JITTER", "TEST_PING_LOSS", "TEST_PING_LOSS_SEQUENCE", "TEST_TTFB_P95"}
	params := map[string]any{"url": a.cfg.Target, "repeats": a.cfg.Repeats, "timeout_ms": int(a.cfg.Timeout() / time.Millisecond)}
	if a.cfg.DownloadURL != "" {
		matrices = append(matrices, "SPEED_DOWNLOAD_AVG", "SPEED_DOWNLOAD_BYTES")
		params["download_url"] = a.cfg.DownloadURL
		params["max_bytes"] = 256 * 1024
		params["max_duration_ms"] = 4000
	}
	if a.cfg.UDPTarget != "" {
		matrices = append(matrices, "UDP_CONNECTIVITY", "UDP_RTT", "UDP_RESPONSE_BYTES",
			"UDP_LOSS_SEQUENCE", "UDP_LOSS_RATE", "UDP_RTT_P50", "UDP_RTT_P95", "UDP_JITTER")
		params["udp_target"] = a.cfg.UDPTarget
		params["udp_timeout_ms"] = 1000
		params["udp_repeats"] = 5
		if a.cfg.UDPMode != "" {
			params["udp_mode"] = a.cfg.UDPMode
		}
	}
	measured := 0
	for _, path := range paths {
		runCtx, cancel := context.WithTimeout(ctx, a.cfg.Timeout())
		_, err := session.Measure(runCtx, path.ID, matrices, params)
		cancel()
		if err == nil {
			measured++
		}
	}
	if measured == 0 {
		return selection.Recommendation{}, a.fail(fmt.Errorf("all %d measurement paths failed", len(paths)))
	}
	rec, err := session.Recommend(ctx, a.workload)
	if err != nil {
		return selection.Recommendation{}, a.fail(err)
	}
	status := Status{Version: "1", Balancer: a.cfg.Balancer, Manage: a.cfg.Manage, LastStep: time.Now().UTC(), NodeCount: len(paths)}
	if rec.Selected != nil {
		node := byID[rec.Selected.Path.ID]
		status.SelectedLabel, status.SelectedTag = node.Label, node.Tag
		if a.cfg.Manage {
			if err := a.apply(ctx, node.Tag); err != nil {
				a.mu.Lock()
				a.status = status
				a.status.LastError = err.Error()
				a.mu.Unlock()
				return rec, err
			}
			status.Applied = true
			exit, exitErr := a.probeLive(ctx)
			status.LiveExit = exit
			if exitErr != nil {
				status.LiveError = exitErr.Error()
			}
		}
	}
	a.mu.Lock()
	a.status = status
	recCopy := rec
	a.rec = &recCopy
	a.paths = append([]domain.PathInstance(nil), paths...)
	a.mu.Unlock()
	slog.Info("xray agent step", "nodes", len(paths), "measured", measured, "selected", status.SelectedLabel, "applied", status.Applied, "live_exit", status.LiveExit)
	return rec, nil
}

func (a *Agent) apply(ctx context.Context, tag string) error {
	cmd := exec.CommandContext(ctx, a.cfg.XrayBinary, "api", "bo", "--server="+a.cfg.APIServer, "-b", a.cfg.Balancer, tag)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("xray api bo %s: %w: %s", tag, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// exitURLs are tried in order: some egress nodes block individual echo services.
var exitURLs = []string{"https://api.ipify.org", "https://ifconfig.me/ip", "https://icanhazip.com"}

func (a *Agent) probeLive(ctx context.Context) (string, error) {
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		return socks.Dial(ctx, a.cfg.LiveSocks, address, "", "", a.cfg.Timeout())
	}
	var lastErr error
	for _, raw := range exitURLs {
		ip, err := fetchExit(ctx, dial, raw)
		if err == nil && ip != "" {
			return ip, nil
		}
		if err != nil {
			lastErr = fmt.Errorf("%s: %w", raw, err)
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no exit-IP URL configured")
	}
	return "", lastErr
}

func fetchExit(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), rawURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DialContext: dial, DisableKeepAlives: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}
	return parseIP(string(raw))
}

func (a *Agent) fail(err error) error {
	a.mu.Lock()
	a.status.LastError = err.Error()
	a.status.LastStep = time.Now().UTC()
	a.mu.Unlock()
	slog.Error("xray agent step failed", "err", err)
	return err
}

// Run loops until canceled; errors never stop the loop.
func (a *Agent) Run(ctx context.Context) error {
	for {
		if _, err := a.Step(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("xray step failed; keeping current override", "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(a.cfg.Interval()):
		}
	}
}

// Status returns a snapshot.
func (a *Agent) Status() Status {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.status
}

// Health returns the local-API health payload.
func (a *Agent) Health() map[string]any {
	return map[string]any{
		"status": "ok", "api_version": "v1",
		"capabilities": []string{"paths", "recommend", "observe", "health"},
		"agent":        a.Status(),
	}
}

// Recommendation returns the last recommendation.
func (a *Agent) Recommendation() *selection.Recommendation {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.rec
}

// Paths returns the last measured path set.
func (a *Agent) Paths() []domain.PathInstance {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]domain.PathInstance(nil), a.paths...)
}

// Observe accepts host-pushed observations and passive samples for the next
// cycle.
func (a *Agent) Observe(observations []domain.Observation, passive []domain.PassiveSample) error {
	for _, o := range observations {
		if err := o.Validate(); err != nil {
			return err
		}
	}
	for _, sample := range passive {
		if err := sample.Validate(); err != nil {
			return err
		}
	}
	a.externalMu.Lock()
	defer a.externalMu.Unlock()
	if len(a.externalObs)+len(observations) > 1024 || len(a.externalPassive)+len(passive) > 1024 {
		return fmt.Errorf("external observation queue is full")
	}
	a.externalObs = append(a.externalObs, observations...)
	a.externalPassive = append(a.externalPassive, passive...)
	return nil
}

func (a *Agent) drainExternal() ([]domain.Observation, []domain.PassiveSample) {
	a.externalMu.Lock()
	defer a.externalMu.Unlock()
	obs, passive := a.externalObs, a.externalPassive
	a.externalObs, a.externalPassive = nil, nil
	return obs, passive
}

func filterObservations(obs []domain.Observation, known map[domain.PathID]bool) []domain.Observation {
	out := obs[:0]
	for _, o := range obs {
		if known[o.Provenance.PathID] {
			out = append(out, o)
		}
	}
	return out
}

func filterPassive(samples []domain.PassiveSample, known map[domain.PathID]bool) []domain.PassiveSample {
	out := samples[:0]
	for _, sample := range samples {
		if known[sample.PathID] {
			out = append(out, sample)
		}
	}
	return out
}

// TargetFromURL parses a probe URL.
func TargetFromURL(raw string) (domain.TargetScope, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return domain.TargetScope{}, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return domain.TargetScope{}, fmt.Errorf("unsupported target scheme %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return domain.TargetScope{}, fmt.Errorf("target %q has no host", raw)
	}
	port := 443
	if u.Scheme == "http" {
		port = 80
	}
	if p := u.Port(); p != "" {
		parsed, err := strconv.Atoi(p)
		if err != nil {
			return domain.TargetScope{}, fmt.Errorf("invalid target port %q", p)
		}
		port = parsed
	}
	return domain.TargetScope{Kind: domain.TargetEndpoint, Endpoint: &domain.Endpoint{Host: host, Port: uint16(port)}}, nil
}

func parseIP(s string) (string, error) {
	for _, candidate := range strings.Fields(s) {
		if ip := net.ParseIP(strings.TrimSpace(candidate)); ip != nil {
			return ip.String(), nil
		}
	}
	return "", fmt.Errorf("no IP in response %q", strings.TrimSpace(s))
}
