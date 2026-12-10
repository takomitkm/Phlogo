// Package scoring is the pure `ewma-v1` scoring core (Go port of the Rust
// `crates/scoring/src/engine.rs`; the DB-backed params/persist adapters were removed
// with the legacy product and stay on the rust-core/archive branches).
package scoring

import "math"

const (
	// ScoreVersion is the exposed scoring version.
	ScoreVersion = "ewma-v1"

	maxLatencyMs = 3000.0
	maxJitterMs  = 1000.0
	maxSpeedKbps = 163840.0
)

// DeepCheck is one EWMA input record (newest first).
type DeepCheck struct {
	AvgLatencyMs int32
	JitterMs     int32
	SpeedKbps    int32
}

// ScoreParams holds the tunable scoring parameters.
type ScoreParams struct {
	Alpha                   float64
	WLatency                float64
	WStability              float64
	WSpeed                  float64
	LatencyCurveK           float64
	JitterLinearThresholdMs float64
}

// DefaultScoreParams returns the authoritative defaults.
func DefaultScoreParams() ScoreParams {
	return ScoreParams{
		Alpha: 0.7, WLatency: 0.7, WStability: 0.3, WSpeed: 0.55,
		LatencyCurveK: 0.3, JitterLinearThresholdMs: 200.0,
	}
}

// ScoreStatus is the score result status.
type ScoreStatus string

const (
	ScoreStatusOK               ScoreStatus = "ok"
	ScoreStatusInsufficientData ScoreStatus = "insufficient_data"
)

// ScoreComponents is the explainable breakdown.
type ScoreComponents struct {
	WeightedLatencyMs float64
	WeightedJitterMs  float64
	LatencyScore      float64
	StabilityScore    float64
	QualityScore      float64
	SpeedScore        *float64
	SampleCount       int
}

// ScoreResult is the computed score + components.
type ScoreResult struct {
	Score      float64
	Status     ScoreStatus
	Version    string
	Components ScoreComponents
}

// Clamp01 clamps to [0,1]; NaN passes through (mirrors f64::clamp in Rust).
func Clamp01(v float64) float64 {
	if math.IsNaN(v) {
		return v
	}
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// ComputeScore computes the EWMA baseline score. records must be newest-first.
func ComputeScore(records []DeepCheck, p ScoreParams) ScoreResult {
	if len(records) == 0 {
		return ScoreResult{
			Score:   0,
			Status:  ScoreStatusInsufficientData,
			Version: ScoreVersion,
			Components: ScoreComponents{
				SpeedScore: nil,
			},
		}
	}
	alpha := p.Alpha
	if alpha <= 0 || alpha > 1 {
		alpha = 0.7
	}

	var sumW, sumLat, sumJit float64
	for i, r := range records {
		latency := float64(r.AvgLatencyMs)
		jitter := float64(r.JitterMs)
		if latency == -1 {
			latency = maxLatencyMs
		}
		if jitter == -1 {
			jitter = maxJitterMs
		}
		w := math.Pow(alpha, float64(i))
		sumW += w
		sumLat += w * latency
		sumJit += w * jitter
	}
	weightedLatency := sumLat / sumW
	weightedJitter := sumJit / sumW

	latencyX := Clamp01(weightedLatency / maxLatencyMs)
	k := p.LatencyCurveK
	if k <= 0 {
		k = 0.3
	}
	latencyScore := 1.0 - math.Log(1.0+k*latencyX)/math.Log(1.0+k)

	jitterX := Clamp01(weightedJitter / maxJitterMs)
	t := Clamp01(p.JitterLinearThresholdMs / maxJitterMs)
	if t <= 0 || t >= 1 {
		t = 70.0 / maxJitterMs
	}
	var stabilityScore float64
	if jitterX <= t {
		stabilityScore = 1.0 - jitterX
	} else {
		stabilityScore = (1.0 - t) * math.Sqrt((1.0-jitterX)/(1.0-t))
	}

	wLat := Clamp01(p.WLatency)
	wStab := Clamp01(p.WStability)
	wSpeed := Clamp01(p.WSpeed)
	totalQ := wLat + wStab
	var wLatAdj, wStabAdj float64
	if totalQ <= 0 {
		wLatAdj, wStabAdj = 0.7, 0.3
	} else {
		wLatAdj = wLat / totalQ
		wStabAdj = wStab / totalQ
	}
	quality := latencyScore*wLatAdj + stabilityScore*wStabAdj

	score := quality
	var speedScore *float64
	speed := float64(records[0].SpeedKbps)
	if speed >= 0 {
		speedX := Clamp01(speed / maxSpeedKbps)
		s := math.Sqrt(speedX)
		speedScore = &s
		score = quality*(1.0-wSpeed) + s*wSpeed
	}
	score = math.Round(score*1e6) / 1e6

	return ScoreResult{
		Score:   score,
		Status:  ScoreStatusOK,
		Version: ScoreVersion,
		Components: ScoreComponents{
			WeightedLatencyMs: weightedLatency,
			WeightedJitterMs:  weightedJitter,
			LatencyScore:      latencyScore,
			StabilityScore:    stabilityScore,
			QualityScore:      quality,
			SpeedScore:        speedScore,
			SampleCount:       len(records),
		},
	}
}
