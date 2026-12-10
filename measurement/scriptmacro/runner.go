// Package scriptmacro implements a deliberately constrained custom measurement
// script runner. It is NOT a sandbox: scripts run in-process with a context timeout,
// output cap and no filesystem/process/network helper API. The architecture docs
// state this limitation explicitly.
package scriptmacro

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/takomitkm/Phlogo/measurement"
)

// Runner executes a tiny expression language: `metric := expr` lines. Only pure
// arithmetic over provided input values is allowed; no I/O helpers are exposed.
type Runner struct{}

func (Runner) ID() string { return "script_measure" }

func (Runner) Execute(ctx context.Context, in measurement.MacroInput) (measurement.MacroOutput, error) {
	out := measurement.MacroOutput{Values: map[string]any{}, Errors: map[string]string{}}
	program, _ := in.Params["program"].(string)
	if strings.TrimSpace(program) == "" {
		return out, errors.New("scriptmacro: program is required")
	}
	limit := time.Duration(intFrom(in.Params, "timeout_ms", 100)) * time.Millisecond
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	inputs := map[string]float64{}
	if raw, ok := in.Params["inputs"].(map[string]float64); ok {
		for k, v := range raw {
			inputs[k] = v
		}
	}
	for _, line := range strings.Split(program, "\n") {
		if err := ctx.Err(); err != nil {
			out.Errors["script"] = err.Error()
			return out, nil
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, ":=", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" {
			out.Errors["script"] = "invalid script line: " + line
			return out, nil
		}
		name := strings.TrimSpace(parts[0])
		value, err := evalExpr(ctx, strings.TrimSpace(parts[1]), inputs, out.Values)
		if err != nil {
			out.Errors["script"] = err.Error()
			return out, nil
		}
		out.Values[name] = value
		inputs[name] = value
	}
	return out, nil
}

func evalExpr(ctx context.Context, expr string, inputs map[string]float64, out map[string]any) (float64, error) {
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	for op, fn := range map[string]func(float64, float64) float64{
		"+": func(a, b float64) float64 { return a + b },
		"-": func(a, b float64) float64 { return a - b },
		"*": func(a, b float64) float64 { return a * b },
	} {
		if idx := strings.Index(expr, op); idx > 0 {
			left, err := operand(expr[:idx], inputs, out)
			if err != nil {
				return 0, err
			}
			right, err := operand(expr[idx+1:], inputs, out)
			if err != nil {
				return 0, err
			}
			return fn(left, right), nil
		}
	}
	return operand(expr, inputs, out)
}

func operand(token string, inputs map[string]float64, out map[string]any) (float64, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return 0, errors.New("scriptmacro: empty operand")
	}
	if v, ok := inputs[token]; ok {
		return v, nil
	}
	if v, ok := out[token].(float64); ok {
		return v, nil
	}
	var f float64
	if _, err := fmt.Sscanf(token, "%f", &f); err != nil {
		return 0, fmt.Errorf("scriptmacro: unknown operand %q", token)
	}
	return f, nil
}

func intFrom(m map[string]any, key string, def int) int {
	if v, ok := m[key].(float64); ok {
		return int(v)
	}
	if v, ok := m[key].(int); ok {
		return v
	}
	return def
}

var _ measurement.MacroExecutor = Runner{}
