package scheduler

import (
	"context"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/measurement"
)

type countMacro struct{ calls atomic.Int64 }

func (m *countMacro) ID() string { return "count" }
func (m *countMacro) Execute(context.Context, measurement.MacroInput) (measurement.MacroOutput, error) {
	m.calls.Add(1)
	return measurement.MacroOutput{Values: map[string]any{"count.value": 1.0}}, nil
}

type periodicHarness struct {
	s     *Scheduler
	macro *countMacro
	node  domain.Node
	snap  domain.CatalogSnapshot
	clock atomic.Int64
}

func newPeriodicHarness(t *testing.T) *periodicHarness {
	t.Helper()
	registry := measurement.NewRegistry()
	macro := &countMacro{}
	if err := registry.RegisterMacro(macro); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterMatrix(measurement.Matrix{ID: "COUNT", Version: "1", Kind: measurement.ValueKindFloat, MacroID: "count", OutputKey: "count.value"}); err != nil {
		t.Fatal(err)
	}
	node, err := domain.NewNode(domain.NodeDescriptor{ExternalRef: "n", IdentityKey: "k", Protocol: domain.ProtocolTrojan, Endpoint: domain.Endpoint{Host: "a.example", Port: 443}}, 1, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := domain.NewCatalogSnapshot("fake", "r", 1, time.Now().UTC(), time.Hour, []domain.Node{node})
	if err != nil {
		t.Fatal(err)
	}
	s := NewWithOptions(measurement.NewExecutor(registry), nil, Options{GlobalLimit: 2, PerNodeLimit: 2, DefaultTimeout: time.Second})
	h := &periodicHarness{s: s, macro: macro, node: node, snap: snapshot}
	h.clock.Store(time.Now().UTC().UnixNano())
	s.now = func() time.Time { return time.Unix(0, h.clock.Load()).UTC() }
	return h
}

func (h *periodicHarness) spec(id string) PeriodicSpec {
	return PeriodicSpec{
		Job:          Job{ID: id, NodeID: h.node.ID, Generation: 1, Matrices: []string{"COUNT"}},
		NodeSnapshot: h.snap,
		Interval:     15 * time.Millisecond,
		MinInterval:  10 * time.Millisecond,
		MaxInterval:  time.Second,
	}
}

func waitCalls(t *testing.T, counter *atomic.Int64, want int64, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if counter.Load() >= want {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("calls = %d, want >= %d", counter.Load(), want)
}

func TestPeriodicLazyProbingAndTrigger(t *testing.T) {
	h := newPeriodicHarness(t)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = h.s.Close(ctx)
	}()
	spec := h.spec("periodic-lazy")
	spec.FreshFor = time.Hour
	cancel, err := h.s.SchedulePeriodic(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	waitCalls(t, &h.macro.calls, 1, time.Second)
	time.Sleep(70 * time.Millisecond)
	if got := h.macro.calls.Load(); got != 1 {
		t.Fatalf("lazy probing must skip fresh runs, calls = %d", got)
	}
	h.s.Trigger("periodic-lazy")
	waitCalls(t, &h.macro.calls, 2, time.Second)
	cancel()
	time.Sleep(20 * time.Millisecond)
}

func TestPeriodicIdleSuspension(t *testing.T) {
	h := newPeriodicHarness(t)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = h.s.Close(ctx)
	}()
	h.s.SetDemand(false)
	spec := h.spec("periodic-idle")
	spec.IdleTimeout = 50 * time.Millisecond
	if _, err := h.s.SchedulePeriodic(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	waitCalls(t, &h.macro.calls, 1, time.Second)
	// Advance the fake clock beyond the idle timeout; the loop must stop probing.
	h.clock.Add(int64(100 * time.Millisecond))
	before := h.macro.calls.Load()
	time.Sleep(70 * time.Millisecond)
	if got := h.macro.calls.Load(); got != before {
		t.Fatalf("idle suspension must stop probes, calls %d -> %d", before, got)
	}
	h.s.SetDemand(true)
	waitCalls(t, &h.macro.calls, before+1, time.Second)
}

func TestCloseStopsPeriodicAndReleasesGoroutines(t *testing.T) {
	baseline := runtime.NumGoroutine()
	h := newPeriodicHarness(t)
	spec := h.spec("periodic-close")
	if _, err := h.s.SchedulePeriodic(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	waitCalls(t, &h.macro.calls, 1, time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := h.s.Close(ctx); err != nil {
		t.Fatalf("close: %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if runtime.NumGoroutine() <= baseline+2 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("goroutines after close = %d, baseline %d", runtime.NumGoroutine(), baseline)
}

func TestSubmitAfterCloseRejected(t *testing.T) {
	h := newPeriodicHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := h.s.Close(ctx); err != nil {
		t.Fatal(err)
	}
	err := h.s.Submit(context.Background(), Job{ID: "x", NodeID: h.node.ID, Generation: 1, Matrices: []string{"COUNT"}}, h.snap)
	if err == nil {
		t.Fatal("submit after close must fail")
	}
}
