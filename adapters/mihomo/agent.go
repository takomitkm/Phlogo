package mihomo

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/takomitkm/PhlogoGnosis/adapters/generic"
	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/measurement/defaults"
	"github.com/takomitkm/PhlogoGnosis/security"
	"github.com/takomitkm/PhlogoGnosis/selection"
	"github.com/takomitkm/PhlogoGnosis/storage"
)

// Status is the observable agent state exposed by the local API.
type Status struct {
	Version                 string    `json:"version"`
	Group                   string    `json:"group"`
	MeasureGroup            string    `json:"measure_group"`
	Manage                  bool      `json:"manage"`
	LastStep                time.Time `json:"last_step,omitempty"`
	LastError               string    `json:"last_error,omitempty"`
	SelectedNode            string    `json:"selected_node,omitempty"`
	Applied                 bool      `json:"applied"`
	RecommendationAvailable bool      `json:"recommendation_available"`
	NodeCount               int       `json:"node_count"`
}

// Agent continuously measures a measurement group and, when Manage is enabled,
// applies the selected node to the live Selector group.
type Agent struct {
	cfg       Config
	client    *Client
	decisions *selection.DecisionEngine
	workload  domain.Workload
	store     *storage.Store
	include   *regexp.Regexp
	exclude   *regexp.Regexp
	target    domain.TargetScope

	mu      sync.RWMutex
	status  Status
	lastRec *selection.Recommendation
	paths   []domain.PathInstance

	externalMu      sync.Mutex
	externalObs     []domain.Observation
	externalPassive []domain.PassiveSample
}

// New builds an agent from a validated config.
func New(cfg Config) (*Agent, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	var include, exclude *regexp.Regexp
	var err error
	if cfg.Include != "" {
		if include, err = regexp.Compile(cfg.Include); err != nil {
			return nil, fmt.Errorf("include regexp: %w", err)
		}
	}
	if cfg.Exclude != "" {
		if exclude, err = regexp.Compile(cfg.Exclude); err != nil {
			return nil, fmt.Errorf("exclude regexp: %w", err)
		}
	}
	target, err := TargetFromURL(cfg.Target)
	if err != nil {
		return nil, err
	}
	workload, err := domain.ParseWorkload(cfg.Workload)
	if err != nil {
		return nil, err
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
	a := &Agent{
		cfg:       cfg,
		client:    NewClient(cfg.Controller, cfg.Secret),
		decisions: selection.NewDecisionEngine(selection.NewPolicyRegistry(), decisionCfg),
		workload:  workload,
		store:     store,
		include:   include,
		exclude:   exclude,
		target:    target,
	}
	a.status = Status{Version: "1", Group: cfg.LiveGroup, MeasureGroup: cfg.MeasureGroup, Manage: cfg.Manage}
	return a, nil
}

// Step performs one measure/recommend/apply cycle. Errors leave the live group
// untouched (fail-open).
func (a *Agent) Step(ctx context.Context) (selection.Recommendation, error) {
	proxies, err := a.client.Proxies(ctx)
	if err != nil {
		return selection.Recommendation{}, a.fail(err)
	}
	measureInfo, ok := proxies[a.cfg.MeasureGroup]
	if !ok {
		return selection.Recommendation{}, a.fail(fmt.Errorf("measure group %q not found", a.cfg.MeasureGroup))
	}
	if measureInfo.Type != "Selector" {
		return selection.Recommendation{}, a.fail(fmt.Errorf("measure group %q is %s, not Selector", a.cfg.MeasureGroup, measureInfo.Type))
	}
	liveInfo, ok := proxies[a.cfg.LiveGroup]
	if !ok {
		return selection.Recommendation{}, a.fail(fmt.Errorf("live group %q not found", a.cfg.LiveGroup))
	}
	if liveInfo.Type != "Selector" {
		return selection.Recommendation{}, a.fail(fmt.Errorf("live group %q is %s, not Selector", a.cfg.LiveGroup, liveInfo.Type))
	}
	nodes := LeafCandidates(measureInfo, proxies, a.include, a.exclude, a.cfg.Nodes)
	if len(nodes) == 0 {
		return selection.Recommendation{}, a.fail(fmt.Errorf("no leaf nodes in measure group %q", a.cfg.MeasureGroup))
	}
	workload := a.workload
	paths, byID, err := BuildPaths(nodes, a.cfg.MeasureGroup, a.cfg.MeasureSocks, a.target, 1, time.Now().UTC())
	if err != nil {
		return selection.Recommendation{}, a.fail(err)
	}
	host := NewHost(a.client, a.cfg.MeasureGroup, a.cfg.MeasureSocks, paths, byID, a.cfg.Timeout())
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
		TargetID: "mihomo-live", Store: a.store, Guard: guard,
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
	if measured == 0 && len(paths) > 0 {
		return selection.Recommendation{}, a.fail(fmt.Errorf("all %d measurement paths failed", len(paths)))
	}
	rec, err := session.Recommend(ctx, workload)
	if err != nil {
		return selection.Recommendation{}, a.fail(err)
	}
	applied := false
	selectedNode := ""
	if rec.Selected != nil {
		selectedNode = byID[rec.Selected.Path.ID]
		if a.cfg.Manage && selectedNode != "" {
			if !containsNode(liveInfo.All, selectedNode) {
				return rec, a.fail(fmt.Errorf("selected node %q is not a member of live group %q", selectedNode, a.cfg.LiveGroup))
			}
			if err := a.client.Select(ctx, a.cfg.LiveGroup, selectedNode); err != nil {
				return rec, a.fail(err)
			}
			applied = true
		}
	}
	a.mu.Lock()
	a.lastRec = &rec
	a.paths = paths
	a.status.LastStep = time.Now().UTC()
	a.status.LastError = ""
	a.status.SelectedNode = selectedNode
	a.status.Applied = applied
	a.status.RecommendationAvailable = true
	a.status.NodeCount = len(paths)
	a.mu.Unlock()
	slog.Info("agent step", "nodes", len(paths), "measured", measured, "selected", selectedNode, "applied", applied, "managed", a.cfg.Manage)
	return rec, nil
}

func (a *Agent) fail(err error) error {
	a.mu.Lock()
	a.status.LastError = err.Error()
	a.status.LastStep = time.Now().UTC()
	a.mu.Unlock()
	slog.Error("agent step failed", "err", err)
	return err
}

// Run loops until the context is canceled. Errors never stop the loop.
func (a *Agent) Run(ctx context.Context) error {
	for {
		if _, err := a.Step(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("step failed; keeping current selection", "err", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(a.cfg.Interval()):
		}
	}
}

// LiveSelection returns the live group's current selection.
func (a *Agent) LiveSelection(ctx context.Context) (string, error) {
	return a.client.Current(ctx, a.cfg.LiveGroup)
}

// Status returns a snapshot.
func (a *Agent) Status() Status {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.status
}

// Recommendation returns the last recommendation.
func (a *Agent) Recommendation() *selection.Recommendation {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.lastRec
}

// Paths returns the last measured path set.
func (a *Agent) Paths() []domain.PathInstance {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return append([]domain.PathInstance(nil), a.paths...)
}

// Health returns the local-API health payload.
func (a *Agent) Health() map[string]any {
	return map[string]any{
		"status": "ok", "api_version": "v1",
		"capabilities": []string{"paths", "recommend", "observe", "health"},
		"agent":        a.Status(),
	}
}

// Observe accepts host-pushed observations and passive samples for the next
// cycle. Validation happens before anything is queued.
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

func containsNode(all []string, node string) bool {
	for _, n := range all {
		if n == node {
			return true
		}
	}
	return false
}

// TargetFromURL parses a probe URL into an endpoint target.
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
		var parsed int
		parsed, err = strconv.Atoi(p)
		if err != nil {
			return domain.TargetScope{}, fmt.Errorf("invalid target port %q", p)
		}
		port = parsed
	}
	return domain.TargetScope{Kind: domain.TargetEndpoint, Endpoint: &domain.Endpoint{Host: host, Port: uint16(port)}}, nil
}
