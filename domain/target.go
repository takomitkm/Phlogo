package domain

import "time"

// OptimizationTarget is a PhlogoGnosis-owned, engine-independent target. It names a
// candidate set and a strategy; adapters map it to their own group semantics.
type OptimizationTarget struct {
	ID         string
	Candidates []NodeID
	Strategy   string
	Generation uint64
	UpdatedAt  time.Time
}

// Validate checks target invariants.
func (t OptimizationTarget) Validate() error {
	if t.ID == "" {
		return errTargetID
	}
	if t.Generation == 0 {
		return errTargetGeneration
	}
	if len(t.Candidates) == 0 {
		return errNoCandidates
	}
	seen := map[NodeID]bool{}
	for _, id := range t.Candidates {
		if _, err := ParseNodeID(string(id)); err != nil {
			return err
		}
		if seen[id] {
			return errDuplicateCandidate
		}
		seen[id] = true
	}
	return nil
}

var (
	errTargetID           = &domainError{"target id is required"}
	errTargetGeneration   = &domainError{"target generation is required"}
	errNoCandidates       = &domainError{"target has no candidates"}
	errDuplicateCandidate = &domainError{"target has duplicate candidates"}
)

type domainError struct{ msg string }

func (e *domainError) Error() string { return "domain: " + e.msg }
