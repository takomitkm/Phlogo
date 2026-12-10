package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeriveSingboxAgent(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "conv.json")
	data := `{"outbounds":[
		{"tag":"info","type":"vless","server":"x"},
		{"tag":"a","type":"vless","server":"a","tls":{"enabled":true,"certificate_sha256":"aa"}},
		{"tag":"b","type":"hysteria2","server":"b"}
	]}`
	if err := os.WriteFile(src, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "config.json")
	n, err := deriveSingboxAgent(src, out, "phlogo-live", "phlogo-measure", 17897, 17898, 19097, "secret", 1, "info")
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("selected = %d", n)
	}
	raw, _ := os.ReadFile(out)
	s := string(raw)
	for _, want := range []string{"phlogo-live", "phlogo-measure", "live-in", "measure-in", "clash_api", "external_controller", "\"listen_port\": 17897"} {
		if !strings.Contains(s, want) {
			t.Fatalf("config missing %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "certificate_sha256") {
		t.Fatal("legacy tls field kept")
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg["inbounds"].([]any)) != 2 {
		t.Fatalf("inbounds = %v", cfg["inbounds"])
	}
}
