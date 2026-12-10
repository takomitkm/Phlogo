package selection

import (
	"strings"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
)

func TestParetoDisabledDoesNotChangePipeline(t *testing.T) {
	now := time.Now().UTC()
	a := NewPathCandidate(testPath(t, "target-a.example", ""))
	b := NewPathCandidate(testPath(t, "target-b.example", "eth1"))
	fullMetrics(&a, now, 50, 60, 0.01, 5, 1_000_000, 20)
	fullMetrics(&b, now, 100, 120, 0.02, 10, 1_000_000, 20)

	eng := engineWithNow(now, nil)
	rec, err := eng.Decide("t", domain.WorkloadOnlineGame, 1, []PathCandidate{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.Excluded) != 0 {
		t.Fatalf("disabled Pareto must not exclude anything: %+v", rec.Excluded)
	}
	if rec.Selected == nil || rec.Selected.Path.ID != a.Path.ID {
		t.Fatalf("selected = %+v", rec.Selected)
	}
}

func TestParetoEnabledExcludesDominatedCandidate(t *testing.T) {
	now := time.Now().UTC()
	a := NewPathCandidate(testPath(t, "target-a.example", ""))
	b := NewPathCandidate(testPath(t, "target-b.example", "eth1"))
	c := NewPathCandidate(testPath(t, "target-c.example", "eth2"))
	fullMetrics(&a, now, 50, 60, 0.01, 5, 1_000_000, 20)
	fullMetrics(&b, now, 100, 120, 0.02, 10, 1_000_000, 20)
	fullMetrics(&c, now, 40, 200, 0.019, 25, 1_000_000, 20)

	eng := engineWithNow(now, func(cfg *DecisionConfig) {
		cfg.Pareto = &ParetoConfig{Enabled: true, Metrics: []ParetoMetric{
			{Metric: MetricRTTp50, Direction: LowerIsBetter},
			{Metric: MetricLossRate, Direction: LowerIsBetter},
		}}
	})
	rec, err := eng.Decide("t", domain.WorkloadOnlineGame, 1, []PathCandidate{a, b, c})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, ex := range rec.Excluded {
		if ex.PathID == b.Path.ID {
			found = true
			if len(ex.Reasons) == 0 || !strings.Contains(ex.Reasons[0], "dominated") {
				t.Fatalf("dominated reason = %+v", ex.Reasons)
			}
		}
	}
	if !found {
		t.Fatalf("dominated candidate b must be excluded: %+v", rec.Excluded)
	}
	// c is not dominated by a (better p50, worse loss), so it must stay ranked.
	for _, ex := range rec.Excluded {
		if ex.PathID == c.Path.ID {
			t.Fatalf("non-dominated candidate c must remain: %+v", ex)
		}
	}
	if rec.Selected == nil {
		t.Fatal("a candidate must be selected")
	}
}

func TestParetoConfigValidation(t *testing.T) {
	if err := (ParetoConfig{Enabled: false}).Validate(); err != nil {
		t.Fatalf("disabled config must validate: %v", err)
	}
	if err := (ParetoConfig{Enabled: true}).Validate(); err == nil {
		t.Fatal("enabled config needs metrics")
	}
	if err := (ParetoConfig{Enabled: true, Metrics: []ParetoMetric{{Metric: "x"}}}).Validate(); err == nil {
		t.Fatal("invalid direction must fail")
	}
	if err := (ParetoConfig{Enabled: true, Metrics: []ParetoMetric{{Metric: "x", Direction: LowerIsBetter}}}).Validate(); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
}
