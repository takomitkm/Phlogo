package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/engine"
	"github.com/takomitkm/PhlogoGnosis/measurement"
)

func intPtr(v int) *int    { return &v }
func boolPtr(v bool) *bool { return &v }

func powerState(battery int, charging bool, radio engine.PowerRadio, metered bool, at time.Time) engine.PowerState {
	return engine.PowerState{
		BatteryPercent: intPtr(battery),
		Charging:       boolPtr(charging),
		Radio:          radio,
		Metered:        boolPtr(metered),
		ReportedAt:     at,
	}
}

func TestDerivePowerProfile(t *testing.T) {
	now := time.Now().UTC()
	cfg := DefaultPowerConfig()
	cfg.Enabled = true
	cases := []struct {
		name  string
		state engine.PowerState
		want  PowerProfile
	}{
		{"healthy", powerState(80, false, engine.PowerRadioWifi, false, now), PowerProfileNormal},
		{"charging", powerState(3, true, engine.PowerRadioWifi, false, now), PowerProfileNormal},
		{"low", powerState(15, false, engine.PowerRadioWifi, false, now), PowerProfileLow},
		{"critical", powerState(3, false, engine.PowerRadioWifi, false, now), PowerProfileCritical},
		{"metered", powerState(80, false, engine.PowerRadioCellular, true, now), PowerProfileMetered},
		{"offline", engine.PowerState{BatteryPercent: intPtr(80), Charging: boolPtr(false), Radio: engine.PowerRadioNone, Metered: boolPtr(false), ReportedAt: now}, PowerProfileOffline},
		{"battery unknown is not healthy", engine.PowerState{Radio: engine.PowerRadioWifi, Metered: boolPtr(false), ReportedAt: now}, PowerProfileUnknown},
		{"metered unknown is not healthy", engine.PowerState{BatteryPercent: intPtr(80), Charging: boolPtr(false), Radio: engine.PowerRadioWifi, ReportedAt: now}, PowerProfileUnknown},
		{"radio unknown is not healthy", powerState(80, false, engine.PowerRadioUnknown, false, now), PowerProfileUnknown},
		{"stale", powerState(80, false, engine.PowerRadioWifi, false, now.Add(-time.Hour)), PowerProfileUnknown},
		{"missing timestamp", engine.PowerState{Radio: engine.PowerRadioWifi, Metered: boolPtr(false)}, PowerProfileUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reason := derivePowerProfile(tc.state, cfg, now)
			if got != tc.want {
				t.Fatalf("profile = %s (%s), want %s", got, reason, tc.want)
			}
			if reason == "" {
				t.Fatal("every profile decision must carry a reason")
			}
		})
	}
}

func TestPowerProfileHysteresis(t *testing.T) {
	now := time.Now().UTC()
	cfg := DefaultPowerConfig()
	cfg.Enabled = true
	cfg.Confirmations = 3
	pc := newPowerController(cfg)
	if got := pc.Profile(); got != PowerProfileNormal {
		t.Fatalf("initial profile = %s", got)
	}
	// Escalation to critical is immediate.
	profile, _, _ := pc.Update(powerState(3, false, engine.PowerRadioWifi, false, now), now)
	if profile != PowerProfileCritical {
		t.Fatalf("critical escalation must be immediate, got %s", profile)
	}
	// Recovery to normal requires three consecutive confirmations.
	for i := 0; i < 2; i++ {
		profile, _, _ = pc.Update(powerState(80, false, engine.PowerRadioWifi, false, now), now)
		if profile != PowerProfileCritical {
			t.Fatalf("de-escalation before quorum must stay critical, got %s", profile)
		}
	}
	profile, _, changed := pc.Update(powerState(80, false, engine.PowerRadioWifi, false, now), now)
	if profile != PowerProfileNormal || !changed {
		t.Fatalf("third confirmation must switch to normal, got %s changed=%v", profile, !changed)
	}
	// Unknown input (battery missing) keeps the current profile instead of
	// assuming a healthy state.
	profile, _, _ = pc.Update(engine.PowerState{Radio: engine.PowerRadioWifi, Metered: boolPtr(false), ReportedAt: now}, now)
	if profile != PowerProfileNormal {
		t.Fatalf("unknown input must keep current profile, got %s", profile)
	}
}

func TestPowerPolicyMapping(t *testing.T) {
	normal := PowerPolicyFor(PowerProfileNormal)
	if normal.IntervalMultiplier != 1 || normal.BudgetScale != 1 || !normal.AllowHeavy || normal.Suspend {
		t.Fatalf("normal policy = %+v", normal)
	}
	low := PowerPolicyFor(PowerProfileLow)
	if low.IntervalMultiplier <= 1 || low.BudgetScale >= 1 || low.AllowHeavy || low.Suspend {
		t.Fatalf("low policy = %+v", low)
	}
	critical := PowerPolicyFor(PowerProfileCritical)
	if critical.IntervalMultiplier <= low.IntervalMultiplier || critical.BudgetScale >= low.BudgetScale || critical.AllowHeavy {
		t.Fatalf("critical policy = %+v", critical)
	}
	if !PowerPolicyFor(PowerProfileOffline).Suspend {
		t.Fatal("offline profile must suspend periodic probing")
	}
}

func TestScaleSizeParamsNeverIncreases(t *testing.T) {
	params := map[string]any{"max_bytes": 1000, "upload_bytes": int64(2000), "other": 5}
	scaled := scaleSizeParams(params, 0.5)
	if scaled["max_bytes"] != 500 || scaled["upload_bytes"] != int64(1000) {
		t.Fatalf("scaled params = %#v", scaled)
	}
	if params["max_bytes"] != 1000 {
		t.Fatal("original params must not be mutated")
	}
	unchanged := scaleSizeParams(params, 1)
	if unchanged["max_bytes"] != 1000 {
		t.Fatalf("scale 1 must not change values: %#v", unchanged)
	}
}

func TestBudgetScaleTightensHardLimit(t *testing.T) {
	b := measurement.NewBudget(1000, 1000, time.Hour)
	b.SetScale(0.5)
	if err := b.Acquire("p", 600); err == nil {
		t.Fatal("scaled budget must reject 600 of 1000")
	}
	if err := b.Acquire("p", 400); err != nil {
		t.Fatalf("400 within scaled limit must pass: %v", err)
	}
	b.SetScale(1)
	if err := b.Acquire("p", 500); err != nil {
		t.Fatalf("restored budget must accept 500 after 400: %v", err)
	}
	if err := b.Acquire("p", 200); err == nil {
		t.Fatal("hard limit 1000 must still reject 1100")
	}
}

func TestSchedulerOfflineProfileSuspendsPeriodic(t *testing.T) {
	h := newPeriodicHarness(t)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = h.s.Close(ctx)
	}()
	cfg := DefaultPowerConfig()
	cfg.Enabled = true
	cfg.Confirmations = 1
	h.s.WithPowerConfig(cfg)
	state := engine.PowerState{
		BatteryPercent: intPtr(80), Charging: boolPtr(false), Radio: engine.PowerRadioNone,
		Metered: boolPtr(false), ReportedAt: h.s.now(),
	}
	if err := h.s.UpdatePowerState(state); err != nil {
		t.Fatal(err)
	}
	if got := h.s.PowerProfile(); got != PowerProfileOffline {
		t.Fatalf("profile = %s", got)
	}
	spec := h.spec("periodic-offline")
	if _, err := h.s.SchedulePeriodic(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	time.Sleep(60 * time.Millisecond)
	if got := h.macro.calls.Load(); got != 0 {
		t.Fatalf("offline profile must suspend periodic probing, calls = %d", got)
	}
	// A healthy snapshot restores probing; confirmations=1 applies immediately.
	healthy := powerState(80, false, engine.PowerRadioWifi, false, h.s.now())
	if err := h.s.UpdatePowerState(healthy); err != nil {
		t.Fatal(err)
	}
	h.s.Trigger("periodic-offline")
	waitCalls(t, &h.macro.calls, 1, time.Second)
}

func TestSchedulerLowPowerRejectsHeavyJob(t *testing.T) {
	h := newPeriodicHarness(t)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = h.s.Close(ctx)
	}()
	cfg := DefaultPowerConfig()
	cfg.Enabled = true
	cfg.Confirmations = 1
	h.s.WithPowerConfig(cfg)
	if err := h.s.UpdatePowerState(powerState(10, false, engine.PowerRadioWifi, false, h.s.now())); err != nil {
		t.Fatal(err)
	}
	job := Job{ID: "heavy-low-power", NodeID: h.node.ID, Generation: 1, Matrices: []string{"COUNT"}, Cost: CostHeavy}
	if err := h.s.Submit(context.Background(), job, h.snap); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := h.s.WaitIdle(ctx); err != nil {
		t.Fatal(err)
	}
	res, ok := h.s.Result("heavy-low-power")
	if !ok || res.Status != StatusCanceled {
		t.Fatalf("heavy job must be canceled under low power, got %+v ok=%v", res, ok)
	}
}

func TestSchedulerPowerStateValidation(t *testing.T) {
	h := newPeriodicHarness(t)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = h.s.Close(ctx)
	}()
	if err := h.s.UpdatePowerState(engine.PowerState{}); err == nil {
		t.Fatal("invalid state must be rejected")
	}
}
