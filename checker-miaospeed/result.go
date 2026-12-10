// Result normalization + mapping (p3-03) and per-tag health rules.
package miaospeed

import (
	"time"

	"github.com/google/uuid"
)

// NormalizedCheckResult is a normalized result with run/tag/time context.
type NormalizedCheckResult struct {
	NodeID     uuid.UUID
	CheckerTag string
	RunID      uuid.UUID
	CheckedAt  time.Time
	Initial    InitialResult
	Deep       *DeepResult
	Region     *string
}

// NormalizeContext carries the normalization context.
type NormalizeContext struct {
	RunID      uuid.UUID
	CheckerTag string
	Now        time.Time
}

// Normalize maps CheckResults to NormalizedCheckResults (stamps context, filters empty region).
func Normalize(raw []CheckResult, ctx NormalizeContext) []NormalizedCheckResult {
	out := make([]NormalizedCheckResult, 0, len(raw))
	for _, r := range raw {
		var deep *DeepResult
		if r.Deep != nil {
			d := *r.Deep
			deep = &d
		}
		var region *string
		if deep != nil && deep.Region != nil && *deep.Region != "" {
			region = deep.Region
		}
		out = append(out, NormalizedCheckResult{
			NodeID:     r.InternalNodeID,
			CheckerTag: ctx.CheckerTag,
			RunID:      ctx.RunID,
			CheckedAt:  ctx.Now,
			Initial:    r.Initial,
			Deep:       deep,
			Region:     region,
		})
	}
	return out
}

// Reconcile dedups by node id (first wins) and returns submitted-but-unreported ids.
func Reconcile(submitted []uuid.UUID, results []NormalizedCheckResult) ([]NormalizedCheckResult, []uuid.UUID) {
	seen := map[uuid.UUID]bool{}
	dedup := make([]NormalizedCheckResult, 0, len(results))
	for _, r := range results {
		if seen[r.NodeID] {
			continue
		}
		seen[r.NodeID] = true
		dedup = append(dedup, r)
	}
	unreported := make([]uuid.UUID, 0)
	for _, id := range submitted {
		if !seen[id] {
			unreported = append(unreported, id)
		}
	}
	return dedup, unreported
}

// NodeHealth is the per-tag health state.
type NodeHealth string

const (
	HealthUnknown NodeHealth = "unknown"
	HealthAlive   NodeHealth = "alive"
	HealthDead    NodeHealth = "dead"
)

// PerTagHealth is a per-tag health snapshot.
type PerTagHealth struct {
	NodeID        uuid.UUID
	CheckerTag    string
	Health        NodeHealth
	LastCheckedAt time.Time
}

// HealthFromResult maps a result to per-tag health (-1 latency = dead).
func HealthFromResult(r NormalizedCheckResult) NodeHealth {
	if r.Initial.LatencyMs == -1 {
		return HealthDead
	}
	return HealthAlive
}

// SnapshotFromResult builds a per-tag snapshot.
func SnapshotFromResult(r NormalizedCheckResult) PerTagHealth {
	return PerTagHealth{
		NodeID:        r.NodeID,
		CheckerTag:    r.CheckerTag,
		Health:        HealthFromResult(r),
		LastCheckedAt: r.CheckedAt,
	}
}

// ShouldOverwrite implements the late-result rule (strictly newer wins).
func ShouldOverwrite(existing *PerTagHealth, incoming NormalizedCheckResult) bool {
	if existing == nil {
		return true
	}
	return incoming.CheckedAt.After(existing.LastCheckedAt)
}

// CrossTagAlive reports alive iff ANY tag reported alive within the window.
func CrossTagAlive(snapshots []PerTagHealth, windowMinutes int64, now time.Time) bool {
	cutoff := now.Add(-time.Duration(windowMinutes) * time.Minute)
	for _, s := range snapshots {
		if !s.LastCheckedAt.Before(cutoff) && s.Health == HealthAlive {
			return true
		}
	}
	return false
}
