package scoring

import (
	"math"
	"sort"
)

// Percentile returns the p-quantile (0..1) of values using the nearest-rank
// method on a sorted copy. Empty input returns NaN, never zero.
func Percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return math.NaN()
	}
	if p < 0 {
		p = 0
	}
	if p > 1 {
		p = 1
	}
	cp := append([]float64(nil), values...)
	sort.Float64s(cp)
	rank := int(math.Ceil(p*float64(len(cp)))) - 1
	if rank < 0 {
		rank = 0
	}
	if rank >= len(cp) {
		rank = len(cp) - 1
	}
	return cp[rank]
}

// Median returns the 50th percentile. Empty input returns NaN.
func Median(values []float64) float64 { return Percentile(values, 0.5) }

// Mean returns the arithmetic mean. Empty input returns NaN.
func Mean(values []float64) float64 {
	if len(values) == 0 {
		return math.NaN()
	}
	var sum float64
	for _, v := range values {
		sum += v
	}
	return sum / float64(len(values))
}

// StdDev returns the sample standard deviation. Fewer than two values yields 0.
func StdDev(values []float64) float64 {
	if len(values) < 2 {
		return 0
	}
	avg := Mean(values)
	var sum float64
	for _, v := range values {
		sum += (v - avg) * (v - avg)
	}
	return math.Sqrt(sum / float64(len(values)-1))
}

// Jitter returns the mean absolute difference between successive samples, which
// is the packet-delay variation used by RTP (RFC 3550 style, without the 1/16
// smoothing). Fewer than two values yields 0.
func Jitter(values []float64) float64 {
	if len(values) < 2 {
		return 0
	}
	var sum float64
	for i := 1; i < len(values); i++ {
		sum += math.Abs(values[i] - values[i-1])
	}
	return sum / float64(len(values)-1)
}

// PacketLoss returns the loss ratio in [0,1]. A non-positive sent count yields 0
// with ok=false, so callers cannot mistake "not measured" for zero loss.
func PacketLoss(sent, lost int) (ratio float64, ok bool) {
	if sent <= 0 {
		return 0, false
	}
	if lost < 0 {
		lost = 0
	}
	if lost > sent {
		lost = sent
	}
	return float64(lost) / float64(sent), true
}

// BurstLossResult summarizes loss bursts. A burst is a run of lost packets where
// consecutive losses are separated by at most gapTolerance successes, following
// the RFC 3611 §4.7.2 burst/gap idea in a simplified form.
type BurstLossResult struct {
	LossRate            float64
	Bursts              int
	LongestBurst        int
	MeanBurstLength     float64
	Gaps                int
	MeasuredPacketCount int
	LostPacketCount     int
}

// ComputeBurstLoss classifies a loss sequence (true = lost). gapTolerance must
// be >= 1; a value of 1 means only adjacent losses form a burst.
func ComputeBurstLoss(lost []bool, gapTolerance int) BurstLossResult {
	res := BurstLossResult{MeasuredPacketCount: len(lost)}
	if gapTolerance < 1 {
		gapTolerance = 1
	}
	if len(lost) == 0 {
		return res
	}
	lostCount := 0
	burstLength := 0
	gapRun := 0
	inBurst := false
	burstLengths := []int{}
	for _, l := range lost {
		if l {
			lostCount++
			burstLength++
			gapRun = 0
			inBurst = true
			continue
		}
		if inBurst {
			gapRun++
			if gapRun >= gapTolerance {
				burstLengths = append(burstLengths, burstLength)
				burstLength = 0
				gapRun = 0
				inBurst = false
				res.Gaps++
			}
		}
	}
	if inBurst {
		burstLengths = append(burstLengths, burstLength)
	}
	res.LostPacketCount = lostCount
	res.LossRate = float64(lostCount) / float64(len(lost))
	res.Bursts = len(burstLengths)
	longest := 0
	var total int
	for _, b := range burstLengths {
		if b > longest {
			longest = b
		}
		total += b
	}
	res.LongestBurst = longest
	if len(burstLengths) > 0 {
		res.MeanBurstLength = float64(total) / float64(len(burstLengths))
	}
	return res
}

// RelativeGain returns how much better best is than current, as a fraction of
// current. Zero or negative current yields +Inf when best is strictly better and
// 0 otherwise; callers must treat +Inf as "switch immediately".
func RelativeGain(best, current float64, lowerBetter bool) float64 {
	if lowerBetter {
		if current <= 0 {
			if best < current {
				return math.Inf(1)
			}
			return 0
		}
		return (current - best) / current
	}
	if current <= 0 {
		if best > current {
			return math.Inf(1)
		}
		return 0
	}
	return (best - current) / current
}

// Normalize maps v into [0,1] using min..max. An empty range returns 0 (callers
// should prefer recording a missing range as a configuration error).
func Normalize(v, min, max float64) float64 {
	if max <= min {
		return 0
	}
	return Clamp01((v - min) / (max - min))
}
