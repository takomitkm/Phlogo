// Package ssrf blocks loopback/private/link-local/ULA/metadata targets. Hostnames are
// resolved once and every resolved IP must pass; the validated set is returned so the
// HTTP client can pin the connection to exactly those IPs (DNS-rebinding defense).
// Go port of `crates/fetch/src/ssrf.rs`.
package ssrf

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

var errInvalidPort = errors.New("invalid port")

// Error is a typed SSRF error: Kind = blocked_address | invalid_url | dns_resolution.
type Error struct {
	Kind string
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

func blockedErr(ip netip.Addr) error {
	return &Error{Kind: "blocked_address", Msg: "blocked address: " + ip.String()}
}

func invalidURLErr(msg string) error { return &Error{Kind: "invalid_url", Msg: "invalid url: " + msg} }
func dnsErr(msg string) error {
	return &Error{Kind: "dns_resolution", Msg: "dns resolution failed: " + msg}
}

var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("::ffff:0:0/96"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
}

// IsAllowedBy reports whether ip is in an explicit allowlist.
func IsAllowedBy(ip netip.Addr, allow []netip.Prefix) bool {
	for _, p := range allow {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// CheckIP checks one IP; IPv4-mapped IPv6 is normalized to IPv4 first.
func CheckIP(ip netip.Addr) error {
	addr := ip.Unmap()
	for _, p := range blockedPrefixes {
		if p.Contains(addr) {
			return blockedErr(addr)
		}
	}
	return nil
}

// Resolver resolves a host to all addresses.
type Resolver func(ctx context.Context, host string, port uint16) ([]netip.Addr, error)

// DefaultResolver uses the system resolver.
func DefaultResolver(ctx context.Context, host string, port uint16) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// ResolveAndGuardWith resolves the URL host with the supplied resolver, verifies EVERY
// address (literal IPs are checked directly), and returns (host, port, validatedIPs).
func ResolveAndGuardWith(ctx context.Context, rawURL string, allow []netip.Prefix, resolver Resolver) (string, uint16, []netip.Addr, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", 0, nil, invalidURLErr(err.Error())
	}
	host := u.Hostname()
	if host == "" {
		return "", 0, nil, invalidURLErr("missing host")
	}
	port := uint16(0)
	if p := u.Port(); p != "" {
		n, err := parsePort(p)
		if err != nil {
			return "", 0, nil, invalidURLErr("invalid port")
		}
		port = n
	} else {
		switch strings.ToLower(u.Scheme) {
		case "http":
			port = 80
		case "https":
			port = 443
		default:
			return "", 0, nil, invalidURLErr("missing port")
		}
	}

	if ip, err := netip.ParseAddr(host); err == nil {
		if !IsAllowedBy(ip, allow) {
			if err := CheckIP(ip); err != nil {
				return "", 0, nil, err
			}
		}
		return host, port, []netip.Addr{ip}, nil
	}

	ips, err := resolver(ctx, host, port)
	if err != nil {
		return "", 0, nil, dnsErr(err.Error())
	}
	if len(ips) == 0 {
		return "", 0, nil, dnsErr("no addresses")
	}
	for _, ip := range ips {
		if !IsAllowedBy(ip, allow) {
			if err := CheckIP(ip); err != nil {
				return "", 0, nil, err
			}
		}
	}
	return host, port, ips, nil
}

func parsePort(s string) (uint16, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 || n > 65535 {
		return 0, errInvalidPort
	}
	return uint16(n), nil
}

// Guard is the backwards-compatible entry that ignores the pinned set.
func Guard(ctx context.Context, rawURL string, allow []netip.Prefix) error {
	_, _, _, err := ResolveAndGuardWith(ctx, rawURL, allow, DefaultResolver)
	return err
}
