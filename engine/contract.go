// Package engine defines Phlogo's engine接入契约. Interfaces are deliberately
// small and capability-based. Adapters (future, outside Core) implement them;
// Core never imports any proxy engine package.
package engine

import (
	"context"
	"errors"
	"net"

	"github.com/takomitkm/Phlogo/domain"
)

// ErrCapabilityUnsupported is returned by adapters for capabilities they do not
// implement. It must not be faked with a success response.
var ErrCapabilityUnsupported = errors.New("engine: capability unsupported")

// Identity identifies an engine adapter implementation.
type Identity struct {
	Name    string
	Version string
}

// Capability describes one supported capability.
type Capability string

const (
	CapCatalog        Capability = "catalog"
	CapStreamDial     Capability = "stream_dial"
	CapPacketDial     Capability = "packet_dial"
	CapOptimization   Capability = "optimization"
	CapConfigRevision Capability = "config_revision"
)

// Engine is the minimal identity/capability surface every adapter exposes.
type Engine interface {
	Identity() Identity
	Capabilities() Capabilities
}

// Capabilities is the set of capabilities an engine reports.
type Capabilities map[Capability]bool

// Has reports whether a capability is present.
func (c Capabilities) Has(capability Capability) bool { return c[capability] }

// CatalogSource provides snapshots of the engine's node catalog.
type CatalogSource interface {
	Identity() Identity
	Capabilities() Capabilities
	Snapshot(ctx context.Context) (domain.CatalogSnapshot, error)
}

// StreamDialer establishes a TCP-like stream connection to a node. The returned
// net.Conn must be closed by the caller. A node's credentials never cross into
// this contract; the adapter owns credential handling internally.
type StreamDialer interface {
	DialStream(ctx context.Context, nodeID domain.NodeID) (net.Conn, error)
}

// NetworkStreamDialer optionally lets a measurement request a specific IP family
// (tcp4/tcp6) for the same node. Adapters that cannot select a family omit it.
type NetworkStreamDialer interface {
	DialStreamNetwork(ctx context.Context, nodeID domain.NodeID, network string) (net.Conn, error)
}

// PacketDialer establishes a UDP-like packet connection to a node.
type PacketDialer interface {
	DialPacket(ctx context.Context, nodeID domain.NodeID) (net.PacketConn, error)
}

// ConfigRevision reports the engine's configuration generation/revision.
type ConfigRevision interface {
	ConfigRevision(ctx context.Context) (string, error)
}

// OptimizationTarget is a generic target that Phlogo may optimize. Its meaning is
// defined by Phlogo, not by a specific engine's group type.
type OptimizationTarget = domain.OptimizationTarget

// TargetProvider lists generic optimization targets owned by the engine.
type TargetProvider interface {
	Targets(ctx context.Context) ([]domain.OptimizationTarget, error)
}

// OptimizationSink exposes current selection and accepts Phlogo decisions.
// An adapter that cannot set selection must not implement this interface.
type OptimizationSink interface {
	Current(ctx context.Context, targetID string) (domain.NodeID, error)
	Apply(ctx context.Context, decision SelectionDecision) error
}

// SelectionDecision is Phlogo's final decision for one target. It is bound to a
// catalog generation so stale decisions can be rejected by adapters.
type SelectionDecision struct {
	TargetID          string
	NodeID            domain.NodeID
	CatalogGeneration uint64
	Explanation       string
	DecidedAt         int64 // UnixNano
}
