//go:build ipv6

// Package stun_test contains the real IPv6 STUN deployment check. It is built
// with -tags ipv6 and executed on a machine with a real IPv6 egress; the default
// test suite never compiles or runs it.
package stun_test

import (
	"context"
	"net"
	"os"
	"testing"

	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/measurement/netmacro"
)

// TestIPv6STUNDeployment runs one real STUN/NAT observation against the servers
// named by PHLOGO_STUN_V6 (required) and PHLOGO_STUN_V6_ALT (optional). It
// reports the mapped address, family and IPv6 NAT class; it never asserts a
// particular NAT type because the deployment environment decides that.
func TestIPv6STUNDeployment(t *testing.T) {
	primary := os.Getenv("PHLOGO_STUN_V6")
	if primary == "" {
		t.Skip("PHLOGO_STUN_V6 not set")
	}
	alt := os.Getenv("PHLOGO_STUN_V6_ALT")
	out, err := netmacro.UDPMacro{}.Execute(context.Background(), measurement.MacroInput{
		Params: map[string]any{
			"udp_mode": "stun_nat", "stun_primary": primary, "stun_alt": alt,
			"stun_timeout_ms": 1200,
		},
		DialPacket: func(context.Context) (net.PacketConn, error) {
			return net.ListenPacket("udp6", "[::]:0")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("binding=%v mapped=%v family=%v nat_type=%v ipv6_nat_class=%v reason=%v errors=%v",
		out.Values["stun.binding_success"], out.Values["stun.mapped_addr"], out.Values["stun.ip_family"],
		out.Values["stun.nat_type"], out.Values["stun.ipv6_nat_class"], out.Values["stun.nat_unknown_reason"], out.Errors)
	if out.Values["stun.binding_success"] != true {
		t.Fatalf("IPv6 STUN binding failed: errors=%v", out.Errors)
	}
	if out.Values["stun.ip_family"] != "ipv6" {
		t.Fatalf("mapped address family = %v, want ipv6", out.Values["stun.ip_family"])
	}
	mapped, _ := out.Values["stun.mapped_addr"].(string)
	if addr, err := net.ResolveUDPAddr("udp6", mapped); err != nil || addr.IP.To4() != nil {
		t.Fatalf("mapped address %q is not IPv6", mapped)
	}
	if alt == "" && out.Values["stun.ipv6_nat_class"] != "unknown" {
		t.Fatalf("without an alternate endpoint the IPv6 NAT class must be unknown, got %v", out.Values["stun.ipv6_nat_class"])
	}
}
