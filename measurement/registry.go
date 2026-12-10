// Package measurement defines Matrix/Macro registration and result types.
// A Matrix is a metric definition; a Macro is a reusable execution unit that can
// feed multiple Matrices.
package measurement

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"sync"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/engine"
	"github.com/takomitkm/PhlogoGnosis/security"
)

// ValueKind describes a matrix output type.
type ValueKind string

const (
	ValueKindFloat  ValueKind = "float"
	ValueKindBytes  ValueKind = "bytes"
	ValueKindBool   ValueKind = "bool"
	ValueKindString ValueKind = "string"
	ValueKindSeries ValueKind = "series"
)

// Matrix is the definition of one metric.
type Matrix struct {
	ID      string
	Version string
	Unit    string
	Kind    ValueKind
	Min     *float64
	Max     *float64
	MacroID string
	// OutputKey names the macro output field that fills this matrix. When empty,
	// the matrix ID is used as the key.
	OutputKey   string
	NeedsStream bool
	NeedsPacket bool
	// RequiredCapability, when set, is matched against the request's
	// capabilities map. A missing capability yields an Unsupported result
	// instead of a fake success.
	RequiredCapability string
	Description        string
}

// Validate checks the matrix definition.
func (m Matrix) Validate() error {
	if m.ID == "" || m.Version == "" || m.MacroID == "" {
		return errors.New("measurement: matrix id/version/macro are required")
	}
	switch m.Kind {
	case ValueKindFloat, ValueKindBytes, ValueKindBool, ValueKindString, ValueKindSeries:
	default:
		return fmt.Errorf("measurement: invalid value kind %q", m.Kind)
	}
	if m.Min != nil && m.Max != nil && *m.Min > *m.Max {
		return errors.New("measurement: min greater than max")
	}
	return nil
}

// MacroOutput is the result of one Macro execution. Values are metric names to
// typed values; errors are isolated per field.
type MacroOutput struct {
	Values map[string]any
	Errors map[string]string
	// States optionally overrides the derived metric state per output key.
	States map[string]domain.MetricState
	// Confidence optionally overrides the per-key confidence.
	Confidence map[string]float64
}

// MacroExecutor executes one measurement macro against a node. Implementations
// live in Core (e.g. HTTP latency, speed, STUN); none import a proxy engine.
type MacroExecutor interface {
	ID() string
	Execute(ctx context.Context, in MacroInput) (MacroOutput, error)
}

// MacroInput carries only non-sensitive node metadata plus connection factories.
// Credentials never appear here: the dialer is provided by the adapter.
type MacroInput struct {
	NodeID      string
	PathID      string
	Endpoint    string
	Params      map[string]any
	DialStream  func(context.Context) (netConn, error)
	DialPacket  func(context.Context) (packetConn, error)
	DialNetwork func(context.Context, string) (netConn, error)
	// DialStreamAddr dials a target address through this path. For proxy paths
	// the host connects through the proxy; for direct paths it dials directly.
	DialStreamAddr func(context.Context, string, string) (netConn, error)
	// DialPacketAddr dials a UDP target address through this path.
	DialPacketAddr func(context.Context, string, string) (packetConn, error)
	// DialQUIC performs one QUIC handshake through this path via the host's
	// injected QUIC stack. A nil value means the capability is unavailable and a
	// QUIC macro must report Unsupported, never a fake success.
	DialQUIC func(context.Context, engine.QUICProbeRequest) (engine.QUICHandshakeResult, error)
	// DialPMTU performs one RFC 8899-style UDP payload probe through this path.
	DialPMTU func(context.Context, engine.PMTUProbeRequest) (engine.PMTUProbeResult, error)
	// Guard validates probe targets. A nil guard means the caller owns target
	// policy validation (the scheduler and adapters always supply one).
	Guard *security.Guard
	// Budget limits probe traffic. A nil budget means no byte budget is
	// enforced by the macro.
	Budget *Budget
	// Provenance carries path/target context filled in by the executor.
	Provenance domain.Provenance
}

type netConn = net.Conn
type packetConn = net.PacketConn

// Registry holds Matrix and Macro definitions.
type Registry struct {
	mu       sync.RWMutex
	macros   map[string]MacroExecutor
	matrices map[string]Matrix
}

// NewRegistry creates an empty registry.
func NewRegistry() *Registry {
	return &Registry{macros: map[string]MacroExecutor{}, matrices: map[string]Matrix{}}
}

// RegisterMacro registers a macro executor.
func (r *Registry) RegisterMacro(m MacroExecutor) error {
	if m == nil || m.ID() == "" {
		return errors.New("measurement: macro id is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.macros[m.ID()]; exists {
		return fmt.Errorf("measurement: macro %s already registered", m.ID())
	}
	r.macros[m.ID()] = m
	return nil
}

// RegisterMatrix registers a matrix definition.
func (r *Registry) RegisterMatrix(m Matrix) error {
	if err := m.Validate(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.matrices[m.ID]; exists {
		return fmt.Errorf("measurement: matrix %s already registered", m.ID)
	}
	if _, ok := r.macros[m.MacroID]; !ok {
		return fmt.Errorf("measurement: macro %s not registered", m.MacroID)
	}
	r.matrices[m.ID] = m
	return nil
}

// Macro returns a registered macro.
func (r *Registry) Macro(id string) (MacroExecutor, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.macros[id]
	return m, ok
}

// Matrix returns a registered matrix.
func (r *Registry) Matrix(id string) (Matrix, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	m, ok := r.matrices[id]
	return m, ok
}

// Matrices returns all registered matrix IDs in deterministic order.
func (r *Registry) Matrices() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.matrices))
	for id := range r.matrices {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// MatrixResult is one Matrix result tied to a Macro execution. State is the
// authoritative four-state (plus measured) result; Value is only non-nil when the
// state carries a value. Zero is never used to mean unknown.
type MatrixResult struct {
	MatrixID   string
	NodeID     string
	PathID     string
	Value      any
	Err        string
	MacroID    string
	Timestamp  int64
	State      domain.MetricState
	Unit       string
	Confidence float64
	ValidUntil time.Time
	Reasons    []string
	Provenance domain.Provenance
}

// ErrMetricUnsupported marks a metric the current source cannot provide.
var ErrMetricUnsupported = errors.New("measurement: metric unsupported")
