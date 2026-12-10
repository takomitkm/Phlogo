package quicprobe

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/engine"
	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/security"
)

func testGuard(t *testing.T) *security.Guard {
	t.Helper()
	g, err := security.NewGuard(security.DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func run(t *testing.T, dial func(context.Context, engine.QUICProbeRequest) (engine.QUICHandshakeResult, error)) measurement.MacroOutput {
	t.Helper()
	out, err := Macro{}.Execute(context.Background(), measurement.MacroInput{
		PathID:   "00000000-0000-0000-0000-000000000001",
		Params:   map[string]any{"quic_target": "8.8.8.8:443"},
		Guard:    testGuard(t),
		DialQUIC: dial,
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestQUICHandshakeSuccess(t *testing.T) {
	var got engine.QUICProbeRequest
	out := run(t, func(_ context.Context, req engine.QUICProbeRequest) (engine.QUICHandshakeResult, error) {
		got = req
		return engine.QUICHandshakeResult{
			Completed: true, HandshakeDuration: 12 * time.Millisecond,
			ZeroRTT: true, Version: "v1", RetryReceived: false, WireBytes: 4096,
		}, nil
	})
	if out.Values["quic.handshake_ok"] != true {
		t.Fatalf("handshake not measured: %#v", out)
	}
	if out.Values["quic.handshake_ms"] != 12.0 {
		t.Fatalf("handshake ms = %v", out.Values["quic.handshake_ms"])
	}
	if out.Values["quic.zero_rtt"] != true || out.Values["quic.version"] != "v1" || out.Values["quic.retry"] != false {
		t.Fatalf("metadata = %#v", out.Values)
	}
	if got.PathID == "" || got.Address != "8.8.8.8:443" || got.Network != "udp" || got.Timeout <= 0 {
		t.Fatalf("request = %+v", got)
	}
}

func TestQUICHandshakeZeroRTTFalse(t *testing.T) {
	out := run(t, func(context.Context, engine.QUICProbeRequest) (engine.QUICHandshakeResult, error) {
		return engine.QUICHandshakeResult{Completed: true, HandshakeDuration: 20 * time.Millisecond, ZeroRTT: false, Version: "v1"}, nil
	})
	if out.Values["quic.zero_rtt"] != false {
		t.Fatalf("zero_rtt = %v", out.Values["quic.zero_rtt"])
	}
}

func TestQUICFailuresAreFailedNotMeasured(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{"blocked", &engine.QUICProbeError{Kind: engine.QUICFailureBlocked, Err: errors.New("udp blocked")}, string(engine.QUICFailureBlocked)},
		{"timeout", &engine.QUICProbeError{Kind: engine.QUICFailureTimeout, Err: context.DeadlineExceeded}, string(engine.QUICFailureTimeout)},
		{"certificate", &engine.QUICProbeError{Kind: engine.QUICFailureCertificate, Err: errors.New("bad cert")}, string(engine.QUICFailureCertificate)},
		{"version", &engine.QUICProbeError{Kind: engine.QUICFailureVersion, Err: errors.New("no version")}, string(engine.QUICFailureVersion)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := run(t, func(context.Context, engine.QUICProbeRequest) (engine.QUICHandshakeResult, error) {
				return engine.QUICHandshakeResult{}, tc.err
			})
			if out.Errors["quic"] == "" {
				t.Fatalf("failure must carry an error: %#v", out)
			}
			if out.Values["quic.failure_kind"] != tc.want {
				t.Fatalf("failure kind = %v, want %s", out.Values["quic.failure_kind"], tc.want)
			}
			if out.Values["quic.handshake_ok"] == true {
				t.Fatal("failed handshake must not be reported as success")
			}
		})
	}
}

func TestQUICMissingDialerIsUnsupported(t *testing.T) {
	out, err := Macro{}.Execute(context.Background(), measurement.MacroInput{
		Params: map[string]any{"quic_target": "8.8.8.8:443"},
		Guard:  testGuard(t),
	})
	if !errors.Is(err, measurement.ErrMetricUnsupported) {
		t.Fatalf("missing dialer must be unsupported, got %v (%#v)", err, out)
	}
}

func TestQUICGuardDeniesPrivateTarget(t *testing.T) {
	called := false
	out, err := Macro{}.Execute(context.Background(), measurement.MacroInput{
		Params: map[string]any{"quic_target": "10.0.0.1:443"},
		Guard:  testGuard(t),
		DialQUIC: func(context.Context, engine.QUICProbeRequest) (engine.QUICHandshakeResult, error) {
			called = true
			return engine.QUICHandshakeResult{Completed: true}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("guard-denied target must not reach the host dialer")
	}
	if out.Errors["quic.guard"] == "" || !strings.Contains(out.Errors["quic.guard"], "denied") {
		t.Fatalf("guard error = %#v", out)
	}
}

func TestQUICIncompleteWithoutErrorIsFailed(t *testing.T) {
	out := run(t, func(context.Context, engine.QUICProbeRequest) (engine.QUICHandshakeResult, error) {
		return engine.QUICHandshakeResult{Completed: false}, nil
	})
	if out.Errors["quic"] == "" || out.Values["quic.handshake_ok"] == true {
		t.Fatalf("incomplete handshake must be failed: %#v", out)
	}
}

func TestQUICMatrixUnsupportedWithoutCapability(t *testing.T) {
	registry := measurement.NewRegistry()
	if err := registry.RegisterMacro(Macro{}); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterMatrix(measurement.Matrix{
		ID: "QUIC_HANDSHAKE_OK", Version: "1", Kind: measurement.ValueKindBool,
		MacroID: "quic_probe", OutputKey: "quic.handshake_ok", RequiredCapability: "quic_probe",
	}); err != nil {
		t.Fatal(err)
	}
	exec := measurement.NewExecutor(registry)
	runResult, err := exec.Run(context.Background(), measurement.Request{
		NodeID: "n1", Matrices: []string{"QUIC_HANDSHAKE_OK"},
		Params: map[string]any{"quic_target": "8.8.8.8:443"}, Guard: testGuard(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(runResult.Results) != 1 || runResult.Results[0].State != "unsupported" {
		t.Fatalf("result = %+v", runResult.Results)
	}
}
