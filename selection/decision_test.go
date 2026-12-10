package selection

import (
	"strings"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/scoring"
)

func testPath(t *testing.T, host, entryName string) domain.PathInstance {
	t.Helper()
	hop, err := domain.NewHop(domain.HopExit, domain.HopDescriptor{
		Protocol: domain.ProtocolTrojan, Endpoint: domain.Endpoint{Host: "exit.example", Port: 443}, IdentityKey: "key",
	}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	tpl := domain.PathTemplate{
		ID: "tpl", Entry: domain.EntryInterface{Kind: domain.EntryKindDirect}, Hops: []domain.Hop{hop}, Transport: domain.Transport{Kind: "tcp"},
	}
	if entryName != "" {
		tpl.Entry = domain.EntryInterface{Kind: domain.EntryKindInterface, Name: entryName}
	}
	p, err := domain.NewPathInstance(tpl, domain.TargetScope{Kind: domain.TargetEndpoint, Endpoint: &domain.Endpoint{Host: host, Port: 443}}, nil, "ref", 1, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func addMetric(c *PathCandidate, metric string, value float64, at time.Time) {
	prov := domain.Provenance{
		PathID: c.Path.ID, Source: domain.SourceActiveProbe, Observer: "local", Scope: domain.ScopePathEndToEnd,
	}
	c.AddObservation(domain.NewMeasuredObservation(metric, value, "unit", at, prov))
}

func addUnknown(c *PathCandidate, metric string, at time.Time) {
	prov := domain.Provenance{
		PathID: c.Path.ID, Source: domain.SourceActiveProbe, Observer: "local", Scope: domain.ScopePathEndToEnd,
	}
	c.AddObservation(domain.NewUnknownObservation(metric, at, prov, "not measured"))
}

func fullMetrics(c *PathCandidate, at time.Time, p50, p95, loss, jitter, throughput, ttfb float64) {
	addMetric(c, MetricRTTp50, p50, at)
	addMetric(c, MetricRTTp95, p95, at)
	addMetric(c, MetricLossRate, loss, at)
	addMetric(c, MetricJitter, jitter, at)
	addMetric(c, MetricThroughputDown, throughput, at)
	addMetric(c, MetricTTFBp95, ttfb, at)
}

func engineWithNow(now time.Time, mutate func(*DecisionConfig)) *DecisionEngine {
	cfg := DefaultDecisionConfig()
	cfg.Now = func() time.Time { return now }
	if mutate != nil {
		mutate(&cfg)
	}
	return NewDecisionEngine(NewPolicyRegistry(), cfg)
}

func TestWorkloadPoliciesChooseDifferentPaths(t *testing.T) {
	now := time.Now().UTC()
	a := NewPathCandidate(testPath(t, "target.example", ""))
	b := NewPathCandidate(testPath(t, "target.example", "eth1"))
	fullMetrics(&a, now, 10, 12, 0.01, 2, 200_000, 15)
	fullMetrics(&b, now, 50, 60, 0.001, 5, 5_000_000, 55)

	game := engineWithNow(now, nil)
	rec, err := game.Decide("t", domain.WorkloadOnlineGame, 1, []PathCandidate{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Selected == nil || rec.Selected.Path.ID != b.Path.ID {
		t.Fatalf("game should prefer lower loss (b): %+v", rec)
	}

	web := engineWithNow(now, nil)
	rec, err = web.Decide("t", domain.WorkloadWeb, 1, []PathCandidate{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Selected == nil || rec.Selected.Path.ID != a.Path.ID {
		t.Fatalf("web should prefer lower p95 rtt (a): %+v", rec)
	}
}

func TestHardConstraintsRecordExclusions(t *testing.T) {
	now := time.Now().UTC()
	a := NewPathCandidate(testPath(t, "a.example", ""))
	b := NewPathCandidate(testPath(t, "b.example", ""))
	addMetric(&a, MetricLossRate, 0.5, now)
	addMetric(&a, MetricRTTp50, 10, now)
	addMetric(&b, MetricRTTp50, 20, now)
	eng := engineWithNow(now, nil)
	rec, err := eng.Decide("t", domain.WorkloadOnlineGame, 1, []PathCandidate{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Selected != nil {
		t.Fatalf("no candidate should be eligible: %+v", rec.Selected)
	}
	if len(rec.Excluded) != 2 {
		t.Fatalf("excluded = %+v", rec.Excluded)
	}
	joined := ""
	for _, ex := range rec.Excluded {
		joined += strings.Join(ex.Reasons, "; ") + "\n"
	}
	if !strings.Contains(joined, "above maximum") || !strings.Contains(joined, "missing metric loss.rate") {
		t.Fatalf("reasons = %s", joined)
	}
}

func TestRelativeHysteresisDwellAndConfirmation(t *testing.T) {
	base := time.Now().UTC()
	now := base
	eng := engineWithNow(base, func(c *DecisionConfig) {
		c.SwitchMargin = 0.2
		c.MinDwell = 10 * time.Second
		c.Cooldown = 5 * time.Second
		c.Confirmations = 2
	})
	eng.cfg.Now = func() time.Time { return now }
	a := NewPathCandidate(testPath(t, "target.example", ""))
	b := NewPathCandidate(testPath(t, "target.example", "eth1"))
	fullMetrics(&a, base, 100, 110, 0.001, 2, 1_000_000, 20)
	fullMetrics(&b, base, 150, 160, 0.001, 2, 1_000_000, 20)
	rec, err := eng.Decide("t", domain.WorkloadGeneralVPN, 1, []PathCandidate{a, b})
	if err != nil || rec.Selected == nil || rec.Selected.Path.ID != a.Path.ID {
		t.Fatalf("initial = %+v err=%v", rec, err)
	}

	// B is 50% better on the first rank key (loss) but dwell blocks.
	now = base.Add(5 * time.Second)
	b2 := NewPathCandidate(b.Path)
	fullMetrics(&b2, now, 150, 160, 0.0005, 2, 1_000_000, 20)
	rec, err = eng.Decide("t", domain.WorkloadGeneralVPN, 1, []PathCandidate{a, b2})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Selected == nil || rec.Selected.Path.ID != a.Path.ID || !strings.Contains(rec.Reason, "dwell") {
		t.Fatalf("dwell must retain a: %+v", rec)
	}

	// Dwell elapsed: first confirmation keeps a, second switches.
	now = base.Add(11 * time.Second)
	b3 := NewPathCandidate(b.Path)
	fullMetrics(&b3, now, 150, 160, 0.0005, 2, 1_000_000, 20)
	rec, _ = eng.Decide("t", domain.WorkloadGeneralVPN, 1, []PathCandidate{a, b3})
	if rec.Selected.Path.ID != a.Path.ID || !strings.Contains(rec.Reason, "confirmation pending") {
		t.Fatalf("first confirmation = %+v", rec.Reason)
	}
	now = base.Add(12 * time.Second)
	b4 := NewPathCandidate(b.Path)
	fullMetrics(&b4, now, 150, 160, 0.0005, 2, 1_000_000, 20)
	rec, _ = eng.Decide("t", domain.WorkloadGeneralVPN, 1, []PathCandidate{a, b4})
	if rec.Selected.Path.ID != b.Path.ID || !rec.Switched {
		t.Fatalf("switch = %+v", rec)
	}

	// A becomes better, but the cooldown after the switch blocks it.
	eng.cfg.MinDwell = 0
	now = base.Add(13 * time.Second)
	a2 := NewPathCandidate(a.Path)
	fullMetrics(&a2, now, 100, 110, 0.0001, 2, 1_000_000, 20)
	rec, _ = eng.Decide("t", domain.WorkloadGeneralVPN, 1, []PathCandidate{a2, b4})
	if rec.Selected.Path.ID != b.Path.ID || !strings.Contains(rec.Reason, "cooldown") {
		t.Fatalf("cooldown must retain b: %+v", rec)
	}
}

func TestFailureThresholdAndRecovery(t *testing.T) {
	base := time.Now().UTC()
	now := base
	eng := engineWithNow(base, func(c *DecisionConfig) {
		c.FailureThreshold = 2
		c.RecoveryThreshold = 2
		c.MinDwell = 0
		c.Cooldown = 0
		c.SwitchMargin = 0.1
		c.Confirmations = 1
	})
	eng.cfg.Now = func() time.Time { return now }
	a := NewPathCandidate(testPath(t, "target.example", ""))
	b := NewPathCandidate(testPath(t, "target.example", "eth1"))
	fullMetrics(&a, base, 100, 110, 0.001, 2, 1_000_000, 20)
	fullMetrics(&b, base, 150, 160, 0.001, 2, 1_000_000, 20)
	if rec, err := eng.Decide("t", domain.WorkloadGeneralVPN, 1, []PathCandidate{a, b}); err != nil || rec.Selected.Path.ID != a.Path.ID {
		t.Fatalf("initial = %+v err=%v", rec, err)
	}
	// Two failed observations mark A degraded.
	for i := 1; i <= 2; i++ {
		now = base.Add(time.Duration(i) * time.Second)
		aFail := NewPathCandidate(a.Path)
		fullMetrics(&aFail, now, 100, 110, 1.0, 2, 1_000_000, 20)
		bNow := NewPathCandidate(b.Path)
		fullMetrics(&bNow, now, 150, 160, 0.001, 2, 1_000_000, 20)
		rec, err := eng.Decide("t", domain.WorkloadGeneralVPN, 1, []PathCandidate{aFail, bNow})
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 {
			if rec.Selected == nil || rec.Selected.Path.ID != b.Path.ID {
				t.Fatalf("degraded A must be excluded: %+v", rec)
			}
			found := false
			for _, ex := range rec.Excluded {
				if ex.PathID == a.Path.ID && strings.Contains(strings.Join(ex.Reasons, " "), "degraded") {
					found = true
				}
			}
			if !found {
				t.Fatalf("degraded reason missing: %+v", rec.Excluded)
			}
		}
	}
	// First recovery success alone is not enough.
	now = base.Add(3 * time.Second)
	a1 := NewPathCandidate(a.Path)
	fullMetrics(&a1, now, 100, 110, 0.001, 2, 1_000_000, 20)
	bNow := NewPathCandidate(b.Path)
	fullMetrics(&bNow, now, 150, 160, 0.001, 2, 1_000_000, 20)
	rec, _ := eng.Decide("t", domain.WorkloadGeneralVPN, 1, []PathCandidate{a1, bNow})
	if rec.Selected.Path.ID != b.Path.ID {
		t.Fatalf("one recovery success must not make A eligible: %+v", rec)
	}
	// Second success recovers A, and with confirmations=1 it can switch.
	now = base.Add(4 * time.Second)
	a2 := NewPathCandidate(a.Path)
	fullMetrics(&a2, now, 100, 110, 0.001, 2, 1_000_000, 20)
	bNow2 := NewPathCandidate(b.Path)
	fullMetrics(&bNow2, now, 150, 160, 0.001, 2, 1_000_000, 20)
	rec, _ = eng.Decide("t", domain.WorkloadGeneralVPN, 1, []PathCandidate{a2, bNow2})
	if rec.Selected.Path.ID != a.Path.ID {
		t.Fatalf("A should recover and win: %+v", rec)
	}
}

func TestColdStartIsProvisionalExploration(t *testing.T) {
	now := time.Now().UTC()
	a := NewPathCandidate(testPath(t, "target.example", ""))
	prov := domain.Provenance{PathID: a.Path.ID, Source: domain.SourceActiveProbe, Observer: "local", Scope: domain.ScopePathEndToEnd}
	o := domain.NewMeasuredObservation(MetricRTTp50, 20, "ms", now, prov)
	o.Confidence = 0.1
	a.AddObservation(o)
	addMetric(&a, MetricLossRate, 0.001, now)
	addMetric(&a, MetricRTTp95, 25, now)
	addMetric(&a, MetricJitter, 1, now)
	eng := engineWithNow(now, nil)
	rec, err := eng.Decide("t", domain.WorkloadGeneralVPN, 1, []PathCandidate{a})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Selected == nil || !rec.Provisional {
		t.Fatalf("cold start must be provisional: %+v", rec)
	}
	if !strings.Contains(rec.Reason, "cold start") {
		t.Fatalf("reason = %q", rec.Reason)
	}
}

func TestUnknownIsNotZero(t *testing.T) {
	now := time.Now().UTC()
	zero := NewPathCandidate(testPath(t, "a.example", ""))
	unknown := NewPathCandidate(testPath(t, "b.example", ""))
	addMetric(&zero, MetricLossRate, 0, now) // measured zero loss
	addMetric(&zero, MetricRTTp50, 30, now)
	addMetric(&zero, MetricRTTp95, 35, now)
	addMetric(&zero, MetricJitter, 2, now)
	addUnknown(&unknown, MetricLossRate, now)
	addMetric(&unknown, MetricRTTp50, 10, now)
	addMetric(&unknown, MetricRTTp95, 12, now)
	addMetric(&unknown, MetricJitter, 1, now)
	eng := engineWithNow(now, nil)
	rec, err := eng.Decide("t", domain.WorkloadOnlineGame, 1, []PathCandidate{zero, unknown})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Selected == nil || rec.Selected.Path.ID != zero.Path.ID {
		t.Fatalf("measured zero must beat unknown: %+v", rec)
	}
	if len(rec.Excluded) != 1 || !strings.Contains(strings.Join(rec.Excluded[0].Reasons, " "), "missing metric loss.rate") {
		t.Fatalf("unknown loss must be excluded: %+v", rec.Excluded)
	}
}

func TestCustomPolicyRegistration(t *testing.T) {
	reg := NewPolicyRegistry()
	custom := WorkloadPolicy{
		ID: "custom-udp-v1", Workload: domain.Workload("udp_probe"), TopN: 1,
		MaxAge: time.Minute, MinConfidence: 0.1, DecisionTTL: time.Minute,
		Constraints: []Constraint{{Kind: ConstraintPresent, Metric: MetricRTTp50}},
		RankKeys:    []RankKey{{Metric: MetricRTTp50, Direction: LowerIsBetter, Aggregation: AggP50}},
	}
	if err := reg.Register(custom); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Get(domain.Workload("udp_probe")); !ok {
		t.Fatal("custom workload must be resolvable")
	}
	if _, err := NewDecisionEngine(reg, DefaultDecisionConfig()).Decide("t", domain.Workload("unknown"), 1, nil); err == nil {
		t.Fatal("unknown workload must error")
	}
}

func TestEWMAProfileDoesNotAffectRanking(t *testing.T) {
	now := time.Now().UTC()
	a := NewPathCandidate(testPath(t, "a.example", ""))
	b := NewPathCandidate(testPath(t, "b.example", ""))
	fullMetrics(&a, now, 100, 110, 0.001, 2, 1_000_000, 20)
	fullMetrics(&b, now, 10, 12, 0.001, 2, 1_000_000, 20)
	high := 0.99
	a.LongTerm = &scoring.ScoreResult{Score: high, Status: scoring.ScoreStatusOK, Version: scoring.ScoreVersion}
	low := 0.1
	b.LongTerm = &scoring.ScoreResult{Score: low, Status: scoring.ScoreStatusOK, Version: scoring.ScoreVersion}
	eng := engineWithNow(now, nil)
	rec, err := eng.Decide("t", domain.WorkloadGeneralVPN, 1, []PathCandidate{a, b})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Selected == nil || rec.Selected.Path.ID != b.Path.ID {
		t.Fatalf("ewma profile must not be a real-time ranking key: %+v", rec)
	}
}
