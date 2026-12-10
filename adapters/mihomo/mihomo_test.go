package mihomo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
)

func TestDeriveConfigAddsMeasureGroupAndListener(t *testing.T) {
	src := `mixed-port: 7890
proxies:
  - name: n1
    type: vless
    server: a.example
    port: 443
    uuid: secret1
  - name: n2
    type: hysteria2
    server: b.example
    port: 443
    password: secret2
proxy-groups:
- name: live
  type: select
  proxies:
  - n1
  - n2
- name: auto
  type: url-test
  proxies:
  - n1
  - n2
rules:
  - MATCH,live
`
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "real.yaml")
	dstPath := filepath.Join(dir, "derived.yaml")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := DeriveConfig(srcPath, dstPath, DeriveOptions{
		MixedPort: 17897, APIPort: 19097, MeasurePort: 17898,
		LiveGroup: "live", MeasureGroup: "__phlogo_measure", Secret: "s3cret",
	}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(dstPath)
	out := string(raw)
	for _, want := range []string{"mixed-port: 17897", "external-controller: 127.0.0.1:19097", "secret: s3cret", "listeners:", "proxy: __phlogo_measure", "- name: __phlogo_measure", "MATCH,live"} {
		if !strings.Contains(out, want) {
			t.Fatalf("derived config missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "mixed-port: 7890") {
		t.Fatal("original port kept")
	}
}

func TestAgentStepMeasuresAndApplies(t *testing.T) {
	state := &fakeAPI{proxies: map[string]Proxy{
		"measure": {Type: "Selector", All: []string{"n1", "n2"}},
		"live":    {Type: "Selector", All: []string{"n1", "n2"}},
		"n1":      {Type: "Vless"},
		"n2":      {Type: "Vless"},
	}}
	apiSrv := httptest.NewServer(http.HandlerFunc(state.handle))
	defer apiSrv.Close()

	socksLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer socksLn.Close()
	go acceptSOCKS(socksLn)

	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer httpSrv.Close()

	cfg := DefaultConfig()
	cfg.Controller = apiSrv.URL
	cfg.LiveGroup = "live"
	cfg.MeasureGroup = "measure"
	cfg.MeasureSocks = socksLn.Addr().String()
	cfg.Manage = true
	cfg.Target = httpSrv.URL
	cfg.Nodes = 2
	cfg.Repeats = 1
	cfg.TimeoutSeconds = 5
	cfg.AllowLocal = true
	agent, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rec, err := agent.Step(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Selected == nil {
		t.Fatalf("no selection: %+v", rec)
	}
	state.mu.Lock()
	live := state.live
	state.mu.Unlock()
	if live == "" {
		t.Fatal("live group was not applied")
	}
	status := agent.Status()
	if !status.Applied || status.NodeCount != 2 || status.SelectedNode == "" {
		t.Fatalf("status = %+v", status)
	}
}

type fakeAPI struct {
	mu      sync.Mutex
	proxies map[string]Proxy
	live    string
}

func (f *fakeAPI) handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/proxies" && r.Method == http.MethodGet {
		f.mu.Lock()
		defer f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"proxies": f.proxies})
		return
	}
	if strings.HasPrefix(r.URL.Path, "/proxies/") && r.Method == http.MethodPut {
		group := strings.TrimPrefix(r.URL.Path, "/proxies/")
		var body struct{ Name string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		defer f.mu.Unlock()
		p := f.proxies[group]
		p.Now = body.Name
		f.proxies[group] = p
		if group == "live" {
			f.live = body.Name
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.URL.Path == "/version" {
		_ = json.NewEncoder(w).Encode(map[string]string{"version": "fake"})
		return
	}
	http.NotFound(w, r)
}

func acceptSOCKS(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go handleSOCKS(conn)
	}
}

func handleSOCKS(conn net.Conn) {
	defer conn.Close()
	var head [2]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil {
		return
	}
	methods := make([]byte, int(head[1]))
	if _, err := io.ReadFull(conn, methods); err != nil {
		return
	}
	_, _ = conn.Write([]byte{0x05, 0x00})
	var req [4]byte
	if _, err := io.ReadFull(conn, req[:]); err != nil {
		return
	}
	var host string
	switch req[3] {
	case 0x01:
		b := make([]byte, 4)
		if _, err := io.ReadFull(conn, b); err != nil {
			return
		}
		host = net.IP(b).String()
	case 0x03:
		var l [1]byte
		if _, err := io.ReadFull(conn, l[:]); err != nil {
			return
		}
		b := make([]byte, int(l[0]))
		if _, err := io.ReadFull(conn, b); err != nil {
			return
		}
		host = string(b)
	default:
		return
	}
	var portBuf [2]byte
	if _, err := io.ReadFull(conn, portBuf[:]); err != nil {
		return
	}
	port := int(portBuf[0])<<8 | int(portBuf[1])
	target, err := net.Dial("tcp", net.JoinHostPort(host, fmt.Sprint(port)))
	if err != nil {
		_, _ = conn.Write([]byte{0x05, 0x01, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer target.Close()
	_, _ = conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
	go io.Copy(target, conn)
	_, _ = io.Copy(conn, target)
}

func TestLeafCandidates(t *testing.T) {
	proxies := map[string]Proxy{
		"g":   {Type: "Selector", All: []string{"n1", "sub", "DIRECT", "剩余流量：1 GB", "n2"}},
		"sub": {Type: "URLTest", All: []string{"n1"}},
		"n1":  {Type: "Vless"}, "n2": {Type: "Hysteria2"},
	}
	group := proxies["g"]
	got := LeafCandidates(group, proxies, nil, nil, 10)
	if len(got) != 2 || got[0] != "n1" || got[1] != "n2" {
		t.Fatalf("leaf = %v", got)
	}
}

func TestBuildPathsIdentity(t *testing.T) {
	target := domain.TargetScope{Kind: domain.TargetEndpoint, Endpoint: &domain.Endpoint{Host: "x.example", Port: 443}}
	a, _, err := BuildPaths([]string{"n1"}, "measure", "127.0.0.1:1", target, 1, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := BuildPaths([]string{"n1"}, "measure", "127.0.0.1:2", target, 1, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if a[0].ID == b[0].ID {
		t.Fatal("measurement listener must be part of path identity")
	}
}
