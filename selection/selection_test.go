package selection

import (
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/scoring"
)

func mkNode(t *testing.T, name string) domain.Node {
	t.Helper()
	n, err := domain.NewNode(domain.NodeDescriptor{
		ExternalRef: name, IdentityKey: name, Protocol: domain.ProtocolTrojan,
		Endpoint: domain.Endpoint{Host: name + ".example", Port: 443},
	}, 1, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestInitialSelectionAndHysteresis(t *testing.T) {
	a, b := mkNode(t, "a"), mkNode(t, "b")
	sel := NewSelector(Policy{MinSamples: 1, SwitchMargin: 0.1, Confirmations: 2, KeepCurrentIfHealthy: true})
	now := time.Now().UTC()
	first, err := sel.Decide("target", []Candidate{
		{Node: a, Healthy: true, SampleCount: 3, Score: scoring.MultiScore{Value: 0.9}},
		{Node: b, Healthy: true, SampleCount: 3, Score: scoring.MultiScore{Value: 0.8}},
	}, 1, now)
	if err != nil || first.NodeID != a.ID || !first.Confirmed {
		t.Fatalf("first = %+v err=%v", first, err)
	}
	// Current a is worse than b but the margin is met; first confirmation keeps a.
	step, _ := sel.Decide("target", []Candidate{
		{Node: a, Healthy: true, SampleCount: 3, Score: scoring.MultiScore{Value: 0.5}},
		{Node: b, Healthy: true, SampleCount: 3, Score: scoring.MultiScore{Value: 0.9}},
	}, 1, now.Add(time.Second))
	if step.NodeID != a.ID {
		t.Fatalf("must wait for confirmation, got %+v", step)
	}
	step, _ = sel.Decide("target", []Candidate{
		{Node: a, Healthy: true, SampleCount: 3, Score: scoring.MultiScore{Value: 0.5}},
		{Node: b, Healthy: true, SampleCount: 3, Score: scoring.MultiScore{Value: 0.9}},
	}, 1, now.Add(2*time.Second))
	if step.NodeID != b.ID || !step.Confirmed {
		t.Fatalf("must switch after confirmation, got %+v", step)
	}
}

func TestFailoverAndValidation(t *testing.T) {
	a, b := mkNode(t, "a"), mkNode(t, "b")
	sel := NewSelector(Policy{MinSamples: 1, KeepCurrentIfHealthy: true})
	now := time.Now().UTC()
	if _, err := sel.Decide("t", []Candidate{{Node: a, Healthy: true, SampleCount: 1, Score: scoring.MultiScore{Value: 0.9}}}, 1, now); err != nil {
		t.Fatal(err)
	}
	decision, err := sel.Decide("t", []Candidate{
		{Node: a, Healthy: false, SampleCount: 1, Score: scoring.MultiScore{Value: 0.9}},
		{Node: b, Healthy: true, SampleCount: 1, Score: scoring.MultiScore{Value: 0.5}},
	}, 1, now.Add(time.Second))
	if err != nil || decision.NodeID != b.ID || !decision.Confirmed {
		t.Fatalf("failover = %+v err=%v", decision, err)
	}
	snapshot, _ := domain.NewCatalogSnapshot("fake", "r", 1, now, time.Hour, []domain.Node{a, b})
	target := domain.OptimizationTarget{ID: "t", Candidates: []domain.NodeID{a.ID, b.ID}, Generation: 1}
	if err := sel.Validate(decision, target, snapshot); err != nil {
		t.Fatal(err)
	}
	stale := decision
	stale.CatalogGeneration = 2
	if err := sel.Validate(stale, target, snapshot); err == nil {
		t.Fatalf("stale decision must be rejected")
	}
}
