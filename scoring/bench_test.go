package scoring

import "testing"

func BenchmarkComputeMulti(b *testing.B) {
	samples := map[string][]MetricSample{
		"rtt":   {{Value: 20, Valid: true}},
		"speed": {{Value: 80000, Valid: true}},
	}
	cfg := MultiConfig{
		Weights:    map[string]float64{"rtt": 0.5, "speed": 0.5},
		Ranges:     map[string]MetricRange{"rtt": {Min: 0, Max: 100}, "speed": {Min: 0, Max: 100000}},
		MinSamples: 1,
	}
	for i := 0; i < b.N; i++ {
		_ = ComputeMulti(samples, samples["rtt"][0].Timestamp, cfg)
	}
}
