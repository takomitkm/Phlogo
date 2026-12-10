// Package storage provides lightweight, dependency-free local persistence for
// measurement history. Data is stored as one JSON document, written atomically
// with a temp file + rename. No external database is required.
package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
)

// RunRecord is one matrix measurement result.
type RunRecord struct {
	ID           string            `json:"id"`
	TaskID       string            `json:"task_id"`
	NodeID       string            `json:"node_id"`
	PathID       string            `json:"path_id,omitempty"`
	PathRevision string            `json:"path_revision,omitempty"`
	MatrixID     string            `json:"matrix_id"`
	Generation   uint64            `json:"generation"`
	Value        any               `json:"value,omitempty"`
	Error        string            `json:"error,omitempty"`
	State        string            `json:"state,omitempty"`
	Confidence   float64           `json:"confidence,omitempty"`
	ValidUntil   time.Time         `json:"valid_until,omitempty"`
	Timestamp    time.Time         `json:"timestamp"`
	Provenance   domain.Provenance `json:"provenance,omitempty"`
	Metadata     map[string]any    `json:"metadata,omitempty"`
}

// Store is a local measurement history store.
type Store struct {
	mu        sync.Mutex
	path      string
	data      storeData
	maxAge    time.Duration
	maxN      int
	auxMaxAge time.Duration
	recMaxN   int
}

type storeData struct {
	Runs            []RunRecord            `json:"runs"`
	Paths           []PathRecord           `json:"paths,omitempty"`
	Recommendations []RecommendationRecord `json:"recommendations,omitempty"`
	Feedback        []FeedbackRecord       `json:"feedback,omitempty"`
}

// Open opens or creates a store. maxAge<=0 disables age pruning; maxN<=0
// disables count pruning.
func Open(path string, maxAge time.Duration, maxN int) (*Store, error) {
	if path == "" {
		return nil, errors.New("storage: path is required")
	}
	s := &Store{path: path, maxAge: maxAge, maxN: maxN}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("storage: mkdir: %w", err)
	}
	raw, err := os.ReadFile(path)
	if err == nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, &s.data); err != nil {
			return nil, fmt.Errorf("storage: decode %s: %w", path, err)
		}
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return s, nil
}

// Save appends a record and persists the store atomically.
func (s *Store) Save(record RunRecord) error {
	if record.MatrixID == "" || (record.NodeID == "" && record.PathID == "") {
		return errors.New("storage: a matrix and a node or path id are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if record.Timestamp.IsZero() {
		record.Timestamp = time.Now().UTC()
	}
	s.data.Runs = append(s.data.Runs, record)
	s.pruneLocked(time.Now().UTC())
	return s.persistLocked()
}

// SaveMany appends multiple records in one atomic write.
func (s *Store) SaveMany(records []RunRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	for _, r := range records {
		if r.Timestamp.IsZero() {
			r.Timestamp = now
		}
		s.data.Runs = append(s.data.Runs, r)
	}
	s.pruneLocked(now)
	return s.persistLocked()
}

// History returns records for a node since the given time, newest first.
func (s *Store) History(nodeID string, since time.Time) []RunRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []RunRecord{}
	for i := len(s.data.Runs) - 1; i >= 0; i-- {
		r := s.data.Runs[i]
		if r.NodeID != nodeID {
			continue
		}
		if !since.IsZero() && r.Timestamp.Before(since) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// All returns all records, newest first.
func (s *Store) All() []RunRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]RunRecord, len(s.data.Runs))
	copy(out, s.data.Runs)
	return out
}

// Prune removes records older than the cutoff.
func (s *Store) Prune(before time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.data.Runs[:0]
	for _, r := range s.data.Runs {
		if !r.Timestamp.Before(before) {
			kept = append(kept, r)
		}
	}
	s.data.Runs = kept
	return s.persistLocked()
}

func (s *Store) pruneLocked(now time.Time) {
	if s.maxAge > 0 {
		cutoff := now.Add(-s.maxAge)
		kept := s.data.Runs[:0]
		for _, r := range s.data.Runs {
			if !r.Timestamp.Before(cutoff) {
				kept = append(kept, r)
			}
		}
		s.data.Runs = kept
	}
	if s.maxN > 0 && len(s.data.Runs) > s.maxN {
		s.data.Runs = append([]RunRecord(nil), s.data.Runs[len(s.data.Runs)-s.maxN:]...)
	}
}

func (s *Store) persistLocked() error {
	raw, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	tmp, err := os.CreateTemp(dir, ".phlogognosis-store-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, s.path)
}
