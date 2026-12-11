// Package config loads PhlogoGnosis Core runtime configuration from a JSON file.
// It intentionally has no dependency on proxy engines or credentials.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/takomitkm/PhlogoGnosis/security"
)

// Config is the Core runtime configuration.
type Config struct {
	Storage   StorageConfig   `json:"storage"`
	Scheduler SchedulerConfig `json:"scheduler"`
	Measure   MeasureConfig   `json:"measurement"`
	Scoring   ScoringConfig   `json:"scoring"`
	Selection SelectionConfig `json:"selection"`
	Security  SecurityConfig  `json:"security"`
	Budget    BudgetConfig    `json:"budget"`
	Decision  DecisionConfig  `json:"decision"`
	Power     PowerConfig     `json:"power"`
}

type StorageConfig struct {
	Path             string `json:"path"`
	MaxAgeMinutes    int    `json:"max_age_minutes"`
	MaxRecords       int    `json:"max_records"`
	AuxMaxAgeMinutes int    `json:"aux_max_age_minutes"`
	AuxMaxRecords    int    `json:"aux_max_records"`
}

type SchedulerConfig struct {
	GlobalLimit           int `json:"global_limit"`
	PerNodeLimit          int `json:"per_node_limit"`
	PerPathLimit          int `json:"per_path_limit"`
	HeavyLimit            int `json:"heavy_limit"`
	MaxRetries            int `json:"max_retries"`
	DefaultTimeoutSeconds int `json:"default_timeout_seconds"`
	MaxResults            int `json:"max_results"`
	IdleTimeoutSeconds    int `json:"idle_timeout_seconds"`
	FreshForSeconds       int `json:"fresh_for_seconds"`
	MaxIntervalSeconds    int `json:"max_interval_seconds"`
}

type MeasureConfig struct {
	LatencyURL     string `json:"latency_url"`
	DownloadURL    string `json:"download_url"`
	UploadURL      string `json:"upload_url"`
	UploadBytes    int    `json:"upload_bytes"`
	MaxBytes       int    `json:"max_bytes"`
	MaxDurationMS  int    `json:"max_duration_ms"`
	UDPServer      string `json:"udp_server"`
	STUNServer     string `json:"stun_server"`
	STUNAltServer  string `json:"stun_alt_server"`
	GeoIPURL       string `json:"geoip_url"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	ScriptMaxSteps int    `json:"script_max_steps"`
	RepeatCount    int    `json:"repeat_count"`
}

type ScoringConfig struct {
	MinSamples int                `json:"min_samples"`
	Weights    map[string]float64 `json:"weights"`
}

type SelectionConfig struct {
	MinScore             float64 `json:"min_score"`
	MinSamples           int     `json:"min_samples"`
	SwitchMargin         float64 `json:"switch_margin"`
	Confirmations        int     `json:"confirmations"`
	CooldownSeconds      int     `json:"cooldown_seconds"`
	KeepCurrentIfHealthy bool    `json:"keep_current_if_healthy"`
}

type SecurityConfig struct {
	AllowLoopback     bool     `json:"allow_loopback"`
	AllowPrivate      bool     `json:"allow_private"`
	AllowLinkLocal    bool     `json:"allow_link_local"`
	AllowUnresolvable bool     `json:"allow_unresolvable"`
	AllowedHosts      []string `json:"allowed_hosts"`
	DeniedHosts       []string `json:"denied_hosts"`
	DeniedCIDRs       []string `json:"denied_cidrs"`
	AllowedPorts      []int    `json:"allowed_ports"`
}

type BudgetConfig struct {
	DayBytes     int64 `json:"day_bytes"`
	PerPathBytes int64 `json:"per_path_bytes"`
	WindowHours  int   `json:"window_hours"`
}

type DecisionConfig struct {
	MinConfidence            float64 `json:"min_confidence"`
	SwitchMargin             float64 `json:"switch_margin"`
	MinDwellSeconds          int     `json:"min_dwell_seconds"`
	CooldownSeconds          int     `json:"cooldown_seconds"`
	Confirmations            int     `json:"confirmations"`
	FailureThreshold         int     `json:"failure_threshold"`
	RecoveryThreshold        int     `json:"recovery_threshold"`
	ExplorationLimit         int     `json:"exploration_limit"`
	MaxObservationAgeSeconds int     `json:"max_observation_age_seconds"`
	TopN                     int     `json:"top_n"`
	DecisionTTLSeconds       int     `json:"decision_ttl_seconds"`
}

// PowerConfig controls the host-reported low-power profile. It is disabled by
// default; when disabled the scheduler behaves exactly as before the feature.
type PowerConfig struct {
	Enabled                bool `json:"enabled"`
	MaxAgeSeconds          int  `json:"max_age_seconds"`
	LowBatteryPercent      int  `json:"low_battery_percent"`
	CriticalBatteryPercent int  `json:"critical_battery_percent"`
	Confirmations          int  `json:"confirmations"`
}

// Default returns production-safe defaults. History retention is conservative
// (90 days) rather than aggressive; zero still disables pruning entirely.
func Default() Config {
	return Config{
		Storage: StorageConfig{
			Path: "data/phlogognosis-history.json", MaxAgeMinutes: 90 * 24 * 60, MaxRecords: 500000,
			AuxMaxAgeMinutes: 90 * 24 * 60, AuxMaxRecords: 100000,
		},
		Scheduler: SchedulerConfig{
			GlobalLimit: 8, PerNodeLimit: 2, PerPathLimit: 2, HeavyLimit: 1, MaxRetries: 1,
			DefaultTimeoutSeconds: 5, MaxResults: 1000, IdleTimeoutSeconds: 900,
			FreshForSeconds: 60, MaxIntervalSeconds: 600,
		},
		Measure: MeasureConfig{
			TimeoutSeconds: 5, UploadBytes: 64 * 1024, MaxBytes: 256 * 1024, MaxDurationMS: 4000,
			ScriptMaxSteps: 1000, RepeatCount: 3,
		},
		Scoring: ScoringConfig{MinSamples: 1, Weights: map[string]float64{}},
		Selection: SelectionConfig{
			MinScore: 0, MinSamples: 1, SwitchMargin: 0.05, Confirmations: 2,
			CooldownSeconds: 60, KeepCurrentIfHealthy: true,
		},
		Security: SecurityConfig{
			DeniedCIDRs: []string{"169.254.169.254/32", "100.100.100.200/32", "fd00:ec2::254/128"},
		},
		Budget: BudgetConfig{DayBytes: 50 << 20, PerPathBytes: 8 << 20, WindowHours: 24},
		Decision: DecisionConfig{
			MinConfidence: 0.3, SwitchMargin: 0.15, MinDwellSeconds: 30, CooldownSeconds: 30,
			Confirmations: 2, FailureThreshold: 3, RecoveryThreshold: 2, ExplorationLimit: 1,
			MaxObservationAgeSeconds: 180, TopN: 3, DecisionTTLSeconds: 60,
		},
		Power: PowerConfig{
			Enabled: false, MaxAgeSeconds: 300, LowBatteryPercent: 20,
			CriticalBatteryPercent: 5, Confirmations: 3,
		},
	}
}

// Load reads a JSON config file, applying defaults first.
func Load(path string) (Config, error) {
	cfg := Default()
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("config: read %q: %w", path, err)
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("config: parse %q: %w", path, err)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks configuration invariants.
func (c Config) Validate() error {
	if c.Storage.Path == "" {
		return errors.New("config: storage.path is required")
	}
	if c.Storage.MaxAgeMinutes < 0 || c.Storage.MaxRecords < 0 || c.Storage.AuxMaxAgeMinutes < 0 || c.Storage.AuxMaxRecords < 0 {
		return errors.New("config: storage retention values must be non-negative")
	}
	if c.Scheduler.GlobalLimit < 1 || c.Scheduler.PerNodeLimit < 1 || c.Scheduler.PerPathLimit < 1 {
		return errors.New("config: scheduler limits must be >= 1")
	}
	if c.Scheduler.HeavyLimit < 1 || c.Scheduler.HeavyLimit > c.Scheduler.GlobalLimit {
		return errors.New("config: scheduler.heavy_limit must be within [1, global_limit]")
	}
	if c.Scheduler.DefaultTimeoutSeconds < 1 || c.Scheduler.MaxResults < 1 {
		return errors.New("config: scheduler timeout and max_results must be >= 1")
	}
	if c.Measure.TimeoutSeconds < 1 || c.Measure.MaxBytes < 1 || c.Measure.MaxDurationMS < 1 {
		return errors.New("config: measurement timeout, max_bytes and max_duration_ms must be >= 1")
	}
	if c.Measure.ScriptMaxSteps < 1 {
		return errors.New("config: measurement.script_max_steps must be >= 1")
	}
	if c.Selection.Confirmations < 1 {
		return errors.New("config: selection.confirmations must be >= 1")
	}
	if c.Budget.DayBytes < 0 || c.Budget.PerPathBytes < 0 || c.Budget.WindowHours < 0 {
		return errors.New("config: budget values must be non-negative")
	}
	if c.Decision.MinConfidence < 0 || c.Decision.MinConfidence > 1 {
		return errors.New("config: decision.min_confidence must be within [0,1]")
	}
	if c.Decision.SwitchMargin < 0 || c.Decision.SwitchMargin > 1 {
		return errors.New("config: decision.switch_margin must be within [0,1]")
	}
	if c.Decision.Confirmations < 1 || c.Decision.FailureThreshold < 1 || c.Decision.RecoveryThreshold < 1 {
		return errors.New("config: decision thresholds must be >= 1")
	}
	if c.Decision.TopN < 1 || c.Decision.ExplorationLimit < 0 || c.Decision.DecisionTTLSeconds < 1 {
		return errors.New("config: decision top_n/ttl must be valid")
	}
	if c.Decision.MaxObservationAgeSeconds < 0 || c.Decision.MinDwellSeconds < 0 || c.Decision.CooldownSeconds < 0 {
		return errors.New("config: decision durations must be non-negative")
	}
	if c.Power.Enabled {
		if c.Power.MaxAgeSeconds < 1 {
			return errors.New("config: power.max_age_seconds must be >= 1 when enabled")
		}
		if c.Power.LowBatteryPercent < 0 || c.Power.LowBatteryPercent > 100 ||
			c.Power.CriticalBatteryPercent < 0 || c.Power.CriticalBatteryPercent > 100 {
			return errors.New("config: power battery thresholds must be within [0,100]")
		}
		if c.Power.CriticalBatteryPercent > c.Power.LowBatteryPercent {
			return errors.New("config: power.critical_battery_percent must not exceed low_battery_percent")
		}
		if c.Power.Confirmations < 1 {
			return errors.New("config: power.confirmations must be >= 1 when enabled")
		}
	}
	return c.Security.Policy().Validate()
}

// Policy converts the security config into a target policy.
func (c SecurityConfig) Policy() security.Policy {
	return security.Policy{
		AllowLoopback: c.AllowLoopback, AllowPrivate: c.AllowPrivate,
		AllowLinkLocal: c.AllowLinkLocal, AllowUnresolvable: c.AllowUnresolvable,
		AllowedHosts: c.AllowedHosts, DeniedHosts: c.DeniedHosts,
		DeniedCIDRs: c.DeniedCIDRs, AllowedPorts: c.AllowedPorts,
	}
}

// Cooldown converts the configured cooldown.
func (c SelectionConfig) Cooldown() time.Duration {
	return time.Duration(c.CooldownSeconds) * time.Second
}

// StorageMaxAge converts the configured retention.
func (c StorageConfig) MaxAge() time.Duration {
	return time.Duration(c.MaxAgeMinutes) * time.Minute
}

// AuxMaxAge converts the configured auxiliary retention.
func (c StorageConfig) AuxMaxAge() time.Duration {
	return time.Duration(c.AuxMaxAgeMinutes) * time.Minute
}

// Timeout converts the scheduler default timeout.
func (c SchedulerConfig) Timeout() time.Duration {
	return time.Duration(c.DefaultTimeoutSeconds) * time.Second
}

// IdleTimeout converts the idle suspension window.
func (c SchedulerConfig) IdleTimeout() time.Duration {
	return time.Duration(c.IdleTimeoutSeconds) * time.Second
}

// FreshFor converts the lazy probing freshness window.
func (c SchedulerConfig) FreshFor() time.Duration {
	return time.Duration(c.FreshForSeconds) * time.Second
}

// MaxInterval converts the adaptive interval ceiling.
func (c SchedulerConfig) MaxInterval() time.Duration {
	return time.Duration(c.MaxIntervalSeconds) * time.Second
}

// BudgetWindow converts the budget window.
func (c BudgetConfig) BudgetWindow() time.Duration {
	return time.Duration(c.WindowHours) * time.Hour
}
