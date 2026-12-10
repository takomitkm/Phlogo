package storage

import (
	"errors"
	"sort"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
)

// PathRecord is the persisted metadata of one path instance. Paths are keyed by
// the internal PathID; a structural change produces a new ID and therefore a new
// record, so historical measurements are never silently reattached.
type PathRecord struct {
	Path      domain.PathInstance `json:"path"`
	FirstSeen time.Time           `json:"first_seen"`
	LastSeen  time.Time           `json:"last_seen"`
}

// RecommendationRecord is one persisted decision with its reasons.
type RecommendationRecord struct {
	ID             string         `json:"id"`
	TargetID       string         `json:"target_id"`
	Workload       string         `json:"workload"`
	PolicyID       string         `json:"policy_id"`
	SelectedPathID string         `json:"selected_path_id"`
	RankedPathIDs  []string       `json:"ranked_path_ids,omitempty"`
	Generation     uint64         `json:"generation"`
	DecidedAt      time.Time      `json:"decided_at"`
	ValidUntil     time.Time      `json:"valid_until,omitempty"`
	Details        map[string]any `json:"details,omitempty"`
}

// FeedbackRecord is one host feedback about an actual selection/switch.
type FeedbackRecord struct {
	TargetID   string    `json:"target_id"`
	PathID     string    `json:"path_id"`
	Applied    bool      `json:"applied"`
	Error      string    `json:"error,omitempty"`
	Generation uint64    `json:"generation"`
	Source     string    `json:"source,omitempty"`
	Timestamp  time.Time `json:"timestamp"`
}

// WithAuxRetention configures retention for paths, recommendations and feedback.
// Zero values disable pruning, which is the conservative default.
func (s *Store) WithAuxRetention(maxAge time.Duration, maxRecords int) *Store {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auxMaxAge = maxAge
	s.recMaxN = maxRecords
	return s
}

// UpsertPath stores or refreshes a path record without losing FirstSeen.
func (s *Store) UpsertPath(path domain.PathInstance, now time.Time) error {
	if err := path.Validate(); err != nil {
		return err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.data.Paths {
		if s.data.Paths[i].Path.ID == path.ID {
			s.data.Paths[i].Path = path
			s.data.Paths[i].LastSeen = now
			s.pruneAuxLocked(time.Now().UTC())
			return s.persistLocked()
		}
	}
	s.data.Paths = append(s.data.Paths, PathRecord{Path: path, FirstSeen: now, LastSeen: now})
	s.pruneAuxLocked(time.Now().UTC())
	return s.persistLocked()
}

// Paths returns path records, oldest first.
func (s *Store) Paths() []PathRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PathRecord, len(s.data.Paths))
	copy(out, s.data.Paths)
	return out
}

// Path returns one path record by internal ID.
func (s *Store) Path(id domain.PathID) (PathRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rec := range s.data.Paths {
		if rec.Path.ID == id {
			return rec, true
		}
	}
	return PathRecord{}, false
}

// SaveRecommendation appends a recommendation record.
func (s *Store) SaveRecommendation(rec RecommendationRecord) error {
	if rec.TargetID == "" || rec.SelectedPathID == "" {
		return errors.New("storage: recommendation target and selected path are required")
	}
	if rec.DecidedAt.IsZero() {
		rec.DecidedAt = time.Now().UTC()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Recommendations = append(s.data.Recommendations, rec)
	s.pruneAuxLocked(time.Now().UTC())
	return s.persistLocked()
}

// Recommendations returns recommendations for a target, newest first. A
// non-positive limit returns all records.
func (s *Store) Recommendations(targetID string, limit int) []RecommendationRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []RecommendationRecord{}
	for i := len(s.data.Recommendations) - 1; i >= 0; i-- {
		if targetID != "" && s.data.Recommendations[i].TargetID != targetID {
			continue
		}
		out = append(out, s.data.Recommendations[i])
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// SaveFeedback appends a host feedback record.
func (s *Store) SaveFeedback(rec FeedbackRecord) error {
	if rec.TargetID == "" || rec.PathID == "" {
		return errors.New("storage: feedback target and path are required")
	}
	if _, err := domain.ParsePathID(rec.PathID); err != nil {
		return err
	}
	if rec.Timestamp.IsZero() {
		rec.Timestamp = time.Now().UTC()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Feedback = append(s.data.Feedback, rec)
	s.pruneAuxLocked(time.Now().UTC())
	return s.persistLocked()
}

// Feedback returns feedback records for a target, newest first.
func (s *Store) Feedback(targetID string, limit int) []FeedbackRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []FeedbackRecord{}
	for i := len(s.data.Feedback) - 1; i >= 0; i-- {
		if targetID != "" && s.data.Feedback[i].TargetID != targetID {
			continue
		}
		out = append(out, s.data.Feedback[i])
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// Counts returns record counts by collection.
func (s *Store) Counts() map[string]int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]int{
		"runs":            len(s.data.Runs),
		"paths":           len(s.data.Paths),
		"recommendations": len(s.data.Recommendations),
		"feedback":        len(s.data.Feedback),
	}
}

// Trend returns the values of one matrix for a path in the time window, oldest
// first. It is a read-only projection over persisted run records.
func (s *Store) Trend(pathID string, matrixID string, since, until time.Time) []RunRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []RunRecord{}
	for _, r := range s.data.Runs {
		if r.PathID != pathID || r.MatrixID != matrixID {
			continue
		}
		if !since.IsZero() && r.Timestamp.Before(since) {
			continue
		}
		if !until.IsZero() && r.Timestamp.After(until) {
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Timestamp.Before(out[j].Timestamp) })
	return out
}

func (s *Store) pruneAuxLocked(now time.Time) {
	if s.auxMaxAge > 0 {
		cutoff := now.Add(-s.auxMaxAge)
		keptPaths := s.data.Paths[:0]
		for _, rec := range s.data.Paths {
			if !rec.LastSeen.Before(cutoff) {
				keptPaths = append(keptPaths, rec)
			}
		}
		s.data.Paths = keptPaths
		keptRecs := s.data.Recommendations[:0]
		for _, rec := range s.data.Recommendations {
			if !rec.DecidedAt.Before(cutoff) {
				keptRecs = append(keptRecs, rec)
			}
		}
		s.data.Recommendations = keptRecs
		keptFeedback := s.data.Feedback[:0]
		for _, rec := range s.data.Feedback {
			if !rec.Timestamp.Before(cutoff) {
				keptFeedback = append(keptFeedback, rec)
			}
		}
		s.data.Feedback = keptFeedback
	}
	if s.recMaxN > 0 {
		if len(s.data.Recommendations) > s.recMaxN {
			s.data.Recommendations = append([]RecommendationRecord(nil), s.data.Recommendations[len(s.data.Recommendations)-s.recMaxN:]...)
		}
		if len(s.data.Feedback) > s.recMaxN {
			s.data.Feedback = append([]FeedbackRecord(nil), s.data.Feedback[len(s.data.Feedback)-s.recMaxN:]...)
		}
	}
}
