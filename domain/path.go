package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
)

// PathID is PhlogoGnosis's internal, opaque path identity. It is derived from the
// structural fingerprint (entry interface + path elements + transport + target
// scope + constraints) and is therefore stable across renames and host restarts.
type PathID string

// ParsePathID validates an internal path ID.
func ParsePathID(s string) (PathID, error) {
	if _, err := uuid.Parse(s); err != nil {
		return "", fmt.Errorf("domain: invalid path id %q: %w", s, err)
	}
	return PathID(s), nil
}

func (id PathID) String() string { return string(id) }

// EntryInterfaceKind describes where a path enters the network.
type EntryInterfaceKind string

const (
	// EntryKindDirect is a host-owned direct network entry (no explicit interface).
	EntryKindDirect EntryInterfaceKind = "direct"
	// EntryKindInterface is a named local network interface.
	EntryKindInterface EntryInterfaceKind = "interface"
	// EntryKindHost is an opaque host-provided entry point (for example an engine
	// listener or a local tunnel endpoint). The name is not a credential.
	EntryKindHost EntryInterfaceKind = "host"
)

func (k EntryInterfaceKind) Valid() bool {
	switch k {
	case EntryKindDirect, EntryKindInterface, EntryKindHost:
		return true
	}
	return false
}

// EntryInterface is part of the path identity: the same exit reached through a
// different local interface is a different path.
type EntryInterface struct {
	Kind EntryInterfaceKind
	Name string
}

// Validate checks the entry interface.
func (e EntryInterface) Validate() error {
	if !e.Kind.Valid() {
		return fmt.Errorf("domain: invalid entry interface kind %q", e.Kind)
	}
	if e.Kind != EntryKindDirect && strings.TrimSpace(e.Name) == "" {
		return errors.New("domain: entry interface name is required for interface/host entries")
	}
	return nil
}

// HopRole separates entry, middle and exit elements of a multi-hop path. A
// single-hop path's only element has the exit role.
type HopRole string

const (
	HopEntry  HopRole = "entry"
	HopMiddle HopRole = "middle"
	HopExit   HopRole = "exit"
)

func (r HopRole) Valid() bool {
	switch r {
	case HopEntry, HopMiddle, HopExit:
		return true
	}
	return false
}

// HopIdentity is the stable identity of one path element. It is computed from
// connection-affecting fields only; roles, names and external references are not
// identity.
type HopIdentity struct {
	Hash    string
	Version IdentityVersion
}

// Valid reports whether the hop identity was computed.
func (i HopIdentity) Valid() bool { return i.Hash != "" && i.Version != 0 }

// EndpointID is the stable identity of a host/port pair.
type EndpointID string

// HopDescriptor is the non-sensitive input used to compute a hop identity. The
// engine's IdentityKey must be a stable, non-sensitive token (for example a hash
// over the engine's credential-bearing config); raw credentials never enter Core.
type HopDescriptor struct {
	Protocol    Protocol
	Endpoint    Endpoint
	IdentityKey string
	Attributes  map[string]string
}

// ComputeHopIdentity computes the hop identity fingerprint. It mirrors
// ComputeIdentity but uses a distinct domain-separation marker so a hop and a
// node with identical fields do not share a hash.
func ComputeHopIdentity(desc HopDescriptor) (HopIdentity, error) {
	if !desc.Protocol.Valid() {
		return HopIdentity{}, fmt.Errorf("domain: invalid hop protocol %q", desc.Protocol)
	}
	if err := desc.Endpoint.Validate(); err != nil {
		return HopIdentity{}, err
	}
	if strings.TrimSpace(desc.IdentityKey) == "" {
		return HopIdentity{}, errors.New("domain: hop identity key is required")
	}
	attrs := desc.Attributes
	if attrs == nil {
		attrs = map[string]string{}
	}
	material := struct {
		Kind        string            `json:"kind"`
		Protocol    string            `json:"protocol"`
		Host        string            `json:"host"`
		Port        uint16            `json:"port"`
		IdentityKey string            `json:"identity_key"`
		Attributes  map[string]string `json:"attributes"`
	}{
		Kind:        "hop",
		Protocol:    strings.ToLower(string(desc.Protocol)),
		Host:        strings.ToLower(strings.TrimSpace(desc.Endpoint.Host)),
		Port:        desc.Endpoint.Port,
		IdentityKey: desc.IdentityKey,
		Attributes:  attrs,
	}
	raw, err := json.Marshal(material)
	if err != nil {
		return HopIdentity{}, fmt.Errorf("domain: marshal hop identity: %w", err)
	}
	sum := sha256.Sum256(raw)
	return HopIdentity{Hash: hex.EncodeToString(sum[:16]), Version: IdentityVersion1}, nil
}

// ComputeChainIdentity derives the stable identity of an ordered hop chain. It
// hashes only the ordered role+hop-identity pairs, so display names, external
// references and catalog ordering never change it. Reordering hops does change
// it because the chain structure is different.
func ComputeChainIdentity(hops []Hop) (string, error) {
	if len(hops) == 0 {
		return "", errors.New("domain: chain identity requires at least one hop")
	}
	type element struct {
		Role     string `json:"role"`
		Identity string `json:"identity"`
	}
	material := struct {
		Kind     string    `json:"kind"`
		Elements []element `json:"elements"`
	}{Kind: "chain"}
	for _, hop := range hops {
		if !hop.Role.Valid() {
			return "", fmt.Errorf("domain: invalid hop role %q", hop.Role)
		}
		if !hop.Identity.Valid() {
			return "", errors.New("domain: hop identity missing")
		}
		material.Elements = append(material.Elements, element{Role: string(hop.Role), Identity: hop.Identity.Hash})
	}
	raw, err := json.Marshal(material)
	if err != nil {
		return "", fmt.Errorf("domain: marshal chain identity: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16]), nil
}

// ComputeEndpointIdentity computes the endpoint identity fingerprint.
func ComputeEndpointIdentity(ep Endpoint) (EndpointID, error) {
	if err := ep.Validate(); err != nil {
		return "", err
	}
	material := struct {
		Kind string `json:"kind"`
		Host string `json:"host"`
		Port uint16 `json:"port"`
	}{Kind: "endpoint", Host: strings.ToLower(strings.TrimSpace(ep.Host)), Port: ep.Port}
	raw, err := json.Marshal(material)
	if err != nil {
		return "", fmt.Errorf("domain: marshal endpoint identity: %w", err)
	}
	sum := sha256.Sum256(raw)
	return EndpointID(hex.EncodeToString(sum[:16])), nil
}

// Hop is one element of a path. DisplayName and ExternalRef do not affect
// identity; changing Protocol, Endpoint, IdentityKey or Attributes does.
type Hop struct {
	Role        HopRole
	Identity    HopIdentity
	Protocol    Protocol
	Endpoint    Endpoint
	ExternalRef string
	DisplayName string
	Attributes  map[string]string
}

// NewHop builds a path element from a non-sensitive descriptor.
func NewHop(role HopRole, desc HopDescriptor, externalRef, displayName string) (Hop, error) {
	if !role.Valid() {
		return Hop{}, fmt.Errorf("domain: invalid hop role %q", role)
	}
	identity, err := ComputeHopIdentity(desc)
	if err != nil {
		return Hop{}, err
	}
	return Hop{
		Role: role, Identity: identity, Protocol: desc.Protocol, Endpoint: desc.Endpoint,
		ExternalRef: externalRef, DisplayName: displayName, Attributes: desc.Attributes,
	}, nil
}

// Validate checks hop invariants.
func (h Hop) Validate() error {
	if !h.Role.Valid() {
		return fmt.Errorf("domain: invalid hop role %q", h.Role)
	}
	if !h.Identity.Valid() {
		return errors.New("domain: hop identity missing")
	}
	if !h.Protocol.Valid() {
		return fmt.Errorf("domain: invalid hop protocol %q", h.Protocol)
	}
	return h.Endpoint.Validate()
}

// Transport describes the transport of a path. Kind is a coarse, host-neutral
// label (tcp, udp, quic, ws, tls, ...). Attributes may contain non-sensitive
// transport parameters. The transport is part of the path identity.
type Transport struct {
	Kind       string
	Attributes map[string]string
}

// Validate checks the transport.
func (t Transport) Validate() error {
	if strings.TrimSpace(t.Kind) == "" {
		return errors.New("domain: transport kind is required")
	}
	return nil
}

// TargetScopeKind is the granularity of a decision target.
type TargetScopeKind string

const (
	// TargetEndpoint is a concrete host/port target.
	TargetEndpoint TargetScopeKind = "endpoint"
	// TargetASNPort is an ASN plus destination port (for example a game server
	// region) without pinning a single host.
	TargetASNPort TargetScopeKind = "asn_port"
	// TargetCategory is a workload-defined target category (for example "web").
	TargetCategory TargetScopeKind = "category"
)

func (k TargetScopeKind) Valid() bool {
	switch k {
	case TargetEndpoint, TargetASNPort, TargetCategory:
		return true
	}
	return false
}

// TargetScope is the target dimension of a path identity. A path to a different
// target is a different path even when every hop is identical.
type TargetScope struct {
	Kind     TargetScopeKind
	Endpoint *Endpoint
	ASN      uint32
	Port     uint16
	Category string
}

// Validate checks that exactly the fields required by Kind are present.
func (t TargetScope) Validate() error {
	if !t.Kind.Valid() {
		return fmt.Errorf("domain: invalid target scope kind %q", t.Kind)
	}
	switch t.Kind {
	case TargetEndpoint:
		if t.Endpoint == nil {
			return errors.New("domain: endpoint target requires an endpoint")
		}
		if t.ASN != 0 || t.Port != 0 || t.Category != "" {
			return errors.New("domain: endpoint target must not set asn/port/category")
		}
		return t.Endpoint.Validate()
	case TargetASNPort:
		if t.ASN == 0 {
			return errors.New("domain: asn_port target requires a non-zero ASN")
		}
		if t.Port == 0 {
			return errors.New("domain: asn_port target requires a non-zero port")
		}
		if t.Endpoint != nil || t.Category != "" {
			return errors.New("domain: asn_port target must not set endpoint/category")
		}
		return nil
	case TargetCategory:
		if strings.TrimSpace(t.Category) == "" {
			return errors.New("domain: category target requires a category")
		}
		if t.Endpoint != nil || t.ASN != 0 || t.Port != 0 {
			return errors.New("domain: category target must not set endpoint/asn/port")
		}
		return nil
	}
	return nil
}

// Canonical renders the target scope in a stable, log-safe form.
func (t TargetScope) Canonical() string {
	switch t.Kind {
	case TargetEndpoint:
		if t.Endpoint == nil {
			return "endpoint:"
		}
		return "endpoint:" + strings.ToLower(t.Endpoint.Host) + ":" + fmt.Sprint(t.Endpoint.Port)
	case TargetASNPort:
		return fmt.Sprintf("asn_port:%d/%d", t.ASN, t.Port)
	case TargetCategory:
		return "category:" + strings.ToLower(t.Category)
	}
	return string(t.Kind)
}

// PathConstraints are host-neutral requirements that are part of the path
// identity (for example "require_udp": "true"). Keeping constraints in the
// identity means a path with different requirements cannot silently reuse
// history from another path.
type PathConstraints map[string]string

// Validate checks that keys and values are non-empty.
func (c PathConstraints) Validate() error {
	for k, v := range c {
		if strings.TrimSpace(k) == "" {
			return errors.New("domain: path constraint key is empty")
		}
		if strings.TrimSpace(v) == "" {
			return fmt.Errorf("domain: path constraint %q has an empty value", k)
		}
	}
	return nil
}

// PathDescriptor is the full structural input of a path identity.
type PathDescriptor struct {
	Entry       EntryInterface
	Hops        []Hop
	Transport   Transport
	Target      TargetScope
	Constraints PathConstraints
}

// Validate checks the descriptor.
func (d PathDescriptor) Validate() error {
	if err := d.Entry.Validate(); err != nil {
		return err
	}
	if err := d.Transport.Validate(); err != nil {
		return err
	}
	if err := d.Target.Validate(); err != nil {
		return err
	}
	if err := d.Constraints.Validate(); err != nil {
		return err
	}
	if err := validateHopOrder(d.Hops); err != nil {
		return err
	}
	return nil
}

func validateHopOrder(hops []Hop) error {
	if len(hops) == 0 {
		return nil
	}
	seen := map[HopIdentity]bool{}
	for i, h := range hops {
		if err := h.Validate(); err != nil {
			return err
		}
		if seen[h.Identity] {
			return errors.New("domain: duplicate hop in path")
		}
		seen[h.Identity] = true
		switch {
		case len(hops) == 1:
			if h.Role != HopExit {
				return errors.New("domain: a single-hop path must use the exit role")
			}
		case i == 0:
			if h.Role != HopEntry {
				return errors.New("domain: first hop must use the entry role")
			}
		case i == len(hops)-1:
			if h.Role != HopExit {
				return errors.New("domain: last hop must use the exit role")
			}
		default:
			if h.Role != HopMiddle {
				return errors.New("domain: middle hops must use the middle role")
			}
		}
	}
	return nil
}

type pathFingerprintMaterial struct {
	Entry       entryMaterial       `json:"entry"`
	Elements    []hopMaterial       `json:"elements"`
	Transport   transportMaterial   `json:"transport"`
	TargetScope targetScopeMaterial `json:"target_scope"`
	Constraints map[string]string   `json:"constraints"`
}

type entryMaterial struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

type hopMaterial struct {
	Role     string `json:"role"`
	Identity string `json:"identity"`
}

type transportMaterial struct {
	Kind       string            `json:"kind"`
	Attributes map[string]string `json:"attributes"`
}

type targetScopeMaterial struct {
	Kind     string `json:"kind"`
	Host     string `json:"host,omitempty"`
	Port     uint16 `json:"port,omitempty"`
	ASN      uint32 `json:"asn,omitempty"`
	Category string `json:"category,omitempty"`
}

func targetMaterial(t TargetScope) targetScopeMaterial {
	m := targetScopeMaterial{Kind: string(t.Kind)}
	switch t.Kind {
	case TargetEndpoint:
		if t.Endpoint != nil {
			m.Host = strings.ToLower(strings.TrimSpace(t.Endpoint.Host))
			m.Port = t.Endpoint.Port
		}
	case TargetASNPort:
		m.ASN = t.ASN
		m.Port = t.Port
	case TargetCategory:
		m.Category = strings.ToLower(strings.TrimSpace(t.Category))
	}
	return m
}

// ComputePathFingerprint hashes the canonical path structure. Names, external
// references and display names are deliberately excluded.
func ComputePathFingerprint(d PathDescriptor) (string, error) {
	if err := d.Validate(); err != nil {
		return "", err
	}
	attrs := d.Transport.Attributes
	if attrs == nil {
		attrs = map[string]string{}
	}
	constraints := d.Constraints
	if constraints == nil {
		constraints = map[string]string{}
	}
	elements := make([]hopMaterial, 0, len(d.Hops))
	for _, h := range d.Hops {
		elements = append(elements, hopMaterial{Role: string(h.Role), Identity: h.Identity.Hash})
	}
	material := pathFingerprintMaterial{
		Entry:       entryMaterial{Kind: string(d.Entry.Kind), Name: strings.ToLower(strings.TrimSpace(d.Entry.Name))},
		Elements:    elements,
		Transport:   transportMaterial{Kind: strings.ToLower(strings.TrimSpace(d.Transport.Kind)), Attributes: attrs},
		TargetScope: targetMaterial(d.Target),
		Constraints: constraints,
	}
	raw, err := json.Marshal(material)
	if err != nil {
		return "", fmt.Errorf("domain: marshal path fingerprint: %w", err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16]), nil
}

// PathIDFromFingerprint derives the opaque internal path ID from a structural
// fingerprint.
func PathIDFromFingerprint(fingerprint string) (PathID, error) {
	if len(fingerprint) != 32 {
		return "", fmt.Errorf("domain: invalid path fingerprint %q", fingerprint)
	}
	if _, err := hex.DecodeString(fingerprint); err != nil {
		return "", fmt.Errorf("domain: invalid path fingerprint %q: %w", fingerprint, err)
	}
	return PathID(uuid.NewSHA1(uuid.NameSpaceOID, []byte("phlogognosis-path:"+fingerprint)).String()), nil
}

// ValidationState is the lifecycle state of a path's validity. It is separate
// from measurement quality: a slow but valid path is still valid, and an invalid
// path must not be recommended regardless of its historical latency.
type ValidationState string

const (
	ValidationUnknown ValidationState = "unknown"
	ValidationValid   ValidationState = "valid"
	ValidationInvalid ValidationState = "invalid"
	ValidationExpired ValidationState = "expired"
)

// Valid reports whether s is a known validation state.
func (s ValidationState) Valid() bool {
	switch s {
	case ValidationUnknown, ValidationValid, ValidationInvalid, ValidationExpired:
		return true
	}
	return false
}

// InvalidationReason explains why a path stopped being valid. It is deliberately
// distinct from "high latency": latency is a quality signal, not a validity
// signal.
type InvalidationReason string

const (
	InvalidationNone               InvalidationReason = ""
	InvalidationHostReferenceLost  InvalidationReason = "host_reference_lost"
	InvalidationPathRemoved        InvalidationReason = "path_removed"
	InvalidationStructureChanged   InvalidationReason = "structure_changed"
	InvalidationNetworkChanged     InvalidationReason = "network_changed"
	InvalidationProbeFailed        InvalidationReason = "probe_failed"
	InvalidationMeasurementExpired InvalidationReason = "measurement_expired"
	InvalidationConfigGeneration   InvalidationReason = "config_generation_changed"
)

// Valid reports whether r is a known invalidation reason (empty means none).
func (r InvalidationReason) Valid() bool {
	switch r {
	case InvalidationNone, InvalidationHostReferenceLost, InvalidationPathRemoved,
		InvalidationStructureChanged, InvalidationNetworkChanged, InvalidationProbeFailed,
		InvalidationMeasurementExpired, InvalidationConfigGeneration:
		return true
	}
	return false
}

// PathTemplate is the static, target-independent topology of a path.
type PathTemplate struct {
	ID        string
	Name      string
	Entry     EntryInterface
	Hops      []Hop
	Transport Transport
}

// Validate checks the template.
func (t PathTemplate) Validate() error {
	if strings.TrimSpace(t.ID) == "" {
		return errors.New("domain: path template id is required")
	}
	if err := t.Entry.Validate(); err != nil {
		return err
	}
	if err := t.Transport.Validate(); err != nil {
		return err
	}
	return validateHopOrder(t.Hops)
}

// Descriptor returns the structural descriptor for a concrete target/constraint set.
func (t PathTemplate) Descriptor(target TargetScope, constraints PathConstraints) PathDescriptor {
	return PathDescriptor{Entry: t.Entry, Hops: t.Hops, Transport: t.Transport, Target: target, Constraints: constraints}
}

// PathInstance is the decision object: a template bound to a target scope and
// constraint set, with a structural revision and validation lifecycle. Names and
// host references are not identity.
type PathInstance struct {
	ID           PathID
	TemplateID   string
	HostRef      string
	DisplayName  string
	Entry        EntryInterface
	Hops         []Hop
	Transport    Transport
	Target       TargetScope
	Constraints  PathConstraints
	Fingerprint  string
	Revision     string
	Generation   uint64
	Capabilities map[string]bool
	ValidSince   time.Time
	// LastValidatedAt is the last time the host or a probe confirmed the path
	// structure still exists. Zero means never validated.
	LastValidatedAt    time.Time
	Validation         ValidationState
	InvalidationReason InvalidationReason
}

// NewPathInstance builds a path instance from a template and target.
func NewPathInstance(t PathTemplate, target TargetScope, constraints PathConstraints, hostRef string, generation uint64, now time.Time) (PathInstance, error) {
	if err := t.Validate(); err != nil {
		return PathInstance{}, err
	}
	if generation == 0 {
		return PathInstance{}, errors.New("domain: path generation is required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	desc := t.Descriptor(target, constraints)
	fingerprint, err := ComputePathFingerprint(desc)
	if err != nil {
		return PathInstance{}, err
	}
	id, err := PathIDFromFingerprint(fingerprint)
	if err != nil {
		return PathInstance{}, err
	}
	return PathInstance{
		ID: id, TemplateID: t.ID, HostRef: hostRef, DisplayName: t.Name,
		Entry: t.Entry, Hops: append([]Hop(nil), t.Hops...), Transport: t.Transport,
		Target: target, Constraints: constraints, Fingerprint: fingerprint, Revision: fingerprint,
		Generation: generation, ValidSince: now, Validation: ValidationUnknown,
	}, nil
}

// Descriptor returns the structural descriptor of this instance.
func (p PathInstance) Descriptor() PathDescriptor {
	return PathDescriptor{Entry: p.Entry, Hops: p.Hops, Transport: p.Transport, Target: p.Target, Constraints: p.Constraints}
}

// ChainIdentity returns the stable identity of this path's ordered hop chain.
func (p PathInstance) ChainIdentity() (string, error) {
	return ComputeChainIdentity(p.Hops)
}

// Validate checks identity consistency and lifecycle invariants.
func (p PathInstance) Validate() error {
	if _, err := ParsePathID(string(p.ID)); err != nil {
		return err
	}
	if p.Generation == 0 {
		return errors.New("domain: path generation is zero")
	}
	if !p.Validation.Valid() {
		return fmt.Errorf("domain: invalid validation state %q", p.Validation)
	}
	if !p.InvalidationReason.Valid() {
		return fmt.Errorf("domain: invalid invalidation reason %q", p.InvalidationReason)
	}
	if p.Validation == ValidationValid && p.LastValidatedAt.IsZero() {
		return errors.New("domain: a valid path requires last_validated_at")
	}
	if p.Validation == ValidationInvalid && p.InvalidationReason == InvalidationNone {
		return errors.New("domain: an invalid path requires an invalidation reason")
	}
	fingerprint, err := ComputePathFingerprint(p.Descriptor())
	if err != nil {
		return err
	}
	if p.Fingerprint != "" && p.Fingerprint != fingerprint {
		return errors.New("domain: path fingerprint does not match structure")
	}
	id, err := PathIDFromFingerprint(fingerprint)
	if err != nil {
		return err
	}
	if p.ID != id {
		return errors.New("domain: path id does not match structure")
	}
	if p.Revision != "" && p.Revision != fingerprint {
		return errors.New("domain: path revision does not match structure")
	}
	return nil
}

// MarkValidated returns a copy marked valid at now.
func (p PathInstance) MarkValidated(now time.Time) PathInstance {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	p.Validation = ValidationValid
	p.LastValidatedAt = now
	p.InvalidationReason = InvalidationNone
	return p
}

// MarkInvalid returns a copy marked invalid with the given reason.
func (p PathInstance) MarkInvalid(reason InvalidationReason, now time.Time) PathInstance {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if reason == InvalidationNone {
		reason = InvalidationProbeFailed
	}
	p.Validation = ValidationInvalid
	p.InvalidationReason = reason
	return p
}

// MarkExpired returns a copy marked expired.
func (p PathInstance) MarkExpired(now time.Time) PathInstance {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	p.Validation = ValidationExpired
	p.InvalidationReason = InvalidationMeasurementExpired
	return p
}

// Capability reports whether the host advertised a per-path capability
// (for example "stream", "packet", "path_probe", "passive_telemetry").
func (p PathInstance) Capability(name string) bool {
	if p.Capabilities == nil {
		return false
	}
	return p.Capabilities[name]
}

// MatchesTarget reports whether the path was created for the given target scope.
func (p PathInstance) MatchesTarget(target TargetScope) bool {
	return p.Target == target
}

// PathSnapshot is a versioned, immutable view of host paths. A generation change
// invalidates measurements from older generations.
type PathSnapshot struct {
	Host       string
	Generation uint64
	Revision   string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	Paths      []PathInstance
}

// NewPathSnapshot builds and validates a path snapshot. Path IDs must be unique.
func NewPathSnapshot(host, revision string, generation uint64, createdAt time.Time, ttl time.Duration, paths []PathInstance) (PathSnapshot, error) {
	if strings.TrimSpace(host) == "" {
		return PathSnapshot{}, errors.New("domain: path snapshot host is empty")
	}
	if generation == 0 {
		return PathSnapshot{}, errors.New("domain: path snapshot generation is zero")
	}
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	seen := map[PathID]bool{}
	for _, p := range paths {
		if err := p.Validate(); err != nil {
			return PathSnapshot{}, err
		}
		if seen[p.ID] {
			return PathSnapshot{}, fmt.Errorf("domain: duplicate path id %s", p.ID)
		}
		seen[p.ID] = true
	}
	var expires time.Time
	if ttl > 0 {
		expires = createdAt.Add(ttl)
	}
	return PathSnapshot{
		Host: host, Generation: generation, Revision: revision, CreatedAt: createdAt,
		ExpiresAt: expires, Paths: append([]PathInstance(nil), paths...),
	}, nil
}

// Expired reports whether the snapshot is expired at now.
func (s PathSnapshot) Expired(now time.Time) bool {
	return !s.ExpiresAt.IsZero() && !now.Before(s.ExpiresAt)
}

// Get returns a path by internal ID.
func (s PathSnapshot) Get(id PathID) (PathInstance, bool) {
	for _, p := range s.Paths {
		if p.ID == id {
			return p, true
		}
	}
	return PathInstance{}, false
}

// ByID returns paths keyed by internal ID.
func (s PathSnapshot) ByID() map[PathID]PathInstance {
	out := make(map[PathID]PathInstance, len(s.Paths))
	for _, p := range s.Paths {
		out[p.ID] = p
	}
	return out
}

// PathDiff describes path changes between two snapshots.
type PathDiff struct {
	Added   []PathID
	Removed []PathID
	Changed []PathID
}

// DiffPaths compares two snapshots by path identity, revision and validation.
// Renames are ignored (display name is not identity).
func DiffPaths(old, next PathSnapshot) PathDiff {
	o, n := old.ByID(), next.ByID()
	var d PathDiff
	for id, cur := range n {
		prev, existed := o[id]
		if !existed {
			d.Added = append(d.Added, id)
			continue
		}
		if prev.Revision != cur.Revision || prev.Generation != cur.Generation ||
			prev.Validation != cur.Validation || prev.InvalidationReason != cur.InvalidationReason ||
			!equalStringMap(prev.Constraints, cur.Constraints) {
			d.Changed = append(d.Changed, id)
		}
	}
	for id := range o {
		if _, exists := n[id]; !exists {
			d.Removed = append(d.Removed, id)
		}
	}
	sort.Slice(d.Added, func(i, j int) bool { return d.Added[i] < d.Added[j] })
	sort.Slice(d.Removed, func(i, j int) bool { return d.Removed[i] < d.Removed[j] })
	sort.Slice(d.Changed, func(i, j int) bool { return d.Changed[i] < d.Changed[j] })
	return d
}
