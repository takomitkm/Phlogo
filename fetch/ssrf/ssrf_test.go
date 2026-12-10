package ssrf

import (
	"context"
	"errors"
	"net/netip"
	"testing"
)

func TestBlocksDangerousAndAllowsPublic(t *testing.T) {
	for _, bad := range []string{
		"127.0.0.1", "10.0.0.5", "172.16.3.4", "192.168.1.1", "169.254.169.254",
		"100.64.0.1", "fe80::1", "192.0.0.170", "198.18.0.1", "224.0.0.1",
		"240.0.0.1", "2001:db8::1", "100::1",
	} {
		if err := CheckIP(netip.MustParseAddr(bad)); err == nil {
			t.Fatalf("expected %s blocked", bad)
		}
	}
	for _, good := range []string{"8.8.8.8", "1.1.1.1", "2606:4700:4700::1111"} {
		if err := CheckIP(netip.MustParseAddr(good)); err != nil {
			t.Fatalf("expected %s allowed: %v", good, err)
		}
	}
}

func TestIPv4MappedIPv6IsJudgedAsIPv4(t *testing.T) {
	for _, bad := range []string{"::ffff:127.0.0.1", "::ffff:169.254.169.254", "::ffff:10.0.0.1"} {
		if err := CheckIP(netip.MustParseAddr(bad)); err == nil {
			t.Fatalf("mapped %s must be blocked", bad)
		}
	}
	if err := CheckIP(netip.MustParseAddr("::ffff:8.8.8.8")); err != nil {
		t.Fatalf("mapped public address must stay allowed: %v", err)
	}
}

func TestMixedDNSAnswerWithOnePrivateIPFailsClosed(t *testing.T) {
	resolver := Resolver(func(_ context.Context, _ string, _ uint16) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("127.0.0.1")}, nil
	})
	_, _, _, err := ResolveAndGuardWith(context.Background(), "http://mixed.example/", nil, resolver)
	var se *Error
	if !errors.As(err, &se) || se.Kind != "blocked_address" {
		t.Fatalf("got %v", err)
	}
}

func TestDNSFailureSurfaces(t *testing.T) {
	resolver := Resolver(func(_ context.Context, _ string, _ uint16) ([]netip.Addr, error) {
		return nil, errors.New("resolver down")
	})
	_, _, _, err := ResolveAndGuardWith(context.Background(), "http://down.example/", nil, resolver)
	var se *Error
	if !errors.As(err, &se) || se.Kind != "dns_resolution" {
		t.Fatalf("got %v", err)
	}
}

func TestValidatedIPsAreReturnedForPinning(t *testing.T) {
	resolver := Resolver(func(_ context.Context, _ string, _ uint16) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("8.8.8.8")}, nil
	})
	host, port, ips, err := ResolveAndGuardWith(context.Background(), "http://public.example:8443/x", nil, resolver)
	if err != nil {
		t.Fatalf("guard: %v", err)
	}
	if host != "public.example" || port != 8443 || len(ips) != 1 || ips[0].String() != "8.8.8.8" {
		t.Fatalf("got %s %d %v", host, port, ips)
	}
}
