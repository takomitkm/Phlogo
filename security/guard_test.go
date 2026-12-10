package security

import (
	"context"
	"errors"
	"net"
	"testing"
)

type fakeResolver struct {
	answers map[string][]string
	err     error
}

func (f *fakeResolver) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []net.IPAddr
	for _, s := range f.answers[host] {
		out = append(out, net.IPAddr{IP: net.ParseIP(s)})
	}
	return out, nil
}

func mustGuard(t *testing.T, p Policy) *Guard {
	t.Helper()
	g, err := NewGuard(p)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestDefaultPolicyBlocksLocalAndMetadataTargets(t *testing.T) {
	g := mustGuard(t, DefaultPolicy())
	for _, addr := range []string{"127.0.0.1", "10.1.2.3", "192.168.1.1", "172.16.0.1", "169.254.1.1", "100.64.0.1", "169.254.169.254", "::1", "fd00::1", "fe80::1"} {
		if err := g.CheckIP(net.ParseIP(addr)); err == nil {
			t.Fatalf("%s must be denied by default", addr)
		}
	}
	if err := g.CheckIP(net.ParseIP("1.1.1.1")); err != nil {
		t.Fatalf("public address denied: %v", err)
	}
	if err := g.CheckIP(net.ParseIP("2606:4700:4700::1111")); err != nil {
		t.Fatalf("public IPv6 denied: %v", err)
	}
}

func TestDeniedCIDRWinsOverAllowFlags(t *testing.T) {
	p := DefaultPolicy()
	p.AllowLinkLocal = true
	p.AllowPrivate = true
	g := mustGuard(t, p)
	if err := g.CheckIP(net.ParseIP("169.254.169.254")); err == nil {
		t.Fatal("metadata address must stay denied even when link-local is allowed")
	}
	if err := g.CheckIP(net.ParseIP("169.254.1.1")); err != nil {
		t.Fatalf("link-local should be allowed by explicit flag: %v", err)
	}
}

func TestDemoTargetsAllowsLoopbackOnly(t *testing.T) {
	g := mustGuard(t, DemoTargets())
	if err := g.CheckIP(net.ParseIP("127.0.0.1")); err != nil {
		t.Fatalf("demo must allow loopback: %v", err)
	}
	if err := g.CheckIP(net.ParseIP("10.0.0.1")); err == nil {
		t.Fatal("demo must not allow private ranges")
	}
}

func TestCheckURL(t *testing.T) {
	g := mustGuard(t, DefaultPolicy())
	g.SetResolver(&fakeResolver{answers: map[string][]string{"example.com": {"93.184.216.34"}}})
	if err := g.CheckURL(context.Background(), "https://example.com/generate_204"); err != nil {
		t.Fatalf("valid url rejected: %v", err)
	}
	if err := g.CheckURL(context.Background(), "https://user:pass@example.com/"); err == nil {
		t.Fatal("url with userinfo must be rejected")
	}
	if err := g.CheckURL(context.Background(), "ftp://example.com/"); err == nil {
		t.Fatal("non-http scheme must be rejected")
	}
	if err := g.checkPort(22); err != nil {
		t.Fatalf("default policy must not restrict ports: %v", err)
	}
}

func TestDNSRebindingIsRejected(t *testing.T) {
	g := mustGuard(t, DefaultPolicy())
	g.SetResolver(&fakeResolver{answers: map[string][]string{"evil.test": {"127.0.0.1"}}})
	if err := g.CheckURL(context.Background(), "http://evil.test/probe"); !errors.Is(err, ErrTargetDenied) {
		t.Fatalf("rebinding target must be denied, got %v", err)
	}
	g.SetResolver(&fakeResolver{err: errors.New("nxdomain")})
	if err := g.CheckURL(context.Background(), "http://missing.test/"); err == nil {
		t.Fatal("unresolvable host must be rejected by default")
	}
	p := DefaultPolicy()
	p.AllowUnresolvable = true
	g2 := mustGuard(t, p)
	g2.SetResolver(&fakeResolver{err: errors.New("nxdomain")})
	if err := g2.CheckURL(context.Background(), "http://missing.test/"); err != nil {
		t.Fatalf("allow_unresolvable should permit: %v", err)
	}
}

func TestAllowedHostsAndPorts(t *testing.T) {
	p := DefaultPolicy()
	p.AllowedHosts = []string{".example.com"}
	p.AllowedPorts = []int{443}
	g := mustGuard(t, p)
	g.SetResolver(&fakeResolver{answers: map[string][]string{"api.example.com": {"93.184.216.34"}}})
	if err := g.CheckURL(context.Background(), "https://api.example.com/"); err != nil {
		t.Fatalf("allowed subdomain rejected: %v", err)
	}
	if err := g.CheckURL(context.Background(), "https://other.test/"); !errors.Is(err, ErrTargetDenied) {
		t.Fatalf("host outside allow list must be denied, got %v", err)
	}
	if err := g.CheckURL(context.Background(), "https://api.example.com:8443/"); !errors.Is(err, ErrTargetDenied) {
		t.Fatalf("port outside allow list must be denied, got %v", err)
	}
}

func TestDialContextUsesValidatedIP(t *testing.T) {
	blocked := mustGuard(t, DefaultPolicy())
	if _, err := blocked.DialContext(context.Background(), "tcp", "127.0.0.1:80"); !errors.Is(err, ErrTargetDenied) {
		t.Fatalf("blocked loopback dial = %v", err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			_ = conn.Close()
		}
	}()
	allowed := mustGuard(t, DemoTargets())
	conn, err := allowed.DialContext(context.Background(), "tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("allowed loopback dial failed: %v", err)
	}
	_ = conn.Close()
}
