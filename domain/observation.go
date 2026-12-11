package domain

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Workload is a business traffic class used to choose a decision policy. The
// built-in values are defaults, not a closed set: callers may register custom
// policies in the selection package for additional workloads.
type Workload string

const (
	WorkloadOnlineGame Workload = "online_game"
	WorkloadGameUDP    Workload = "game_udp"
	WorkloadVoice      Workload = "voice"
	WorkloadVoiceVideo Workload = "voice_video"
	WorkloadVideo      Workload = "video"
	WorkloadStreaming  Workload = "streaming"
	WorkloadDownload   Workload = "download"
	WorkloadWeb        Workload = "web"
	WorkloadGeneralVPN Workload = "general_vpn"
)

// KnownWorkloads lists the built-in workloads.
func KnownWorkloads() []Workload {
	return []Workload{
		WorkloadOnlineGame, WorkloadGameUDP, WorkloadVoice, WorkloadVoiceVideo,
		WorkloadVideo, WorkloadStreaming, WorkloadDownload, WorkloadWeb, WorkloadGeneralVPN,
	}
}

// Valid reports whether w is one of the built-in workloads.
func (w Workload) Valid() bool {
	switch w {
	case WorkloadOnlineGame, WorkloadGameUDP, WorkloadVoice, WorkloadVoiceVideo,
		WorkloadVideo, WorkloadStreaming, WorkloadDownload, WorkloadWeb, WorkloadGeneralVPN:
		return true
	}
	return false
}

// ParseWorkload validates a workload name. Unknown names are rejected here; use
// a custom policy registration to support additional workloads.
func ParseWorkload(s string) (Workload, error) {
	w := Workload(strings.ToLower(strings.TrimSpace(s)))
	if !w.Valid() {
		return "", fmt.Errorf("domain: unknown workload %q", s)
	}
	return w, nil
}

// MetricState is the four-state (plus measured) result of one metric. Zero is a
// legitimate measured value and must never be used to mean "unknown".
type MetricState string

const (
	// MetricMeasured is a successful measurement with a non-zero value.
	MetricMeasured MetricState = "measured"
	// MetricZero is a successful measurement whose value is exactly zero.
	MetricZero MetricState = "zero"
	// MetricUnknown means the metric was not measured (yet).
	MetricUnknown MetricState = "unknown"
	// MetricFailed means a measurement was attempted and failed.
	MetricFailed MetricState = "failed"
	// MetricUnsupported means the source cannot provide this metric.
	MetricUnsupported MetricState = "unsupported"
)

// Valid reports whether s is a known metric state.
func (s MetricState) Valid() bool {
	switch s {
	case MetricMeasured, MetricZero, MetricUnknown, MetricFailed, MetricUnsupported:
		return true
	}
	return false
}

// HasValue reports whether the state carries a numeric value.
func (s MetricState) HasValue() bool { return s == MetricMeasured || s == MetricZero }

// MeasurementScope records what a measurement actually covers. A node-level
// latency must never be reported as end-to-end path latency.
type MeasurementScope string

const (
	ScopeNodeConnectivity MeasurementScope = "node_connectivity"
	ScopeNodeEntry        MeasurementScope = "node_entry"
	ScopeNodeExit         MeasurementScope = "node_exit"
	ScopePathEndToEnd     MeasurementScope = "path_end_to_end"
	ScopeApplication      MeasurementScope = "application"
)

// Valid reports whether s is a known scope.
func (s MeasurementScope) Valid() bool {
	switch s {
	case ScopeNodeConnectivity, ScopeNodeEntry, ScopeNodeExit, ScopePathEndToEnd, ScopeApplication:
		return true
	}
	return false
}

// MeasurementSource identifies where a measurement came from. Passive telemetry
// must never be mixed with active probe samples.
type MeasurementSource string

const (
	SourceActiveProbe      MeasurementSource = "active_probe"
	SourceHostProbe        MeasurementSource = "host_probe"
	SourcePassiveTelemetry MeasurementSource = "passive_telemetry"
	SourceRemoteObserver   MeasurementSource = "remote_observer"
)

// Valid reports whether s is a known source.
func (s MeasurementSource) Valid() bool {
	switch s {
	case SourceActiveProbe, SourceHostProbe, SourcePassiveTelemetry, SourceRemoteObserver:
		return true
	}
	return false
}

// HopLevel distinguishes per-hop samples from chain-level samples. An empty
// value is the legacy single-hop/unspecified form and remains valid.
type HopLevel string

const (
	HopLevelPerHop HopLevel = "per_hop"
	HopLevelChain  HopLevel = "chain"
)

// Valid reports whether l is a known hop level.
func (l HopLevel) Valid() bool { return l == HopLevelPerHop || l == HopLevelChain }

// Provenance is the mandatory context of one observation. LocalAddress and
// RemoteAddress are optional and must be redacted before user-facing output.
type Provenance struct {
	PathID           PathID
	PathRevision     string
	MeasurementType  string
	Target           TargetScope
	Protocol         string
	ProbeMethod      string
	Source           MeasurementSource
	Observer         string
	NetworkInterface string
	LocalAddress     string
	RemoteAddress    string
	Scope            MeasurementScope
	// Multi-hop fields. HopLevel empty keeps the legacy behavior. Per-hop samples
	// must name the chain, hop index, hop identity and hop role; chain-level
	// samples must not carry a hop identity.
	ChainID     string
	HopLevel    HopLevel
	HopIndex    int
	HopIdentity string
	HopRole     HopRole
}

// Validate checks provenance invariants. End-to-end and application samples must
// name the path they were measured on.
func (p Provenance) Validate() error {
	if !p.Source.Valid() {
		return fmt.Errorf("domain: invalid measurement source %q", p.Source)
	}
	if !p.Scope.Valid() {
		return fmt.Errorf("domain: invalid measurement scope %q", p.Scope)
	}
	if strings.TrimSpace(p.Observer) == "" {
		return errors.New("domain: observer is required")
	}
	if p.PathID != "" {
		if _, err := ParsePathID(string(p.PathID)); err != nil {
			return err
		}
	}
	if (p.Scope == ScopePathEndToEnd || p.Scope == ScopeApplication) && p.PathID == "" {
		return errors.New("domain: end-to-end samples require a path id")
	}
	switch p.HopLevel {
	case "":
		// Legacy or unspecified: no hop-specific invariants.
	case HopLevelPerHop:
		if strings.TrimSpace(p.ChainID) == "" {
			return errors.New("domain: per-hop provenance requires a chain id")
		}
		if p.HopIndex < 0 {
			return errors.New("domain: per-hop provenance requires a non-negative hop index")
		}
		if strings.TrimSpace(p.HopIdentity) == "" {
			return errors.New("domain: per-hop provenance requires a hop identity")
		}
		if !p.HopRole.Valid() {
			return fmt.Errorf("domain: invalid hop role %q", p.HopRole)
		}
	case HopLevelChain:
		if strings.TrimSpace(p.ChainID) == "" {
			return errors.New("domain: chain-level provenance requires a chain id")
		}
		if p.HopIndex != -1 {
			return errors.New("domain: chain-level provenance must use hop index -1")
		}
		if p.HopIdentity != "" {
			return errors.New("domain: chain-level provenance must not carry a hop identity")
		}
	default:
		return fmt.Errorf("domain: invalid hop level %q", p.HopLevel)
	}
	return nil
}

// Observation is one measured (or unmeasured) metric sample.
type Observation struct {
	Metric     string
	State      MetricState
	Value      *float64
	Unit       string
	Timestamp  time.Time
	Confidence float64
	ValidUntil time.Time
	Stale      bool
	Reasons    []string
	Provenance Provenance
}

// Validate checks the state/value invariant and provenance.
func (o Observation) Validate() error {
	if strings.TrimSpace(o.Metric) == "" {
		return errors.New("domain: observation metric is required")
	}
	if !o.State.Valid() {
		return fmt.Errorf("domain: invalid metric state %q", o.State)
	}
	if o.State.HasValue() != (o.Value != nil) {
		return fmt.Errorf("domain: metric state %q and value presence disagree", o.State)
	}
	if o.State == MetricZero && o.Value != nil && *o.Value != 0 {
		return errors.New("domain: zero state requires a zero value")
	}
	if o.Confidence < 0 || o.Confidence > 1 {
		return errors.New("domain: confidence must be within [0,1]")
	}
	if o.Timestamp.IsZero() {
		return errors.New("domain: observation timestamp is required")
	}
	return o.Provenance.Validate()
}

// IsFresh reports whether the observation is usable at now given a maximum age.
// A zero maxAge disables the age check; ValidUntil always applies when set.
func (o Observation) IsFresh(now time.Time, maxAge time.Duration) bool {
	if o.Stale {
		return false
	}
	if !o.ValidUntil.IsZero() && !now.Before(o.ValidUntil) {
		return false
	}
	if maxAge > 0 && now.Sub(o.Timestamp) > maxAge {
		return false
	}
	return true
}

// NewMeasuredObservation builds a measured observation. A value of exactly zero
// is recorded as MetricZero, never as "unknown".
func NewMeasuredObservation(metric string, value float64, unit string, at time.Time, prov Provenance) Observation {
	state := MetricMeasured
	if value == 0 {
		state = MetricZero
	}
	v := value
	return Observation{Metric: metric, State: state, Value: &v, Unit: unit, Timestamp: at, Confidence: 1, Provenance: prov}
}

// NewUnknownObservation builds an observation for a metric that was not measured.
func NewUnknownObservation(metric string, at time.Time, prov Provenance, reasons ...string) Observation {
	return Observation{Metric: metric, State: MetricUnknown, Timestamp: at, Provenance: prov, Reasons: reasons}
}

// NewFailedObservation builds an observation for a failed measurement attempt.
func NewFailedObservation(metric string, at time.Time, prov Provenance, reasons ...string) Observation {
	return Observation{Metric: metric, State: MetricFailed, Timestamp: at, Provenance: prov, Reasons: reasons}
}

// NewUnsupportedObservation builds an observation for a metric the source cannot
// provide.
func NewUnsupportedObservation(metric string, at time.Time, prov Provenance, reasons ...string) Observation {
	return Observation{Metric: metric, State: MetricUnsupported, Timestamp: at, Provenance: prov, Reasons: reasons}
}

// PassiveSample is one host-provided passive telemetry sample. DemandActive is
// required context: without real business demand, low throughput must not be
// treated as a bad path.
type PassiveSample struct {
	PathID            PathID
	Timestamp         time.Time
	Source            string
	DownloadBPS       float64
	UploadBPS         float64
	AppRTTMs          float64
	TCPRetransmits    uint64
	QUICLossRate      float64
	ConnectionFailure int
	DemandActive      bool
	Congestion        string
}

// Validate checks passive sample invariants.
func (p PassiveSample) Validate() error {
	if p.PathID == "" {
		return errors.New("domain: passive sample path id is required")
	}
	if _, err := ParsePathID(string(p.PathID)); err != nil {
		return err
	}
	if p.Timestamp.IsZero() {
		return errors.New("domain: passive sample timestamp is required")
	}
	if p.Source == "" {
		return errors.New("domain: passive sample source is required")
	}
	if p.DownloadBPS < 0 || p.UploadBPS < 0 || p.AppRTTMs < 0 || p.QUICLossRate < 0 {
		return errors.New("domain: passive sample values must be non-negative")
	}
	if p.QUICLossRate > 1 {
		return errors.New("domain: QUIC loss rate must be within [0,1]")
	}
	return nil
}

// NetworkEventType describes a host network environment change.
type NetworkEventType string

const (
	NetworkInterfaceChanged NetworkEventType = "interface_changed"
	NetworkRouteChanged     NetworkEventType = "route_changed"
	NetworkOnline           NetworkEventType = "online"
	NetworkOffline          NetworkEventType = "offline"
)

// NetworkEvent is one host network change notification.
type NetworkEvent struct {
	Type   NetworkEventType
	Detail string
	At     time.Time
}

// PathChangeType describes a host-side path catalog change.
type PathChangeType string

const (
	PathAdded   PathChangeType = "added"
	PathUpdated PathChangeType = "updated"
	PathRemoved PathChangeType = "removed"
)

// PathChange is one host-side path lifecycle notification.
type PathChange struct {
	Type PathChangeType
	Path PathInstance
	At   time.Time
}
