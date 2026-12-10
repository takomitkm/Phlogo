package storage

import (
	"path/filepath"
	"testing"
	"time"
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
