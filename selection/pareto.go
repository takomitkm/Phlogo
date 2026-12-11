package selection

import (
	"errors"
	"fmt"
	"strings"

	"github.com/takomitkm/PhlogoGnosis/domain"
)

// ParetoMetric is one dimension of the optional Pareto pre-filter.
type ParetoMetric struct {
	Metric    string
	Direction Direction
}

// ParetoConfig controls the optional Pareto layer. It is disabled unless a
// caller explicitly enables it; disabled behavior is byte-for-byte the existing
// lexicographic pipeline.
type ParetoConfig struct {
	Enabled bool
	Metrics []ParetoMetric
}

// Validate checks the Pareto configuration.
func (c ParetoConfig) Validate() error {
	if !c.Enabled {
		return nil
	}
	if len(c.Metrics) == 0 {
		return errors.New("selection: pareto requires at least one metric")
	}
	for _, metric := range c.Metrics {
		if strings.TrimSpace(metric.Metric) == "" {
			return errors.New("selection: pareto metric name is required")
		}
		if !metric.Direction.Valid() {
			return fmt.Errorf("selection: invalid pareto direction %q", metric.Direction)
		}
	}
	return nil
}

// paretoFilter returns the non-dominated candidates and explicit exclusion
// records for dominated ones. A candidate is dominated only when another
// candidate is no worse on every configured metric and strictly better on at
// least one; candidates with a missing metric are never silently dropped.
func paretoFilter(items []evaluated, metrics []ParetoMetric) ([]evaluated, []ExcludedPath) {
	if len(items) < 2 || len(metrics) == 0 {
		return items, nil
	}
	dominatedBy := make([][]domain.PathID, len(items))
	for i := range items {
		for j := range items {
			if i == j {
				continue
			}
			if dominates(items[j], items[i], metrics) {
				dominatedBy[i] = append(dominatedBy[i], items[j].cand.Path.ID)
			}
		}
	}
	kept := make([]evaluated, 0, len(items))
	var excluded []ExcludedPath
	for i, item := range items {
		if len(dominatedBy[i]) > 0 {
			reasons := make([]string, 0, len(dominatedBy[i]))
			for _, id := range dominatedBy[i] {
				reasons = append(reasons, "dominated by path "+string(id)+" on the configured Pareto metrics")
			}
			excluded = append(excluded, ExcludedPath{
				PathID:      item.cand.Path.ID,
				DisplayName: item.cand.Path.DisplayName,
				Reasons:     reasons,
			})
			continue
		}
		kept = append(kept, item)
	}
	if len(kept) == 0 {
		return items, nil
	}
	return kept, excluded
}

func dominates(a, b evaluated, metrics []ParetoMetric) bool {
	strict := false
	for _, metric := range metrics {
		av, aok := a.metrics[metric.Metric]
		bv, bok := b.metrics[metric.Metric]
		if !aok || !bok || !av.Present || !bv.Present {
			return false
		}
		switch metric.Direction {
		case LowerIsBetter:
			if av.Value > bv.Value {
				return false
			}
			if av.Value < bv.Value {
				strict = true
			}
		case HigherIsBetter:
			if av.Value < bv.Value {
				return false
			}
			if av.Value > bv.Value {
				strict = true
			}
		default:
			return false
		}
	}
	return strict
}
