package miaospeed

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func tAt(offsetMin int64) time.Time {
	return time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC).Add(time.Duration(offsetMin) * time.Minute)
}

func ctxAt(tag string, at time.Time) NormalizeContext {
	return NormalizeContext{RunID: uuid.New(), CheckerTag: tag, Now: at}
}

func resultOf(node uuid.UUID, latency int32) CheckResult {
	return CheckResult{InternalNodeID: node, Initial: InitialResult{LatencyMs: latency}}
}

func TestMapsEachResultToCorrectNodeID(t *testing.T) {
	n1, n2 := uuid.New(), uuid.New()
	out := Normalize([]CheckResult{resultOf(n1, 42), resultOf(n2, 100)}, ctxAt("default", tAt(0)))
	if len(out) != 2 || out[0].NodeID != n1 || out[1].NodeID != n2 {
		t.Fatalf("got %+v", out)
	}
	if out[0].Initial.LatencyMs != 42 || out[0].CheckerTag != "default" || out[0].Region != nil {
		t.Fatalf("got %+v", out[0])
	}
}

func TestLateResultDoesNotOverwriteNewerSnapshot(t *testing.T) {
	n := uuid.New()
	newer := SnapshotFromResult(Normalize([]CheckResult{resultOf(n, 50)}, ctxAt("a", tAt(10)))[0])
	late := Normalize([]CheckResult{resultOf(n, 70)}, ctxAt("a", tAt(0)))[0]
	if ShouldOverwrite(&newer, late) {
		t.Fatalf("late result must be dropped")
	}
	if newer.Health != HealthAlive {
		t.Fatalf("health = %v", newer.Health)
	}
	older := SnapshotFromResult(Normalize([]CheckResult{resultOf(n, 50)}, ctxAt("a", tAt(0)))[0])
	fresh := Normalize([]CheckResult{resultOf(n, 70)}, ctxAt("a", tAt(10)))[0]
	if !ShouldOverwrite(&older, fresh) {
		t.Fatalf("newer result must overwrite")
	}
	if !ShouldOverwrite(nil, fresh) {
		t.Fatalf("first-ever write always wins")
	}
}

func TestPartialAndDuplicateAndReconnect(t *testing.T) {
	submitted := make([]uuid.UUID, 5)
	for i := range submitted {
		submitted[i] = uuid.New()
	}
	raw := []CheckResult{resultOf(submitted[0], 10), resultOf(submitted[1], 20), resultOf(submitted[2], -1), resultOf(submitted[1], 20)}
	out := Normalize(raw, ctxAt("default", tAt(0)))
	dedup, unreported := Reconcile(submitted, out)
	if len(dedup) != 3 {
		t.Fatalf("dedup = %d", len(dedup))
	}
	if len(unreported) != 2 || unreported[0] != submitted[3] || unreported[1] != submitted[4] {
		t.Fatalf("unreported = %v", unreported)
	}
	for _, r := range dedup {
		if r.NodeID == submitted[2] && HealthFromResult(r) != HealthDead {
			t.Fatalf("dead node health = %v", HealthFromResult(r))
		}
	}
}

func TestCrossTagAliveMerge(t *testing.T) {
	n := uuid.New()
	mk := func(tag string, latency int32, at time.Time) PerTagHealth {
		return SnapshotFromResult(Normalize([]CheckResult{resultOf(n, latency)}, ctxAt(tag, at))[0])
	}
	now := tAt(1000)
	window := int64(240)
	if !CrossTagAlive([]PerTagHealth{mk("a", -1, tAt(990)), mk("b", 30, tAt(995))}, window, now) {
		t.Fatalf("tag B alive in window => alive")
	}
	if CrossTagAlive([]PerTagHealth{mk("a", -1, tAt(990)), mk("b", -1, tAt(995))}, window, now) {
		t.Fatalf("both dead => dead")
	}
	if CrossTagAlive([]PerTagHealth{mk("b", 30, tAt(700))}, window, now) {
		t.Fatalf("alive outside window => dead")
	}
	if !CrossTagAlive([]PerTagHealth{mk("b", 30, tAt(760))}, window, now) {
		t.Fatalf("alive at exact cutoff => alive")
	}
}
