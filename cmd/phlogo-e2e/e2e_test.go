package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDeriveMihomoConfig(t *testing.T) {
	src := `port: 7890
mixed-port: 7897
proxies:
  - name: "node-a"
    type: vless
    server: a.example
    port: 443
    uuid: secret-a
  - name: node-b
    type: hysteria2
    server: b.example
    port: 443
    password: secret-b
proxy-groups:
  - name: main
    type: select
    proxies: [node-a, node-b]
  - name: auto
    type: url-test
    proxies: [node-a, node-b]
rules:
  - MATCH,main
`
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "src.yaml")
	dstPath := filepath.Join(dir, "derived.yaml")
	if err := os.WriteFile(srcPath, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := deriveMihomoConfig(srcPath, dstPath, 17897, 19097, "s3cret", "main"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(dstPath)
	if err != nil {
		t.Fatal(err)
	}
	out := string(raw)
	for _, want := range []string{"mixed-port: 17897", "external-controller: 127.0.0.1:19097", "secret: s3cret", "node-a", "node-b", "name: main", "MATCH,main"} {
		if !strings.Contains(out, want) {
			t.Fatalf("derived config missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "port: 7890") || strings.Contains(out, "port: 7897") {
		t.Fatal("derived config must not keep the original ports")
	}
	if err := deriveMihomoConfig(srcPath, dstPath, 17897, 19097, "s3cret", "missing"); err == nil {
		t.Fatal("missing group must be rejected")
	}
}

func TestDialSOCKS5(t *testing.T) {
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		conn, err := echo.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		buf := make([]byte, 64)
		n, err := conn.Read(buf)
		if err == nil {
			_, _ = conn.Write(buf[:n])
		}
	}()

	socks, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer socks.Close()
	go func() {
		conn, err := socks.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		handleTestSOCKS(conn)
	}()

	conn, err := dialSOCKS5(context.Background(), socks.Addr().String(), echo.Addr().String(), "", "", 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil {
		t.Fatal(err)
	}
	if string(buf) != "ping" {
		t.Fatalf("echo = %q", buf)
	}
}

func handleTestSOCKS(conn net.Conn) {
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
	target, err := net.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		_, _ = conn.Write([]byte{0x05, 0x01, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer target.Close()
	_, _ = conn.Write([]byte{0x05, 0x00, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
	go io.Copy(target, conn)
	_, _ = io.Copy(conn, target)
}

func TestSelectVerifiesGroup(t *testing.T) {
	var mu sync.Mutex
	now := "old"
	mux := http.NewServeMux()
	mux.HandleFunc("/proxies", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"proxies": map[string]any{
			"main": map[string]any{"type": "Selector", "now": now, "all": []string{"old", "new"}},
		}})
	})
	mux.HandleFunc("/proxies/main", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body struct{ Name string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		now = body.Name
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	api := newMihomoAPI(srv.URL, "")
	if err := api.Select(context.Background(), "main", "new"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if now != "new" {
		t.Fatalf("selection not applied: %s", now)
	}
}

func TestTargetAndMask(t *testing.T) {
	target, addr, err := targetFromURL("https://example.com/generate_204")
	if err != nil {
		t.Fatal(err)
	}
	if addr != "example.com:443" || target.Endpoint.Port != 443 {
		t.Fatalf("target = %+v addr=%s", target, addr)
	}
	if got := maskedIP("85.234.83.209", false); got != "85.234.83.x" {
		t.Fatalf("masked = %q", got)
	}
	if got := maskedIP("85.234.83.209", true); got != "85.234.83.209" {
		t.Fatalf("reveal = %q", got)
	}
}

func TestBuildSingboxConfig(t *testing.T) {
	dir := t.TempDir()
	conv := `{"outbounds":[
		{"tag":"info","type":"vless","server":"x"},
		{"tag":"a","type":"vless","server":"a","tls":{"enabled":true,"certificate_sha256":"aa"}},
		{"tag":"b","type":"hysteria2","server":"b"}
	]}`
	convPath := filepath.Join(dir, "conv.json")
	if err := os.WriteFile(convPath, []byte(conv), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "config.json")
	mapPath := filepath.Join(dir, "map.json")
	o := options{buildSingbox: convPath, outConfig: cfgPath, outMap: mapPath, nodes: 1, portBase: 22001, coreLabel: "sing-box test", exclude: "info"}
	if err := runBuildSingbox(o); err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	raw, _ := os.ReadFile(cfgPath)
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	inbounds, _ := cfg["inbounds"].([]any)
	outbounds, _ := cfg["outbounds"].([]any)
	if len(inbounds) != 1 || len(outbounds) != 2 {
		t.Fatalf("inbounds=%d outbounds=%d", len(inbounds), len(outbounds))
	}
	if strings.Contains(string(raw), "certificate_sha256") {
		t.Fatal("legacy tls field must be stripped")
	}
	var mf staticMapFile
	rawMap, _ := os.ReadFile(mapPath)
	if err := json.Unmarshal(rawMap, &mf); err != nil {
		t.Fatal(err)
	}
	if mf.Core != "sing-box test" || len(mf.Nodes) != 1 || mf.Nodes[0].Socks != "127.0.0.1:22001" {
		t.Fatalf("map = %+v", mf)
	}
}
