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
	Description string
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
	Endpoint    string
	Params      map[string]any
	DialStream  func(context.Context) (netConn, error)
	DialPacket  func(context.Context) (packetConn, error)
	DialNetwork func(context.Context, string) (netConn, error)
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

// MatrixResult is one Matrix result tied to a Macro execution.
type MatrixResult struct {
	MatrixID  string
	NodeID    string
	Value     any
	Err       string
	MacroID   string
	Timestamp int64
}
