package selection

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/scoring"
)

// Metric names used by the decision contract. Adapters map measurement matrix
// results onto these names; they are not host-specific.
const (
	MetricReachability   = "reachability"
	MetricLossRate       = "loss.rate"
	MetricLossBurstMax   = "loss.burst_max"
	MetricLossBurstMean  = "loss.burst_mean"
	MetricLossBurstCount = "loss.burst_count"
	MetricRTTp50         = "rtt.p50_ms"
	MetricRTTp95         = "rtt.p95_ms"
	MetricJitter         = "rtt.jitter_ms"
	MetricTTFBp95        = "ttfb.p95_ms"
	MetricThroughputDown = "throughput.download_bps"
	MetricThroughputUp   = "throughput.upload_bps"
	MetricUDPReachable   = "udp.reachable"
	MetricUDPLossRate    = "udp.loss_rate"
	MetricUDPBurstMax    = "udp.loss.burst_max"
	MetricUDPBurstMean   = "udp.loss.burst_mean"
	MetricUDPBurstCount  = "udp.loss.burst_count"
	MetricUDPRTT         = "udp.rtt_ms"
	MetricUDPRTTp50      = "udp.rtt.p50_ms"
	MetricUDPRTTp95      = "udp.rtt.p95_ms"
	MetricUDPJitter      = "udp.rtt.jitter_ms"
)

// PathCandidate is one path plus its observed metric series. LongTerm is the
// ewma-v1 profile; it is used for explanation only and is never a real-time
// ranking key.
type PathCandidate struct {
	Path     domain.PathInstance
	Series   map[string][]domain.Observation
	LongTerm *scoring.ScoreResult
}

// NewPathCandidate creates an empty candidate for a path.
func NewPathCandidate(path domain.PathInstance) PathCandidate {
	return PathCandidate{Path: path, Series: map[string][]domain.Observation{}}
}

// AddObservation appends one observation to its metric series.
func (c *PathCandidate) AddObservation(o domain.Observation) {
	if c.Series == nil {
		c.Series = map[string][]domain.Observation{}
	}
	c.Series[o.Metric] = append(c.Series[o.Metric], o)
}

// Latest returns the newest observation for a metric.
func (c PathCandidate) Latest(metric string) (domain.Observation, bool) {
	series := c.Series[metric]
	if len(series) == 0 {
		return domain.Observation{}, false
	}
	newest := series[0]
	for _, o := range series[1:] {
		if o.Timestamp.After(newest.Timestamp) {
			newest = o
		}
	}
	return newest, true
}

// RankValue is one computed rank metric with its aggregation.
type RankValue struct {
	Metric      string
	Aggregation Aggregation
	Direction   Direction
	Value       float64
	State       domain.MetricState
	At          time.Time
	Present     bool
}

// RankedPath is one recommended candidate.
type RankedPath struct {
	Path       domain.PathInstance
	RankKey    []RankValue
	Metrics    map[string]RankValue
	Weight     float64
	Confidence float64
	Reasons    []string
	LongTerm   *scoring.ScoreResult
}

// ExcludedPath records why a candidate did not enter the ranking.
type ExcludedPath struct {
	PathID      domain.PathID
	DisplayName string
	Reasons     []string
}

// Recommendation is the explainable decision output.
type Recommendation struct {
	TargetID           string
	Workload           domain.Workload
	PolicyID           string
	Generation         uint64
	Selected           *RankedPath
	Ranked             []RankedPath
	Exploration        []RankedPath
	Excluded           []ExcludedPath
	MissingMetrics     []string
	Confidence         float64
	DataFreshness      time.Duration
	Switched           bool
	Provisional        bool
	Previous           domain.PathID
	Reason             string
	DecisionValidUntil time.Time
	ReevaluateWhen     []string
	GeneratedAt        time.Time
}

// DecisionConfig is engine-wide decision timing and hysteresis.
type DecisionConfig struct {
	MinConfidence     float64
	SwitchMargin      float64 // relative improvement required to switch
	MinDwell          time.Duration
	Cooldown          time.Duration
	Confirmations     int
	FailureThreshold  int
	RecoveryThreshold int
	ExplorationLimit  int
	MaxAge            time.Duration
	TopN              int
	DecisionTTL       time.Duration
	Now               func() time.Time
	// Pareto optionally pre-filters dominated candidates before lexicographic
	// ranking. Nil or Enabled=false leaves the original pipeline untouched.
	Pareto *ParetoConfig
}

// DefaultDecisionConfig returns conservative defaults: relative hysteresis,
// minimum dwell, failure decay and a stricter recovery threshold.
func DefaultDecisionConfig() DecisionConfig {
	return DecisionConfig{
		MinConfidence: 0.3, SwitchMargin: 0.15, MinDwell: 30 * time.Second,
		Cooldown: 30 * time.Second, Confirmations: 2, FailureThreshold: 3,
		RecoveryThreshold: 2, ExplorationLimit: 1, MaxAge: 3 * time.Minute,
		TopN: 3, DecisionTTL: 60 * time.Second,
	}
}

type pathRuntime struct {
	failures      int
	successes     int
	degraded      bool
	lastOutcomeAt time.Time
}

type targetRuntime struct {
	current      domain.PathID
	pending      domain.PathID
	pendingWins  int
	lastSwitch   time.Time
	lastDecision time.Time
}

// DecisionEngine runs the five-stage pipeline: hard constraints, confidence,
// workload lexicographic ranking, hysteresis, and Top-N + weights + reasons.
// The legacy Selector remains available for node-based callers.
type DecisionEngine struct {
	policies *PolicyRegistry
	cfg      DecisionConfig
	mu       sync.Mutex
	paths    map[domain.PathID]*pathRuntime
	targets  map[string]*targetRuntime
}

// NewDecisionEngine creates an engine. A nil registry uses the built-ins.
func NewDecisionEngine(policies *PolicyRegistry, cfg DecisionConfig) *DecisionEngine {
	if policies == nil {
		policies = NewPolicyRegistry()
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	if cfg.Confirmations < 1 {
		cfg.Confirmations = 1
	}
	if cfg.FailureThreshold < 1 {
		cfg.FailureThreshold = 1
	}
	if cfg.RecoveryThreshold < 1 {
		cfg.RecoveryThreshold = 1
	}
	if cfg.TopN < 1 {
		cfg.TopN = 1
	}
	return &DecisionEngine{policies: policies, cfg: cfg, paths: map[domain.PathID]*pathRuntime{}, targets: map[string]*targetRuntime{}}
}

// Current returns the current path for a target.
func (e *DecisionEngine) Current(targetID string) domain.PathID {
	e.mu.Lock()
	defer e.mu.Unlock()
	if st := e.targets[targetID]; st != nil {
		return st.current
	}
	return ""
}

type evaluated struct {
	cand       PathCandidate
	rank       []RankValue
	metrics    map[string]RankValue
	confidence float64
	freshness  time.Duration
	reasons    []string
}

// Decide evaluates candidates and returns an explainable recommendation. The
// current path is kept unless a candidate is better by the relative margin, the
// dwell/cooldown has elapsed and confirmations agree.
func (e *DecisionEngine) Decide(targetID string, workload domain.Workload, generation uint64, candidates []PathCandidate) (Recommendation, error) {
	if strings.TrimSpace(targetID) == "" {
		return Recommendation{}, fmt.Errorf("selection: target id is required")
	}
	if generation == 0 {
		return Recommendation{}, fmt.Errorf("selection: generation is required")
	}
	policy, ok := e.policies.Get(workload)
	if !ok {
		return Recommendation{}, fmt.Errorf("selection: no policy for workload %q", workload)
	}
	now := e.cfg.Now()
	maxAge := e.cfg.MaxAge
	if policy.MaxAge > 0 && (maxAge <= 0 || policy.MaxAge < maxAge) {
		maxAge = policy.MaxAge
	}
	minConfidence := policy.MinConfidence
	if minConfidence <= 0 {
		minConfidence = e.cfg.MinConfidence
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	rec := Recommendation{
		TargetID: targetID, Workload: workload, PolicyID: policy.ID, Generation: generation,
		GeneratedAt: now,
	}
	if st := e.targets[targetID]; st != nil {
		rec.Previous = st.current
	}
	var eligible []evaluated
	var exploration []evaluated
	var excluded []ExcludedPath
	missingSet := map[string]bool{}
	for _, cand := range candidates {
		ev := e.evaluate(cand, policy, generation, now, maxAge)
		if len(ev.reasons) > 0 {
			excluded = append(excluded, ExcludedPath{PathID: cand.Path.ID, DisplayName: cand.Path.DisplayName, Reasons: ev.reasons})
			for _, reason := range ev.reasons {
				if strings.HasPrefix(reason, "missing metric ") {
					missingSet[strings.TrimPrefix(reason, "missing metric ")] = true
				}
			}
			continue
		}
		for _, key := range policy.RankKeys {
			if rv := ev.metrics[key.Metric]; !rv.Present {
				missingSet[key.Metric] = true
			}
		}
		if ev.confidence < minConfidence {
			ev.reasons = append(ev.reasons, fmt.Sprintf("exploration: confidence %.2f below %.2f", ev.confidence, minConfidence))
			exploration = append(exploration, ev)
			continue
		}
		eligible = append(eligible, ev)
	}
	sortEvaluated(eligible, policy.RankKeys)
	sortEvaluated(exploration, policy.RankKeys)
	if e.cfg.Pareto != nil && e.cfg.Pareto.Enabled && e.cfg.Pareto.Validate() == nil && len(eligible) > 1 {
		kept, dominated := paretoFilter(eligible, e.cfg.Pareto.Metrics)
		eligible = kept
		excluded = append(excluded, dominated...)
	}
	sort.Slice(excluded, func(i, j int) bool { return excluded[i].PathID < excluded[j].PathID })
	for m := range missingSet {
		rec.MissingMetrics = append(rec.MissingMetrics, m)
	}
	sort.Strings(rec.MissingMetrics)
	rec.Excluded = excluded

	st := e.targets[targetID]
	if st == nil {
		st = &targetRuntime{}
		e.targets[targetID] = st
	}
	st.lastDecision = now

	// Nothing eligible: keep a still-valid current path, else report failure.
	if len(eligible) == 0 {
		if st.current != "" {
			for _, cand := range candidates {
				if cand.Path.ID == st.current {
					rec.Selected = &RankedPath{Path: cand.Path, Reasons: []string{"retained despite no eligible candidate"}}
					rec.Reason = "no eligible candidate; current path retained"
					rec.Confidence = 0
					rec.DecisionValidUntil = now.Add(decisionTTL(policy, e.cfg))
					rec.ReevaluateWhen = []string{"current path becomes eligible again", "new measurement arrives", "config generation changes"}
					return rec, nil
				}
			}
		}
		if len(exploration) > 0 && st.current == "" {
			top := exploration[0]
			rec.Exploration = rankedPaths(exploration, policy, e.topN())
			rec.Selected = &rec.Exploration[0]
			rec.Selected.Reasons = append(rec.Selected.Reasons, "cold start: provisional exploration choice, not a verified healthy path")
			rec.Provisional = true
			rec.Reason = "cold start: no verified candidate; provisional exploration selection"
			rec.Confidence = top.confidence
			st.current = top.cand.Path.ID
			st.lastSwitch = now
			rec.DecisionValidUntil = now.Add(decisionTTL(policy, e.cfg))
			rec.ReevaluateWhen = []string{"confidence rises above threshold", "new measurement arrives"}
			return rec, nil
		}
		rec.Reason = "no eligible candidate and no current path retained"
		rec.DecisionValidUntil = now.Add(decisionTTL(policy, e.cfg))
		rec.ReevaluateWhen = []string{"new measurement arrives", "path validation recovers", "config generation changes"}
		return rec, nil
	}

	rec.Ranked = rankedPaths(eligible, policy, e.topN())
	rec.Exploration = rankedPaths(exploration, policy, e.cfg.ExplorationLimit)
	rec.DecisionValidUntil = now.Add(decisionTTL(policy, e.cfg))
	best := rec.Ranked[0]
	rec.Confidence = best.Confidence
	rec.DataFreshness = newestFreshnessEligible(eligible, now)
	rec.ReevaluateWhen = []string{"new measurement arrives", "decision expires", "config generation changes", "current path fails"}

	current := findRanked(rec.Ranked, st.current)
	switch {
	case st.current == "":
		rec.Selected = &rec.Ranked[0]
		rec.Selected.Reasons = append(rec.Selected.Reasons, "initial selection")
		st.current = best.Path.ID
		st.lastSwitch = now
		rec.Reason = "initial selection: best eligible candidate"
	case current == nil:
		rec.Selected = &rec.Ranked[0]
		rec.Selected.Reasons = append(rec.Selected.Reasons, "failover: previous path is no longer eligible")
		rec.Previous = st.current
		st.current = best.Path.ID
		st.lastSwitch = now
		st.pending, st.pendingWins = "", 0
		rec.Switched = true
		rec.Reason = "failover: current path became ineligible"
	case best.Path.ID == current.Path.ID:
		rec.Selected = current
		st.pending, st.pendingWins = "", 0
		rec.Reason = "current path remains best"
	default:
		gain := relativeGainLexicographic(best, *current, policy.RankKeys)
		switch {
		case gain < e.cfg.SwitchMargin:
			rec.Selected = current
			st.pending, st.pendingWins = "", 0
			rec.Reason = fmt.Sprintf("switch margin not met: best improves the current path by %.1f%% (< %.1f%%)", gain*100, e.cfg.SwitchMargin*100)
		case now.Sub(st.lastSwitch) < e.cfg.MinDwell:
			rec.Selected = current
			rec.Reason = "minimum dwell time not elapsed; current path retained"
			rec.ReevaluateWhen = append(rec.ReevaluateWhen, "dwell time elapses")
		case now.Sub(st.lastSwitch) < e.cfg.Cooldown:
			rec.Selected = current
			rec.Reason = "cooldown active after a recent switch; current path retained"
			rec.ReevaluateWhen = append(rec.ReevaluateWhen, "cooldown elapses")
		default:
			if st.pending != best.Path.ID {
				st.pending = best.Path.ID
				st.pendingWins = 1
			} else {
				st.pendingWins++
			}
			if st.pendingWins < e.cfg.Confirmations {
				rec.Selected = current
				rec.Reason = fmt.Sprintf("candidate confirmation pending (%d/%d)", st.pendingWins, e.cfg.Confirmations)
				rec.ReevaluateWhen = append(rec.ReevaluateWhen, "confirmation quorum reached")
				break
			}
			rec.Selected = &rec.Ranked[0]
			rec.Selected.Reasons = append(rec.Selected.Reasons, fmt.Sprintf("switch: %.1f%% better than the current path and confirmed %d times", gain*100, st.pendingWins))
			rec.Previous = st.current
			st.current = best.Path.ID
			st.lastSwitch = now
			st.pending, st.pendingWins = "", 0
			rec.Switched = true
			rec.Reason = fmt.Sprintf("switched after %.1f%% relative gain and %d confirmations", gain*100, e.cfg.Confirmations)
		}
	}
	rec.Selected.Reasons = append(rec.Selected.Reasons, fmt.Sprintf("policy %s", policy.ID))
	return rec, nil
}

func (e *DecisionEngine) topN() int {
	if e.cfg.TopN > 0 {
		return e.cfg.TopN
	}
	return 3
}

func decisionTTL(p WorkloadPolicy, cfg DecisionConfig) time.Duration {
	if p.DecisionTTL > 0 {
		return p.DecisionTTL
	}
	if cfg.DecisionTTL > 0 {
		return cfg.DecisionTTL
	}
	return time.Minute
}

// evaluate applies validation, generation, runtime health and hard constraints.
func (e *DecisionEngine) evaluate(cand PathCandidate, policy WorkloadPolicy, generation uint64, now time.Time, maxAge time.Duration) evaluated {
	ev := evaluated{cand: cand, metrics: map[string]RankValue{}, confidence: 1}
	if err := cand.Path.Validate(); err != nil {
		addReason(&ev.reasons, "invalid path: "+err.Error())
		return ev
	}
	if cand.Path.Generation != generation {
		addReason(&ev.reasons, fmt.Sprintf("stale generation: path %d != target %d", cand.Path.Generation, generation))
	}
	if cand.Path.Validation == domain.ValidationInvalid || cand.Path.Validation == domain.ValidationExpired {
		addReason(&ev.reasons, fmt.Sprintf("path validation %s (%s)", cand.Path.Validation, cand.Path.InvalidationReason))
	}
	rt := e.pathRuntime(cand.Path.ID)
	if failed, known, at := outcome(cand, now, maxAge); known && at.After(rt.lastOutcomeAt) {
		rt.lastOutcomeAt = at
		if failed {
			rt.failures++
			rt.successes = 0
			if rt.failures >= e.cfg.FailureThreshold {
				rt.degraded = true
			}
		} else if rt.degraded {
			rt.successes++
			if rt.successes >= e.cfg.RecoveryThreshold {
				rt.degraded = false
				rt.failures = 0
				rt.successes = 0
			}
		} else if rt.failures > 0 {
			rt.failures--
		}
	}
	if rt.degraded {
		addReason(&ev.reasons, fmt.Sprintf("path degraded: %d failures and %d/%d recovery successes", rt.failures, rt.successes, e.cfg.RecoveryThreshold))
	}
	// Metrics required by constraints and ranking.
	metrics := map[string]bool{}
	for _, c := range policy.Constraints {
		if c.Metric != "" {
			metrics[c.Metric] = true
		}
	}
	for _, k := range policy.RankKeys {
		metrics[k.Metric] = true
	}
	if policy.WeightMetric != "" {
		metrics[policy.WeightMetric] = true
	}
	for metric := range metrics {
		agg := aggregationFor(metric, policy)
		ev.metrics[metric] = aggregateMetric(cand, metric, agg, now, maxAge)
		if c, ok := metricConfidence(cand, metric, now, maxAge); ok && c < ev.confidence {
			ev.confidence = c
		}
	}
	for _, c := range policy.Constraints {
		rv, ok := ev.metrics[c.Metric]
		switch c.Kind {
		case ConstraintPresent:
			if !ok || !rv.Present {
				addReason(&ev.reasons, "missing metric "+c.Metric)
			}
		case ConstraintMin:
			if !ok || !rv.Present {
				addReason(&ev.reasons, "missing metric "+c.Metric)
			} else if rv.Value < c.Value {
				addReason(&ev.reasons, fmt.Sprintf("metric %s = %.3f below minimum %.3f", c.Metric, rv.Value, c.Value))
			}
		case ConstraintMax:
			if !ok || !rv.Present {
				addReason(&ev.reasons, "missing metric "+c.Metric)
			} else if rv.Value > c.Value {
				addReason(&ev.reasons, fmt.Sprintf("metric %s = %.3f above maximum %.3f", c.Metric, rv.Value, c.Value))
			}
		case ConstraintTransport:
			if !containsFold(c.Values, cand.Path.Transport.Kind) {
				addReason(&ev.reasons, fmt.Sprintf("transport %s not allowed", cand.Path.Transport.Kind))
			}
		}
	}
	presentKeys := 0
	for _, k := range policy.RankKeys {
		rv := ev.metrics[k.Metric]
		ev.rank = append(ev.rank, rv)
		if rv.Present {
			presentKeys++
		}
	}
	if presentKeys == 0 {
		// No ranking data at all: this is cold start, not a healthy candidate.
		ev.confidence = 0
	}
	return ev
}

func addReason(reasons *[]string, reason string) {
	for _, existing := range *reasons {
		if existing == reason {
			return
		}
	}
	*reasons = append(*reasons, reason)
}

func (e *DecisionEngine) pathRuntime(id domain.PathID) *pathRuntime {
	rt := e.paths[id]
	if rt == nil {
		rt = &pathRuntime{}
		e.paths[id] = rt
	}
	return rt
}

func aggregationFor(metric string, policy WorkloadPolicy) Aggregation {
	for _, k := range policy.RankKeys {
		if k.Metric == metric {
			return k.Aggregation
		}
	}
	if metric == MetricLossRate || metric == MetricJitter || strings.HasPrefix(metric, "throughput.") {
		return AggMean
	}
	return AggP50
}

// aggregateMetric summarizes a fresh metric series. Missing data is Unknown, not
// zero; a measured zero stays a measured value.
func aggregateMetric(cand PathCandidate, metric string, agg Aggregation, now time.Time, maxAge time.Duration) RankValue {
	rv := RankValue{Metric: metric, Aggregation: agg, State: domain.MetricUnknown}
	series := cand.Series[metric]
	var values []float64
	var newest time.Time
	var nonValueState domain.MetricState
	var nonValueAt time.Time
	for _, o := range series {
		if !o.IsFresh(now, maxAge) {
			continue
		}
		if o.State.HasValue() && o.Value != nil {
			values = append(values, *o.Value)
			if o.Timestamp.After(newest) {
				newest = o.Timestamp
			}
		} else if o.Timestamp.After(nonValueAt) {
			nonValueAt = o.Timestamp
			nonValueState = o.State
		}
	}
	if len(values) == 0 {
		rv.State = nonValueState
		if rv.State == "" {
			rv.State = domain.MetricUnknown
		}
		return rv
	}
	rv.Present = true
	rv.State = domain.MetricMeasured
	rv.At = newest
	rv.Value = aggregateValues(values, series, agg)
	return rv
}

func aggregateValues(values []float64, series []domain.Observation, agg Aggregation) float64 {
	switch agg {
	case AggLatest:
		newest := series[0]
		has := false
		for _, o := range series {
			if o.State.HasValue() && o.Value != nil && (!has || o.Timestamp.After(newest.Timestamp)) {
				newest = o
				has = true
			}
		}
		if has && newest.Value != nil {
			return *newest.Value
		}
		return 0
	case AggMean:
		return scoring.Mean(values)
	case AggMedian:
		return scoring.Median(values)
	case AggP50:
		return scoring.Percentile(values, 0.50)
	case AggP95:
		return scoring.Percentile(values, 0.95)
	case AggP99:
		return scoring.Percentile(values, 0.99)
	case AggMax:
		return scoring.Percentile(values, 1)
	case AggMin:
		return scoring.Percentile(values, 0)
	}
	return scoring.Mean(values)
}

func metricConfidence(cand PathCandidate, metric string, now time.Time, maxAge time.Duration) (float64, bool) {
	minConfidence := 1.0
	found := false
	for _, o := range cand.Series[metric] {
		if !o.IsFresh(now, maxAge) || !o.State.HasValue() || o.Value == nil {
			continue
		}
		if !found || o.Confidence < minConfidence {
			minConfidence = o.Confidence
		}
		found = true
	}
	return minConfidence, found
}

func outcome(cand PathCandidate, now time.Time, maxAge time.Duration) (failed bool, known bool, at time.Time) {
	if o, ok := cand.Latest(MetricReachability); ok && o.Value != nil && o.State.HasValue() && o.IsFresh(now, maxAge) {
		return *o.Value <= 0, true, o.Timestamp
	}
	if o, ok := cand.Latest(MetricLossRate); ok && o.Value != nil && o.State.HasValue() && o.IsFresh(now, maxAge) {
		return *o.Value >= 1, true, o.Timestamp
	}
	var newest domain.Observation
	found := false
	for _, series := range cand.Series {
		for _, o := range series {
			if !found || o.Timestamp.After(newest.Timestamp) {
				newest = o
				found = true
			}
		}
	}
	if !found || !newest.IsFresh(now, maxAge) {
		return false, false, time.Time{}
	}
	if newest.State == domain.MetricFailed {
		return true, true, newest.Timestamp
	}
	if newest.State.HasValue() {
		return false, true, newest.Timestamp
	}
	return false, false, time.Time{}
}

func sortEvaluated(items []evaluated, keys []RankKey) {
	sort.SliceStable(items, func(i, j int) bool {
		cmp := compareRank(items[i].rank, items[j].rank, keys)
		if cmp == 0 {
			return items[i].cand.Path.ID < items[j].cand.Path.ID
		}
		return cmp < 0
	})
}

func compareRank(a, b []RankValue, keys []RankKey) int {
	for i, key := range keys {
		if i >= len(a) || i >= len(b) {
			break
		}
		av, bv := a[i], b[i]
		if !av.Present && !bv.Present {
			continue
		}
		if !av.Present {
			return 1
		}
		if !bv.Present {
			return -1
		}
		if av.Value == bv.Value {
			continue
		}
		if key.Direction == LowerIsBetter {
			if av.Value < bv.Value {
				return -1
			}
			return 1
		}
		if av.Value > bv.Value {
			return -1
		}
		return 1
	}
	return 0
}

func rankedPaths(items []evaluated, policy WorkloadPolicy, limit int) []RankedPath {
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	if len(items) == 0 {
		return nil
	}
	out := make([]RankedPath, 0, len(items))
	for _, ev := range items {
		out = append(out, RankedPath{Path: ev.cand.Path, RankKey: ev.rank, Metrics: ev.metrics, Confidence: ev.confidence, Reasons: ev.reasons, LongTerm: ev.cand.LongTerm})
	}
	assignWeights(out, policy)
	return out
}

func assignWeights(paths []RankedPath, policy WorkloadPolicy) {
	if len(paths) == 0 {
		return
	}
	if policy.WeightMetric == "" {
		for i := range paths {
			paths[i].Weight = 1 / float64(len(paths))
		}
		return
	}
	weights := make([]float64, len(paths))
	var total float64
	for i := range paths {
		rv, ok := paths[i].Metrics[policy.WeightMetric]
		if !ok || !rv.Present {
			continue
		}
		w := rv.Value
		if policy.WeightDirection == LowerIsBetter {
			w = 1 / math.Max(rv.Value, 1e-9)
		}
		if w < 0 {
			w = 0
		}
		weights[i] = w
		total += w
	}
	if total <= 0 {
		for i := range paths {
			paths[i].Weight = 1 / float64(len(paths))
		}
		return
	}
	for i := range paths {
		paths[i].Weight = weights[i] / total
	}
}

// relativeGainLexicographic returns the relative gain on the first rank key that
// actually differs. Using only the first key would make switching impossible
// whenever that key ties.
func relativeGainLexicographic(best, current RankedPath, keys []RankKey) float64 {
	for _, key := range keys {
		var b, c RankValue
		for _, rv := range best.RankKey {
			if rv.Metric == key.Metric {
				b = rv
			}
		}
		for _, rv := range current.RankKey {
			if rv.Metric == key.Metric {
				c = rv
			}
		}
		if !b.Present || !c.Present {
			continue
		}
		if b.Value == c.Value {
			continue
		}
		return scoring.RelativeGain(b.Value, c.Value, key.Direction == LowerIsBetter)
	}
	return 0
}

func findRanked(paths []RankedPath, id domain.PathID) *RankedPath {
	if id == "" {
		return nil
	}
	for i := range paths {
		if paths[i].Path.ID == id {
			return &paths[i]
		}
	}
	return nil
}

func newestFreshnessEligible(candidates []evaluated, now time.Time) time.Duration {
	var newest time.Time
	for _, c := range candidates {
		for _, series := range c.cand.Series {
			for _, o := range series {
				if o.Timestamp.After(newest) {
					newest = o.Timestamp
				}
			}
		}
	}
	if newest.IsZero() || newest.After(now) {
		return 0
	}
	return now.Sub(newest)
}

func newestFreshness(candidates []PathCandidate, now time.Time) time.Duration {
	var newest time.Time
	for _, c := range candidates {
		for _, series := range c.Series {
			for _, o := range series {
				if o.Timestamp.After(newest) {
					newest = o.Timestamp
				}
			}
		}
	}
	if newest.IsZero() {
		return 0
	}
	return now.Sub(newest)
}

func containsFold(values []string, target string) bool {
	for _, v := range values {
		if strings.EqualFold(v, target) {
			return true
		}
	}
	return false
}
