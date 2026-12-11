// Package pmtu implements an RFC 8899-style UDP payload PMTU search over a
// host-injected datagram prober. Core never opens a raw socket and never sets
// kernel parameters: the host owns the socket and the "don't fragment" behavior.
package pmtu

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

// Config bounds the search.
type Config struct {
	MinPayload int
	MaxPayload int
	MaxRounds  int
	Timeout    time.Duration
	// overhead is the IP+UDP header size (28 IPv4, 48 IPv6); Search derives it
	// from the target in the macro path.
	overhead int
}

// Estimate is the search outcome.
type Estimate struct {
	// PayloadBytes is the largest payload confirmed delivered.
	PayloadBytes int
	// MTUBytes is PayloadBytes plus the IP+UDP overhead for the target family.
	MTUBytes int
	// AtLeastMax is true when the maximum configured payload was delivered.
	AtLeastMax bool
	Rounds     int
	// UnknownReason is non-empty when the estimate is not measured. Filtered or
	// silent probes produce Unknown, never Failed and never a guessed MTU.
	UnknownReason string
}

// Overhead returns the IP+UDP header size for a host:port target (28 for IPv4,
// 48 for IPv6).
func Overhead(target string) int {
	host, _, err := net.SplitHostPort(target)
	if err == nil {
		if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil && ip.To4() == nil {
			return 48
		}
	}
	return 28
}

// Search runs a bounded monotonic search. probe must set the DF bit (or the
// platform equivalent) and report ICMP feedback; it returns Delivered, TooBig
// (with optional NextHopMTU) or TimedOut.
func Search(ctx context.Context, cfg Config, probe func(ctx context.Context, payloadBytes int) (engine.PMTUProbeResult, error)) (Estimate, error) {
	if probe == nil {
		return Estimate{}, errors.New("pmtu: probe function is required")
	}
	if cfg.MinPayload <= 0 {
		cfg.MinPayload = 1200
	}
	if cfg.MaxPayload < cfg.MinPayload {
		cfg.MaxPayload = cfg.MinPayload
	}
	if cfg.MaxRounds <= 0 {
		cfg.MaxRounds = 12
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 2 * time.Second
	}
	out := Estimate{}
	call := func(payload int) (engine.PMTUProbeResult, error) {
		if out.Rounds >= cfg.MaxRounds {
			return engine.PMTUProbeResult{}, errRoundLimit
		}
		out.Rounds++
		ctx, cancel := context.WithTimeout(ctx, cfg.Timeout)
		defer cancel()
		return probe(ctx, payload)
	}
	res, err := call(cfg.MinPayload)
	if err != nil {
		if errors.Is(err, errRoundLimit) {
			return out, fmt.Errorf("pmtu: round limit reached before the first probe")
		}
		return out, err
	}
	if res.Delivered {
		out.PayloadBytes = cfg.MinPayload
	} else {
		if res.TooBig && res.NextHopMTU > 0 {
			return Estimate{Rounds: out.Rounds, UnknownReason: fmt.Sprintf("path MTU %d is below the minimum probe payload %d", res.NextHopMTU, cfg.MinPayload)}, nil
		}
		return Estimate{Rounds: out.Rounds, UnknownReason: "minimum-size probe was not delivered (filtered or silent path)"}, nil
	}
	floor, ceiling := cfg.MinPayload, cfg.MaxPayload
	if floor == ceiling {
		out.MTUBytes = floor + OverheadForTarget(cfg)
		return out, nil
	}
	res, err = call(cfg.MaxPayload)
	if err != nil {
		if errors.Is(err, errRoundLimit) {
			out.UnknownReason = "round limit reached while probing the maximum payload"
			return out, nil
		}
		return out, err
	}
	switch {
	case res.Delivered:
		out.PayloadBytes = cfg.MaxPayload
		out.MTUBytes = cfg.MaxPayload + OverheadForTarget(cfg)
		out.AtLeastMax = true
		return out, nil
	case res.TooBig:
		ceiling = cfg.MaxPayload
		if res.NextHopMTU > 0 {
			// NextHopMTU is the largest packet size that still passes, so the
			// largest allowed payload is NextHopMTU-overhead. Keep ceiling as an
			// exclusive "known bad" bound: one byte above that payload.
			next := res.NextHopMTU - OverheadForTarget(cfg) + 1
			if next < ceiling {
				ceiling = next
			}
		}
	case res.TimedOut:
		return Estimate{Rounds: out.Rounds, UnknownReason: "maximum-size probe timed out (black hole or filtered path)"}, nil
	default:
		return Estimate{Rounds: out.Rounds, UnknownReason: "probe returned no delivery/too-big/timeout classification"}, nil
	}
	if ceiling <= floor {
		return Estimate{Rounds: out.Rounds, UnknownReason: "ICMP next-hop MTU leaves no searchable range"}, nil
	}
	for floor+1 < ceiling && out.Rounds < cfg.MaxRounds {
		mid := floor + (ceiling-floor)/2
		res, err := call(mid)
		if err != nil {
			if errors.Is(err, errRoundLimit) {
				break
			}
			return out, err
		}
		switch {
		case res.Delivered:
			floor = mid
		case res.TooBig:
			if res.NextHopMTU > 0 {
				if next := res.NextHopMTU - OverheadForTarget(cfg) + 1; next < ceiling {
					ceiling = next
				}
			} else {
				ceiling = mid
			}
		case res.TimedOut:
			return Estimate{Rounds: out.Rounds, UnknownReason: fmt.Sprintf("probe of %d bytes timed out (black hole or filtered path)", mid)}, nil
		default:
			return Estimate{Rounds: out.Rounds, UnknownReason: fmt.Sprintf("probe of %d bytes returned no classification", mid)}, nil
		}
		if floor >= ceiling {
			break
		}
	}
	if floor <= 0 {
		return Estimate{Rounds: out.Rounds, UnknownReason: "no payload size was confirmed"}, nil
	}
	out.PayloadBytes = floor
	out.MTUBytes = floor + OverheadForTarget(cfg)
	if ceiling <= floor+1 && ceiling == cfg.MaxPayload {
		out.AtLeastMax = false
	}
	return out, nil
}

// OverheadForTarget is used by Search; the macro sets the target family in the
// config's private field below.
func OverheadForTarget(cfg Config) int {
	if cfg.overhead > 0 {
		return cfg.overhead
	}
	return 28
}

// Macro implements the pmtu_probe macro.
type Macro struct{}

// ID returns the macro id.
func (Macro) ID() string { return "pmtu_probe" }

// Execute runs one search through the host PMTU prober.
func (Macro) Execute(ctx context.Context, in measurement.MacroInput) (measurement.MacroOutput, error) {
	out := measurement.MacroOutput{Values: map[string]any{}, Errors: map[string]string{}}
	target, _ := in.Params["pmtu_target"].(string)
	if target == "" {
		target = in.Endpoint
	}
	if strings.TrimSpace(target) == "" {
		return out, errors.New("pmtu: pmtu_target is required")
	}
	host, _, err := net.SplitHostPort(target)
	if err != nil {
		return out, fmt.Errorf("pmtu: invalid target %q: %w", target, err)
	}
	if in.Guard != nil {
		if _, err := in.Guard.Resolve(ctx, host); err != nil {
			out.Errors["pmtu.guard"] = err.Error()
			return out, nil
		}
	}
	if in.DialPMTU == nil {
		return out, fmt.Errorf("%w: host does not provide PMTUProber", measurement.ErrMetricUnsupported)
	}
	cfg := Config{
		MinPayload: intFrom(in.Params, "pmtu_min_payload", 1200),
		MaxPayload: intFrom(in.Params, "pmtu_max_payload", 1472),
		MaxRounds:  intFrom(in.Params, "pmtu_max_rounds", 12),
		Timeout:    time.Duration(intFrom(in.Params, "pmtu_timeout_ms", 2000)) * time.Millisecond,
		overhead:   Overhead(target),
	}
	probe := func(ctx context.Context, payload int) (engine.PMTUProbeResult, error) {
		if in.Budget != nil {
			if err := in.Budget.Acquire(in.PathID, int64(payload)); err != nil {
				return engine.PMTUProbeResult{}, err
			}
		}
		return in.DialPMTU(ctx, engine.PMTUProbeRequest{
			PathID:       domain.PathID(in.PathID),
			Network:      networkForTarget(target),
			Address:      target,
			PayloadBytes: payload,
			Timeout:      cfg.Timeout,
		})
	}
	estimate, err := Search(ctx, cfg, probe)
	if err != nil {
		if errors.Is(err, measurement.ErrBudgetExhausted) {
			out.Errors["pmtu.budget"] = err.Error()
			return out, nil
		}
		out.Errors["pmtu"] = err.Error()
		return out, nil
	}
	out.Values["pmtu.rounds"] = float64(estimate.Rounds)
	out.Values["pmtu.probe_method"] = "udp_payload"
	if estimate.UnknownReason != "" {
		out.Values["pmtu.unknown_reason"] = estimate.UnknownReason
		out.States = map[string]domain.MetricState{"pmtu.estimated_bytes": domain.MetricUnknown}
		return out, nil
	}
	out.Values["pmtu.payload_bytes"] = float64(estimate.PayloadBytes)
	out.Values["pmtu.estimated_bytes"] = float64(estimate.MTUBytes)
	out.Values["pmtu.at_least_max"] = estimate.AtLeastMax
	return out, nil
}

func networkForTarget(target string) string {
	host, _, err := net.SplitHostPort(target)
	if err == nil {
		if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
			if ip.To4() == nil {
				return "udp6"
			}
			return "udp4"
		}
	}
	return "udp"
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

var errRoundLimit = errors.New("pmtu: round limit reached")
