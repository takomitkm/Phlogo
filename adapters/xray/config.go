package xray

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"time"
)

// Config is the Xray agent configuration.
type Config struct {
	XrayBinary string `json:"xray_binary"`
	APIServer  string `json:"api_server"`
	Balancer   string `json:"balancer"`
	MapPath    string `json:"map_path"`
	LiveSocks  string `json:"live_socks"`
	Manage     bool   `json:"manage"`

	Workload    string `json:"workload"`
	Target      string `json:"target"`
	DownloadURL string `json:"download_url"`
	UDPTarget   string `json:"udp_target"`
	UDPMode     string `json:"udp_mode"`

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

	DataPath   string `json:"data_path"`
	AllowLocal bool   `json:"allow_local"`
	Listen     string `json:"listen"`
	Token      string `json:"token"`
}

// DefaultConfig returns safe defaults.
func DefaultConfig() Config {
	return Config{
		APIServer: "127.0.0.1:19097", Balancer: "phlogo-live", Manage: false,
		Workload: "general_vpn", Target: "https://www.gstatic.com/generate_204",
		IntervalSeconds: 60, Repeats: 3, TimeoutSeconds: 10,
		SwitchMargin: 0.15, MinDwellSeconds: 30, CooldownSeconds: 30, Confirmations: 2,
		FailureThreshold: 3, RecoveryThreshold: 2, TopN: 3, MaxAgeSeconds: 180, DecisionTTLSeconds: 60,
	}
}

// Load reads a JSON config over the defaults.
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

// Validate checks the config.
func (c Config) Validate() error {
	if c.XrayBinary == "" {
		return errors.New("xray_binary is required")
	}
	if c.APIServer == "" || c.Balancer == "" || c.MapPath == "" {
		return errors.New("api_server, balancer and map_path are required")
	}
	if _, _, err := net.SplitHostPort(c.LiveSocks); err != nil {
		return fmt.Errorf("live_socks: %w", err)
	}
	if c.IntervalSeconds < 10 || c.Repeats < 1 || c.TimeoutSeconds < 1 {
		return errors.New("interval_seconds >= 10, repeats >= 1, timeout_seconds >= 1")
	}
	if c.TopN < 1 || c.Confirmations < 1 || c.FailureThreshold < 1 || c.RecoveryThreshold < 1 {
		return errors.New("top_n and thresholds must be >= 1")
	}
	if c.MaxAgeSeconds < 1 || c.DecisionTTLSeconds < 1 {
		return errors.New("max_age_seconds and decision_ttl_seconds must be >= 1")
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

func (c Config) Interval() time.Duration { return time.Duration(c.IntervalSeconds) * time.Second }
func (c Config) Timeout() time.Duration  { return time.Duration(c.TimeoutSeconds) * time.Second }
