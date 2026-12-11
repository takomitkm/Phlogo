// Package quicprobe consumes a host-injected QUIC handshake capability. It never
// imports a QUIC library and never opens a QUIC socket itself: the host owns the
// QUIC stack, credentials and connection lifecycle.
package quicprobe

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/engine"
	"github.com/takomitkm/PhlogoGnosis/measurement"
)

// Macro implements the quic_probe macro.
type Macro struct{}

// ID returns the macro id.
func (Macro) ID() string { return "quic_probe" }

// Execute runs one handshake through the host dialer and maps the result to the
// four-state contract. A missing host capability is Unsupported; a typed host
// failure is Failed; incomplete metadata without an error is Failed, never a fake
// success.
func (Macro) Execute(ctx context.Context, in measurement.MacroInput) (measurement.MacroOutput, error) {
	out := measurement.MacroOutput{Values: map[string]any{}, Errors: map[string]string{}}
	target, _ := in.Params["quic_target"].(string)
	if target == "" {
		target = in.Endpoint
	}
	if strings.TrimSpace(target) == "" {
		return out, errors.New("quicprobe: quic_target is required")
	}
	host, _, err := net.SplitHostPort(target)
	if err != nil {
		return out, fmt.Errorf("quicprobe: invalid target %q: %w", target, err)
	}
	if in.Guard != nil {
		if _, err := in.Guard.Resolve(ctx, host); err != nil {
			out.Errors["quic.guard"] = err.Error()
			return out, nil
		}
	}
	if in.DialQUIC == nil {
		return out, fmt.Errorf("%w: host does not provide PathQUICDialer", measurement.ErrMetricUnsupported)
	}
	timeout := time.Duration(intFrom(in.Params, "quic_timeout_ms", 3000)) * time.Millisecond
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	network := "udp"
	if family, _ := in.Params["quic_network"].(string); family == "udp4" || family == "udp6" {
		network = family
	}
	serverName, _ := in.Params["quic_server_name"].(string)
	estimate := int64(intFrom(in.Params, "quic_probe_bytes", 8192))
	if in.Budget != nil {
		if err := in.Budget.Acquire(in.PathID, estimate); err != nil {
			out.Errors["quic.budget"] = err.Error()
			return out, nil
		}
	}
	result, err := in.DialQUIC(ctx, engine.QUICProbeRequest{
		PathID:     domain.PathID(in.PathID),
		Network:    network,
		Address:    target,
		ServerName: serverName,
		Timeout:    timeout,
	})
	if in.Budget != nil {
		actual := result.WireBytes
		if actual <= 0 {
			actual = 0
		}
		if unused := estimate - actual; unused > 0 {
			in.Budget.Release(in.PathID, unused)
		}
	}
	if err != nil {
		if errors.Is(err, engine.ErrCapabilityUnsupported) {
			return out, fmt.Errorf("%w: %v", measurement.ErrMetricUnsupported, err)
		}
		var probeErr *engine.QUICProbeError
		if errors.As(err, &probeErr) && probeErr.Kind != "" {
			out.Values["quic.failure_kind"] = string(probeErr.Kind)
		} else {
			out.Values["quic.failure_kind"] = string(engine.QUICFailureOther)
		}
		out.Errors["quic"] = err.Error()
		return out, nil
	}
	if !result.Completed {
		out.Values["quic.failure_kind"] = string(engine.QUICFailureOther)
		out.Errors["quic"] = "host reported an incomplete handshake without an error"
		return out, nil
	}
	out.Values["quic.handshake_ok"] = true
	out.Values["quic.handshake_ms"] = float64(result.HandshakeDuration.Microseconds()) / 1000.0
	out.Values["quic.zero_rtt"] = result.ZeroRTT
	out.Values["quic.retry"] = result.RetryReceived
	if result.Version != "" {
		out.Values["quic.version"] = result.Version
	}
	return out, nil
}

func intFrom(m map[string]any, key string, def int) int {
	if v, ok := m[key].(int); ok {
		return v
	}
	if v, ok := m[key].(float64); ok {
		return int(v)
	}
	return def
}
