package generic

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/engine"
	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/security"
	"github.com/takomitkm/PhlogoGnosis/selection"
	"github.com/takomitkm/PhlogoGnosis/storage"
)

// SessionOptions configures a measurement/decision session.
type SessionOptions struct {
	TargetID string
	Store    *storage.Store
	Guard    *security.Guard
	Budget   *measurement.Budget
	Observer string
}

// Session orchestrates the generic adapter: measure one path through its dialer,
// ingest the observations, produce a recommendation and hand the result back to
// the caller. It does not reimplement scoring or selection.
type Session struct {
	adapter   *Adapter
	executor  *measurement.Executor
	decisions *selection.DecisionEngine
	store     *storage.Store
	guard     *security.Guard
	budget    *measurement.Budget
	targetID  string
	observer  string

	mu     sync.Mutex
	series map[domain.PathID]map[string][]domain.Observation
}

// NewSession creates a session. executor and decisions are required.
func NewSession(adapter *Adapter, executor *measurement.Executor, decisions *selection.DecisionEngine, opts SessionOptions) (*Session, error) {
	if adapter == nil || executor == nil || decisions == nil {
		return nil, errors.New("generic: adapter, executor and decision engine are required")
	}
	observer := opts.Observer
	if observer == "" {
		observer = "local"
	}
	targetID := opts.TargetID
	if targetID == "" {
		targetID = "default"
	}
	return &Session{
		adapter: adapter, executor: executor, decisions: decisions, store: opts.Store,
		guard: opts.Guard, budget: opts.Budget, targetID: targetID, observer: observer,
		series: map[domain.PathID]map[string][]domain.Observation{},
	}, nil
}

// Measure runs matrices through the specified path. The path must exist in the
// host catalog; unknown paths are rejected without a direct-dial fallback.
func (s *Session) Measure(ctx context.Context, pathID domain.PathID, matrices []string, params map[string]any) (measurement.RunResult, error) {
	path, ok := s.adapter.Path(pathID)
	if !ok {
		if _, _, err := s.adapter.Refresh(ctx); err != nil {
			return measurement.RunResult{}, err
		}
		path, ok = s.adapter.Path(pathID)
		if !ok {
			return measurement.RunResult{}, fmt.Errorf("%w: %s", ErrUnknownPath, pathID)
		}
	}
	caps := map[string]bool{}
	declared := s.adapter.host.Capabilities()
	if declared.Has(engine.CapPathStreamDial) {
		caps["stream"] = true
	}
	if declared.Has(engine.CapPathPacketDial) {
		caps["packet"] = true
	}
	// Per-path flags may narrow the host declaration; an explicit false wins.
	if path.Capabilities != nil {
		if v, ok := path.Capabilities["stream"]; ok {
			caps["stream"] = v
		}
		if v, ok := path.Capabilities["packet"]; ok {
			caps["packet"] = v
		}
	}
	if path.Capability("path_probe") {
		caps["path_probe"] = true
	}
	if path.Capability("passive_telemetry") {
		caps["passive_telemetry"] = true
	}
	req := measurement.Request{
		PathID: string(path.ID), PathRevision: path.Revision, Generation: path.Generation,
		Matrices: matrices, Params: params, Target: path.Target,
		Scope: domain.ScopePathEndToEnd, Protocol: path.Transport.Kind,
		ProbeMethod: "path_active_probe", Observer: s.observer,
		Capabilities: caps, Guard: s.guard, Budget: s.budget,
		DialStreamAddr: func(ctx context.Context, network, address string) (net.Conn, error) {
			return s.adapter.DialPathStream(ctx, path.ID, network, address)
		},
		DialPacketAddr: func(ctx context.Context, network, address string) (net.PacketConn, error) {
			return s.adapter.DialPathPacket(ctx, path.ID, network, address)
		},
	}
	run, err := s.executor.Run(ctx, req)
	if len(run.Results) > 0 {
		s.Observe(run)
		s.persistRun(run)
	}
	return run, err
}

// Observe ingests a run into the session's observation series.
func (s *Session) Observe(run measurement.RunResult) {
	if run.PathID == "" {
		return
	}
	pathID := domain.PathID(run.PathID)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.series[pathID] == nil {
		s.series[pathID] = map[string][]domain.Observation{}
	}
	for _, res := range run.Results {
		metric, ok := DecisionMetric(res.MatrixID)
		if !ok {
			continue
		}
		prov := res.Provenance
		prov.MeasurementType = res.MatrixID
		var value *float64
		if res.State.HasValue() {
			v, ok := numeric(res.Value)
			if !ok {
				continue
			}
			value = &v
		}
		o := domain.Observation{
			Metric: metric, State: res.State, Value: value, Unit: res.Unit,
			Timestamp: time.Unix(0, res.Timestamp).UTC(), Confidence: res.Confidence,
			ValidUntil: res.ValidUntil, Provenance: prov,
		}
		if res.Err != "" {
			o.Reasons = []string{res.Err}
		}
		s.series[pathID][metric] = appendBounded(s.series[pathID][metric], o, 256)
		if res.MatrixID == "TEST_PING_LOSS" {
			reachability := 1.0
			state := domain.MetricMeasured
			switch {
			case res.State.HasValue() && value != nil && *value >= 1:
				reachability = 0
			case res.State == domain.MetricFailed || res.State == domain.MetricUnsupported:
				reachability = 0
				state = res.State
			case !res.State.HasValue():
				state = res.State
				reachability = 0
			}
			o2 := domain.Observation{
				Metric: selection.MetricReachability, State: state, Timestamp: o.Timestamp,
				Confidence: o.Confidence, ValidUntil: o.ValidUntil, Provenance: prov,
			}
			if state.HasValue() {
				o2.Value = &reachability
			}
			s.series[pathID][selection.MetricReachability] = appendBounded(s.series[pathID][selection.MetricReachability], o2, 256)
		}
	}
}

// Recommend builds candidates for the current path snapshot and runs the
// decision engine.
func (s *Session) Recommend(ctx context.Context, workload domain.Workload) (selection.Recommendation, error) {
	snapshot := s.adapter.Cached()
	if snapshot.Generation == 0 {
		var err error
		snapshot, err = s.adapter.Snapshot(ctx)
		if err != nil {
			return selection.Recommendation{}, err
		}
	}
	s.mu.Lock()
	candidates := make([]selection.PathCandidate, 0, len(snapshot.Paths))
	for _, path := range snapshot.Paths {
		cand := selection.NewPathCandidate(path)
		if series, ok := s.series[path.ID]; ok {
			for metric, observations := range series {
				cand.Series[metric] = append([]domain.Observation(nil), observations...)
			}
		}
		candidates = append(candidates, cand)
	}
	s.mu.Unlock()
	rec, err := s.decisions.Decide(s.targetID, workload, snapshot.Generation, candidates)
	if err != nil {
		return rec, err
	}
	s.persistRecommendation(rec)
	return rec, nil
}

// Apply hands a recommendation back to the host if it implements
// SelectionApplier. Otherwise it returns engine.ErrCapabilityUnsupported.
func (s *Session) Apply(ctx context.Context, rec selection.Recommendation) error {
	applier, ok := s.adapter.host.(SelectionApplier)
	if !ok {
		return engine.ErrCapabilityUnsupported
	}
	if rec.Selected == nil {
		return errors.New("generic: recommendation has no selected path")
	}
	err := applier.ApplyPathSelection(ctx, rec.TargetID, rec.Selected.Path.ID, rec.Generation)
	if s.store != nil {
		feedback := storage.FeedbackRecord{
			TargetID: rec.TargetID, PathID: string(rec.Selected.Path.ID), Applied: err == nil,
			Generation: rec.Generation, Source: "generic-adapter", Timestamp: time.Now().UTC(),
		}
		if err != nil {
			feedback.Error = err.Error()
		}
		_ = s.store.SaveFeedback(feedback)
	}
	return err
}

// Refresh reloads the host catalog and persists path metadata/invalidations.
func (s *Session) Refresh(ctx context.Context) (domain.PathDiff, error) {
	previous := s.adapter.Cached()
	snapshot, diff, err := s.adapter.Refresh(ctx)
	if err != nil {
		return diff, err
	}
	if s.store != nil {
		now := time.Now().UTC()
		for _, id := range diff.Removed {
			if path, ok := previous.Get(id); ok {
				_ = s.store.UpsertPath(path.MarkInvalid(domain.InvalidationPathRemoved, now), now)
			}
		}
		current := snapshot.ByID()
		for _, id := range append(append([]domain.PathID{}, diff.Added...), diff.Changed...) {
			if path, ok := current[id]; ok {
				_ = s.store.UpsertPath(path, now)
			}
		}
	}
	return diff, nil
}

// ResetSeries drops the in-memory observation window. It is used by controlled
// demos at scripted phase boundaries so old conditions do not smear a deliberate
// transition; production callers rely on observation age instead.
func (s *Session) ResetSeries() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.series = map[domain.PathID]map[string][]domain.Observation{}
}

// Series returns a copy of the observations for one path.
func (s *Session) Series(pathID domain.PathID) map[string][]domain.Observation {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string][]domain.Observation{}
	for metric, series := range s.series[pathID] {
		out[metric] = append([]domain.Observation(nil), series...)
	}
	return out
}

func (s *Session) persistRun(run measurement.RunResult) {
	if s.store == nil {
		return
	}
	records := make([]storage.RunRecord, 0, len(run.Results))
	for _, r := range run.Results {
		records = append(records, storage.RunRecord{
			NodeID: r.NodeID, PathID: r.PathID, PathRevision: r.Provenance.PathRevision,
			MatrixID: r.MatrixID, Generation: run.Generation, Value: r.Value, Error: r.Err,
			State: string(r.State), Confidence: r.Confidence, ValidUntil: r.ValidUntil,
			Timestamp: time.Unix(0, r.Timestamp).UTC(), Provenance: r.Provenance,
		})
	}
	_ = s.store.SaveMany(records)
}

func (s *Session) persistRecommendation(rec selection.Recommendation) {
	if s.store == nil || rec.Selected == nil {
		return
	}
	record := storage.RecommendationRecord{
		ID: uuid.NewString(), TargetID: rec.TargetID, Workload: string(rec.Workload),
		PolicyID: rec.PolicyID, SelectedPathID: string(rec.Selected.Path.ID),
		Generation: rec.Generation, DecidedAt: rec.GeneratedAt, ValidUntil: rec.DecisionValidUntil,
		Details: map[string]any{
			"reason": rec.Reason, "confidence": rec.Confidence, "switched": rec.Switched,
			"missing_metrics": rec.MissingMetrics,
		},
	}
	for _, ranked := range rec.Ranked {
		record.RankedPathIDs = append(record.RankedPathIDs, string(ranked.Path.ID))
	}
	if len(rec.Excluded) > 0 {
		excluded := map[string]any{}
		for _, ex := range rec.Excluded {
			excluded[string(ex.PathID)] = ex.Reasons
		}
		record.Details["excluded"] = excluded
	}
	_ = s.store.SaveRecommendation(record)
}

func appendBounded(series []domain.Observation, o domain.Observation, limit int) []domain.Observation {
	series = append(series, o)
	if len(series) > limit {
		series = append([]domain.Observation(nil), series[len(series)-limit:]...)
	}
	return series
}

func numeric(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	}
	return 0, false
}

// DecisionMetric maps a PhlogoGnosis matrix ID onto the decision-contract metric name.
func DecisionMetric(matrixID string) (string, bool) {
	switch matrixID {
	case "TEST_PING_P50_RTT":
		return selection.MetricRTTp50, true
	case "TEST_PING_P95_RTT":
		return selection.MetricRTTp95, true
	case "TEST_PING_JITTER":
		return selection.MetricJitter, true
	case "TEST_PING_LOSS":
		return selection.MetricLossRate, true
	case "TEST_TTFB_P95":
		return selection.MetricTTFBp95, true
	case "TEST_PING_RTT":
		return "rtt.avg_ms", true
	case "SPEED_DOWNLOAD_AVG", "SPEED_AVERAGE":
		return selection.MetricThroughputDown, true
	case "SPEED_DOWNLOAD_MAX":
		return "throughput.download_max_bps", true
	case "SPEED_UPLOAD_AVG":
		return selection.MetricThroughputUp, true
	}
	return "", false
}
