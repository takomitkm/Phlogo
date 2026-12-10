package measurement

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
)

type stateMacro struct{ calls int }

func (m *stateMacro) ID() string { return "states" }
func (m *stateMacro) Execute(context.Context, MacroInput) (MacroOutput, error) {
	m.calls++
	return MacroOutput{
		Values: map[string]any{"m.ok": 1.5, "m.zero": 0.0},
		Errors: map[string]string{"m.fail": "boom"},
	}, nil
}

type unsupportedMacro struct{ calls int }

func (m *unsupportedMacro) ID() string { return "unsupported" }
func (m *unsupportedMacro) Execute(context.Context, MacroInput) (MacroOutput, error) {
	m.calls++
	return MacroOutput{}, ErrMetricUnsupported
}

func TestExecutorFourStatesAndProvenance(t *testing.T) {
	r := NewRegistry()
	macro := &stateMacro{}
	if err := r.RegisterMacro(macro); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"M_OK", "M_ZERO", "M_FAIL", "M_MISSING"} {
		if err := r.RegisterMatrix(Matrix{ID: id, Version: "1", Kind: ValueKindFloat, MacroID: "states", OutputKey: "m." + map[string]string{
			"M_OK": "ok", "M_ZERO": "zero", "M_FAIL": "fail", "M_MISSING": "missing",
		}[id]}); err != nil {
			t.Fatal(err)
		}
	}
	exec := NewExecutor(r)
	out, err := exec.Run(context.Background(), Request{
		PathID:       "11111111-1111-1111-1111-111111111111",
		PathRevision: "0123456789abcdef0123456789abcdef",
		Generation:   7,
		Matrices:     []string{"M_OK", "M_ZERO", "M_FAIL", "M_MISSING"},
		Target:       domain.TargetScope{Kind: domain.TargetEndpoint, Endpoint: &domain.Endpoint{Host: "example.com", Port: 443}},
		Scope:        domain.ScopePathEndToEnd,
		Protocol:     "tcp",
		Observer:     "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Results) != 4 || out.PathID == "" {
		t.Fatalf("results = %+v", out)
	}
	byMatrix := map[string]MatrixResult{}
	for _, res := range out.Results {
		byMatrix[res.MatrixID] = res
		if res.Provenance.PathID.String() != out.PathID {
			t.Fatalf("provenance path id = %q", res.Provenance.PathID)
		}
		if res.Provenance.Scope != domain.ScopePathEndToEnd {
			t.Fatalf("provenance scope = %q", res.Provenance.Scope)
		}
	}
	if got := byMatrix["M_OK"]; got.State != domain.MetricMeasured || got.Value != 1.5 {
		t.Fatalf("ok = %+v", got)
	}
	if got := byMatrix["M_ZERO"]; got.State != domain.MetricZero || got.Value != 0.0 {
		t.Fatalf("zero = %+v", got)
	}
	if got := byMatrix["M_FAIL"]; got.State != domain.MetricFailed || got.Value != nil || got.Err == "" {
		t.Fatalf("fail = %+v", got)
	}
	if got := byMatrix["M_MISSING"]; got.State != domain.MetricUnknown || got.Value != nil {
		t.Fatalf("missing = %+v", got)
	}
}

func TestExecutorUnsupportedCapabilitySkipsMacro(t *testing.T) {
	r := NewRegistry()
	macro := &stateMacro{}
	if err := r.RegisterMacro(macro); err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterMatrix(Matrix{ID: "M_PACKET", Version: "1", Kind: ValueKindFloat, MacroID: "states", OutputKey: "m.ok", RequiredCapability: "packet"}); err != nil {
		t.Fatal(err)
	}
	out, err := NewExecutor(r).Run(context.Background(), Request{NodeID: "n1", Matrices: []string{"M_PACKET"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Results) != 1 || out.Results[0].State != domain.MetricUnsupported {
		t.Fatalf("result = %+v", out.Results)
	}
	if macro.calls != 0 {
		t.Fatalf("macro must not run when capability is missing, calls=%d", macro.calls)
	}
}

func TestExecutorUnsupportedMacroError(t *testing.T) {
	r := NewRegistry()
	macro := &unsupportedMacro{}
	if err := r.RegisterMacro(macro); err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterMatrix(Matrix{ID: "M_U", Version: "1", Kind: ValueKindFloat, MacroID: "unsupported"}); err != nil {
		t.Fatal(err)
	}
	out, err := NewExecutor(r).Run(context.Background(), Request{NodeID: "n1", Matrices: []string{"M_U"}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Results[0].State != domain.MetricUnsupported {
		t.Fatalf("state = %q", out.Results[0].State)
	}
}

func TestBudgetLimitsAndRelease(t *testing.T) {
	b := NewBudget(100, 60, time.Hour)
	if err := b.Acquire("p1", 50); err != nil {
		t.Fatal(err)
	}
	if err := b.Acquire("p1", 20); err == nil {
		t.Fatal("per-path limit must reject")
	}
	if err := b.Acquire("p2", 50); err != nil {
		t.Fatalf("global has room for p2: %v", err)
	}
	if err := b.Acquire("p3", 1); err == nil {
		t.Fatal("global limit must reject")
	}
	b.Release("p1", 40)
	if got := b.UsedByPath("p1"); got != 10 {
		t.Fatalf("p1 used = %d", got)
	}
	if err := b.Acquire("p3", 40); err != nil {
		t.Fatalf("released bytes must be reusable: %v", err)
	}
	if b.Rejected() < 2 {
		t.Fatalf("rejected = %d", b.Rejected())
	}
}

func TestBudgetWindowReset(t *testing.T) {
	b := NewBudget(10, 10, time.Minute)
	base := time.Now().UTC()
	b.now = func() time.Time { return base }
	if err := b.Acquire("p", 10); err != nil {
		t.Fatal(err)
	}
	if err := b.Acquire("p", 1); !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("expected exhaustion, got %v", err)
	}
	b.now = func() time.Time { return base.Add(2 * time.Minute) }
	if err := b.Acquire("p", 10); err != nil {
		t.Fatalf("window reset must free budget: %v", err)
	}
}

func TestBudgetDisabled(t *testing.T) {
	b := NewBudget(0, 0, time.Hour)
	if err := b.Acquire("p", 1<<40); err != nil {
		t.Fatalf("disabled budget must allow: %v", err)
	}
	var nilBudget *Budget
	if err := nilBudget.Acquire("p", 1); err != nil {
		t.Fatal(err)
	}
}
