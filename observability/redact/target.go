package redact

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/takomitkm/PhlogoGnosis/domain"
)

// RedactHost hashes a host name so logs can correlate targets without recording
// the address itself.
func RedactHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("host:" + host))
	return "host-" + hex.EncodeToString(sum[:6])
}

// RedactAddress hashes a local/remote socket address.
func RedactAddress(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("addr:" + addr))
	return "addr-" + hex.EncodeToString(sum[:6])
}

// RedactTarget renders a target scope without exposing the host. Ports and ASNs
// are retained because they are routing context, not addresses.
func RedactTarget(t domain.TargetScope) string {
	switch t.Kind {
	case domain.TargetEndpoint:
		if t.Endpoint == nil {
			return "endpoint:"
		}
		return fmt.Sprintf("endpoint:%s:%d", RedactHost(t.Endpoint.Host), t.Endpoint.Port)
	case domain.TargetASNPort:
		return fmt.Sprintf("asn_port:%d/%d", t.ASN, t.Port)
	case domain.TargetCategory:
		// Categories are policy labels, not addresses.
		return "category:" + strings.ToLower(t.Category)
	}
	return string(t.Kind)
}

// RedactProvenance returns a copy safe for user-facing logs. The target host is
// hashed, addresses are hashed, and the network interface name is kept because it
// identifies a local link rather than a remote endpoint.
func RedactProvenance(p domain.Provenance) domain.Provenance {
	orig := p.Target
	p.Target = domain.TargetScope{Kind: orig.Kind}
	switch orig.Kind {
	case domain.TargetEndpoint:
		if orig.Endpoint != nil {
			p.Target.Endpoint = &domain.Endpoint{Host: RedactHost(orig.Endpoint.Host), Port: orig.Endpoint.Port}
		}
	case domain.TargetASNPort:
		p.Target.ASN = orig.ASN
		p.Target.Port = orig.Port
	case domain.TargetCategory:
		p.Target.Category = orig.Category
	}
	p.LocalAddress = RedactAddress(p.LocalAddress)
	p.RemoteAddress = RedactAddress(p.RemoteAddress)
	return p
}
