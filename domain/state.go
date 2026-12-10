package domain

import "time"

// Health is a node health state used by measurement/scoring consumers.
type Health string

const (
	HealthUnknown   Health = "unknown"
	HealthHealthy   Health = "healthy"
	HealthDegraded  Health = "degraded"
	HealthUnhealthy Health = "unhealthy"
)

// NodeState is a persisted/observable health snapshot.
type NodeState struct {
	NodeID        NodeID
	Health        Health
	LastCheckedAt time.Time
	Failures      int
	LastError     string
}
