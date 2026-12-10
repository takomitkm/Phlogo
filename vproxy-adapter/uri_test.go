package vproxyadapter

import (
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/takomitkm/Phlogo/domain"
)

func uriCtx() domain.SourceContext {
	return domain.SourceContext{SourceID: uuid.Nil, FetchRunID: uuid.Nil}
}

func parseURI(t *testing.T, raw string) *domain.NormalizedNode {
	t.Helper()
	n := ParseURILine(raw, uriCtx())
	if n == nil {
		t.Fatalf("expected parse: %s", raw)
	}
	return n
}

func payloadOf(t *testing.T, n *domain.NormalizedNode) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(n.RawConfigReference), &m); err != nil {
		t.Fatalf("raw payload: %v (%s)", err, n.RawConfigReference)
	}
	return m
}

func TestTrojanRoundtripShape(t *testing.T) {
	n := parseURI(t, "trojan://p%40ss%20w@e.example:443?security=tls&sni=e.example&type=ws&path=%2Fws&host=cdn.example#JP%2001")
	if n.Protocol != "trojan" || n.Server != "e.example" || n.Port != 443 {
		t.Fatalf("node = %+v", n)
	}
	if n.Credentials.Password != "p@ss w" {
		t.Fatalf("password = %q", n.Credentials.Password)
	}
	if n.Transport == nil || n.Transport.Kind != "ws" || n.Transport.Path == nil || *n.Transport.Path != "/ws" || n.Transport.Host == nil || *n.Transport.Host != "cdn.example" {
		t.Fatalf("transport = %+v", n.Transport)
	}
	if n.TLS == nil || !n.TLS.Enabled || n.TLS.SNI == nil || *n.TLS.SNI != "e.example" {
		t.Fatalf("tls = %+v", n.TLS)
	}
	if n.DisplayName == nil || *n.DisplayName != "JP 01" {
		t.Fatalf("display = %v", n.DisplayName)
	}
}

func TestSSSIP002Roundtrip(t *testing.T) {
	n := parseURI(t, "ss://YWVzLTI1Ni1nY206cEBzcw@a.example:8388#SS01")
	if n.Protocol != "ss" || n.Credentials.Password != "p@ss" || n.Server != "a.example" || n.Port != 8388 {
		t.Fatalf("node = %+v", n)
	}
	if payloadOf(t, n)["cipher"] != "aes-256-gcm" {
		t.Fatalf("payload = %#v", payloadOf(t, n))
	}
}

func TestVmessRoundtrip(t *testing.T) {
	body := `{"v":"2","ps":"VM01","add":"b.example","port":"443","id":"11111111-1111-1111-1111-111111111111","aid":"0","scy":"auto","net":"ws","type":"none","host":"cdn.example","path":"/ray","tls":"tls","sni":"b.example"}`
	uri := "vmess://" + base64.StdEncoding.EncodeToString([]byte(body))
	n := parseURI(t, uri)
	if n.Protocol != "vmess" || n.Server != "b.example" || n.Port != 443 || n.Credentials.UUID != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("node = %+v", n)
	}
	if n.Transport == nil || n.Transport.Path == nil || *n.Transport.Path != "/ray" {
		t.Fatalf("transport = %+v", n.Transport)
	}
	if n.TLS == nil || !n.TLS.Enabled {
		t.Fatalf("tls = %+v", n.TLS)
	}
	p := payloadOf(t, n)
	if p["alterId"] != float64(0) || p["cipher"] != "auto" || p["ws-opts"].(map[string]any)["path"] != "/ray" {
		t.Fatalf("payload = %#v", p)
	}
}

func TestVlessRealityFieldsSurvive(t *testing.T) {
	n := parseURI(t, "vless://22222222-2222-2222-2222-222222222222@c.example:443?security=reality&sni=c.example&fp=chrome&pbk=PBKVALUE&sid=ab&flow=xtls-rprx-vision&type=tcp#R01")
	if n.TLS == nil || n.TLS.Reality == nil || *n.TLS.Reality != "PBKVALUE" {
		t.Fatalf("tls = %+v", n.TLS)
	}
	p := payloadOf(t, n)
	if p["flow"] != "xtls-rprx-vision" || p["reality-opts"].(map[string]any)["public-key"] != "PBKVALUE" || p["reality-opts"].(map[string]any)["short-id"] != "ab" || p["client-fingerprint"] != "chrome" {
		t.Fatalf("payload = %#v", p)
	}
}

func TestHysteria2AndTuicKeepExtras(t *testing.T) {
	hy2 := parseURI(t, "hysteria2://pw@f.example:8443?sni=f.example&obfs=salamander&obfs-password=op&insecure=1#H01")
	p := payloadOf(t, hy2)
	if p["obfs"] != "salamander" || p["obfs-password"] != "op" || p["skip-cert-verify"] != true {
		t.Fatalf("hy2 payload = %#v", p)
	}
	tuic := parseURI(t, "tuic://44444444-4444-4444-4444-444444444444:tp@g.example:443?congestion_control=bbr&udp_relay_mode=native&alpn=h3#U01")
	if tuic.Credentials.Kind != domain.CredentialTUIC || tuic.Credentials.UUID != "44444444-4444-4444-4444-444444444444" || tuic.Credentials.Password != "tp" {
		t.Fatalf("tuic creds = %+v", tuic.Credentials)
	}
	p = payloadOf(t, tuic)
	if p["congestion-controller"] != "bbr" || p["udp-relay-mode"] != "native" {
		t.Fatalf("tuic payload = %#v", p)
	}
}

func TestSocks5AndHTTPUserinfo(t *testing.T) {
	n := parseURI(t, "socks5://u%40x:p%23w@h.example:1080#S")
	if n.Credentials.Username != "u@x" || n.Credentials.Password != "p#w" {
		t.Fatalf("creds = %+v", n.Credentials)
	}
	if ParseURILine("http://h.example:8080#PLAIN", uriCtx()) != nil {
		t.Fatalf("credential-less http must be skipped")
	}
}

func TestIPv6LiteralIsParsed(t *testing.T) {
	n := parseURI(t, "trojan://p@[2001:db8::1]:443?sni=v6.example#V6")
	if n.Server != "2001:db8::1" || n.Port != 443 {
		t.Fatalf("node = %+v", n)
	}
}

func TestUnknownAndMalformedAreNone(t *testing.T) {
	for _, raw := range []string{"ssr://whatever", "mieru://x", "trojan://no-authority", "not-a-uri", "", "# comment"} {
		if ParseURILine(raw, uriCtx()) != nil {
			t.Fatalf("expected nil for %q", raw)
		}
	}
}

func TestURIListAndDetection(t *testing.T) {
	body := "trojan://pw@a.example:443#A\n# note\n\nss://YWVzLTI1Ni1nY206cEBzcw@b.example:8388#B\n"
	if !LooksLikeURIList(body) {
		t.Fatalf("expected URI list")
	}
	nodes := ParseURIList(body, uriCtx())
	if len(nodes) != 2 || nodes[0].Protocol != "trojan" || nodes[1].Protocol != "ss" {
		t.Fatalf("nodes = %+v", nodes)
	}
	if LooksLikeURIList("proxies:\n  - name: x") {
		t.Fatalf("yaml must not look like URI list")
	}
}

func TestVmessAlpnFPRoundtrip(t *testing.T) {
	body := `{"v":"2","ps":"VM-FP","add":"vm.example","port":"443","id":"66666666-6666-6666-6666-666666666666","aid":"0","scy":"auto","net":"ws","type":"none","host":"vmcdn.example","path":"/vmpath","tls":"tls","sni":"vm.example","alpn":"h2,http/1.1","fp":"firefox"}`
	uri := "vmess://" + base64.StdEncoding.EncodeToString([]byte(body))
	n := parseURI(t, uri)
	if n.TLS == nil || len(n.TLS.ALPN) != 2 || n.TLS.ALPN[0] != "h2" || n.TLS.ALPN[1] != "http/1.1" {
		t.Fatalf("alpn = %+v", n.TLS)
	}
	p := payloadOf(t, n)
	if p["client-fingerprint"] != "firefox" {
		t.Fatalf("payload = %#v", p)
	}
}
