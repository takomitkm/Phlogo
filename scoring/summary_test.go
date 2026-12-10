package scoring

import (
	"math"
	"testing"
)

func TestPercentileAndMedian(t *testing.T) {
	values := []float64{4, 1, 3, 2}
	if got := Percentile(values, 0.5); got != 2 {
		t.Fatalf("p50 = %v", got)
	}
	if got := Percentile(values, 0.95); got != 4 {
		t.Fatalf("p95 = %v", got)
	}
	if got := Median(values); got != 2 {
		t.Fatalf("median = %v", got)
	}
	if !math.IsNaN(Percentile(nil, 0.5)) {
		t.Fatal("empty percentile must be NaN, not zero")
	}
}

func TestJitterAndStdDev(t *testing.T) {
	values := []float64{10, 12, 11}
	if got := Jitter(values); math.Abs(got-1.5) > 1e-9 {
		t.Fatalf("jitter = %v", got)
	}
	if got := Jitter([]float64{10}); got != 0 {
		t.Fatalf("single sample jitter = %v", got)
	}
	if got := StdDev(nil); got != 0 {
		t.Fatalf("empty stddev = %v", got)
	}
}

func TestPacketLoss(t *testing.T) {
	ratio, ok := PacketLoss(10, 3)
	if !ok || math.Abs(ratio-0.3) > 1e-9 {
		t.Fatalf("loss = %v ok=%v", ratio, ok)
	}
	if _, ok := PacketLoss(0, 0); ok {
		t.Fatal("zero sent packets must not report zero loss")
	}
	ratio, _ = PacketLoss(4, 9)
	if ratio != 1 {
		t.Fatalf("loss clamped = %v", ratio)
	}
}

func TestBurstLoss(t *testing.T) {
	lost := []bool{true, true, false, true, false, false, true, false}
	res := ComputeBurstLoss(lost, 2)
	if res.MeasuredPacketCount != 8 || res.LostPacketCount != 4 {
		t.Fatalf("counts = %+v", res)
	}
	if math.Abs(res.LossRate-0.5) > 1e-9 {
		t.Fatalf("loss rate = %v", res.LossRate)
	}
	if res.Bursts != 2 || res.LongestBurst != 3 {
		t.Fatalf("bursts = %+v", res)
	}
	if math.Abs(res.MeanBurstLength-2) > 1e-9 {
		t.Fatalf("mean burst = %v", res.MeanBurstLength)
	}
	clean := ComputeBurstLoss([]bool{false, false, false}, 2)
	if clean.Bursts != 0 || clean.LossRate != 0 {
		t.Fatalf("clean = %+v", clean)
	}
	empty := ComputeBurstLoss(nil, 2)
	if empty.Bursts != 0 || empty.MeasuredPacketCount != 0 {
		t.Fatalf("empty = %+v", empty)
	}
}

func TestRelativeGain(t *testing.T) {
	if got := RelativeGain(80, 100, true); math.Abs(got-0.2) > 1e-9 {
		t.Fatalf("lower-better gain = %v", got)
	}
	if got := RelativeGain(120, 100, false); math.Abs(got-0.2) > 1e-9 {
		t.Fatalf("higher-better gain = %v", got)
	}
	if got := RelativeGain(10, 0, false); !math.IsInf(got, 1) {
		t.Fatalf("zero throughput baseline = %v", got)
	}
	if got := RelativeGain(100, 100, true); got != 0 {
		t.Fatalf("equal = %v", got)
	}
}

func TestNormalize(t *testing.T) {
	if got := Normalize(50, 0, 100); got != 0.5 {
		t.Fatalf("normalize = %v", got)
	}
	if got := Normalize(200, 0, 100); got != 1 {
		t.Fatalf("clamp = %v", got)
	}
	if got := Normalize(1, 5, 5); got != 0 {
		t.Fatalf("empty range = %v", got)
	}
}
