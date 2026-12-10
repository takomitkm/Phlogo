// Package scheduler manages measurement jobs with concurrency budgets, retry,
// cancellation, progress and catalog generation validation.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/takomitkm/Phlogo/domain"
	"github.com/takomitkm/Phlogo/engine"
	"github.com/takomitkm/Phlogo/measurement"
	"github.com/takomitkm/Phlogo/storage"
)

// Job is one measurement request.
type Job struct {
	ID         string
	NodeID     domain.NodeID
	Generation uint64
	Matrices   []string
	Params     map[string]any
	MaxRetries int
	Priority   int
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

// Scheduler executes measurement jobs.
type Scheduler struct {
	executor     *measurement.Executor
	engine       engine.Engine
	global       chan struct{}
	perNodeLimit int
	mu           sync.Mutex
	perNode      map[domain.NodeID]chan struct{}
	store        *storage.Store
	progress     map[string]Progress
	results      map[string]Result
	cancel       map[string]context.CancelFunc
}

// New creates a Scheduler with explicit resource budgets.
func New(executor *measurement.Executor, eng engine.Engine, globalLimit, perNodeLimit int) *Scheduler {
	if globalLimit < 1 {
		globalLimit = 1
	}
	if perNodeLimit < 1 {
		perNodeLimit = 1
	}
	return &Scheduler{
		executor:     executor,
		engine:       eng,
		global:       make(chan struct{}, globalLimit),
		perNodeLimit: perNodeLimit,
		perNode:      map[domain.NodeID]chan struct{}{},
		progress:     map[string]Progress{},
		results:      map[string]Result{},
		cancel:       map[string]context.CancelFunc{},
	}
}

// Submit enqueues and starts a job. Snapshot generation is checked at execution time.
// WithStore attaches a local history store; results are persisted on completion.
func (s *Scheduler) WithStore(store *storage.Store) *Scheduler {
	s.store = store
	return s
}

func (s *Scheduler) Submit(ctx context.Context, job Job, snapshot domain.CatalogSnapshot) error {
	if job.ID == "" || job.NodeID == "" {
		return errors.New("scheduler: job id and node id are required")
	}
	if _, ok := snapshot.GetNode(job.NodeID); !ok {
		return fmt.Errorf("scheduler: node %s not in snapshot", job.NodeID)
	}
	s.mu.Lock()
	if _, exists := s.results[job.ID]; exists {
		s.mu.Unlock()
		return fmt.Errorf("scheduler: duplicate job %s", job.ID)
	}
	s.setProgressLocked(job.ID, Progress{Status: StatusQueued, Message: "queued"})
	nodeSem := s.perNode[job.NodeID]
	if nodeSem == nil {
		nodeSem = make(chan struct{}, s.perNodeLimit)
		s.perNode[job.NodeID] = nodeSem
	}
	jobCtx, cancel := context.WithCancel(ctx)
	s.cancel[job.ID] = cancel
	s.mu.Unlock()

	go s.run(jobCtx, job, snapshot)
	return nil
}

func (s *Scheduler) run(ctx context.Context, job Job, snapshot domain.CatalogSnapshot) {
	s.global <- struct{}{}
	defer func() { <-s.global }()
	s.mu.Lock()
	sem := s.perNode[job.NodeID]
	s.mu.Unlock()
	sem <- struct{}{}
	defer func() { <-sem }()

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
		current, ok := snapshot.GetNode(job.NodeID)
		if !ok || current.Generation != job.Generation {
			lastErr = fmt.Errorf("scheduler: stale generation %d for node %s", job.Generation, job.NodeID)
			break
		}
		req := measurement.Request{
			NodeID: string(job.NodeID), Generation: job.Generation,
			Matrices: job.Matrices, Params: job.Params,
		}
		if stream, ok := s.engine.(engine.StreamDialer); ok {
			req.DialStream = func(ctx context.Context) (net.Conn, error) { return stream.DialStream(ctx, current.ID) }
		}
		if packet, ok := s.engine.(engine.PacketDialer); ok {
			req.DialPacket = func(ctx context.Context) (net.PacketConn, error) { return packet.DialPacket(ctx, current.ID) }
		}
		if network, ok := s.engine.(engine.NetworkStreamDialer); ok {
			req.DialNetwork = func(ctx context.Context, family string) (net.Conn, error) {
				return network.DialStreamNetwork(ctx, current.ID, family)
			}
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
	s.finish(job.ID, Result{JobID: job.ID, Status: StatusFailed, Err: lastErr.Error()})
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
	s.results[jobID] = result
	if s.store != nil && len(result.Run.Results) > 0 {
		records := make([]storage.RunRecord, 0, len(result.Run.Results))
		for _, r := range result.Run.Results {
			records = append(records, storage.RunRecord{TaskID: jobID, NodeID: r.NodeID, MatrixID: r.MatrixID, Generation: result.Run.Generation, Value: r.Value, Error: r.Err, Timestamp: time.Unix(0, r.Timestamp).UTC()})
		}
		_ = s.store.SaveMany(records)
	}
	s.setProgressLocked(jobID, Progress{Status: result.Status, Message: result.Err})
}
