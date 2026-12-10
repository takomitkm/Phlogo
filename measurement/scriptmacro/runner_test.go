package scriptmacro_test

import (
	"context"
	"strings"
	"testing"

	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/measurement/scriptmacro"
)

func run(t *testing.T, params map[string]any) measurement.MacroOutput {
	t.Helper()
	out, err := scriptmacro.Runner{}.Execute(context.Background(), measurement.MacroInput{Params: params})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestOperatorPrecedence(t *testing.T) {
	out := run(t, map[string]any{"program": "a := 1 + 2 * 3"})
	if out.Values["a"] != 7.0 {
		t.Fatalf("a = %v errors=%v", out.Values["a"], out.Errors)
	}
	out = run(t, map[string]any{"program": "a := 10 - 2 - 3"})
	if out.Values["a"] != 5.0 {
		t.Fatalf("left associativity broken: %v", out.Values["a"])
	}
}

func TestInputsAreUsable(t *testing.T) {
	out := run(t, map[string]any{"program": "score := rtt * 0.5", "inputs": map[string]float64{"rtt": 40}})
	if out.Values["score"] != 20.0 {
		t.Fatalf("score = %v errors=%v", out.Values["score"], out.Errors)
	}
}

func TestStepLimit(t *testing.T) {
	out := run(t, map[string]any{"program": "a := 1 + 2 + 3 + 4", "max_steps": 2})
	if !strings.Contains(out.Errors["script"], "step limit") {
		t.Fatalf("errors = %v", out.Errors)
	}
}

func TestOutputLimit(t *testing.T) {
	out := run(t, map[string]any{"program": "a := 1\nb := 2", "max_output_vars": 1})
	if !strings.Contains(out.Errors["script"], "output variable limit") {
		t.Fatalf("errors = %v", out.Errors)
	}
}

func TestNestingLimit(t *testing.T) {
	program := "a := " + strings.Repeat("1+", 40) + "1"
	out := run(t, map[string]any{"program": program})
	if !strings.Contains(out.Errors["script"], "too deep") {
		t.Fatalf("errors = %v", out.Errors)
	}
}

func TestRejectsCallsAndBadNames(t *testing.T) {
	out := run(t, map[string]any{"program": "a := exec('rm -rf /')"})
	if out.Errors["script"] == "" {
		t.Fatal("function call must be rejected")
	}
	out = run(t, map[string]any{"program": "bad-name := 1"})
	if out.Errors["script"] == "" {
		t.Fatal("bad variable name must be rejected")
	}
	out = run(t, map[string]any{"program": "a := " + strings.Repeat("9", 600)})
	if out.Errors["script"] == "" {
		t.Fatal("oversized expression must be rejected")
	}
}
