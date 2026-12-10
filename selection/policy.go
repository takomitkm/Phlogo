package selection

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
)

// Direction is the ranking direction of a metric.
type Direction string

const (
	LowerIsBetter  Direction = "lower"
	HigherIsBetter Direction = "higher"
)

// Valid reports whether the direction is known.
func (d Direction) Valid() bool { return d == LowerIsBetter || d == HigherIsBetter }

// Aggregation selects how a metric series is summarized. Latest is the raw last
// sample; percentiles are used for tail-latency and stability.
type Aggregation string

const (
	AggLatest Aggregation = "latest"
	AggMean   Aggregation = "mean"
	AggMedian Aggregation = "median"
	AggP50    Aggregation = "p50"
	AggP95    Aggregation = "p95"
	AggP99    Aggregation = "p99"
	AggMax    Aggregation = "max"
	AggMin    Aggregation = "min"
)

// Valid reports whether the aggregation is known.
func (a Aggregation) Valid() bool {
	switch a {
	case AggLatest, AggMean, AggMedian, AggP50, AggP95, AggP99, AggMax, AggMin:
		return true
	}
	return false
}

// RankKey is one lexicographic ranking key. Metric names are part of the
// decision contract (for example rtt.p50_ms, loss.rate, rtt.jitter_ms,
// throughput.download_bps).
type RankKey struct {
	Metric      string
	Direction   Direction
	Aggregation Aggregation
}

// Validate checks the rank key.
func (k RankKey) Validate() error {
	if strings.TrimSpace(k.Metric) == "" {
		return errors.New("selection: rank key metric is required")
	}
	if !k.Direction.Valid() {
		return fmt.Errorf("selection: invalid rank direction %q", k.Direction)
	}
	if !k.Aggregation.Valid() {
		return fmt.Errorf("selection: invalid aggregation %q", k.Aggregation)
	}
	return nil
}

// ConstraintKind is a hard filter on one metric or path property.
type ConstraintKind string

const (
	ConstraintMin       ConstraintKind = "min"
	ConstraintMax       ConstraintKind = "max"
	ConstraintPresent   ConstraintKind = "present"
	ConstraintTransport ConstraintKind = "transport"
)

// Constraint is a hard filter. A candidate that violates it is excluded with an
// explicit reason and never silently dropped.
type Constraint struct {
	Kind   ConstraintKind
	Metric string
	Value  float64
	Values []string
}

// Validate checks the constraint.
func (c Constraint) Validate() error {
	switch c.Kind {
	case ConstraintMin, ConstraintMax, ConstraintPresent:
		if strings.TrimSpace(c.Metric) == "" {
			return fmt.Errorf("selection: %s constraint requires a metric", c.Kind)
		}
	case ConstraintTransport:
		if len(c.Values) == 0 {
			return errors.New("selection: transport constraint requires values")
		}
	default:
		return fmt.Errorf("selection: invalid constraint kind %q", c.Kind)
	}
	return nil
}

// WorkloadPolicy is a workload's hard constraints, lexicographic rank keys and
// decision timing. It is data, not code: callers can register custom policies.
type WorkloadPolicy struct {
	ID            string
	Workload      domain.Workload
	Constraints   []Constraint
	RankKeys      []RankKey
	MinConfidence float64
	MaxAge        time.Duration
	TopN          int
	DecisionTTL   time.Duration
	// WeightMetric optionally derives dispersion weights from a metric. Empty
	// means equal weights across the recommended set.
	WeightMetric    string
	WeightDirection Direction
}

// Validate checks the policy.
func (p WorkloadPolicy) Validate() error {
	if strings.TrimSpace(p.ID) == "" {
		return errors.New("selection: policy id is required")
	}
	if strings.TrimSpace(string(p.Workload)) == "" {
		return errors.New("selection: policy workload is required")
	}
	if len(p.RankKeys) == 0 {
		return errors.New("selection: policy requires at least one rank key")
	}
	for _, k := range p.RankKeys {
		if err := k.Validate(); err != nil {
			return err
		}
	}
	for _, c := range p.Constraints {
		if err := c.Validate(); err != nil {
			return err
		}
	}
	if p.MinConfidence < 0 || p.MinConfidence > 1 {
		return errors.New("selection: min confidence must be within [0,1]")
	}
	if p.WeightMetric != "" && !p.WeightDirection.Valid() {
		return errors.New("selection: weight metric requires a direction")
	}
	return nil
}

// PolicyRegistry holds workload policies.
type PolicyRegistry struct {
	mu     sync.RWMutex
	byID   map[string]WorkloadPolicy
	byLoad map[domain.Workload]string
}

// NewPolicyRegistry returns a registry with the built-in policies.
func NewPolicyRegistry() *PolicyRegistry {
	r := &PolicyRegistry{byID: map[string]WorkloadPolicy{}, byLoad: map[domain.Workload]string{}}
	for _, p := range BuiltinPolicies() {
		_ = r.Register(p)
	}
	return r
}

// Register adds a policy. Registering a new workload is how custom workloads are
// supported; a later registration for the same workload replaces the earlier one.
func (r *PolicyRegistry) Register(p WorkloadPolicy) error {
	if err := p.Validate(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.byID[p.ID]; exists {
		return fmt.Errorf("selection: policy %s already registered", p.ID)
	}
	r.byID[p.ID] = p
	r.byLoad[p.Workload] = p.ID
	return nil
}

// Get returns the policy for a workload.
func (r *PolicyRegistry) Get(w domain.Workload) (WorkloadPolicy, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	id, ok := r.byLoad[w]
	if !ok {
		return WorkloadPolicy{}, false
	}
	p, ok := r.byID[id]
	return p, ok
}

// ByID returns a policy by ID.
func (r *PolicyRegistry) ByID(id string) (WorkloadPolicy, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.byID[id]
	return p, ok
}

// Workloads returns the registered workloads in deterministic order.
func (r *PolicyRegistry) Workloads() []domain.Workload {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]domain.Workload, 0, len(r.byLoad))
	for w := range r.byLoad {
		out = append(out, w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// BuiltinPolicies returns the default workload policies. Defaults are reference
// points, not hardcoded truth: every caller may register its own policy.
func BuiltinPolicies() []WorkloadPolicy {
	return []WorkloadPolicy{
		{
			ID: "online-game-v1", Workload: domain.WorkloadOnlineGame, TopN: 3,
			MaxAge: 2 * time.Minute, MinConfidence: 0.5, DecisionTTL: 30 * time.Second,
			Constraints: []Constraint{
				{Kind: ConstraintPresent, Metric: "loss.rate"},
				{Kind: ConstraintMax, Metric: "loss.rate", Value: 0.02},
				{Kind: ConstraintMax, Metric: "rtt.jitter_ms", Value: 30},
				{Kind: ConstraintMax, Metric: "rtt.p50_ms", Value: 120},
			},
			RankKeys: []RankKey{
				{Metric: "loss.rate", Direction: LowerIsBetter, Aggregation: AggMean},
				{Metric: "rtt.p95_ms", Direction: LowerIsBetter, Aggregation: AggP95},
				{Metric: "rtt.jitter_ms", Direction: LowerIsBetter, Aggregation: AggMean},
			},
			WeightMetric: "rtt.p50_ms", WeightDirection: LowerIsBetter,
		},
		{
			// game_udp ranks the UDP path itself. A TCP-only path cannot satisfy
			// "udp.reachable", so it is excluded instead of being silently used.
			ID: "game-udp-v1", Workload: domain.WorkloadGameUDP, TopN: 3,
			MaxAge: 90 * time.Second, MinConfidence: 0.5, DecisionTTL: 30 * time.Second,
			Constraints: []Constraint{
				{Kind: ConstraintPresent, Metric: "udp.reachable"},
				{Kind: ConstraintMin, Metric: "udp.reachable", Value: 1},
				{Kind: ConstraintMax, Metric: "udp.loss_rate", Value: 0.02},
			},
			RankKeys: []RankKey{
				{Metric: "udp.loss.burst_max", Direction: LowerIsBetter, Aggregation: AggMax},
				{Metric: "udp.rtt.p95_ms", Direction: LowerIsBetter, Aggregation: AggP95},
				{Metric: "udp.rtt.jitter_ms", Direction: LowerIsBetter, Aggregation: AggMean},
			},
			WeightMetric: "udp.rtt.p50_ms", WeightDirection: LowerIsBetter,
		},
		{
			ID: "voice-v1", Workload: domain.WorkloadVoice, TopN: 3,
			MaxAge: 2 * time.Minute, MinConfidence: 0.5, DecisionTTL: 30 * time.Second,
			Constraints: []Constraint{
				{Kind: ConstraintPresent, Metric: "loss.rate"},
				{Kind: ConstraintMax, Metric: "loss.rate", Value: 0.03},
				{Kind: ConstraintMax, Metric: "rtt.jitter_ms", Value: 30},
				{Kind: ConstraintMax, Metric: "rtt.p50_ms", Value: 150},
			},
			RankKeys: []RankKey{
				{Metric: "rtt.jitter_ms", Direction: LowerIsBetter, Aggregation: AggMean},
				{Metric: "loss.rate", Direction: LowerIsBetter, Aggregation: AggMean},
				{Metric: "rtt.p50_ms", Direction: LowerIsBetter, Aggregation: AggP50},
			},
			WeightMetric: "rtt.p50_ms", WeightDirection: LowerIsBetter,
		},
		{
			ID: "voice-video-v1", Workload: domain.WorkloadVoiceVideo, TopN: 3,
			MaxAge: 2 * time.Minute, MinConfidence: 0.5, DecisionTTL: 30 * time.Second,
			Constraints: []Constraint{
				{Kind: ConstraintPresent, Metric: "loss.rate"},
				{Kind: ConstraintMax, Metric: "loss.rate", Value: 0.04},
				{Kind: ConstraintMax, Metric: "rtt.jitter_ms", Value: 35},
				{Kind: ConstraintMax, Metric: "rtt.p50_ms", Value: 180},
			},
			RankKeys: []RankKey{
				{Metric: "rtt.jitter_ms", Direction: LowerIsBetter, Aggregation: AggMean},
				{Metric: "loss.burst_max", Direction: LowerIsBetter, Aggregation: AggMax},
				{Metric: "loss.rate", Direction: LowerIsBetter, Aggregation: AggMean},
			},
			WeightMetric: "rtt.jitter_ms", WeightDirection: LowerIsBetter,
		},
		{
			ID: "video-v1", Workload: domain.WorkloadVideo, TopN: 3,
			MaxAge: 5 * time.Minute, MinConfidence: 0.5, DecisionTTL: 60 * time.Second,
			Constraints: []Constraint{
				{Kind: ConstraintPresent, Metric: "loss.rate"},
				{Kind: ConstraintMax, Metric: "loss.rate", Value: 0.05},
				{Kind: ConstraintMin, Metric: "throughput.download_bps", Value: 500 * 1000},
				{Kind: ConstraintMax, Metric: "rtt.p50_ms", Value: 200},
			},
			RankKeys: []RankKey{
				{Metric: "throughput.download_bps", Direction: HigherIsBetter, Aggregation: AggMean},
				{Metric: "loss.rate", Direction: LowerIsBetter, Aggregation: AggMean},
				{Metric: "rtt.p50_ms", Direction: LowerIsBetter, Aggregation: AggP50},
			},
			WeightMetric: "throughput.download_bps", WeightDirection: HigherIsBetter,
		},
		{
			ID: "streaming-v1", Workload: domain.WorkloadStreaming, TopN: 3,
			MaxAge: 5 * time.Minute, MinConfidence: 0.5, DecisionTTL: 60 * time.Second,
			Constraints: []Constraint{
				{Kind: ConstraintPresent, Metric: "throughput.download_bps"},
				{Kind: ConstraintMin, Metric: "throughput.download_bps", Value: 2 * 1000 * 1000},
				{Kind: ConstraintMax, Metric: "loss.rate", Value: 0.03},
				{Kind: ConstraintMax, Metric: "ttfb.p95_ms", Value: 1200},
			},
			RankKeys: []RankKey{
				{Metric: "throughput.download_bps", Direction: HigherIsBetter, Aggregation: AggMean},
				{Metric: "ttfb.p95_ms", Direction: LowerIsBetter, Aggregation: AggP95},
				{Metric: "loss.rate", Direction: LowerIsBetter, Aggregation: AggMean},
			},
			WeightMetric: "throughput.download_bps", WeightDirection: HigherIsBetter,
		},
		{
			ID: "download-v1", Workload: domain.WorkloadDownload, TopN: 3,
			MaxAge: 5 * time.Minute, MinConfidence: 0.5, DecisionTTL: 60 * time.Second,
			Constraints: []Constraint{
				{Kind: ConstraintPresent, Metric: "throughput.download_bps"},
				{Kind: ConstraintMin, Metric: "throughput.download_bps", Value: 1 * 1000 * 1000},
				{Kind: ConstraintMax, Metric: "loss.rate", Value: 0.1},
			},
			RankKeys: []RankKey{
				{Metric: "throughput.download_bps", Direction: HigherIsBetter, Aggregation: AggMean},
				{Metric: "loss.rate", Direction: LowerIsBetter, Aggregation: AggMean},
				{Metric: "rtt.p50_ms", Direction: LowerIsBetter, Aggregation: AggP50},
			},
			WeightMetric: "throughput.download_bps", WeightDirection: HigherIsBetter,
		},
		{
			ID: "web-v1", Workload: domain.WorkloadWeb, TopN: 3,
			MaxAge: 3 * time.Minute, MinConfidence: 0.4, DecisionTTL: 45 * time.Second,
			Constraints: []Constraint{
				{Kind: ConstraintPresent, Metric: "rtt.p50_ms"},
				{Kind: ConstraintMax, Metric: "rtt.p50_ms", Value: 300},
				{Kind: ConstraintMax, Metric: "loss.rate", Value: 0.05},
			},
			RankKeys: []RankKey{
				{Metric: "rtt.p95_ms", Direction: LowerIsBetter, Aggregation: AggP95},
				{Metric: "ttfb.p95_ms", Direction: LowerIsBetter, Aggregation: AggP95},
				{Metric: "loss.rate", Direction: LowerIsBetter, Aggregation: AggMean},
			},
			WeightMetric: "rtt.p50_ms", WeightDirection: LowerIsBetter,
		},
		{
			ID: "general-vpn-v1", Workload: domain.WorkloadGeneralVPN, TopN: 3,
			MaxAge: 3 * time.Minute, MinConfidence: 0.3, DecisionTTL: 60 * time.Second,
			Constraints: []Constraint{
				{Kind: ConstraintPresent, Metric: "rtt.p50_ms"},
			},
			RankKeys: []RankKey{
				{Metric: "loss.rate", Direction: LowerIsBetter, Aggregation: AggMean},
				{Metric: "rtt.p50_ms", Direction: LowerIsBetter, Aggregation: AggP50},
				{Metric: "rtt.jitter_ms", Direction: LowerIsBetter, Aggregation: AggMean},
			},
			WeightMetric: "rtt.p50_ms", WeightDirection: LowerIsBetter,
		},
	}
}
