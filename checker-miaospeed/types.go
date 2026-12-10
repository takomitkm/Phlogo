// Package miaospeed is the optional MiaoSpeed WebSocket adapter.
// Go port of `crates/checker-miaospeed` (protocol golden, result mapping, health).
package miaospeed

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// ErrorKind identifies the checker failure class.
type ErrorKind string

const (
	ErrConnect  ErrorKind = "connect"
	ErrWS       ErrorKind = "ws"
	ErrAuth     ErrorKind = "auth"
	ErrProtocol ErrorKind = "protocol"
)

// CheckerError is a typed adapter error.
type CheckerError struct {
	Kind    ErrorKind
	Message string
}

func (e *CheckerError) Error() string {
	switch e.Kind {
	case ErrConnect:
		return "connect failed: " + e.Message
	case ErrWS:
		return "websocket: " + e.Message
	case ErrAuth:
		return "auth rejected: " + e.Message
	case ErrProtocol:
		return "protocol violation: " + e.Message
	default:
		return e.Message
	}
}

// CheckJobID is the adapter task handle returned by Submit.
type CheckJobID struct{ ID string }

// SubmitRequest is one submitted task.
type SubmitRequest struct {
	RunID      uuid.UUID
	CheckerTag string
	Vendor     string
	Presets    []string
	Nodes      []VendorNode
}

// VendorNode is a vendor node plus the internal node id it maps back to.
type VendorNode struct {
	InternalNodeID uuid.UUID
	VendorID       string
	Payload        any
}

// CheckResult is the Gnosis-side check result (not MiaoSpeed-native).
type CheckResult struct {
	InternalNodeID uuid.UUID
	Initial        InitialResult
	Deep           *DeepResult
}

// InitialResult is the initial latency result (-1 = dead).
type InitialResult struct{ LatencyMs int32 }

// DeepResult is the deep-check result.
type DeepResult struct {
	AvgLatencyMs int32
	JitterMs     int32
	SpeedKbps    int32
	Region       *string
	Streaming    any
	Metadata     any
}

// CheckerStatus reports endpoint health.
type CheckerStatus struct{ Online bool }

// Checker is the object-safe adapter interface (same shape as the Rust trait).
type Checker interface {
	Submit(ctx context.Context, job SubmitRequest) (CheckJobID, error)
	Collect(ctx context.Context, jobID CheckJobID) ([]CheckResult, error)
	Status(ctx context.Context) (CheckerStatus, error)
}

func checkerError(kind ErrorKind, format string, args ...any) *CheckerError {
	return &CheckerError{Kind: kind, Message: fmt.Sprintf(format, args...)}
}
