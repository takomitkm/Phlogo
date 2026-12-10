// Package scriptmacro implements a deliberately constrained custom measurement
// script runner. It is NOT a sandbox: scripts run in-process with a context
// timeout, hard step/output caps and no filesystem, process or network helper
// API. Because there is no I/O surface, a script cannot bypass the scheduler or
// reach system resources; it must not be described as a security sandbox.
package scriptmacro

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/takomitkm/PhlogoGnosis/measurement"
)

const (
	defaultMaxSteps  = 1000
	defaultMaxOutput = 64
	maxExprLen       = 512
	maxNameLen       = 64
	maxDepth         = 32
)

// Runner executes a tiny expression language: `metric := expr` lines. Only pure
// arithmetic over provided input values is allowed; no I/O helpers are exposed.
type Runner struct{}

func (Runner) ID() string { return "script_measure" }

func (Runner) Execute(ctx context.Context, in measurement.MacroInput) (measurement.MacroOutput, error) {
	out := measurement.MacroOutput{Values: map[string]any{}, Errors: map[string]string{}}
	defer func() {
		if r := recover(); r != nil {
			out.Errors["script"] = fmt.Sprintf("script panic: %v", r)
		}
	}()
	program, _ := in.Params["program"].(string)
	if strings.TrimSpace(program) == "" {
		return out, errors.New("scriptmacro: program is required")
	}
	maxSteps := intFrom(in.Params, "max_steps", defaultMaxSteps)
	if maxSteps < 1 {
		maxSteps = defaultMaxSteps
	}
	maxOutput := intFrom(in.Params, "max_output_vars", defaultMaxOutput)
	if maxOutput < 1 {
		maxOutput = defaultMaxOutput
	}
	limit := time.Duration(intFrom(in.Params, "timeout_ms", 100)) * time.Millisecond
	if limit <= 0 {
		limit = 100 * time.Millisecond
	}
	runCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	inputs := map[string]float64{}
	if raw, ok := in.Params["inputs"].(map[string]float64); ok {
		for k, v := range raw {
			inputs[k] = v
		}
	}
	steps := 0
	for _, line := range strings.Split(program, "\n") {
		if err := runCtx.Err(); err != nil {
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
		if name == "" || len(name) > maxNameLen {
			out.Errors["script"] = "invalid variable name"
			return out, nil
		}
		if !validName(name) {
			out.Errors["script"] = "invalid variable name: " + name
			return out, nil
		}
		if _, exists := out.Values[name]; !exists && len(out.Values) >= maxOutput {
			out.Errors["script"] = "output variable limit exceeded"
			return out, nil
		}
		expr := strings.TrimSpace(parts[1])
		if len(expr) > maxExprLen {
			out.Errors["script"] = "expression too long"
			return out, nil
		}
		value, err := evalExpr(runCtx, expr, inputs, out.Values, &steps, maxSteps, 0)
		if err != nil {
			out.Errors["script"] = err.Error()
			return out, nil
		}
		out.Values[name] = value
		inputs[name] = value
	}
	return out, nil
}

func validName(name string) bool {
	for i, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r == '_':
		case i > 0 && r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}

func evalExpr(ctx context.Context, expr string, inputs map[string]float64, out map[string]any, steps *int, maxSteps, depth int) (float64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if depth > maxDepth {
		return 0, errors.New("scriptmacro: expression nesting too deep")
	}
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return 0, errors.New("scriptmacro: empty expression")
	}
	// Lowest precedence first: + and -, then *.
	for _, ops := range []string{"+-", "*"} {
		if idx := lastTopLevelOp(expr, ops); idx > 0 {
			*steps++
			if *steps > maxSteps {
				return 0, errors.New("scriptmacro: step limit exceeded")
			}
			left, err := evalExpr(ctx, expr[:idx], inputs, out, steps, maxSteps, depth+1)
			if err != nil {
				return 0, err
			}
			right, err := evalExpr(ctx, expr[idx+1:], inputs, out, steps, maxSteps, depth+1)
			if err != nil {
				return 0, err
			}
			switch expr[idx] {
			case '+':
				return left + right, nil
			case '-':
				return left - right, nil
			case '*':
				return left * right, nil
			}
		}
	}
	return operand(expr, inputs, out)
}

// lastTopLevelOp returns the rightmost operator index outside the leading
// position. The language has no parentheses, so every occurrence is top level.
func lastTopLevelOp(expr, ops string) int {
	for i := len(expr) - 1; i > 0; i-- {
		if strings.ContainsRune(ops, rune(expr[i])) {
			return i
		}
	}
	return -1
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
	f, err := strconv.ParseFloat(token, 64)
	if err != nil {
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
