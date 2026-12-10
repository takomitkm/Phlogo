// Package engine defines PhlogoGnosis's engine接入契约. Interfaces are deliberately
// small and capability-based. Adapters (future, outside Core) implement them;
// Core never imports any proxy engine package.
package engine

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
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

	// Path-level capabilities. A host that omits one must return
	// ErrCapabilityUnsupported from the corresponding interface instead of
	// faking a successful result.
	CapPathCatalog       Capability = "path_catalog"
	CapPathStreamDial    Capability = "path_stream_dial"
	CapPathPacketDial    Capability = "path_packet_dial"
	CapPathProbe         Capability = "path_probe"
	CapPassiveTelemetry  Capability = "passive_telemetry"
	CapNetworkChange     Capability = "network_change"
	CapSelectionStatus   Capability = "selection_status"
	CapSelectionFeedback Capability = "selection_feedback"
	CapPathChangeFeed    Capability = "path_change_feed"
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

// OptimizationTarget is a generic target that PhlogoGnosis may optimize. Its meaning is
// defined by PhlogoGnosis, not by a specific engine's group type.
type OptimizationTarget = domain.OptimizationTarget

// TargetProvider lists generic optimization targets owned by the engine.
type TargetProvider interface {
	Targets(ctx context.Context) ([]domain.OptimizationTarget, error)
}

// OptimizationSink exposes current selection and accepts PhlogoGnosis decisions.
// An adapter that cannot set selection must not implement this interface.
type OptimizationSink interface {
	Current(ctx context.Context, targetID string) (domain.NodeID, error)
	Apply(ctx context.Context, decision SelectionDecision) error
}

// SelectionDecision is PhlogoGnosis's final decision for one target. It is bound to a
// catalog generation so stale decisions can be rejected by adapters.
type SelectionDecision struct {
	TargetID          string
	NodeID            domain.NodeID
	CatalogGeneration uint64
	Explanation       string
	DecidedAt         int64 // UnixNano
}

// PathSelectionDecision is PhlogoGnosis's recommendation for a path target.
type PathSelectionDecision struct {
	TargetID    string
	Workload    domain.Workload
	PathID      domain.PathID
	Revision    string
	Generation  uint64
	Ranked      []PathRank
	Excluded    map[domain.PathID][]string
	Explanation string
	DecidedAt   int64 // UnixNano
	ValidUntil  int64 // UnixNano; zero means no explicit expiry
}

// PathRank is one recommended path with a dispersion weight and the reasons it
// was ranked there. Weight is a rank-derived share for load dispersion, not a
// quality score.
type PathRank struct {
	PathID     domain.PathID
	Weight     float64
	Confidence float64
	RankKey    []string
	Reasons    []string
}

// PathCatalog provides the host's candidate paths. Paths must carry a valid
// structural fingerprint, generation and validation state.
type PathCatalog interface {
	Engine
	Paths(ctx context.Context) ([]domain.PathInstance, error)
}

// PathStreamDialer dials a target address through a specific candidate path.
// network is a Go network string ("tcp", "tcp4", "tcp6"); empty means "tcp".
// For a proxy path the adapter connects through the proxy; for a direct path it
// dials the address itself. Using a node-level dialer here would silently send
// every probe over the same network path and is therefore not allowed.
type PathStreamDialer interface {
	DialPathStream(ctx context.Context, pathID domain.PathID, network, address string) (net.Conn, error)
}

// PathPacketDialer dials a UDP target address through a specific candidate path.
type PathPacketDialer interface {
	DialPathPacket(ctx context.Context, pathID domain.PathID, network, address string) (net.PacketConn, error)
}

// PathProbeRequest asks a host for a native end-to-end probe.
type PathProbeRequest struct {
	PathID   domain.PathID
	Revision string
	Target   domain.TargetScope
	Timeout  time.Duration
}

// PathProbe is an optional host-native end-to-end probe. Observations must carry
// Source=host_probe and Scope=path_end_to_end/application.
type PathProbe interface {
	ProbePath(ctx context.Context, req PathProbeRequest) ([]domain.Observation, error)
}

// PassiveTelemetry streams host-observed business telemetry. Passive samples
// never replace active probes; they are context for explanations and constraints.
type PassiveTelemetry interface {
	PassiveSamples(ctx context.Context) (<-chan domain.PassiveSample, error)
}

// NetworkChangeSource streams host network environment changes.
type NetworkChangeSource interface {
	NetworkEvents(ctx context.Context) (<-chan domain.NetworkEvent, error)
}

// PathChangeSource streams host path catalog changes so Core can invalidate
// measurements and decisions without requiring a specific host state machine.
type PathChangeSource interface {
	PathChanges(ctx context.Context) (<-chan domain.PathChange, error)
}

// SelectionStatus is the host's actual selection state for one target.
type SelectionStatus struct {
	TargetID   string
	PathID     domain.PathID
	Generation uint64
	AppliedAt  time.Time
}

// SelectionStatusSource reports the host's current selection.
type SelectionStatusSource interface {
	SelectionStatus(ctx context.Context, targetID string) (SelectionStatus, error)
}

// SelectionFeedback reports the outcome of an apply/switch attempt back to Core.
type SelectionFeedback struct {
	TargetID   string
	PathID     domain.PathID
	Applied    bool
	Error      string
	Generation uint64
	ReportedAt time.Time
}

// SelectionFeedbackSink accepts host feedback about actual selections and
// switch failures.
type SelectionFeedbackSink interface {
	ReportSelection(ctx context.Context, feedback SelectionFeedback) error
}
