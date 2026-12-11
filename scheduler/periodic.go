package scheduler

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
)

// PeriodicSpec describes a repeating measurement task.
type PeriodicSpec struct {
	Job          Job
	NodeSnapshot domain.CatalogSnapshot
	PathSnapshot domain.PathSnapshot
	Interval     time.Duration
	// MinInterval and MaxInterval clamp adaptive intervals. MaxInterval defaults
	// to 10*Interval when zero.
	MinInterval time.Duration
	MaxInterval time.Duration
	// FreshFor enables lazy probing: a run is skipped while the last successful
	// result is newer than FreshFor.
	FreshFor time.Duration
	// IdleTimeout enables idle suspension: while no demand is reported for this
	// long, runs are skipped. SetDemand(true) resumes immediately.
	IdleTimeout time.Duration
}

// SchedulePeriodic starts a periodic task and returns a cancel function. The
// same Job ID is reused each tick, so results and progress are overwritten rather
// than accumulating. The loop runs in a scheduler goroutine that Close waits for.
func (s *Scheduler) SchedulePeriodic(ctx context.Context, spec PeriodicSpec) (func(), error) {
	if spec.Job.ID == "" {
		return nil, errors.New("scheduler: periodic job id is required")
	}
	if spec.Job.PathID == "" && spec.Job.NodeID == "" {
		return nil, errors.New("scheduler: periodic job needs a path or node id")
	}
	if spec.Interval < 10*time.Millisecond {
		return nil, fmt.Errorf("scheduler: interval %s is below the 10ms floor", spec.Interval)
	}
	if spec.MaxInterval <= 0 {
		spec.MaxInterval = 10 * spec.Interval
	}
	if spec.MinInterval <= 0 {
		spec.MinInterval = spec.Interval
	}
	loopCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		cancel()
		return nil, errors.New("scheduler: closed")
	}
	trigger := make(chan struct{}, 1)
	s.periodic[spec.Job.ID] = cancel
	s.triggers[spec.Job.ID] = trigger
	s.wg.Add(1)
	s.mu.Unlock()

	go func() {
		defer s.wg.Done()
		defer func() {
			s.mu.Lock()
			delete(s.periodic, spec.Job.ID)
			delete(s.triggers, spec.Job.ID)
			s.mu.Unlock()
		}()
		s.periodicLoop(loopCtx, spec, trigger)
	}()
	return cancel, nil
}

func (s *Scheduler) periodicLoop(ctx context.Context, spec PeriodicSpec, trigger <-chan struct{}) {
	interval := s.effectiveInterval(spec)
	timer := time.NewTimer(0)
	defer timer.Stop()
	force := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-trigger:
			force = true
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(0)
			continue
		case <-timer.C:
		}
		if !force && s.shouldSkip(spec) {
			interval = s.effectiveInterval(spec)
			timer.Reset(interval)
			continue
		}
		force = false
		started := time.Now()
		s.run(ctx, spec.Job, spec.NodeSnapshot, spec.PathSnapshot)
		if ctx.Err() != nil {
			return
		}
		elapsed := time.Since(started)
		if interval < elapsed {
			interval = elapsed
		}
		if res, ok := s.Result(spec.Job.ID); ok && res.Status == StatusFailed {
			interval *= 2
			if interval > spec.MaxInterval {
				interval = spec.MaxInterval
			}
		} else {
			interval = s.effectiveInterval(spec)
		}
		if interval < spec.MinInterval {
			interval = spec.MinInterval
		}
		timer.Reset(interval)
	}
}

func (s *Scheduler) shouldSkip(spec PeriodicSpec) bool {
	now := s.now()
	if s.powerPolicy().Suspend {
		return true
	}
	if spec.IdleTimeout > 0 && !s.demand.Load() {
		last := s.lastDemandChange.Load()
		if last != 0 && now.Sub(time.Unix(0, last)) >= spec.IdleTimeout {
			return true
		}
	}
	if spec.FreshFor > 0 {
		s.mu.Lock()
		res, ok := s.results[spec.Job.ID]
		s.mu.Unlock()
		if ok && res.Status == StatusSucceeded && now.Sub(res.Run.StartedAt) < s.scaledFreshFor(spec.FreshFor) {
			return true
		}
	}
	return false
}

// scaledFreshFor extends the lazy-probing freshness window under low-power
// profiles. It never shortens the caller's window.
func (s *Scheduler) scaledFreshFor(base time.Duration) time.Duration {
	policy := s.powerPolicy()
	scaled := time.Duration(float64(base) * policy.FreshForMultiplier)
	if scaled < base {
		return base
	}
	return scaled
}

// Trigger requests an immediate periodic run, bypassing lazy and idle gates for
// that tick. It is a no-op when the periodic task is not scheduled.
func (s *Scheduler) Trigger(jobID string) {
	s.mu.Lock()
	trigger := s.triggers[jobID]
	s.mu.Unlock()
	if trigger == nil {
		return
	}
	select {
	case trigger <- struct{}{}:
	default:
	}
}

// DemandActive reports whether real business demand is currently assumed.
func (s *Scheduler) DemandActive() bool { return s.demand.Load() }
