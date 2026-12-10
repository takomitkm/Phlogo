package domain

import (
	"testing"

	"github.com/google/uuid"
)

func testCtx() SourceContext {
	return SourceContext{SourceID: uuid.Nil, FetchRunID: uuid.Nil}
}

func trojan(name string) NormalizedNode {
	ws := Transport{Kind: "ws", Path: strptr("/ray"), Host: strptr("a.example.com")}
	sni := "a.example.com"
	return NormalizedNode{
		Protocol:    "trojan",
		Server:      "a.example.com",
		Port:        443,
		Credentials: Credential{Kind: CredentialPassword, Password: "s3cr3t"},
		Transport:   &ws,
		TLS: &TLSSettings{
			Enabled: true,
			SNI:     &sni,
			ALPN:    []string{"h2"},
		},
		NetworkOptions:     nil,
		DisplayName:        strptr(name),
		SourceContext:      testCtx(),
		RawConfigReference: "{}",
	}
}

func vmess(u string) NormalizedNode {
	n := trojan("x")
	n.Protocol = "vmess"
	n.Credentials = Credential{Kind: CredentialUUID, UUID: u}
	return n
}

func strptr(s string) *string { return &s }

func identity(t *testing.T, n NormalizedNode) string {
	t.Helper()
	h, ok := ComputeIdentity(&n)
	if !ok {
		t.Fatalf("expected computable identity")
	}
	return h
}

func TestNameChangeSameIdentity(t *testing.T) {
	a := trojan("name-a")
	b := trojan("name-b")
	if identity(t, a) != identity(t, b) {
		t.Fatalf("renaming must not change identity")
	}
}

func TestUUIDChangeDiffers(t *testing.T) {
	a := vmess("11111111-1111-1111-1111-111111111111")
	b := vmess("22222222-2222-2222-2222-222222222222")
	if identity(t, a) == identity(t, b) {
		t.Fatalf("uuid change must change identity")
	}
}

func TestPasswordChangeDiffers(t *testing.T) {
	a := trojan("a")
	b := trojan("a")
	b.Credentials = Credential{Kind: CredentialPassword, Password: "other"}
	if identity(t, a) == identity(t, b) {
		t.Fatalf("password change must change identity")
	}
}

func TestTransportChangeDiffers(t *testing.T) {
	a := trojan("a")
	b := trojan("a")
	b.Transport.Path = strptr("/other")
	if identity(t, a) == identity(t, b) {
		t.Fatalf("transport change must change identity")
	}
}

func TestTLSChangeDiffers(t *testing.T) {
	a := trojan("a")
	b := trojan("a")
	b.TLS.SNI = strptr("other.example.com")
	if identity(t, a) == identity(t, b) {
		t.Fatalf("tls change must change identity")
	}
}

func TestServerChangeDiffers(t *testing.T) {
	a := trojan("a")
	b := trojan("a")
	b.Server = "b.example.com"
	if identity(t, a) == identity(t, b) {
		t.Fatalf("server change must change identity")
	}
}

func TestPortChangeDiffers(t *testing.T) {
	a := trojan("a")
	b := trojan("a")
	b.Port = 8443
	if identity(t, a) == identity(t, b) {
		t.Fatalf("port change must change identity")
	}
}

func TestFieldOrderSameIdentity(t *testing.T) {
	a := trojan("a")
	b := trojan("a")
	a.NetworkOptions = map[string]any{"z": 1, "a": 2}
	b.NetworkOptions = map[string]any{"a": 2, "z": 1}
	if identity(t, a) != identity(t, b) {
		t.Fatalf("object key order must not change identity")
	}
}

func TestNullDefaultSameIdentity(t *testing.T) {
	a := trojan("a")
	a.Transport = nil
	a.TLS = nil
	b := trojan("a")
	b.Transport = &Transport{}
	b.TLS = &TLSSettings{}
	if identity(t, a) != identity(t, b) {
		t.Fatalf("absent vs empty-default transport/tls must hash identically")
	}
}

func TestPercentDecodeInvariant(t *testing.T) {
	cases := map[string]string{
		"abc%25def":   "abc%def",
		"abc%def":     "abc%def",
		"abc%20def":   "abc def",
		"abc def":     "abc def",
		"abc%2520def": "abc def",
	}
	for in, want := range cases {
		if got := NormalizeCredential(in); got != want {
			t.Fatalf("NormalizeCredential(%q) = %q, want %q", in, got, want)
		}
	}
	if NormalizeCredential("abc%2520def") != NormalizeCredential("abc%20def") {
		t.Fatalf("multi-level %%25 vs single-level decode must converge")
	}
}

func TestPercentDecodeFeedsIdentity(t *testing.T) {
	a := trojan("a")
	a.Credentials = Credential{Kind: CredentialPassword, Password: "abc%25def"}
	b := trojan("a")
	b.Credentials = Credential{Kind: CredentialPassword, Password: "abc%def"}
	if identity(t, a) != identity(t, b) {
		t.Fatalf("encoded vs literal credential must hash identically")
	}
}

func TestEmptyIdentityNone(t *testing.T) {
	n := trojan("a")
	n.Protocol = ""
	if _, ok := ComputeIdentity(&n); ok {
		t.Fatalf("empty protocol must have no identity")
	}
	n = trojan("a")
	n.Server = ""
	if _, ok := ComputeIdentity(&n); ok {
		t.Fatalf("empty server must have no identity")
	}
	n = trojan("a")
	n.Port = 0
	if _, ok := ComputeIdentity(&n); ok {
		t.Fatalf("zero port must have no identity")
	}
}

func TestStampSetsVersion(t *testing.T) {
	n := trojan("a")
	Stamp(&n)
	if n.FingerprintVersion != CurrentFingerprintVersion {
		t.Fatalf("fingerprint version = %d, want %d", n.FingerprintVersion, CurrentFingerprintVersion)
	}
	if len(n.IdentityHash) != 32 {
		t.Fatalf("identity hash length = %d, want 32", len(n.IdentityHash))
	}
}

func TestIdentityIgnoresDisplayNameButNotTransport(t *testing.T) {
	a := trojan("name-a")
	b := trojan("name-b")
	if identity(t, a) != identity(t, b) {
		t.Fatalf("renaming must not change identity")
	}
	b.Transport.Path = strptr("/y")
	if identity(t, a) == identity(t, b) {
		t.Fatalf("transport change must change identity")
	}
}
