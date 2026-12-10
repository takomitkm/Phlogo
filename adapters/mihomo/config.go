package mihomo

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"time"
)

// Config is the agent configuration.
type Config struct {
	Controller string `json:"controller"`
	Secret     string `json:"secret"`
	LiveGroup  string `json:"live_group"`
	// MeasureGroup is a dedicated Selector group used only for probing. It must
	// not be the live group unless AllowSameGroup is set.
	MeasureGroup string `json:"measure_group"`
	// MeasureSocks is the SOCKS listener bound to MeasureGroup.
	MeasureSocks string `json:"measure_socks"`
	// Manage applies the recommendation to LiveGroup through the controller.
	Manage bool `json:"manage"`

	Workload    string `json:"workload"`
	Target      string `json:"target"`
	DownloadURL string `json:"download_url"`
	// UDPTarget is a host:port for game_udp probes. Required for game_udp.
	UDPTarget string `json:"udp_target"`
	// UDPMode is "stun" to send STUN binding requests, empty for plain echo probes.
	UDPMode string `json:"udp_mode"`
	Include string `json:"include"`
	Exclude string `json:"exclude"`
	Nodes   int    `json:"nodes"`

	IntervalSeconds int `json:"interval_seconds"`
	Repeats         int `json:"repeats"`
	TimeoutSeconds  int `json:"timeout_seconds"`

	SwitchMargin       float64 `json:"switch_margin"`
	MinDwellSeconds    int     `json:"min_dwell_seconds"`
	CooldownSeconds    int     `json:"cooldown_seconds"`
	Confirmations      int     `json:"confirmations"`
	FailureThreshold   int     `json:"failure_threshold"`
	RecoveryThreshold  int     `json:"recovery_threshold"`
	TopN               int     `json:"top_n"`
	MaxAgeSeconds      int     `json:"max_age_seconds"`
	DecisionTTLSeconds int     `json:"decision_ttl_seconds"`

	// Listen enables the local read-only API, for example 127.0.0.1:18080.
	Listen string `json:"listen"`
	Token  string `json:"token"`
	// DataPath optionally persists runs and recommendations.
	DataPath string `json:"data_path"`
	// AllowLocal permits loopback/private probe targets (demo/test only).
	AllowLocal bool `json:"allow_local"`
	// AllowSameGroup permits measurement through the live group (disruptive).
	AllowSameGroup bool `json:"allow_same_group"`
}

// DefaultConfig returns safe defaults.
func DefaultConfig() Config {
	return Config{
		Controller: "http://127.0.0.1:9090", LiveGroup: "", MeasureGroup: "__phlogo_measure",
		MeasureSocks: "127.0.0.1:17898", Manage: false,
		Workload: "general_vpn", Target: "https://www.gstatic.com/generate_204",
		Exclude: "剩余流量|套餐到期|距离下次", IntervalSeconds: 60, Repeats: 3, TimeoutSeconds: 10,
		SwitchMargin: 0.15, MinDwellSeconds: 30, CooldownSeconds: 30, Confirmations: 2,
		FailureThreshold: 3, RecoveryThreshold: 2, TopN: 3, MaxAgeSeconds: 180, DecisionTTLSeconds: 60,
	}
}

// Load reads a JSON configuration over the defaults.
func Load(path string) (Config, error) {
	cfg := DefaultConfig()
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate checks the configuration.
func (c Config) Validate() error {
	if c.Controller == "" {
		return errors.New("controller is required")
	}
	if c.LiveGroup == "" {
		return errors.New("live_group is required")
	}
	if c.MeasureGroup == "" {
		return errors.New("measure_group is required")
	}
	if c.MeasureGroup == c.LiveGroup && !c.AllowSameGroup {
		return errors.New("measure_group must differ from live_group (set allow_same_group only for tests)")
	}
	if _, _, err := net.SplitHostPort(c.MeasureSocks); err != nil {
		return fmt.Errorf("measure_socks: %w", err)
	}
	if c.IntervalSeconds < 10 {
		return errors.New("interval_seconds must be >= 10")
	}
	if c.Repeats < 1 || c.TimeoutSeconds < 1 {
		return errors.New("repeats and timeout_seconds must be >= 1")
	}
	if c.Nodes < 0 {
		return errors.New("nodes must be >= 0")
	}
	if c.TopN < 1 || c.Confirmations < 1 || c.FailureThreshold < 1 || c.RecoveryThreshold < 1 {
		return errors.New("top_n and thresholds must be >= 1")
	}
	if c.MaxAgeSeconds < 1 || c.DecisionTTLSeconds < 1 {
		return errors.New("max_age_seconds and decision_ttl_seconds must be >= 1")
	}
	if c.MinDwellSeconds < 0 || c.CooldownSeconds < 0 {
		return errors.New("dwell/cooldown must be non-negative")
	}
	if c.SwitchMargin < 0 || c.SwitchMargin > 1 {
		return errors.New("switch_margin must be within [0,1]")
	}
	if c.Workload == "game_udp" && c.UDPTarget == "" {
		return errors.New("udp_target is required for workload game_udp")
	}
	if (c.Workload == "streaming" || c.Workload == "download") && c.DownloadURL == "" {
		return errors.New("download_url is required for streaming/download workloads")
	}
	if c.Listen != "" {
		if c.Token == "" {
			return errors.New("token is required when listen is enabled")
		}
		if !loopbackListen(c.Listen) {
			return errors.New("listen must bind to loopback for the local API")
		}
	}
	return nil
}

// Interval converts the configured interval.
func (c Config) Interval() time.Duration { return time.Duration(c.IntervalSeconds) * time.Second }

// Timeout converts the per-path timeout.
func (c Config) Timeout() time.Duration { return time.Duration(c.TimeoutSeconds) * time.Second }

func loopbackListen(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
