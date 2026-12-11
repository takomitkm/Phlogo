package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultsAndLoad(t *testing.T) {
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"storage":{"path":"x.json"},"scheduler":{"global_limit":2,"per_node_limit":1},"measurement":{"timeout_seconds":3},"selection":{"confirmations":1}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Storage.Path != "x.json" || loaded.Scheduler.GlobalLimit != 2 || loaded.Selection.Confirmations != 1 {
		t.Fatalf("loaded = %+v", loaded)
	}
}

func TestInvalidConfigRejected(t *testing.T) {
	cfg := Default()
	cfg.Scheduler.GlobalLimit = 0
	if err := cfg.Validate(); err == nil {
		t.Fatalf("invalid scheduler limit must fail")
	}
}

func TestSecurityPolicyFromConfig(t *testing.T) {
	cfg := Default()
	if cfg.Security.Policy().AllowLoopback {
		t.Fatal("loopback must be denied by default")
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"storage":{"path":"x.json"},"security":{"allow_loopback":true,"allowed_hosts":[".example.com"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	p := loaded.Security.Policy()
	if !p.AllowLoopback || len(p.AllowedHosts) != 1 {
		t.Fatalf("policy = %+v", p)
	}
	if len(p.DeniedCIDRs) == 0 {
		t.Fatal("default metadata CIDRs must survive a partial security block")
	}
}

func TestInvalidBudgetAndDecisionRejected(t *testing.T) {
	cfg := Default()
	cfg.Budget.DayBytes = -1
	if err := cfg.Validate(); err == nil {
		t.Fatal("negative budget must fail")
	}
	cfg = Default()
	cfg.Decision.SwitchMargin = 1.5
	if err := cfg.Validate(); err == nil {
		t.Fatal("out-of-range switch margin must fail")
	}
	cfg = Default()
	cfg.Scheduler.HeavyLimit = cfg.Scheduler.GlobalLimit + 1
	if err := cfg.Validate(); err == nil {
		t.Fatal("heavy limit above global must fail")
	}
}

func TestPowerConfigValidationAndDefaultOff(t *testing.T) {
	cfg := Default()
	if cfg.Power.Enabled {
		t.Fatal("power profile must be disabled by default")
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("default power config must validate: %v", err)
	}
	cfg.Power.Enabled = true
	cfg.Power.CriticalBatteryPercent = cfg.Power.LowBatteryPercent + 1
	if err := cfg.Validate(); err == nil {
		t.Fatal("critical battery above low threshold must fail")
	}
	cfg = Default()
	cfg.Power.Enabled = true
	cfg.Power.Confirmations = 0
	if err := cfg.Validate(); err == nil {
		t.Fatal("enabled power profile requires at least one confirmation")
	}
	cfg = Default()
	cfg.Power.Enabled = true
	cfg.Power.MaxAgeSeconds = 0
	if err := cfg.Validate(); err == nil {
		t.Fatal("enabled power profile requires a positive max age")
	}
}
