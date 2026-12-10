package pmtu

import (
	"context"
	"errors"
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

func fakeProber(limit, overhead int) func(context.Context, int) (engine.PMTUProbeResult, error) {
	return func(_ context.Context, payload int) (engine.PMTUProbeResult, error) {
		if payload <= limit {
			return engine.PMTUProbeResult{Delivered: true}, nil
		}
		return engine.PMTUProbeResult{TooBig: true, NextHopMTU: limit + overhead}, nil
	}
}

func TestSearchConvergesIPv4(t *testing.T) {
	est, err := Search(context.Background(), Config{MinPayload: 1200, MaxPayload: 1472, MaxRounds: 12, Timeout: time.Second, overhead: 28}, fakeProber(1400, 28))
	if err != nil {
		t.Fatal(err)
	}
	if est.UnknownReason != "" {
		t.Fatalf("unexpected unknown: %s", est.UnknownReason)
	}
	if est.MTUBytes != 1428 {
		t.Fatalf("estimated MTU = %d, want 1428 (values %+v)", est.MTUBytes, est)
	}
}

func TestSearchConvergesIPv6Overhead(t *testing.T) {
	est, err := Search(context.Background(), Config{MinPayload: 1200, MaxPayload: 1452, MaxRounds: 12, Timeout: time.Second, overhead: 48}, fakeProber(1400, 48))
	if err != nil {
		t.Fatal(err)
	}
	if est.MTUBytes != 1448 {
		t.Fatalf("estimated MTU = %d, want 1448 (values %+v)", est.MTUBytes, est)
	}
}

func TestSearchUsesICMPNextHopMTU(t *testing.T) {
	probe := func(_ context.Context, payload int) (engine.PMTUProbeResult, error) {
		if payload <= 1272 {
			return engine.PMTUProbeResult{Delivered: true}, nil
		}
		return engine.PMTUProbeResult{TooBig: true, NextHopMTU: 1300}, nil
	}
	est, err := Search(context.Background(), Config{MinPayload: 1200, MaxPayload: 1472, MaxRounds: 12, Timeout: time.Second, overhead: 28}, probe)
	if err != nil {
		t.Fatal(err)
	}
	if est.MTUBytes != 1300 {
		t.Fatalf("estimated MTU = %d, want 1300 (values %+v)", est.MTUBytes, est)
	}
}

func TestSearchMaxDeliveredIsLowerBound(t *testing.T) {
	est, err := Search(context.Background(), Config{MinPayload: 1200, MaxPayload: 1472, MaxRounds: 4, Timeout: time.Second, overhead: 28}, fakeProber(9000, 28))
	if err != nil {
		t.Fatal(err)
	}
	if !est.AtLeastMax || est.MTUBytes != 1500 {
		t.Fatalf("max-delivered estimate = %+v", est)
	}
}

func TestSearchTimeoutIsUnknownNotFailed(t *testing.T) {
	probe := func(_ context.Context, payload int) (engine.PMTUProbeResult, error) {
		if payload == 1200 {
			return engine.PMTUProbeResult{Delivered: true}, nil
		}
		return engine.PMTUProbeResult{TimedOut: true}, nil
	}
	est, err := Search(context.Background(), Config{MinPayload: 1200, MaxPayload: 1472, Timeout: time.Second, overhead: 28}, probe)
	if err != nil {
		t.Fatal(err)
	}
	if est.UnknownReason == "" || est.MTUBytes != 0 {
		t.Fatalf("filtered path must be unknown: %+v", est)
	}
}

func TestSearchSmallestProbeSilentIsUnknown(t *testing.T) {
	probe := func(context.Context, int) (engine.PMTUProbeResult, error) {
		return engine.PMTUProbeResult{TimedOut: true}, nil
	}
	est, err := Search(context.Background(), Config{MinPayload: 1200, MaxPayload: 1472, Timeout: time.Second, overhead: 28}, probe)
	if err != nil {
		t.Fatal(err)
	}
	if est.UnknownReason == "" {
		t.Fatalf("silent path must be unknown: %+v", est)
	}
}

func TestPMTUProbeRoundsAreBounded(t *testing.T) {
	rounds := 0
	probe := func(_ context.Context, payload int) (engine.PMTUProbeResult, error) {
		rounds++
		if payload <= 1300 {
			return engine.PMTUProbeResult{Delivered: true}, nil
		}
		return engine.PMTUProbeResult{TooBig: true, NextHopMTU: 1328}, nil
	}
	est, err := Search(context.Background(), Config{MinPayload: 1200, MaxPayload: 1472, MaxRounds: 4, Timeout: time.Second, overhead: 28}, probe)
	if err != nil {
		t.Fatal(err)
	}
	if rounds > 4 || est.Rounds > 4 {
		t.Fatalf("rounds = %d (est %d), want <= 4", rounds, est.Rounds)
	}
}

func runMacro(t *testing.T, dial func(context.Context, engine.PMTUProbeRequest) (engine.PMTUProbeResult, error)) measurement.MacroOutput {
	t.Helper()
	out, err := Macro{}.Execute(context.Background(), measurement.MacroInput{
		PathID: "00000000-0000-0000-0000-000000000001",
		Params: map[string]any{
			"pmtu_target": "8.8.8.8:443", "pmtu_min_payload": 1200, "pmtu_max_payload": 1472,
			"pmtu_max_rounds": 12, "pmtu_timeout_ms": 500,
		},
		Guard:    testGuard(t),
		DialPMTU: dial,
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPMTUMacroMeasures(t *testing.T) {
	out := runMacro(t, func(_ context.Context, req engine.PMTUProbeRequest) (engine.PMTUProbeResult, error) {
		if req.PayloadBytes <= 1400 {
			return engine.PMTUProbeResult{Delivered: true}, nil
		}
		return engine.PMTUProbeResult{TooBig: true, NextHopMTU: 1428}, nil
	})
	if out.Values["pmtu.estimated_bytes"] != 1428.0 {
		t.Fatalf("pmtu = %#v", out)
	}
	if out.Values["pmtu.probe_method"] != "udp_payload" {
		t.Fatalf("probe method = %v", out.Values["pmtu.probe_method"])
	}
}

func TestPMTUMacroMissingProberIsUnsupported(t *testing.T) {
	_, err := Macro{}.Execute(context.Background(), measurement.MacroInput{
		Params: map[string]any{"pmtu_target": "8.8.8.8:443"}, Guard: testGuard(t),
	})
	if !errors.Is(err, measurement.ErrMetricUnsupported) {
		t.Fatalf("missing prober must be unsupported, got %v", err)
	}
}

func TestPMTUMacroGuardDeniesPrivate(t *testing.T) {
	called := false
	out, err := Macro{}.Execute(context.Background(), measurement.MacroInput{
		Params: map[string]any{"pmtu_target": "10.0.0.1:443"}, Guard: testGuard(t),
		DialPMTU: func(context.Context, engine.PMTUProbeRequest) (engine.PMTUProbeResult, error) {
			called = true
			return engine.PMTUProbeResult{Delivered: true}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if called || out.Errors["pmtu.guard"] == "" {
		t.Fatalf("guard must block before probing: %#v", out)
	}
}

func TestPMTUMacroSilentPathIsUnknownState(t *testing.T) {
	out := runMacro(t, func(context.Context, engine.PMTUProbeRequest) (engine.PMTUProbeResult, error) {
		return engine.PMTUProbeResult{TimedOut: true}, nil
	})
	if out.Values["pmtu.unknown_reason"] == "" {
		t.Fatalf("silent path must carry an unknown reason: %#v", out)
	}
	if _, ok := out.Values["pmtu.estimated_bytes"]; ok {
		t.Fatalf("unknown must not carry an estimate: %#v", out.Values)
	}
}
