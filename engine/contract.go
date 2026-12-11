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

	// Capability bits for the embedded observation features. A host that omits a
	// capability must return ErrCapabilityUnsupported from the corresponding
	// interface; Core never substitutes a guessed value.
	CapQUICProbe  Capability = "quic_probe"
	CapMultiHop   Capability = "multi_hop"
	CapPowerState Capability = "power_state"
	CapPMTU       Capability = "pmtu"
	// CapICMP is reserved for the privileged ICMP part. The embedded build does
	// not implement raw sockets; a host may declare this only if it provides its
	// own host-side ICMP probing.
	CapICMP Capability = "icmp"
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

// QUICProbeRequest asks the host for one QUIC handshake through a specific path.
// Core supplies only non-sensitive metadata; the host owns the QUIC stack,
// credentials and connection lifecycle. Core never imports a QUIC library.
type QUICProbeRequest struct {
	PathID     domain.PathID
	Network    string // "udp", "udp4" or "udp6"
	Address    string // host:port
	ServerName string // TLS SNI; may be empty for an IP target
	Timeout    time.Duration
}

// QUICFailureKind classifies a failed handshake attempt so Core can map it to a
// state with an explicit reason instead of guessing.
type QUICFailureKind string

const (
	QUICFailureBlocked     QUICFailureKind = "blocked"
	QUICFailureTimeout     QUICFailureKind = "timeout"
	QUICFailureCertificate QUICFailureKind = "certificate"
	QUICFailureVersion     QUICFailureKind = "version"
	QUICFailureOther       QUICFailureKind = "other"
)

// QUICProbeError is the typed error a host returns for a failed handshake.
type QUICProbeError struct {
	Kind QUICFailureKind
	Err  error
}

func (e *QUICProbeError) Error() string {
	if e == nil {
		return "engine: quic probe failed"
	}
	if e.Err == nil {
		return "engine: quic probe " + string(e.Kind)
	}
	return "engine: quic probe " + string(e.Kind) + ": " + e.Err.Error()
}

func (e *QUICProbeError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// QUICHandshakeResult is the handshake metadata a host reports on success.
type QUICHandshakeResult struct {
	Completed         bool
	HandshakeDuration time.Duration
	ZeroRTT           bool
	Version           string
	RetryReceived     bool
	// WireBytes is the host-reported number of bytes sent/received for the
	// handshake. Zero means the host does not report it; the caller then keeps the
	// conservative reservation.
	WireBytes int64
}

// PathQUICDialer is the host-injected QUIC handshake capability. A host that
// does not implement it causes QUIC metrics to be reported as unsupported.
type PathQUICDialer interface {
	DialPathQUIC(ctx context.Context, req QUICProbeRequest) (QUICHandshakeResult, error)
}

// PMTUProbeRequest asks the host to send one RFC 8899-style UDP payload probe
// through a path. The host owns the socket and the "don't fragment" flag; Core
// only decides payload sizes and interprets the feedback.
type PMTUProbeRequest struct {
	PathID       domain.PathID
	Network      string // udp, udp4, udp6
	Address      string // host:port
	PayloadBytes int
	Timeout      time.Duration
}

// PMTUProbeResult is one probe outcome.
type PMTUProbeResult struct {
	// Delivered means the probe reached the peer (an application acknowledgement
	// or echo was observed).
	Delivered bool
	// TooBig means the host received ICMP Fragmentation Needed / Packet Too Big.
	TooBig bool
	// NextHopMTU is the MTU reported by ICMP when non-zero.
	NextHopMTU int
	// TimedOut means no acknowledgement arrived before the deadline.
	TimedOut bool
}

// PMTUProber is the host-injected datagram probe capability used by the RFC 8899
// search. A host that omits it causes PMTU metrics to be unsupported.
type PMTUProber interface {
	ProbePMTU(ctx context.Context, req PMTUProbeRequest) (PMTUProbeResult, error)
}

// PowerRadio is the host-reported radio/network type. Empty is invalid; use
// PowerRadioUnknown when the host cannot tell.
type PowerRadio string

const (
	PowerRadioUnknown  PowerRadio = "unknown"
	PowerRadioWifi     PowerRadio = "wifi"
	PowerRadioCellular PowerRadio = "cellular"
	PowerRadioEthernet PowerRadio = "ethernet"
	PowerRadioNone     PowerRadio = "none"
)

// Valid reports whether r is a known radio value.
func (r PowerRadio) Valid() bool {
	switch r {
	case PowerRadioUnknown, PowerRadioWifi, PowerRadioCellular, PowerRadioEthernet, PowerRadioNone:
		return true
	}
	return false
}

// PowerState is a host-reported power/radio snapshot. Pointer fields distinguish
// "unknown" from a real zero/false value; Core never treats an absent field as a
// healthy value.
type PowerState struct {
	BatteryPercent *int
	Charging       *bool
	LowPowerMode   *bool
	Radio          PowerRadio
	Metered        *bool
	ReportedAt     time.Time
}

// Validate checks the value ranges and required timestamp.
func (p PowerState) Validate() error {
	if p.BatteryPercent != nil {
		if *p.BatteryPercent < 0 || *p.BatteryPercent > 100 {
			return errors.New("engine: battery percent must be within [0,100]")
		}
	}
	if !p.Radio.Valid() {
		return errors.New("engine: power radio state is invalid")
	}
	if p.ReportedAt.IsZero() {
		return errors.New("engine: power state timestamp is required")
	}
	return nil
}

// PowerStateSource is the host-reported power/radio channel. Core never reads a
// platform battery API itself.
type PowerStateSource interface {
	PowerState(ctx context.Context) (PowerState, error)
}
