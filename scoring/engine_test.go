package scoring

import (
	"math"
	"testing"
)

func params() ScoreParams { return DefaultScoreParams() }

func TestEWMABaselineFixture(t *testing.T) {
	records := []DeepCheck{
		{AvgLatencyMs: 100, JitterMs: 20, SpeedKbps: 163840},
		{AvgLatencyMs: 200, JitterMs: 40, SpeedKbps: 0},
		{AvgLatencyMs: 500, JitterMs: 100, SpeedKbps: 0},
	}
	out := ComputeScore(records, params())
	if math.Abs(out.Score-0.967722) > 1e-6 {
		t.Fatalf("golden fixture mismatch: %v", out.Score)
	}
	if out.Status != ScoreStatusOK || out.Version != "ewma-v1" {
		t.Fatalf("status/version = %v/%v", out.Status, out.Version)
	}
	c := out.Components
	if math.Abs(c.WeightedLatencyMs-485.0/2.19) > 1e-9 {
		t.Fatalf("weighted latency = %v", c.WeightedLatencyMs)
	}
	if math.Abs(c.WeightedJitterMs-97.0/2.19) > 1e-9 {
		t.Fatalf("weighted jitter = %v", c.WeightedJitterMs)
	}
	if math.Abs(c.QualityScore-0.928270) > 1e-5 {
		t.Fatalf("quality = %v", c.QualityScore)
	}
	if c.SpeedScore == nil || *c.SpeedScore != 1.0 {
		t.Fatalf("speed score = %v", c.SpeedScore)
	}
	if c.SampleCount != 3 {
		t.Fatalf("sample count = %d", c.SampleCount)
	}
}

func TestUnreachableRecordWorstCase(t *testing.T) {
	out := ComputeScore([]DeepCheck{{AvgLatencyMs: -1, JitterMs: -1, SpeedKbps: 0}}, params())
	if math.Abs(out.Score) > 1e-9 {
		t.Fatalf("worst case must score ~0, got %v", out.Score)
	}
}

func TestRoundsTo6Decimals(t *testing.T) {
	records := make([]DeepCheck, 0, 7)
	for i := 0; i < 7; i++ {
		records = append(records, DeepCheck{AvgLatencyMs: int32(37 + i), JitterMs: int32(11 + i), SpeedKbps: int32(1000 + i)})
	}
	out := ComputeScore(records, params())
	scaled := out.Score * 1e6
	if math.Abs(scaled-math.Round(scaled)) > 1e-6 {
		t.Fatalf("must be 6-decimal rounded: %v", out.Score)
	}
	if Clamp01(1.5) != 1.0 || Clamp01(-0.1) != 0.0 {
		t.Fatalf("clamp01 bounds wrong")
	}
}

func TestReturnsVersionAndInsufficientData(t *testing.T) {
	out := ComputeScore(nil, params())
	if out.Status != ScoreStatusInsufficientData || out.Score != 0 || out.Version != "ewma-v1" {
		t.Fatalf("got %+v", out)
	}
}
