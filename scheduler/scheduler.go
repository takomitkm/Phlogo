// Package scheduler manages measurement jobs with concurrency budgets, retry,
// cancellation, progress, catalog/path generation validation, periodic probing
// with adaptive intervals, lazy probing and idle suspension.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/engine"
	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/security"
	"github.com/takomitkm/PhlogoGnosis/storage"
)

// CostClass separates cheap latency probes from heavy throughput probes. Heavy
// jobs have their own concurrency budget so they can never occupy every slot and
// block low-cost latency measurement.
type CostClass string

const (
	CostLight CostClass = "light"
	CostHeavy CostClass = "heavy"
)

// Job is one measurement request. NodeID and PathID are each optional but at
// least one must be set. PathID selects a host path and its per-path dialers.
type Job struct {
	ID         string
	NodeID     domain.NodeID
	PathID     domain.PathID
	TargetID   string
	Workload   domain.Workload
	Generation uint64
	Matrices   []string
	Macro      string
	Params     map[string]any
	MaxRetries int
	Priority   int
	Cost       CostClass
	Timeout    time.Duration
}

// Status is a job lifecycle state.
type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusFailed    Status = "failed"
	StatusCanceled  Status = "canceled"
)

// Progress is the latest observable job state.
type Progress struct {
	JobID     string
	Status    Status
	Attempt   int
	Message   string
	UpdatedAt time.Time
}

// Result is a completed job outcome.
type Result struct {
	JobID  string
	Status Status
	Run    measurement.RunResult
	Err    string
}

// Options configures scheduler budgets.
type Options struct {
	GlobalLimit    int
	PerPathLimit   int
	PerNodeLimit   int
	HeavyLimit     int
	DefaultTimeout time.Duration
	MaxResults     int
}

// Stats is a counter snapshot.
type Stats struct {
	Queued    int64
	Running   int64
	Succeeded int64
	Failed    int64
	Canceled  int64
}

// Scheduler executes measurement jobs.
type Scheduler struct {
	executor       *measurement.Executor
	engine         engine.Engine
	total          chan struct{}
	heavy          chan struct{}
	perPathLimit   int
	perNodeLimit   int
	defaultTimeout time.Duration
	maxResults     int
	guard          *security.Guard
	budget         *measurement.Budget
	power          *powerController

	mu       sync.Mutex
	perKey   map[string]chan struct{}
	store    *storage.Store
	progress map[string]Progress
	results  map[string]Result
	cancel   map[string]context.CancelFunc
	periodic map[string]context.CancelFunc
	triggers map[string]chan struct{}
	closed   bool
	wg       sync.WaitGroup

	queued           atomic.Int64
	inflight         atomic.Int64
	running          atomic.Int64
	succeeded        atomic.Int64
	failed           atomic.Int64
	canceled         atomic.Int64
	demand           atomic.Bool
	lastDemandChange atomic.Int64 // UnixNano
	lastDone         atomic.Int64 // UnixNano
	now              func() time.Time
}

// New creates a Scheduler with explicit resource budgets. It keeps the original
// node-oriented signature; path jobs use SubmitPath.
func New(executor *measurement.Executor, eng engine.Engine, globalLimit, perNodeLimit int) *Scheduler {
	return NewWithOptions(executor, eng, Options{GlobalLimit: globalLimit, PerNodeLimit: perNodeLimit, PerPathLimit: perNodeLimit})
}

// NewWithOptions creates a Scheduler with explicit budgets. HeavyLimit defaults
// to 1 and is clamped to GlobalLimit; the light budget is GlobalLimit-HeavyLimit
// so heavy probes always leave slots for latency probes.
func NewWithOptions(executor *measurement.Executor, eng engine.Engine, opts Options) *Scheduler {
	if opts.GlobalLimit < 1 {
		opts.GlobalLimit = 1
	}
	if opts.PerPathLimit < 1 {
		opts.PerPathLimit = 1
	}
	if opts.PerNodeLimit < 1 {
		opts.PerNodeLimit = opts.PerPathLimit
	}
	if opts.HeavyLimit < 1 {
		opts.HeavyLimit = 1
	}
	if opts.HeavyLimit >= opts.GlobalLimit && opts.GlobalLimit > 1 {
		opts.HeavyLimit = opts.GlobalLimit - 1
	}
	if opts.DefaultTimeout <= 0 {
		opts.DefaultTimeout = 15 * time.Second
	}
	if opts.MaxResults <= 0 {
		opts.MaxResults = 1000
	}
	s := &Scheduler{
		executor:       executor,
		engine:         eng,
		total:          make(chan struct{}, opts.GlobalLimit),
		heavy:          make(chan struct{}, opts.HeavyLimit),
		perPathLimit:   opts.PerPathLimit,
		perNodeLimit:   opts.PerNodeLimit,
		defaultTimeout: opts.DefaultTimeout,
		maxResults:     opts.MaxResults,
		perKey:         map[string]chan struct{}{},
		progress:       map[string]Progress{},
		results:        map[string]Result{},
		cancel:         map[string]context.CancelFunc{},
		periodic:       map[string]context.CancelFunc{},
		triggers:       map[string]chan struct{}{},
		power:          newPowerController(DefaultPowerConfig()),
		now:            func() time.Time { return time.Now().UTC() },
	}
	s.demand.Store(true)
	return s
}

// WithStore attaches a local history store; results are persisted on completion.
func (s *Scheduler) WithStore(store *storage.Store) *Scheduler {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.store = store
	return s
}

// WithGuard attaches probe target validation.
func (s *Scheduler) WithGuard(guard *security.Guard) *Scheduler {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.guard = guard
	return s
}

// WithBudget attaches the active-probe traffic budget.
func (s *Scheduler) WithBudget(budget *measurement.Budget) *Scheduler {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.budget = budget
	if budget != nil {
		budget.SetScale(s.powerPolicyLocked().BudgetScale)
	}
	return s
}

// WithPowerConfig enables host-reported power profiles. The default config keeps
// the feature disabled, so existing behavior is unchanged unless a caller opts in.
func (s *Scheduler) WithPowerConfig(cfg PowerConfig) *Scheduler {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.power = newPowerController(cfg)
	if s.budget != nil {
		s.budget.SetScale(s.powerPolicyLocked().BudgetScale)
	}
	return s
}

// UpdatePowerState applies one host-reported power snapshot. It returns an error
// only for malformed input; unknown or stale input keeps the current profile.
func (s *Scheduler) UpdatePowerState(state engine.PowerState) error {
	if err := state.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	power := s.power
	s.mu.Unlock()
	profile, _, _ := power.Update(state, s.now())
	if s.budget != nil {
		s.budget.SetScale(PowerPolicyFor(profile).BudgetScale)
	}
	return nil
}

// PowerProfile returns the currently applied profile.
func (s *Scheduler) PowerProfile() PowerProfile {
	s.mu.Lock()
	power := s.power
	s.mu.Unlock()
	return power.Profile()
}

// powerPolicyLocked returns the current policy; the caller holds s.mu.
func (s *Scheduler) powerPolicyLocked() PowerPolicy {
	if s.power == nil {
		return PowerPolicyFor(PowerProfileNormal)
	}
	return s.power.Policy()
}

func (s *Scheduler) powerPolicy() PowerPolicy {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.powerPolicyLocked()
}

// effectiveInterval applies the active power profile to a periodic interval.
func (s *Scheduler) effectiveInterval(spec PeriodicSpec) time.Duration {
	policy := s.powerPolicy()
	interval := time.Duration(float64(spec.Interval) * policy.IntervalMultiplier)
	if interval < spec.MinInterval {
		interval = spec.MinInterval
	}
	if spec.MaxInterval > 0 && interval > spec.MaxInterval {
		interval = spec.MaxInterval
	}
	return interval
}

// scaleSizeParams tightens byte-size parameters for low-power/metered profiles.
// It never increases a caller's value.
func scaleSizeParams(params map[string]any, scale float64) map[string]any {
	if len(params) == 0 || scale >= 1 {
		return params
	}
	if scale < 0 {
		scale = 0
	}
	out := make(map[string]any, len(params))
	for k, v := range params {
		out[k] = v
	}
	for _, key := range []string{"max_bytes", "upload_bytes"} {
		switch value := out[key].(type) {
		case int:
			if scaled := int(float64(value) * scale); scaled >= 1 {
				out[key] = scaled
			} else {
				out[key] = 1
			}
		case int64:
			if scaled := int64(float64(value) * scale); scaled >= 1 {
				out[key] = scaled
			} else {
				out[key] = int64(1)
			}
		case float64:
			if scaled := value * scale; scaled >= 1 {
				out[key] = scaled
			} else {
				out[key] = float64(1)
			}
		}
	}
	return out
}

// SetDemand marks whether real business demand exists. Without demand, idle
// suspension may stop periodic probes.
func (s *Scheduler) SetDemand(active bool) {
	s.demand.Store(active)
	s.lastDemandChange.Store(s.now().UnixNano())
}

// Stats returns counter values.
func (s *Scheduler) Stats() Stats {
	return Stats{
		Queued: s.queued.Load(), Running: s.running.Load(), Succeeded: s.succeeded.Load(),
		Failed: s.failed.Load(), Canceled: s.canceled.Load(),
	}
}

// Submit enqueues and starts a node job. Snapshot generation is checked at
// execution time.
func (s *Scheduler) Submit(ctx context.Context, job Job, snapshot domain.CatalogSnapshot) error {
	if job.PathID != "" {
		return errors.New("scheduler: path jobs must use SubmitPath")
	}
	return s.submit(ctx, job, snapshot, domain.PathSnapshot{})
}

// SubmitPath enqueues a path job. The path must exist in the snapshot, and its
// generation must match the job generation at execution time.
func (s *Scheduler) SubmitPath(ctx context.Context, job Job, snapshot domain.PathSnapshot) error {
	if job.PathID == "" {
		return errors.New("scheduler: path id is required")
	}
	path, ok := snapshot.Get(job.PathID)
	if !ok {
		return fmt.Errorf("scheduler: path %s not in snapshot", job.PathID)
	}
	if job.Generation == 0 {
		return errors.New("scheduler: path job generation is required")
	}
	if job.Generation != snapshot.Generation || path.Generation != job.Generation {
		return fmt.Errorf("scheduler: stale generation %d for path %s (snapshot %d, path %d)", job.Generation, job.PathID, snapshot.Generation, path.Generation)
	}
	return s.submit(ctx, job, domain.CatalogSnapshot{}, snapshot)
}

func (s *Scheduler) submit(ctx context.Context, job Job, nodeSnapshot domain.CatalogSnapshot, pathSnapshot domain.PathSnapshot) error {
	if job.ID == "" {
		return errors.New("scheduler: job id is required")
	}
	if job.NodeID == "" && job.PathID == "" {
		return errors.New("scheduler: node id or path id is required")
	}
	if job.PathID == "" {
		if _, ok := nodeSnapshot.GetNode(job.NodeID); !ok {
			return fmt.Errorf("scheduler: node %s not in snapshot", job.NodeID)
		}
	}
	timeout := job.Timeout
	if timeout <= 0 {
		timeout = s.defaultTimeout
	}
	jobCtx, cancel := context.WithTimeout(ctx, timeout)
	jobCtx, cancelAll := context.WithCancel(jobCtx)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		cancelAll()
		cancel()
		return errors.New("scheduler: closed")
	}
	if _, exists := s.results[job.ID]; exists {
		s.mu.Unlock()
		cancelAll()
		cancel()
		return fmt.Errorf("scheduler: duplicate job %s", job.ID)
	}
	s.setProgressLocked(job.ID, Progress{Status: StatusQueued, Message: "queued"})
	s.cancel[job.ID] = func() { cancelAll(); cancel() }
	s.wg.Add(1)
	s.mu.Unlock()
	s.queued.Add(1)
	s.inflight.Add(1)

	go func() {
		defer s.wg.Done()
		s.run(jobCtx, job, nodeSnapshot, pathSnapshot)
	}()
	return nil
}

// runOne is the shared execution path for submitted and periodic jobs.
func (s *Scheduler) run(ctx context.Context, job Job, nodeSnapshot domain.CatalogSnapshot, pathSnapshot domain.PathSnapshot) {
	if job.Cost != "" && job.Cost != CostLight && job.Cost != CostHeavy {
		s.finish(job.ID, Result{JobID: job.ID, Status: StatusFailed, Err: "invalid cost class"})
		return
	}
	if job.Cost == CostHeavy && !s.powerPolicy().AllowHeavy {
		s.finish(job.ID, Result{JobID: job.ID, Status: StatusCanceled, Err: "power profile " + string(s.PowerProfile()) + " does not allow heavy probes"})
		return
	}
	if job.Cost == CostHeavy {
		select {
		case s.heavy <- struct{}{}:
			defer func() { <-s.heavy }()
		case <-ctx.Done():
			s.finish(job.ID, Result{JobID: job.ID, Status: StatusCanceled, Err: ctx.Err().Error()})
			return
		}
	}
	select {
	case s.total <- struct{}{}:
		defer func() { <-s.total }()
	case <-ctx.Done():
		s.finish(job.ID, Result{JobID: job.ID, Status: StatusCanceled, Err: ctx.Err().Error()})
		return
	}
	key := s.jobKey(job)
	perKey := s.semaphoreFor(key)
	select {
	case perKey <- struct{}{}:
		defer func() { <-perKey }()
	case <-ctx.Done():
		s.finish(job.ID, Result{JobID: job.ID, Status: StatusCanceled, Err: ctx.Err().Error()})
		return
	}

	s.running.Add(1)
	defer s.running.Add(-1)
	s.setProgress(job.ID, Progress{Status: StatusRunning, Attempt: 1, Message: "running"})
	attempts := job.MaxRetries + 1
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		if ctx.Err() != nil {
			s.finish(job.ID, Result{JobID: job.ID, Status: StatusCanceled, Err: ctx.Err().Error()})
			return
		}
		req, err := s.buildRequest(job, nodeSnapshot, pathSnapshot)
		if err != nil {
			lastErr = err
			break
		}
		run, err := s.executor.Run(ctx, req)
		if err == nil {
			s.finish(job.ID, Result{JobID: job.ID, Status: StatusSucceeded, Run: run})
			return
		}
		lastErr = err
		s.setProgress(job.ID, Progress{Status: StatusRunning, Attempt: attempt, Message: err.Error()})
		select {
		case <-ctx.Done():
			s.finish(job.ID, Result{JobID: job.ID, Status: StatusCanceled, Err: ctx.Err().Error()})
			return
		case <-time.After(time.Duration(attempt) * 50 * time.Millisecond):
		}
	}
	if lastErr == nil {
		lastErr = errors.New("scheduler: job failed without an error")
	}
	s.finish(job.ID, Result{JobID: job.ID, Status: StatusFailed, Err: lastErr.Error()})
}

func (s *Scheduler) jobKey(job Job) string {
	if job.PathID != "" {
		return "path:" + string(job.PathID)
	}
	return "node:" + string(job.NodeID)
}

func (s *Scheduler) semaphoreFor(key string) chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	sem := s.perKey[key]
	if sem == nil {
		limit := s.perPathLimit
		if len(key) >= 5 && key[:5] == "node:" {
			limit = s.perNodeLimit
		}
		sem = make(chan struct{}, limit)
		s.perKey[key] = sem
	}
	return sem
}

func (s *Scheduler) buildRequest(job Job, nodeSnapshot domain.CatalogSnapshot, pathSnapshot domain.PathSnapshot) (measurement.Request, error) {
	matrices := job.Matrices
	if len(matrices) == 0 && job.Macro != "" {
		for _, id := range s.executor.Registry().Matrices() {
			if m, ok := s.executor.Registry().Matrix(id); ok && m.MacroID == job.Macro {
				matrices = append(matrices, id)
			}
		}
	}
	req := measurement.Request{
		NodeID: string(job.NodeID), Generation: job.Generation, Matrices: matrices,
		Params: scaleSizeParams(job.Params, s.powerPolicy().BudgetScale), Guard: s.guard, Budget: s.budget,
		Observer: "local",
	}
	s.mu.Lock()
	eng := s.engine
	s.mu.Unlock()
	if job.PathID != "" {
		path, ok := pathSnapshot.Get(job.PathID)
		if !ok {
			return req, fmt.Errorf("scheduler: stale path %s not in snapshot", job.PathID)
		}
		if path.Generation != job.Generation {
			return req, fmt.Errorf("scheduler: stale generation %d for path %s (path generation %d)", job.Generation, job.PathID, path.Generation)
		}
		if err := path.Validate(); err != nil {
			return req, err
		}
		req.PathID = string(path.ID)
		req.PathRevision = path.Revision
		req.Target = path.Target
		req.Scope = domain.ScopePathEndToEnd
		req.ProbeMethod = "path_active_probe"
		req.NetworkInterface = path.Entry.Name
		req.Protocol = path.Transport.Kind
		req.Capabilities = pathCapabilities(path, eng)
		if stream, ok := eng.(engine.PathStreamDialer); ok {
			id := path.ID
			req.DialStreamAddr = func(ctx context.Context, network, address string) (net.Conn, error) {
				return stream.DialPathStream(ctx, id, network, address)
			}
		}
		if packet, ok := eng.(engine.PathPacketDialer); ok {
			id := path.ID
			req.DialPacketAddr = func(ctx context.Context, network, address string) (net.PacketConn, error) {
				return packet.DialPathPacket(ctx, id, network, address)
			}
		}
		if quic, ok := eng.(engine.PathQUICDialer); ok {
			id := path.ID
			req.DialQUIC = func(ctx context.Context, probe engine.QUICProbeRequest) (engine.QUICHandshakeResult, error) {
				probe.PathID = id
				return quic.DialPathQUIC(ctx, probe)
			}
		}
		if pmtu, ok := eng.(engine.PMTUProber); ok {
			id := path.ID
			req.DialPMTU = func(ctx context.Context, probe engine.PMTUProbeRequest) (engine.PMTUProbeResult, error) {
				probe.PathID = id
				return pmtu.ProbePMTU(ctx, probe)
			}
		}
		if req.DialStreamAddr == nil && req.DialPacketAddr == nil && req.DialQUIC == nil && req.DialPMTU == nil {
			return req, engine.ErrCapabilityUnsupported
		}
		return req, nil
	}
	node, ok := nodeSnapshot.GetNode(job.NodeID)
	if !ok || node.Generation != job.Generation {
		return req, fmt.Errorf("scheduler: stale generation %d for node %s", job.Generation, job.NodeID)
	}
	req.Target = domain.TargetScope{Kind: domain.TargetEndpoint, Endpoint: &node.Endpoint}
	req.Scope = domain.ScopeNodeExit
	req.Protocol = string(node.Protocol)
	req.NetworkInterface = node.Attributes["interface"]
	req.Capabilities = nodeCapabilities(eng)
	if stream, ok := eng.(engine.StreamDialer); ok {
		id := node.ID
		req.DialStream = func(ctx context.Context) (net.Conn, error) { return stream.DialStream(ctx, id) }
	}
	if packet, ok := eng.(engine.PacketDialer); ok {
		id := node.ID
		req.DialPacket = func(ctx context.Context) (net.PacketConn, error) { return packet.DialPacket(ctx, id) }
	}
	if network, ok := eng.(engine.NetworkStreamDialer); ok {
		id := node.ID
		req.DialNetwork = func(ctx context.Context, family string) (net.Conn, error) {
			return network.DialStreamNetwork(ctx, id, family)
		}
	}
	return req, nil
}

func pathCapabilities(path domain.PathInstance, eng engine.Engine) map[string]bool {
	caps := map[string]bool{}
	if _, ok := eng.(engine.PathStreamDialer); ok {
		caps["stream"] = true
	}
	if _, ok := eng.(engine.PathPacketDialer); ok {
		caps["packet"] = true
	}
	if path.Capability("path_probe") {
		caps["path_probe"] = true
	}
	if path.Capability("passive_telemetry") {
		caps["passive_telemetry"] = true
	}
	if _, ok := eng.(engine.PathQUICDialer); ok {
		caps["quic_probe"] = true
	}
	if _, ok := eng.(engine.PMTUProber); ok {
		caps["pmtu"] = true
	}
	if eng != nil && eng.Capabilities().Has(engine.CapMultiHop) {
		caps["multi_hop"] = true
	}
	return caps
}

func nodeCapabilities(eng engine.Engine) map[string]bool {
	caps := map[string]bool{}
	if eng == nil {
		return caps
	}
	declared := eng.Capabilities()
	if declared.Has(engine.CapStreamDial) {
		caps["stream"] = true
	}
	if declared.Has(engine.CapPacketDial) {
		caps["packet"] = true
	}
	return caps
}

// Cancel cancels a running job.
func (s *Scheduler) Cancel(jobID string) {
	s.mu.Lock()
	cancel := s.cancel[jobID]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Progress returns the latest progress for a job.
func (s *Scheduler) Progress(jobID string) (Progress, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.progress[jobID]
	return p, ok
}

// Result returns a completed result.
func (s *Scheduler) Result(jobID string) (Result, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.results[jobID]
	return r, ok
}

func (s *Scheduler) setProgress(jobID string, p Progress) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setProgressLocked(jobID, p)
}

func (s *Scheduler) setProgressLocked(jobID string, p Progress) {
	p.JobID = jobID
	p.UpdatedAt = time.Now().UTC()
	s.progress[jobID] = p
}

func (s *Scheduler) finish(jobID string, result Result) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cancel, jobID)
	s.inflight.Add(-1)
	s.results[jobID] = result
	switch result.Status {
	case StatusSucceeded:
		s.succeeded.Add(1)
	case StatusFailed:
		s.failed.Add(1)
	case StatusCanceled:
		s.canceled.Add(1)
	}
	s.lastDone.Store(time.Now().UnixNano())
	if s.store != nil && len(result.Run.Results) > 0 {
		records := make([]storage.RunRecord, 0, len(result.Run.Results))
		for _, r := range result.Run.Results {
			records = append(records, storage.RunRecord{
				TaskID: jobID, NodeID: r.NodeID, PathID: r.PathID, PathRevision: r.Provenance.PathRevision,
				MatrixID: r.MatrixID, Generation: result.Run.Generation, Value: r.Value, Error: r.Err,
				State: string(r.State), Confidence: r.Confidence, ValidUntil: r.ValidUntil,
				Timestamp: time.Unix(0, r.Timestamp).UTC(), Provenance: r.Provenance,
			})
		}
		_ = s.store.SaveMany(records)
	}
	s.setProgressLocked(jobID, Progress{Status: result.Status, Message: result.Err, UpdatedAt: time.Now().UTC()})
	s.pruneResultsLocked()
}

func (s *Scheduler) pruneResultsLocked() {
	if len(s.results) <= s.maxResults {
		return
	}
	// Results are small; drop the lexicographically first entries when the cap is
	// exceeded. Periodic jobs keep stable IDs and overwrite in place.
	for id := range s.results {
		if len(s.results) <= s.maxResults {
			break
		}
		delete(s.results, id)
		delete(s.cancel, id)
	}
}

// Close cancels all jobs and periodic loops and waits for goroutines to finish.
func (s *Scheduler) Close(ctx context.Context) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
	} else {
		s.closed = true
		cancels := make([]context.CancelFunc, 0, len(s.cancel)+len(s.periodic))
		for _, cancel := range s.cancel {
			cancels = append(cancels, cancel)
		}
		for _, cancel := range s.periodic {
			cancels = append(cancels, cancel)
		}
		s.mu.Unlock()
		for _, cancel := range cancels {
			cancel()
		}
	}
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// WaitIdle waits until no job is running and no progress is queued.
func (s *Scheduler) WaitIdle(ctx context.Context) error {
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		if s.inflight.Load() == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
