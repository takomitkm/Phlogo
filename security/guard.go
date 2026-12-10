// Package security implements target validation for measurement probes. It is a
// Core package: it has no dependency on proxy engines and never stores
// credentials.
package security

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrTargetDenied is returned when a probe target violates the security policy.
var ErrTargetDenied = errors.New("security: target denied")

// Resolver is the DNS surface used for target validation. Tests inject a fake
// resolver to simulate DNS rebinding.
type Resolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

// Policy describes which targets are allowed. The zero value is permissive; use
// DefaultPolicy for production-safe defaults.
type Policy struct {
	// AllowLoopback permits 127.0.0.0/8 and ::1/128.
	AllowLoopback bool
	// AllowPrivate permits RFC 1918, IPv6 ULA and CGNAT ranges.
	AllowPrivate bool
	// AllowLinkLocal permits 169.254.0.0/16 and fe80::/10.
	AllowLinkLocal bool
	// AllowMulticast permits multicast addresses.
	AllowMulticast bool
	// AllowUnresolvable permits hostnames whose local resolution fails. Keep
	// false when probes resolve locally (DNS rebinding guard).
	AllowUnresolvable bool
	// AllowedHosts restricts hostnames to this list (exact match, or a leading
	// dot matches subdomains). Empty means any hostname.
	AllowedHosts []string
	// DeniedHosts always rejects matching hostnames (deny wins over allow).
	DeniedHosts []string
	// DeniedCIDRs are always rejected, even when a broad Allow* flag is set.
	// DefaultPolicy denies the well-known cloud metadata addresses.
	DeniedCIDRs []string
	// AllowedPorts restricts destination ports. Empty means any port.
	AllowedPorts []int
}

// DefaultPolicy returns production-safe defaults: no loopback, private,
// link-local or multicast targets, and explicit metadata-address denial.
func DefaultPolicy() Policy {
	return Policy{
		DeniedCIDRs: []string{
			"169.254.169.254/32", // AWS/GCP/Azure metadata
			"100.100.100.200/32", // Alibaba Cloud metadata
			"fd00:ec2::254/128",  // AWS IPv6 metadata
		},
	}
}

// DemoTargets returns a policy suitable for the loopback demo: loopback is
// allowed, everything else stays denied.
func DemoTargets() Policy {
	p := DefaultPolicy()
	p.AllowLoopback = true
	return p
}

// Validate parses the CIDRs and ports.
func (p Policy) Validate() error {
	for _, c := range p.DeniedCIDRs {
		if _, _, err := net.ParseCIDR(c); err != nil {
			return fmt.Errorf("security: invalid denied cidr %q: %w", c, err)
		}
	}
	for _, port := range p.AllowedPorts {
		if port < 1 || port > 65535 {
			return fmt.Errorf("security: invalid allowed port %d", port)
		}
	}
	return nil
}

// Guard validates probe targets. It is safe for concurrent use.
type Guard struct {
	policy   Policy
	resolver Resolver
	dialer   *net.Dialer
	denied   []*net.IPNet
}

// NewGuard builds a Guard. A nil resolver uses net.DefaultResolver.
func NewGuard(p Policy) (*Guard, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	g := &Guard{policy: p, resolver: net.DefaultResolver, dialer: &net.Dialer{Timeout: 10 * time.Second}}
	for _, c := range p.DeniedCIDRs {
		_, network, err := net.ParseCIDR(c)
		if err != nil {
			return nil, err
		}
		g.denied = append(g.denied, network)
	}
	return g, nil
}

// SetResolver replaces the DNS resolver (used by tests).
func (g *Guard) SetResolver(r Resolver) {
	if r != nil {
		g.resolver = r
	}
}

// Policy returns the guard policy.
func (g *Guard) Policy() Policy { return g.policy }

// CheckURL validates a probe URL: http/https only, no userinfo (credentials must
// never enter Core), allowed host and port, and a resolvable non-denied address.
func (g *Guard) CheckURL(ctx context.Context, rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("security: parse probe url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("security: unsupported probe url scheme %q", u.Scheme)
	}
	if u.User != nil {
		return errors.New("security: probe urls must not carry userinfo")
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("security: probe url has no host")
	}
	port := 0
	if rawPort := u.Port(); rawPort != "" {
		port, err = strconv.Atoi(rawPort)
		if err != nil {
			return fmt.Errorf("security: invalid probe url port %q", rawPort)
		}
	} else if u.Scheme == "https" {
		port = 443
	} else {
		port = 80
	}
	if err := g.checkHostPolicy(host); err != nil {
		return err
	}
	if err := g.checkPort(port); err != nil {
		return err
	}
	_, err = g.Resolve(ctx, host)
	return err
}

// Resolve validates a host and returns its allowed IPs. IP literals are checked
// directly; hostnames are resolved and every answer is validated before dialing
// (DNS rebinding guard).
func (g *Guard) Resolve(ctx context.Context, host string) ([]net.IPAddr, error) {
	if err := g.checkHostPolicy(host); err != nil {
		return nil, err
	}
	if ip := net.ParseIP(strings.Trim(host, "[]")); ip != nil {
		if err := g.CheckIP(ip); err != nil {
			return nil, err
		}
		return []net.IPAddr{{IP: ip}}, nil
	}
	ips, err := g.resolver.LookupIPAddr(ctx, host)
	if err != nil {
		if g.policy.AllowUnresolvable {
			return nil, nil
		}
		return nil, fmt.Errorf("security: cannot resolve probe host %q: %w", host, err)
	}
	if len(ips) == 0 {
		if g.policy.AllowUnresolvable {
			return nil, nil
		}
		return nil, fmt.Errorf("security: probe host %q resolved to no addresses", host)
	}
	for _, ip := range ips {
		if err := g.CheckIP(ip.IP); err != nil {
			return nil, fmt.Errorf("security: host %q resolved to denied address %s: %w", host, ip.IP, err)
		}
	}
	return ips, nil
}

// CheckIP validates one IP against deny CIDRs and the allow flags.
func (g *Guard) CheckIP(ip net.IP) error {
	if ip == nil {
		return fmt.Errorf("%w: empty address", ErrTargetDenied)
	}
	for _, network := range g.denied {
		if network.Contains(ip) {
			return fmt.Errorf("%w: %s is in denied cidr %s", ErrTargetDenied, ip, network)
		}
	}
	if ip.IsUnspecified() {
		return fmt.Errorf("%w: unspecified address %s", ErrTargetDenied, ip)
	}
	if ip.IsLoopback() && !g.policy.AllowLoopback {
		return fmt.Errorf("%w: loopback address %s", ErrTargetDenied, ip)
	}
	if isCGNAT(ip) && !g.policy.AllowPrivate {
		return fmt.Errorf("%w: cgnat address %s", ErrTargetDenied, ip)
	}
	if ip.IsPrivate() && !g.policy.AllowPrivate {
		return fmt.Errorf("%w: private address %s", ErrTargetDenied, ip)
	}
	if ip.IsLinkLocalUnicast() && !g.policy.AllowLinkLocal {
		return fmt.Errorf("%w: link-local address %s", ErrTargetDenied, ip)
	}
	if ip.IsMulticast() && !g.policy.AllowMulticast {
		return fmt.Errorf("%w: multicast address %s", ErrTargetDenied, ip)
	}
	return nil
}

// DialContext resolves and validates address, then dials a validated IP literal
// so a second DNS answer cannot bypass the check. The hostname is never passed to
// the dialer.
func (g *Guard) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("security: invalid dial address %q: %w", address, err)
	}
	portNum, err := strconv.Atoi(port)
	if err != nil {
		return nil, fmt.Errorf("security: invalid dial port %q: %w", port, err)
	}
	if err := g.checkPort(portNum); err != nil {
		return nil, err
	}
	ips, err := g.Resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("security: no validated address for %q", host)
	}
	var lastErr error
	for _, ip := range ips {
		if !familyMatches(network, ip.IP) {
			continue
		}
		target := net.JoinHostPort(ip.String(), port)
		if ip.Zone != "" {
			target = net.JoinHostPort(ip.String()+"%"+ip.Zone, port)
		}
		conn, err := g.dialer.DialContext(ctx, network, target)
		if err == nil {
			return conn, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("security: no %s address for %q", network, host)
	}
	return nil, lastErr
}

func (g *Guard) checkHostPolicy(host string) error {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" {
		return fmt.Errorf("%w: empty host", ErrTargetDenied)
	}
	for _, denied := range g.policy.DeniedHosts {
		if hostMatches(host, strings.ToLower(denied)) {
			return fmt.Errorf("%w: host %q is denied", ErrTargetDenied, host)
		}
	}
	if len(g.policy.AllowedHosts) == 0 {
		return nil
	}
	for _, allowed := range g.policy.AllowedHosts {
		if hostMatches(host, strings.ToLower(allowed)) {
			return nil
		}
	}
	return fmt.Errorf("%w: host %q is not in the allow list", ErrTargetDenied, host)
}

func (g *Guard) checkPort(port int) error {
	if len(g.policy.AllowedPorts) == 0 {
		return nil
	}
	for _, allowed := range g.policy.AllowedPorts {
		if port == allowed {
			return nil
		}
	}
	return fmt.Errorf("%w: port %d is not allowed", ErrTargetDenied, port)
}

func hostMatches(host, pattern string) bool {
	pattern = strings.TrimSuffix(pattern, ".")
	if pattern == "" {
		return false
	}
	if strings.HasPrefix(pattern, ".") {
		return strings.HasSuffix(host, pattern) || host == strings.TrimPrefix(pattern, ".")
	}
	return host == pattern
}

func familyMatches(network string, ip net.IP) bool {
	switch {
	case strings.HasSuffix(network, "4"):
		return ip.To4() != nil
	case strings.HasSuffix(network, "6"):
		return ip.To4() == nil
	default:
		return true
	}
}

func isCGNAT(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	return v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127
}
