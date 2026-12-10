package scoring

import (
	"math"
	"sort"
	"time"
)

// MetricSample is one raw measurement observation.
type MetricSample struct {
	Value     float64
	Valid     bool
	Timestamp time.Time
}

// MetricRange maps a raw metric value to [0,1].
type MetricRange struct {
	Min float64
	Max float64
}

// MultiConfig configures multi-metric scoring.
type MultiConfig struct {
	Weights        map[string]float64
	Ranges         map[string]MetricRange
	HigherIsBetter map[string]bool
	Freshness      time.Duration
	MinSamples     int
}

// Component explains one metric contribution.
type Component struct {
	Metric     string
	Raw        float64
	Normalized float64
	Weight     float64
	Valid      bool
	Reason     string
}

// MultiScore is an explainable multi-metric score.
type MultiScore struct {
	Value       float64
	Components  []Component
	Missing     []string
	Invalid     []string
	SampleCount int
}

// ComputeMulti computes a weighted score. Missing metrics are excluded from both
// numerator and denominator; invalid samples are not treated as zero.
func ComputeMulti(samples map[string][]MetricSample, now time.Time, cfg MultiConfig) MultiScore {
	result := MultiScore{}
	metrics := make([]string, 0, len(cfg.Weights))
	for metric := range cfg.Weights {
		metrics = append(metrics, metric)
	}
	sort.Strings(metrics)
	var weightedSum, weightSum float64
	for _, metric := range metrics {
		weight := cfg.Weights[metric]
		if weight <= 0 {
			continue
		}
		rawSamples, present := samples[metric]
		if !present || len(rawSamples) == 0 {
			result.Missing = append(result.Missing, metric)
			result.Components = append(result.Components, Component{Metric: metric, Weight: weight, Reason: "missing"})
			continue
		}
		var valueSum, freshnessSum float64
		validCount := 0
		invalidCount := 0
		for _, sample := range rawSamples {
			if !sample.Valid || math.IsNaN(sample.Value) || math.IsInf(sample.Value, 0) {
				invalidCount++
				continue
			}
			freshness := 1.0
			if cfg.Freshness > 0 && !sample.Timestamp.IsZero() {
				age := now.Sub(sample.Timestamp)
				if age > 0 {
					freshness = math.Exp(-float64(age) / float64(cfg.Freshness))
				}
			}
			valueSum += sample.Value * freshness
			freshnessSum += freshness
			validCount++
		}
		if validCount < cfg.MinSamples || validCount == 0 {
			result.Invalid = append(result.Invalid, metric)
			result.Components = append(result.Components, Component{Metric: metric, Weight: weight, Reason: "insufficient valid samples"})
			continue
		}
		result.SampleCount += validCount
		raw := valueSum / freshnessSum
		rng, ok := cfg.Ranges[metric]
		if !ok || rng.Max == rng.Min {
			result.Components = append(result.Components, Component{Metric: metric, Raw: raw, Weight: weight, Reason: "missing range"})
			continue
		}
		normalized := (raw - rng.Min) / (rng.Max - rng.Min)
		if higher, ok := cfg.HigherIsBetter[metric]; ok && !higher {
			normalized = 1 - normalized
		}
		normalized = clamp01(normalized)
		effectiveWeight := weight * (freshnessSum / float64(validCount))
		weightedSum += normalized * effectiveWeight
		weightSum += effectiveWeight
		result.Components = append(result.Components, Component{Metric: metric, Raw: raw, Normalized: normalized, Weight: effectiveWeight, Valid: true})
	}
	if weightSum > 0 {
		result.Value = weightedSum / weightSum
	}
	return result
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
