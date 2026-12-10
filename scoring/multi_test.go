package scoring

import (
	"testing"
	"time"
)

func TestMultiScoreExcludesMissingAndInvalid(t *testing.T) {
	now := time.Now().UTC()
	cfg := MultiConfig{
		Weights: map[string]float64{"rtt": 0.7, "speed": 0.3},
		Ranges: map[string]MetricRange{
			"rtt": {Min: 0, Max: 100}, "speed": {Min: 0, Max: 100},
		},
		HigherIsBetter: map[string]bool{"rtt": false, "speed": true},
		MinSamples:     1,
	}
	score := ComputeMulti(map[string][]MetricSample{
		"rtt":   {{Value: 20, Valid: true, Timestamp: now}},
		"speed": {{Value: 0, Valid: false, Timestamp: now}},
	}, now, cfg)
	if len(score.Missing) != 0 || len(score.Invalid) != 1 {
		t.Fatalf("missing=%v invalid=%v", score.Missing, score.Invalid)
	}
	if score.Value <= 0 || score.Value >= 1 {
		t.Fatalf("score = %v", score.Value)
	}
}

func TestMultiScoreMissingIsNotZero(t *testing.T) {
	now := time.Now().UTC()
	score := ComputeMulti(map[string][]MetricSample{
		"rtt": {{Value: 10, Valid: true, Timestamp: now}},
	}, now, MultiConfig{
		Weights:    map[string]float64{"rtt": 1, "speed": 1},
		Ranges:     map[string]MetricRange{"rtt": {Min: 0, Max: 100}, "speed": {Min: 0, Max: 100}},
		MinSamples: 1,
	})
	if len(score.Missing) != 1 || score.Missing[0] != "speed" {
		t.Fatalf("missing = %v", score.Missing)
	}
	if score.Value <= 0 {
		t.Fatalf("score must be computed from present metric: %v", score.Value)
	}
}
