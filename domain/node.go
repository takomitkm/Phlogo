// Package domain is PhlogoGnosis's engine-independent domain model: node identity,
// catalog snapshots, optimization targets and selection decisions.
//
// PhlogoGnosis owns these types; engine adapters map their own objects onto them. No
// proxy-engine package is imported here, and credentials never enter this package.
package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Protocol is a coarse protocol category, not an engine-specific implementation.
type Protocol string

const (
	ProtocolHTTP        Protocol = "http"
	ProtocolSOCKS5      Protocol = "socks5"
	ProtocolVMess       Protocol = "vmess"
	ProtocolVLESS       Protocol = "vless"
	ProtocolTrojan      Protocol = "trojan"
	ProtocolShadowsocks Protocol = "shadowsocks"
	ProtocolHysteria2   Protocol = "hysteria2"
	ProtocolTUIC        Protocol = "tuic"
	ProtocolWireGuard   Protocol = "wireguard"
	ProtocolOther       Protocol = "other"
)

// Valid reports whether p is a supported coarse protocol category.
func (p Protocol) Valid() bool {
	switch p {
	case ProtocolHTTP, ProtocolSOCKS5, ProtocolVMess, ProtocolVLESS, ProtocolTrojan,
		ProtocolShadowsocks, ProtocolHysteria2, ProtocolTUIC, ProtocolWireGuard, ProtocolOther:
		return true
	}
	return false
}

// Endpoint is a host/port pair. Host may be a DNS name or an IP literal.
type Endpoint struct {
	Host string
	Port uint16
}

// Validate checks the endpoint.
func (e Endpoint) Validate() error {
	if strings.TrimSpace(e.Host) == "" {
		return errors.New("domain: endpoint host is empty")
	}
	if e.Port == 0 {
		return errors.New("domain: endpoint port is zero")
	}
	return nil
}

// String renders host:port (IPv6 literals bracketed).
func (e Endpoint) String() string {
	return fmt.Sprintf("%s:%d", e.Host, e.Port)
}

// NodeID is PhlogoGnosis's internal node identity. It is derived from the identity
// fingerprint, so it is stable across engine restarts and node renames.
type NodeID string

// NewNodeID creates a random internal ID (used only for non-catalog objects).
func NewNodeID() NodeID { return NodeID(uuid.NewString()) }

// ParseNodeID validates an internal node ID.
func ParseNodeID(s string) (NodeID, error) {
	if _, err := uuid.Parse(s); err != nil {
		return "", fmt.Errorf("domain: invalid node id %q: %w", s, err)
	}
	return NodeID(s), nil
}

func (id NodeID) String() string { return string(id) }

// IdentityVersion versions the identity algorithm.
type IdentityVersion uint8

const (
	// IdentityVersion1 is the initial PhlogoGnosis identity algorithm.
	IdentityVersion1 IdentityVersion = 1
)

// Identity is the core-owned identity fingerprint.
type Identity struct {
	Hash    string
	Version IdentityVersion
}

// Valid reports whether the identity was computed.
func (i Identity) Valid() bool { return i.Hash != "" && i.Version != 0 }

// NodeDescriptor is what an engine adapter supplies for one node. IdentityKey is
// a stable, non-sensitive engine-computed token (for example a hash over the
// engine's credential-bearing config); PhlogoGnosis never sees the credential itself.
type NodeDescriptor struct {
	ExternalRef string
	IdentityKey string
	DisplayName string
	Protocol    Protocol
	Endpoint    Endpoint
	Attributes  map[string]string // non-sensitive connection-affecting attributes
	Source      string
}

type identityMaterial struct {
	Protocol    string            `json:"protocol"`
	Host        string            `json:"host"`
	Port        uint16            `json:"port"`
	IdentityKey string            `json:"identity_key"`
	Attributes  map[string]string `json:"attributes"`
}

// ComputeIdentity computes the canonical identity fingerprint. Names and source
// metadata are deliberately excluded; identity changes when protocol, endpoint,
// engine identity key, or any connection attribute changes.
func ComputeIdentity(desc NodeDescriptor) (Identity, error) {
	if !desc.Protocol.Valid() {
		return Identity{}, fmt.Errorf("domain: invalid protocol %q", desc.Protocol)
	}
	if err := desc.Endpoint.Validate(); err != nil {
		return Identity{}, err
	}
	if strings.TrimSpace(desc.IdentityKey) == "" {
		return Identity{}, errors.New("domain: engine identity key is required")
	}
	material := identityMaterial{
		Protocol:    strings.ToLower(string(desc.Protocol)),
		Host:        strings.ToLower(strings.TrimSpace(desc.Endpoint.Host)),
		Port:        desc.Endpoint.Port,
		IdentityKey: desc.IdentityKey,
		Attributes:  desc.Attributes,
	}
	raw, err := json.Marshal(material)
	if err != nil {
		return Identity{}, fmt.Errorf("domain: marshal identity: %w", err)
	}
	sum := sha256.Sum256(raw)
	return Identity{Hash: hex.EncodeToString(sum[:16]), Version: IdentityVersion1}, nil
}

// NodeIDFromIdentity derives the stable internal node ID from the identity hash.
func NodeIDFromIdentity(identity Identity) NodeID {
	if !identity.Valid() {
		return ""
	}
	return NodeID(uuid.NewSHA1(uuid.NameSpaceOID, []byte(identity.Hash)).String())
}

// Node is one node in a catalog snapshot.
type Node struct {
	ID          NodeID
	Identity    Identity
	ExternalRef string
	DisplayName string
	Protocol    Protocol
	Endpoint    Endpoint
	Attributes  map[string]string
	Source      string
	Generation  uint64
	FirstSeen   time.Time
	LastSeen    time.Time
}

// NewNode builds a domain node from an engine descriptor. The node ID is derived
// from the identity, not from the engine's reference.
func NewNode(desc NodeDescriptor, generation uint64, now time.Time) (Node, error) {
	identity, err := ComputeIdentity(desc)
	if err != nil {
		return Node{}, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return Node{
		ID:          NodeIDFromIdentity(identity),
		Identity:    identity,
		ExternalRef: desc.ExternalRef,
		DisplayName: desc.DisplayName,
		Protocol:    desc.Protocol,
		Endpoint:    desc.Endpoint,
		Attributes:  desc.Attributes,
		Source:      desc.Source,
		Generation:  generation,
		FirstSeen:   now,
		LastSeen:    now,
	}, nil
}

// Validate checks the node invariants.
func (n Node) Validate() error {
	if _, err := ParseNodeID(string(n.ID)); err != nil {
		return err
	}
	if !n.Identity.Valid() {
		return errors.New("domain: node identity missing")
	}
	if n.ID != NodeIDFromIdentity(n.Identity) {
		return errors.New("domain: node id does not match identity")
	}
	if !n.Protocol.Valid() {
		return fmt.Errorf("domain: invalid protocol %q", n.Protocol)
	}
	return n.Endpoint.Validate()
}
