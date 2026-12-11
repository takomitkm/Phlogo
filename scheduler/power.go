package scheduler

import (
	"sync"
	"time"

	"github.com/takomitkm/PhlogoGnosis/engine"
)

// PowerProfile is the scheduler-visible power mode. It only changes probing
// cadence and budgets; it never changes host connection policy or keepalive.
type PowerProfile string

const (
	PowerProfileNormal   PowerProfile = "normal"
	PowerProfileLow      PowerProfile = "low_power"
	PowerProfileCritical PowerProfile = "critical"
	PowerProfileMetered  PowerProfile = "metered"
	PowerProfileOffline  PowerProfile = "offline"
	PowerProfileUnknown  PowerProfile = "unknown"
)

// PowerConfig enables the host-reported power profile. Enabled defaults to false:
// when disabled the scheduler behaves exactly as before this feature existed.
type PowerConfig struct {
	Enabled                bool
	MaxAge                 time.Duration
	LowBatteryPercent      int
	CriticalBatteryPercent int
	Confirmations          int
}

// DefaultPowerConfig keeps the feature off and uses conservative thresholds.
func DefaultPowerConfig() PowerConfig {
	return PowerConfig{
		Enabled:                false,
		MaxAge:                 5 * time.Minute,
		LowBatteryPercent:      20,
		CriticalBatteryPercent: 5,
		Confirmations:          3,
	}
}

// PowerPolicy is the concrete effect of one profile.
type PowerPolicy struct {
	IntervalMultiplier float64
	FreshForMultiplier float64
	AllowHeavy         bool
	BudgetScale        float64
	Suspend            bool
}

// PowerPolicyFor maps a profile to scheduler behavior. Unknown keeps the current
// behavior; it never assumes a healthy state.
func PowerPolicyFor(p PowerProfile) PowerPolicy {
	switch p {
	case PowerProfileLow:
		return PowerPolicy{IntervalMultiplier: 2, FreshForMultiplier: 3, AllowHeavy: false, BudgetScale: 0.5}
	case PowerProfileCritical:
		return PowerPolicy{IntervalMultiplier: 4, FreshForMultiplier: 6, AllowHeavy: false, BudgetScale: 0.25}
	case PowerProfileOffline:
		return PowerPolicy{IntervalMultiplier: 4, FreshForMultiplier: 6, AllowHeavy: false, BudgetScale: 0.25, Suspend: true}
	case PowerProfileMetered:
		return PowerPolicy{IntervalMultiplier: 1.5, FreshForMultiplier: 2, AllowHeavy: true, BudgetScale: 0.5}
	default:
		return PowerPolicy{IntervalMultiplier: 1, FreshForMultiplier: 1, AllowHeavy: true, BudgetScale: 1}
	}
}

func powerSeverity(p PowerProfile) int {
	switch p {
	case PowerProfileMetered:
		return 1
	case PowerProfileLow:
		return 2
	case PowerProfileCritical:
		return 3
	case PowerProfileOffline:
		return 4
	default:
		return 0
	}
}

// derivePowerProfile turns one host snapshot into a profile. Unknown or stale
// input yields PowerProfileUnknown with a reason; callers keep the current
// profile and never treat absence as "healthy".
func derivePowerProfile(state engine.PowerState, cfg PowerConfig, now time.Time) (PowerProfile, string) {
	if state.ReportedAt.IsZero() {
		return PowerProfileUnknown, "state has no timestamp"
	}
	if cfg.MaxAge > 0 && now.Sub(state.ReportedAt) > cfg.MaxAge {
		return PowerProfileUnknown, "state is stale"
	}
	if err := state.Validate(); err != nil {
		return PowerProfileUnknown, "state invalid: " + err.Error()
	}
	if state.Radio == engine.PowerRadioNone {
		return PowerProfileOffline, "radio is off"
	}
	if state.BatteryPercent != nil {
		battery := *state.BatteryPercent
		charging := state.Charging != nil && *state.Charging
		if !charging && battery <= cfg.CriticalBatteryPercent {
			return PowerProfileCritical, "battery at or below critical threshold"
		}
		if !charging && battery <= cfg.LowBatteryPercent {
			return PowerProfileLow, "battery at or below low threshold"
		}
	}
	if state.LowPowerMode != nil && *state.LowPowerMode {
		return PowerProfileLow, "host low-power mode is on"
	}
	if state.Metered != nil && *state.Metered {
		return PowerProfileMetered, "network is metered"
	}
	if state.BatteryPercent == nil {
		return PowerProfileUnknown, "battery percent unknown"
	}
	if state.Radio == engine.PowerRadioUnknown {
		return PowerProfileUnknown, "radio type unknown"
	}
	if state.Metered == nil {
		return PowerProfileUnknown, "metered flag unknown"
	}
	return PowerProfileNormal, "healthy"
}

type powerController struct {
	mu      sync.Mutex
	cfg     PowerConfig
	current PowerProfile
	pending PowerProfile
	wins    int
}

func newPowerController(cfg PowerConfig) *powerController {
	if cfg.MaxAge <= 0 {
		cfg.MaxAge = DefaultPowerConfig().MaxAge
	}
	if cfg.LowBatteryPercent <= 0 {
		cfg.LowBatteryPercent = DefaultPowerConfig().LowBatteryPercent
	}
	if cfg.CriticalBatteryPercent <= 0 {
		cfg.CriticalBatteryPercent = DefaultPowerConfig().CriticalBatteryPercent
	}
	if cfg.CriticalBatteryPercent > cfg.LowBatteryPercent {
		cfg.CriticalBatteryPercent = cfg.LowBatteryPercent
	}
	if cfg.Confirmations < 1 {
		cfg.Confirmations = 1
	}
	return &powerController{cfg: cfg, current: PowerProfileNormal}
}

// Update applies one host snapshot. Escalation to critical/offline is immediate;
// every other change needs cfg.Confirmations consecutive observations. Unknown
// input keeps the current profile.
func (c *powerController) Update(state engine.PowerState, now time.Time) (PowerProfile, string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.cfg.Enabled {
		return c.current, "power profile disabled", false
	}
	next, reason := derivePowerProfile(state, c.cfg, now)
	if next == PowerProfileUnknown {
		return c.current, reason, false
	}
	if next == c.current {
		c.pending, c.wins = "", 0
		return c.current, reason, false
	}
	escalation := powerSeverity(next) > powerSeverity(c.current) &&
		(next == PowerProfileCritical || next == PowerProfileOffline)
	if escalation {
		c.current = next
		c.pending, c.wins = "", 0
		return c.current, reason, true
	}
	if next == c.pending {
		c.wins++
	} else {
		c.pending = next
		c.wins = 1
	}
	if c.wins >= c.cfg.Confirmations {
		c.current = next
		c.pending, c.wins = "", 0
		return c.current, reason, true
	}
	return c.current, reason, false
}

func (c *powerController) Profile() PowerProfile {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.current
}

func (c *powerController) Policy() PowerPolicy {
	return PowerPolicyFor(c.Profile())
}

func (c *powerController) Config() PowerConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg
}
