// Package config loads Phlogo Core runtime configuration from a JSON file.
// It intentionally has no dependency on proxy engines or credentials.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

// Config is the Core runtime configuration.
type Config struct {
	Storage   StorageConfig   `json:"storage"`
	Scheduler SchedulerConfig `json:"scheduler"`
	Measure   MeasureConfig   `json:"measurement"`
	Scoring   ScoringConfig   `json:"scoring"`
	Selection SelectionConfig `json:"selection"`
}

type StorageConfig struct {
	Path          string `json:"path"`
	MaxAgeMinutes int    `json:"max_age_minutes"`
	MaxRecords    int    `json:"max_records"`
}
type SchedulerConfig struct {
	GlobalLimit  int `json:"global_limit"`
	PerNodeLimit int `json:"per_node_limit"`
	MaxRetries   int `json:"max_retries"`
}
type MeasureConfig struct {
	LatencyURL     string `json:"latency_url"`
	DownloadURL    string `json:"download_url"`
	UploadURL      string `json:"upload_url"`
	UploadBytes    int    `json:"upload_bytes"`
	UDPServer      string `json:"udp_server"`
	STUNServer     string `json:"stun_server"`
	GeoIPURL       string `json:"geoip_url"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	ScriptMaxSteps int    `json:"script_max_steps"`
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

// Default returns production-safe defaults.
func Default() Config {
	return Config{
		Storage:   StorageConfig{Path: "data/phlogo-history.json", MaxAgeMinutes: 14 * 24 * 60, MaxRecords: 100000},
		Scheduler: SchedulerConfig{GlobalLimit: 16, PerNodeLimit: 2, MaxRetries: 1},
		Measure:   MeasureConfig{TimeoutSeconds: 5, UploadBytes: 64 * 1024, ScriptMaxSteps: 100000},
		Scoring:   ScoringConfig{MinSamples: 1, Weights: map[string]float64{}},
		Selection: SelectionConfig{MinScore: 0, MinSamples: 1, SwitchMargin: 0.05, Confirmations: 2, CooldownSeconds: 60, KeepCurrentIfHealthy: true},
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
	if c.Scheduler.GlobalLimit < 1 || c.Scheduler.PerNodeLimit < 1 {
		return errors.New("config: scheduler limits must be >= 1")
	}
	if c.Measure.TimeoutSeconds < 1 {
		return errors.New("config: measurement.timeout_seconds must be >= 1")
	}
	if c.Selection.Confirmations < 1 {
		return errors.New("config: selection.confirmations must be >= 1")
	}
	return nil
}

// Cooldown converts the configured cooldown.
func (c SelectionConfig) Cooldown() time.Duration {
	return time.Duration(c.CooldownSeconds) * time.Second
}
