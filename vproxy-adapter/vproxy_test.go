package vproxyadapter

import (
	"encoding/base64"
	"testing"

	"github.com/google/uuid"

	"github.com/takomitkm/Phlogo/domain"
)

func testCtx() domain.SourceContext {
	return domain.SourceContext{SourceID: uuid.Nil, FetchRunID: uuid.Nil}
}

const clashFixture = `
proxies:
  - name: "hk-vmess-01"
    type: vmess
    server: hk.example.com
    port: 443
    uuid: 11111111-1111-1111-1111-111111111111
    alterId: 0
    cipher: auto
    tls: true
    network: ws
    ws-opts:
      path: "/ray"
      headers:
        Host: hk.example.com
  - name: "jp-vmess-02"
    type: vmess
    server: jp.example.com
    port: 443
    uuid: 22222222-2222-2222-2222-222222222222
    alterId: 0
    cipher: auto
  - name: "sg-trojan-01"
    type: trojan
    server: sg.example.com
    port: 443
    password: "s3cr3t-password"
    sni: sg.example.com
    alpn: ["h2"]
`

const singboxFixture = `{
  "outbounds": [
    {"type":"vmess","tag":"sb-vmess","server":"sb.example.com","server_port":8443,
     "uuid":"33333333-3333-3333-3333-333333333333",
     "transport":{"type":"ws","path":"/ws"},
     "tls":{"enabled":true,"server_name":"sb.example.com","alpn":["h2"]}},
    {"type":"trojan","tag":"sb-trojan","server":"t.example.com","server_port":443,
     "password":"tpw"}
  ]
}`

func TestClash(t *testing.T) {
	nodes, err := ParseSubscription([]byte(clashFixture), testCtx())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(nodes) != 3 {
		t.Fatalf("len = %d", len(nodes))
	}
	if nodes[0].DisplayName == nil || *nodes[0].DisplayName != "hk-vmess-01" {
		t.Fatalf("display name = %v", nodes[0].DisplayName)
	}
	if nodes[0].Protocol != "vmess" || nodes[0].Credentials.Kind != domain.CredentialUUID || nodes[0].Credentials.UUID != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("node0 = %+v", nodes[0])
	}
	if nodes[0].Transport == nil || nodes[0].Transport.Path == nil || *nodes[0].Transport.Path != "/ray" {
		t.Fatalf("transport = %+v", nodes[0].Transport)
	}
	if nodes[0].Transport.Host == nil || *nodes[0].Transport.Host != "hk.example.com" {
		t.Fatalf("transport host = %+v", nodes[0].Transport)
	}
	if nodes[2].Protocol != "trojan" || nodes[2].Credentials.Password != "s3cr3t-password" {
		t.Fatalf("node2 = %+v", nodes[2])
	}
	if nodes[2].TLS == nil || len(nodes[2].TLS.ALPN) != 1 || nodes[2].TLS.ALPN[0] != "h2" {
		t.Fatalf("tls = %+v", nodes[2].TLS)
	}
}

func TestSingbox(t *testing.T) {
	nodes, err := ParseSubscription([]byte(singboxFixture), testCtx())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(nodes) != 2 {
		t.Fatalf("len = %d", len(nodes))
	}
	if nodes[0].Protocol != "vmess" || nodes[0].Port != 8443 {
		t.Fatalf("node0 = %+v", nodes[0])
	}
	if nodes[0].Transport == nil || nodes[0].Transport.Kind != "ws" {
		t.Fatalf("transport = %+v", nodes[0].Transport)
	}
	if nodes[0].TLS == nil || nodes[0].TLS.SNI == nil || *nodes[0].TLS.SNI != "sb.example.com" {
		t.Fatalf("tls = %+v", nodes[0].TLS)
	}
	if nodes[1].Credentials.Password != "tpw" {
		t.Fatalf("node1 = %+v", nodes[1])
	}
}

func TestBase64(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte(clashFixture))
	nodes, err := ParseSubscription([]byte(encoded), testCtx())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(nodes) != 3 {
		t.Fatalf("base64(clash) must decode and parse, got %d", len(nodes))
	}
}

const clashModern = `
proxies:
  - { name: "hy2-01", type: hysteria2, server: hy2.example.com, port: 443, password: "hy2-pw", sni: hy2.example.com, skip-cert-verify: true }
  - { name: "tuic-01", type: tuic, server: tuic.example.com, port: 443, uuid: "uu-11", password: "tuic-pw" }
  - { name: "anytls-01", type: anytls, server: at.example.com, port: 443, password: "at-pw" }
  - { name: "ss-01", type: ss, server: ss.example.com, port: 443, cipher: aes-256-gcm, password: "ss-pw" }
  - { name: "wg-01", type: wireguard, server: wg.example.com, port: 51820, private-key: "wg-key" }
  - { name: "snell-01", type: snell, server: snell.example.com, port: 443, psk: "snell-psk" }
  - { name: "socks-01", type: socks5, server: sk.example.com, port: 1080, username: "u1", password: "p1" }
`

func TestModernProtocolsAreParsed(t *testing.T) {
	nodes, err := ParseSubscription([]byte(clashModern), testCtx())
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(nodes) != 7 {
		t.Fatalf("len = %d", len(nodes))
	}
	byName := map[string]domain.NormalizedNode{}
	for _, n := range nodes {
		if n.DisplayName != nil {
			byName[*n.DisplayName] = n
		}
	}
	if byName["hy2-01"].Credentials.Password != "hy2-pw" {
		t.Fatalf("hy2 creds = %+v", byName["hy2-01"].Credentials)
	}
	if byName["tuic-01"].Credentials.Kind != domain.CredentialTUIC || byName["tuic-01"].Credentials.UUID != "uu-11" {
		t.Fatalf("tuic creds = %+v", byName["tuic-01"].Credentials)
	}
	if byName["ss-01"].Credentials.Password != "ss-pw" {
		t.Fatalf("ss creds = %+v", byName["ss-01"].Credentials)
	}
	if byName["wg-01"].Credentials.PrivateKey != "wg-key" {
		t.Fatalf("wg creds = %+v", byName["wg-01"].Credentials)
	}
	if byName["snell-01"].Credentials.PSK != "snell-psk" {
		t.Fatalf("snell creds = %+v", byName["snell-01"].Credentials)
	}
	if byName["socks-01"].Credentials.Username != "u1" || byName["socks-01"].Credentials.Password != "p1" {
		t.Fatalf("socks creds = %+v", byName["socks-01"].Credentials)
	}
}

func TestCredentialsMatchUpstreamNodeAuth(t *testing.T) {
	nodes, _ := ParseSubscription([]byte(clashModern), testCtx())
	for _, n := range nodes {
		if domain.NodeAuth(n.Protocol, n.Credentials) == "" {
			t.Fatalf("%s produced an empty auth", n.Protocol)
		}
	}
	for _, n := range nodes {
		if n.Protocol == "hysteria2" && domain.NodeAuth(n.Protocol, n.Credentials) != "hy2-pw" {
			t.Fatalf("hy2 auth = %q", domain.NodeAuth(n.Protocol, n.Credentials))
		}
		if n.Protocol == "tuic" && domain.NodeAuth(n.Protocol, n.Credentials) != "uu-11:tuic-pw" {
			t.Fatalf("tuic auth = %q", domain.NodeAuth(n.Protocol, n.Credentials))
		}
	}
}

func TestFieldSeparation(t *testing.T) {
	nodes, _ := ParseSubscription([]byte(clashFixture), testCtx())
	a := nodes[0]
	renamed := a
	other := "totally-different"
	renamed.DisplayName = &other
	ha, _ := domain.ComputeIdentity(&a)
	hr, _ := domain.ComputeIdentity(&renamed)
	if ha != hr {
		t.Fatalf("renaming must not change identity")
	}
	moved := a
	tp := *a.Transport
	path := "/other"
	tp.Path = &path
	moved.Transport = &tp
	hm, _ := domain.ComputeIdentity(&moved)
	if ha == hm {
		t.Fatalf("transport change must change identity")
	}
}

func TestSameEndpointDifferentCipherIsDifferentIdentity(t *testing.T) {
	yaml := `
proxies:
  - { name: "ss-aes", type: ss, server: ss.example.com, port: 443, cipher: aes-256-gcm, password: "pw" }
  - { name: "ss-chacha", type: ss, server: ss.example.com, port: 443, cipher: chacha20-ietf-poly1305, password: "pw" }
`
	nodes, err := ParseSubscription([]byte(yaml), testCtx())
	if err != nil || len(nodes) != 2 {
		t.Fatalf("parse: %v len=%d", err, len(nodes))
	}
	if nodes[0].NetworkOptions == nil {
		t.Fatalf("connection options must be populated")
	}
	h0, _ := domain.ComputeIdentity(&nodes[0])
	h1, _ := domain.ComputeIdentity(&nodes[1])
	if h0 == h1 {
		t.Fatalf("same endpoint with different cipher must differ")
	}
}

func TestDifferentSourcesSameNodeSameIdentity(t *testing.T) {
	yaml := `proxies:
  - { name: "node", type: trojan, server: t.example.com, port: 443, password: "pw" }
`
	s1 := domain.SourceContext{SourceID: uuid.New(), FetchRunID: uuid.New()}
	s2 := domain.SourceContext{SourceID: uuid.New(), FetchRunID: uuid.New()}
	a, _ := ParseSubscription([]byte(yaml), s1)
	b, _ := ParseSubscription([]byte(yaml), s2)
	if len(a) != 1 || len(b) != 1 {
		t.Fatalf("parse lengths %d/%d", len(a), len(b))
	}
	h1, _ := domain.ComputeIdentity(&a[0])
	h2, _ := domain.ComputeIdentity(&b[0])
	if h1 != h2 {
		t.Fatalf("source metadata must not change identity")
	}
}

func TestPlainNodeKeepsV1Identity(t *testing.T) {
	yaml := `proxies:
  - { name: "t", type: trojan, server: t.example.com, port: 443, password: "pw" }
`
	nodes, _ := ParseSubscription([]byte(yaml), testCtx())
	if len(nodes) != 1 {
		t.Fatalf("len = %d", len(nodes))
	}
	if nodes[0].NetworkOptions != nil {
		t.Fatalf("no extra connection options => nil")
	}
}
