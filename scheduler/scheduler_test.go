package scheduler_test

import (
	"context"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/engine"
	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/scheduler"
)

type testEngine struct{}

func (testEngine) Identity() engine.Identity         { return engine.Identity{Name: "fake", Version: "test"} }
func (testEngine) Capabilities() engine.Capabilities { return engine.Capabilities{} }

type sleepMacro struct{}

func (sleepMacro) ID() string { return "sleep" }
func (sleepMacro) Execute(ctx context.Context, _ measurement.MacroInput) (measurement.MacroOutput, error) {
	select {
	case <-time.After(20 * time.Millisecond):
		return measurement.MacroOutput{Values: map[string]any{"sleep.value": 1.0}}, nil
	case <-ctx.Done():
		return measurement.MacroOutput{}, ctx.Err()
	}
}

func TestSchedulerRunsAndProgresses(t *testing.T) {
	registry := measurement.NewRegistry()
	if err := registry.RegisterMacro(sleepMacro{}); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterMatrix(measurement.Matrix{ID: "SLEEP", Version: "1", Kind: measurement.ValueKindFloat, MacroID: "sleep", OutputKey: "sleep.value"}); err != nil {
		t.Fatal(err)
	}
	node, err := domain.NewNode(domain.NodeDescriptor{ExternalRef: "n", IdentityKey: "k", Protocol: domain.ProtocolTrojan, Endpoint: domain.Endpoint{Host: "a.example", Port: 443}}, 1, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	snapshot, _ := domain.NewCatalogSnapshot("fake", "r", 1, time.Now().UTC(), time.Hour, []domain.Node{node})
	s := scheduler.New(measurement.NewExecutor(registry), testEngine{}, 2, 1)
	job := scheduler.Job{ID: "job-1", NodeID: node.ID, Generation: 1, Matrices: []string{"SLEEP"}}
	if err := s.Submit(context.Background(), job, snapshot); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if res, ok := s.Result("job-1"); ok {
			if res.Status != scheduler.StatusSucceeded || len(res.Run.Results) != 1 {
				t.Fatalf("result = %+v", res)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	p, _ := s.Progress("job-1")
	t.Fatalf("job did not finish; progress=%+v", p)
}
