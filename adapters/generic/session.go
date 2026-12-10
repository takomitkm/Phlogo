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
	"github.com/takomitkm/PhlogoGnosis/scoring"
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
		prov := res.Provenance
		prov.MeasurementType = res.MatrixID
		if res.MatrixID == "TEST_PING_LOSS_SEQUENCE" {
			s.observeBurstLoss(pathID, res, prov, selection.MetricLossBurstCount, selection.MetricLossBurstMax, selection.MetricLossBurstMean)
			continue
		}
		if res.MatrixID == "UDP_LOSS_SEQUENCE" {
			s.observeBurstLoss(pathID, res, prov, selection.MetricUDPBurstCount, selection.MetricUDPBurstMax, selection.MetricUDPBurstMean)
			continue
		}
		metric, ok := DecisionMetric(res.MatrixID)
		if !ok {
			continue
		}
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
		if res.MatrixID == "UDP_LOSS_RATE" {
			reachable := 1.0
			state := domain.MetricMeasured
			switch {
			case res.State.HasValue() && value != nil && *value >= 1:
				reachable = 0
			case res.State == domain.MetricFailed || res.State == domain.MetricUnsupported:
				reachable = 0
				state = res.State
			case !res.State.HasValue():
				state = res.State
				reachable = 0
			}
			o2 := domain.Observation{
				Metric: selection.MetricUDPReachable, State: state, Timestamp: o.Timestamp,
				Confidence: o.Confidence, ValidUntil: o.ValidUntil, Provenance: prov,
			}
			if state.HasValue() {
				o2.Value = &reachable
			}
			s.series[pathID][selection.MetricUDPReachable] = appendBounded(s.series[pathID][selection.MetricUDPReachable], o2, 256)
		}
	}
}

// observeBurstLoss turns a per-probe loss sequence into RFC 3611-style burst
// observations. A missing or unsupported sequence produces no synthetic zeros.
func (s *Session) observeBurstLoss(pathID domain.PathID, res measurement.MatrixResult, prov domain.Provenance, countMetric, maxMetric, meanMetric string) {
	if !res.State.HasValue() {
		return
	}
	lost, ok := boolSeries(res.Value)
	if !ok || len(lost) == 0 {
		return
	}
	burst := scoring.ComputeBurstLoss(lost, 1)
	ts := time.Unix(0, res.Timestamp).UTC()
	appendObs := func(metric string, value float64) {
		v := value
		s.series[pathID][metric] = appendBounded(s.series[pathID][metric], domain.Observation{
			Metric: metric, State: domain.MetricMeasured, Value: &v, Unit: "packets",
			Timestamp: ts, Confidence: res.Confidence, ValidUntil: res.ValidUntil, Provenance: prov,
		}, 256)
	}
	appendObs(countMetric, float64(burst.Bursts))
	appendObs(maxMetric, float64(burst.LongestBurst))
	appendObs(meanMetric, burst.MeanBurstLength)
}

// IngestPassive records host-observed business telemetry. Passive samples are
// stored under passive.* metric names and never merged into active probe series.
func (s *Session) IngestPassive(samples ...domain.PassiveSample) error {
	for _, sample := range samples {
		if err := sample.Validate(); err != nil {
			return err
		}
		path, ok := s.adapter.Path(sample.PathID)
		if !ok {
			return fmt.Errorf("%w: %s", ErrUnknownPath, sample.PathID)
		}
		prov := domain.Provenance{
			PathID: sample.PathID, PathRevision: path.Revision, MeasurementType: "passive_telemetry",
			Target: path.Target, Protocol: path.Transport.Kind, ProbeMethod: "host_telemetry",
			Source: domain.SourcePassiveTelemetry, Observer: sample.Source,
			Scope: domain.ScopeApplication,
		}
		values := map[string]float64{
			"passive.download_bps":        sample.DownloadBPS,
			"passive.upload_bps":          sample.UploadBPS,
			"passive.app_rtt_ms":          sample.AppRTTMs,
			"passive.tcp_retransmits":     float64(sample.TCPRetransmits),
			"passive.quic_loss_rate":      sample.QUICLossRate,
			"passive.connection_failures": float64(sample.ConnectionFailure),
		}
		if sample.DemandActive {
			values["passive.demand_active"] = 1
		} else {
			values["passive.demand_active"] = 0
		}
		s.mu.Lock()
		if s.series[sample.PathID] == nil {
			s.series[sample.PathID] = map[string][]domain.Observation{}
		}
		for metric, value := range values {
			v := value
			state := domain.MetricMeasured
			if v == 0 {
				state = domain.MetricZero
			}
			o := domain.Observation{
				Metric: metric, State: state, Value: &v, Timestamp: sample.Timestamp.UTC(),
				Confidence: 1, Provenance: prov,
			}
			s.series[sample.PathID][metric] = appendBounded(s.series[sample.PathID][metric], o, 256)
		}
		s.mu.Unlock()
	}
	return nil
}

// IngestObservations records explicitly supplied observations for known paths.
// It is used by hosts that push their own measurements; provenance is mandatory.
func (s *Session) IngestObservations(observations ...domain.Observation) error {
	for _, o := range observations {
		if err := o.Validate(); err != nil {
			return err
		}
		path, ok := s.adapter.Path(o.Provenance.PathID)
		if !ok {
			return fmt.Errorf("%w: %s", ErrUnknownPath, o.Provenance.PathID)
		}
		if o.Provenance.PathRevision == "" {
			o.Provenance.PathRevision = path.Revision
		}
		s.mu.Lock()
		if s.series[o.Provenance.PathID] == nil {
			s.series[o.Provenance.PathID] = map[string][]domain.Observation{}
		}
		s.series[o.Provenance.PathID][o.Metric] = appendBounded(s.series[o.Provenance.PathID][o.Metric], o, 256)
		s.mu.Unlock()
	}
	return nil
}

// ConsumePassive drains a host passive-telemetry feed until it closes or ctx is
// canceled.
func (s *Session) ConsumePassive(ctx context.Context, source engine.PassiveTelemetry) error {
	if source == nil {
		return engine.ErrCapabilityUnsupported
	}
	ch, err := source.PassiveSamples(ctx)
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case sample, ok := <-ch:
			if !ok {
				return nil
			}
			if err := s.IngestPassive(sample); err != nil {
				return err
			}
		}
	}
}

// ConsumeNetworkEvents invalidates cached paths when the host reports an
// interface/route change or going offline. A later Refresh re-validates them.
func (s *Session) ConsumeNetworkEvents(ctx context.Context, source engine.NetworkChangeSource) error {
	if source == nil {
		return engine.ErrCapabilityUnsupported
	}
	ch, err := source.NetworkEvents(ctx)
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case event, ok := <-ch:
			if !ok {
				return nil
			}
			switch event.Type {
			case domain.NetworkInterfaceChanged, domain.NetworkRouteChanged, domain.NetworkOffline:
				s.InvalidateAll(domain.InvalidationNetworkChanged, event.At)
			}
		}
	}
}

// ConsumePathChanges applies a host path feed to the cached catalog. Removed
// paths are invalidated; added/updated paths are upserted without re-scoring.
func (s *Session) ConsumePathChanges(ctx context.Context, source engine.PathChangeSource) error {
	if source == nil {
		return engine.ErrCapabilityUnsupported
	}
	ch, err := source.PathChanges(ctx)
	if err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case change, ok := <-ch:
			if !ok {
				return nil
			}
			at := change.At
			if at.IsZero() {
				at = time.Now().UTC()
			}
			switch change.Type {
			case domain.PathRemoved:
				s.adapter.MarkInvalid(change.Path.ID, domain.InvalidationPathRemoved, at)
			case domain.PathAdded, domain.PathUpdated:
				if err := s.adapter.UpsertPath(change.Path); err != nil {
					return err
				}
			}
			if s.store != nil {
				_ = s.store.UpsertPath(change.Path, at)
			}
		}
	}
}

// InvalidateAll marks every cached path invalid with a shared reason.
func (s *Session) InvalidateAll(reason domain.InvalidationReason, at time.Time) {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	for _, path := range s.adapter.Cached().Paths {
		updated, ok := s.adapter.MarkInvalid(path.ID, reason, at)
		if ok && s.store != nil {
			_ = s.store.UpsertPath(updated, at)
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
	case bool:
		if n {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

func boolSeries(v any) ([]bool, bool) {
	switch series := v.(type) {
	case []bool:
		return append([]bool(nil), series...), true
	case []any:
		out := make([]bool, 0, len(series))
		for _, item := range series {
			b, ok := item.(bool)
			if !ok {
				return nil, false
			}
			out = append(out, b)
		}
		return out, true
	}
	return nil, false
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
	case "TEST_DNS_LOOKUP_AVG":
		return "dns.lookup_ms", true
	case "TEST_DNS_LOOKUP_P95":
		return "dns.lookup_p95_ms", true
	case "TEST_PING_RTT":
		return "rtt.avg_ms", true
	case "SPEED_DOWNLOAD_AVG", "SPEED_AVERAGE":
		return selection.MetricThroughputDown, true
	case "SPEED_DOWNLOAD_MAX":
		return "throughput.download_max_bps", true
	case "SPEED_UPLOAD_AVG":
		return selection.MetricThroughputUp, true
	case "UDP_CONNECTIVITY":
		return selection.MetricUDPReachable, true
	case "UDP_RTT":
		return selection.MetricUDPRTT, true
	case "UDP_LOSS_RATE":
		return selection.MetricUDPLossRate, true
	case "UDP_RTT_P50":
		return selection.MetricUDPRTTp50, true
	case "UDP_RTT_P95":
		return selection.MetricUDPRTTp95, true
	case "UDP_JITTER":
		return selection.MetricUDPJitter, true
	}
	return "", false
}
