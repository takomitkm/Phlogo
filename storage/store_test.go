package storage

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
)

func TestStorePersistsAndPrunes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	s, err := Open(path, 24*time.Hour, 10)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := s.Save(RunRecord{NodeID: "n1", MatrixID: "TEST_PING_RTT", Value: 12.5, Timestamp: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(RunRecord{NodeID: "n2", MatrixID: "TEST_PING_RTT", Value: 20.0, Timestamp: now}); err != nil {
		t.Fatal(err)
	}
	if got := len(s.History("n1", time.Time{})); got != 1 {
		t.Fatalf("history = %d", got)
	}
	// Reopen: data must survive a process restart.
	s2, err := Open(path, 24*time.Hour, 10)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(s2.All()); got != 2 {
		t.Fatalf("after reopen = %d", got)
	}
	if err := s2.Prune(now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if got := len(s2.All()); got != 0 {
		t.Fatalf("after prune = %d", got)
	}
}

func TestStorePrunesByCount(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	s, _ := Open(path, 0, 2)
	for i := 0; i < 5; i++ {
		if err := s.Save(RunRecord{NodeID: "n", MatrixID: "m", Value: float64(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(s.All()); got != 2 {
		t.Fatalf("records = %d", got)
	}
}

func testPath(t *testing.T, host string) domain.PathInstance {
	t.Helper()
	hop, err := domain.NewHop(domain.HopExit, domain.HopDescriptor{
		Protocol: domain.ProtocolTrojan, Endpoint: domain.Endpoint{Host: "exit.example", Port: 443}, IdentityKey: "key",
	}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	tpl := domain.PathTemplate{ID: "t", Entry: domain.EntryInterface{Kind: domain.EntryKindDirect}, Hops: []domain.Hop{hop}, Transport: domain.Transport{Kind: "tcp"}}
	p, err := domain.NewPathInstance(tpl, domain.TargetScope{Kind: domain.TargetEndpoint, Endpoint: &domain.Endpoint{Host: host, Port: 443}}, nil, "ref", 1, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStorePersistsPathsRecommendationsAndFeedback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	s, err := Open(path, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	p := testPath(t, "target.example")
	now := time.Now().UTC()
	if err := s.UpsertPath(p, now); err != nil {
		t.Fatal(err)
	}
	if err := s.UpsertPath(p, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := len(s.Paths()); got != 1 {
		t.Fatalf("paths = %d", got)
	}
	rec, ok := s.Path(p.ID)
	if !ok || !rec.FirstSeen.Equal(now) || !rec.LastSeen.Equal(now.Add(time.Minute)) {
		t.Fatalf("path record = %+v", rec)
	}
	if err := s.SaveRecommendation(RecommendationRecord{TargetID: "target", SelectedPathID: string(p.ID), Workload: "voice", PolicyID: "voice-v1", DecidedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveFeedback(FeedbackRecord{TargetID: "target", PathID: string(p.ID), Applied: true, Timestamp: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(RunRecord{PathID: string(p.ID), MatrixID: "TEST_PING_RTT", Value: 12.0, State: "measured", Timestamp: now}); err != nil {
		t.Fatal(err)
	}

	// Reopen and verify all collections survive a restart.
	s2, err := Open(path, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(s2.Paths()); got != 1 {
		t.Fatalf("paths after reopen = %d", got)
	}
	if got := s2.Recommendations("target", 10); len(got) != 1 || got[0].PolicyID != "voice-v1" {
		t.Fatalf("recommendations = %+v", got)
	}
	if got := s2.Feedback("target", 10); len(got) != 1 || !got[0].Applied {
		t.Fatalf("feedback = %+v", got)
	}
	if got := s2.Trend(string(p.ID), "TEST_PING_RTT", time.Time{}, time.Time{}); len(got) != 1 || got[0].State != "measured" {
		t.Fatalf("trend = %+v", got)
	}
	if counts := s2.Counts(); counts["paths"] != 1 || counts["recommendations"] != 1 || counts["feedback"] != 1 || counts["runs"] != 1 {
		t.Fatalf("counts = %+v", counts)
	}
}

func TestStoreAuxRetention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.json")
	s, _ := Open(path, 0, 0)
	s.WithAuxRetention(time.Hour, 2)
	p := testPath(t, "target.example")
	old := time.Now().UTC().Add(-2 * time.Hour)
	if err := s.UpsertPath(p, old); err != nil {
		t.Fatal(err)
	}
	if got := len(s.Paths()); got != 0 {
		t.Fatalf("expired path must be pruned, got %d", got)
	}
	for i := 0; i < 3; i++ {
		if err := s.SaveRecommendation(RecommendationRecord{TargetID: "t", SelectedPathID: string(p.ID), DecidedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(s.Recommendations("", 0)); got != 2 {
		t.Fatalf("recommendation cap = %d", got)
	}
}

func TestStoreLoadsLegacyRunsOnlyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.json")
	legacy := []byte(`{"runs":[{"node_id":"n1","matrix_id":"m","value":1,"timestamp":"2026-01-01T00:00:00Z"}]}`)
	if err := os.WriteFile(path, legacy, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(s.All()); got != 1 {
		t.Fatalf("legacy runs = %d", got)
	}
	if got := len(s.Paths()); got != 0 {
		t.Fatalf("paths = %d", got)
	}
}
