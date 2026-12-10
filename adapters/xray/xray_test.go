package xray

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
)

func TestDeriveVLESSConfig(t *testing.T) {
	uris := "vless://11111111-1111-1111-1111-111111111111@a.example:443?security=tls&type=ws&sni=a.example&fp=safari&host=a.example&path=%2Fws#node-a\n" +
		"vless://11111111-1111-1111-1111-111111111111@a.example:443?security=tls&type=ws&sni=a.example&host=a.example&path=%2Fws#dup\n" +
		"vless://22222222-2222-2222-2222-222222222222@b.example:443?security=reality&type=tcp&sni=b.example&pbk=pub&sid=ab#node-b\n"
	dir := t.TempDir()
	uriPath := filepath.Join(dir, "uris.txt")
	if err := os.WriteFile(uriPath, []byte(base64.StdEncoding.EncodeToString([]byte(uris))), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "config.json")
	mapPath := filepath.Join(dir, "map.json")
	nodes, err := Derive(uriPath, cfgPath, mapPath, "phlogo-live", "xray test", 17897, 22001, 19097, 6, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 {
		t.Fatalf("nodes = %d, want 2 unique", len(nodes))
	}
	raw, _ := os.ReadFile(cfgPath)
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg["outbounds"].([]any)) != 2 || len(cfg["inbounds"].([]any)) != 4 {
		t.Fatalf("outbounds=%d inbounds=%d", len(cfg["outbounds"].([]any)), len(cfg["inbounds"].([]any)))
	}
	if !strings.Contains(string(raw), "phlogo-live") || !strings.Contains(string(raw), "RoutingService") {
		t.Fatalf("config = %s", raw)
	}
	var mf MapFile
	rawMap, _ := os.ReadFile(mapPath)
	if err := json.Unmarshal(rawMap, &mf); err != nil {
		t.Fatal(err)
	}
	if len(mf.Nodes) != 2 || mf.Nodes[0].Tag != "node-01" || mf.Nodes[0].Socks != "127.0.0.1:22001" {
		t.Fatalf("map = %+v", mf)
	}
}

func TestBuildPathsIdentity(t *testing.T) {
	nodes := []Node{{Label: "node-01", Tag: "node-01", Socks: "127.0.0.1:22001", Type: "vless"}}
	target := domain.TargetScope{Kind: domain.TargetEndpoint, Endpoint: &domain.Endpoint{Host: "x.example", Port: 443}}
	a, _, err := BuildPaths(nodes, "xray", target, 1, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	nodes2 := []Node{{Label: "node-01", Tag: "node-01", Socks: "127.0.0.1:22002", Type: "vless"}}
	b, _, err := BuildPaths(nodes2, "xray", target, 1, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if a[0].ID == b[0].ID {
		t.Fatal("measurement port must be part of path identity")
	}
}
