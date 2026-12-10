package main

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/takomitkm/PhlogoGnosis/adapters/generic"
	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/measurement/defaults"
	"github.com/takomitkm/PhlogoGnosis/security"
	"github.com/takomitkm/PhlogoGnosis/selection"
)

type nodeMeta struct {
	Label string
	Type  string
}

func newCoreSession(host generic.Host, o options, topN int, targetID string) (*generic.Session, error) {
	policy := security.DefaultPolicy()
	if o.allowLocal {
		policy.AllowLoopback = true
		policy.AllowPrivate = true
	}
	guard, err := security.NewGuard(policy)
	if err != nil {
		return nil, err
	}
	registry, err := defaults.New(nil)
	if err != nil {
		return nil, err
	}
	decisionCfg := selection.DefaultDecisionConfig()
	decisionCfg.MinDwell = 0
	decisionCfg.Cooldown = 0
	decisionCfg.Confirmations = 1
	decisionCfg.FailureThreshold = 2
	decisionCfg.RecoveryThreshold = 1
	decisionCfg.MaxAge = 10 * time.Minute
	decisionCfg.TopN = topN
	decisionCfg.DecisionTTL = 5 * time.Minute
	decisions := selection.NewDecisionEngine(selection.NewPolicyRegistry(), decisionCfg)
	adapter, err := generic.New(host)
	if err != nil {
		return nil, err
	}
	return generic.NewSession(adapter, measurement.NewExecutor(registry), decisions, generic.SessionOptions{
		TargetID: targetID, Guard: guard,
	})
}

func measurementParams(o options) ([]string, map[string]any) {
	matrices := []string{"TEST_PING_P50_RTT", "TEST_PING_P95_RTT", "TEST_PING_JITTER", "TEST_PING_LOSS", "TEST_TTFB_P95"}
	params := map[string]any{"url": o.probeURL, "repeats": o.repeats, "timeout_ms": int(o.timeout / time.Millisecond)}
	if o.downloadURL != "" {
		matrices = append(matrices, "SPEED_DOWNLOAD_AVG", "SPEED_DOWNLOAD_BYTES")
		params["download_url"] = o.downloadURL
		params["max_bytes"] = 256 * 1024
		params["max_duration_ms"] = 4000
	}
	if o.udpTarget != "" {
		matrices = append(matrices, "UDP_CONNECTIVITY", "UDP_RTT", "UDP_LOSS_SEQUENCE", "UDP_LOSS_RATE",
			"UDP_RTT_P50", "UDP_RTT_P95", "UDP_JITTER")
		params["udp_target"] = o.udpTarget
		params["udp_repeats"] = o.repeats
		params["udp_timeout_ms"] = int(o.timeout / time.Millisecond)
		if o.udpMode != "" {
			params["udp_mode"] = o.udpMode
		}
	}
	return matrices, params
}

func measurePaths(ctx context.Context, o options, session *generic.Session, host generic.Host, paths []domain.PathInstance, byID map[domain.PathID]string, meta map[domain.PathID]nodeMeta) ([]pathEvidence, error) {
	matrices, params := measurementParams(o)
	results := make([]pathEvidence, 0, len(paths))
	for _, path := range paths {
		m := meta[path.ID]
		pe := pathEvidence{
			Label: m.Label, NodeType: m.Type,
			PathID: string(path.ID), Validation: string(path.Validation),
		}
		runCtx, cancel := context.WithTimeout(ctx, timeoutOr(o.timeout, 15*time.Second))
		run, err := session.Measure(runCtx, path.ID, matrices, params)
		cancel()
		if err != nil {
			pe.MeasureError = err.Error()
		}
		pe.Measurements = collectMeasurements(run)
		exitIP, exitErr := probeExitIP(ctx, func(ctx context.Context, network, addr string) (net.Conn, error) {
			return host.DialStream(ctx, path.ID, network, addr)
		}, o.exitURL, o.exitURLs(), 10*time.Second)
		pe.ExitIPFull = exitIP
		pe.ExitIP = maskedIP(exitIP, o.revealIPs)
		if exitErr != nil {
			pe.ExitError = exitErr.Error()
		}
		results = append(results, pe)
		fmt.Printf("measured %-9s state=%s p50=%s exit=%s\n", pe.Label, summarizeState(pe), formatMS(pe, "TEST_PING_P50_RTT"), pe.ExitIP)
	}
	return results, nil
}

func directExitIP(ctx context.Context, o options) (string, error) {
	return probeExitIP(ctx, directDialer(timeoutOr(o.timeout, 10*time.Second)), o.exitURL, o.exitURLs(), 10*time.Second)
}

func attachRecommendation(ctx context.Context, o options, session *generic.Session, labelByPath map[domain.PathID]string) (*recommendationEvidence, error) {
	rec, err := session.Recommend(ctx, o.workload)
	if err != nil {
		return nil, err
	}
	return convertRecommendation(rec, labelByPath), nil
}
