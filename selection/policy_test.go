package selection

import (
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
)

func TestGameUDPPolicyRequiresUDPMetricAndRanksUDPRTT(t *testing.T) {
	now := time.Now().UTC()
	lowUDP := NewPathCandidate(testPath(t, "target.example", ""))
	highUDP := NewPathCandidate(testPath(t, "target.example", "eth1"))
	addMetric(&lowUDP, MetricUDPReachable, 1, now)
	addMetric(&lowUDP, MetricUDPLossRate, 0, now)
	addMetric(&lowUDP, MetricUDPBurstMax, 1, now)
	addMetric(&lowUDP, MetricUDPRTTp95, 20, now)
	addMetric(&lowUDP, MetricUDPJitter, 2, now)
	addMetric(&highUDP, MetricUDPReachable, 1, now)
	addMetric(&highUDP, MetricUDPLossRate, 0, now)
	addMetric(&highUDP, MetricUDPBurstMax, 4, now)
	addMetric(&highUDP, MetricUDPRTTp95, 60, now)
	addMetric(&highUDP, MetricUDPJitter, 8, now)
	rec, err := engineWithNow(now, nil).Decide("t", domain.WorkloadGameUDP, 1, []PathCandidate{lowUDP, highUDP})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Selected == nil || rec.Selected.Path.ID != lowUDP.Path.ID {
		t.Fatalf("game_udp should prefer lower UDP RTT: %+v", rec)
	}

	// A TCP-only path has no UDP measurement and must be excluded, not guessed.
	tcpOnly := NewPathCandidate(testPath(t, "target.example", "eth2"))
	fullMetrics(&tcpOnly, now, 5, 6, 0.0, 1, 10_000_000, 10)
	rec, err = engineWithNow(now, nil).Decide("t", domain.WorkloadGameUDP, 1, []PathCandidate{tcpOnly, lowUDP})
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.Excluded) == 0 || rec.Excluded[0].PathID != tcpOnly.Path.ID {
		t.Fatalf("TCP-only path must be excluded for game_udp: %+v", rec)
	}
}

func TestStreamingPolicyRanksThroughput(t *testing.T) {
	now := time.Now().UTC()
	fast := NewPathCandidate(testPath(t, "target.example", ""))
	slow := NewPathCandidate(testPath(t, "target.example", "eth1"))
	addMetric(&fast, MetricThroughputDown, 8_000_000, now)
	addMetric(&fast, MetricTTFBp95, 400, now)
	addMetric(&fast, MetricLossRate, 0.005, now)
	addMetric(&slow, MetricThroughputDown, 2_500_000, now)
	addMetric(&slow, MetricTTFBp95, 80, now)
	addMetric(&slow, MetricLossRate, 0.001, now)
	rec, err := engineWithNow(now, nil).Decide("t", domain.WorkloadStreaming, 1, []PathCandidate{fast, slow})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Selected == nil || rec.Selected.Path.ID != fast.Path.ID {
		t.Fatalf("streaming should prefer throughput: %+v", rec)
	}
}

func TestVoiceVideoPolicyExists(t *testing.T) {
	registry := NewPolicyRegistry()
	policy, ok := registry.Get(domain.WorkloadVoiceVideo)
	if !ok || policy.ID != "voice-video-v1" {
		t.Fatalf("voice_video policy = %+v, ok=%v", policy, ok)
	}
	if !domain.WorkloadGameUDP.Valid() || !domain.WorkloadStreaming.Valid() {
		t.Fatal("new built-in workloads must be valid")
	}
}
