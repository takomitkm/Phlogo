package domain

import (
	"strings"
	"testing"
	"time"
)

func testTemplate(t *testing.T, name string) PathTemplate {
	t.Helper()
	hop, err := NewHop(HopExit, HopDescriptor{
		Protocol: ProtocolTrojan, Endpoint: Endpoint{Host: "exit.example", Port: 443},
		IdentityKey: "key-exit", Attributes: map[string]string{"cipher": "aes-256-gcm"},
	}, "ext-exit", "Exit Node")
	if err != nil {
		t.Fatal(err)
	}
	return PathTemplate{
		ID: "template-1", Name: name,
		Entry:     EntryInterface{Kind: EntryKindDirect},
		Hops:      []Hop{hop},
		Transport: Transport{Kind: "tcp"},
	}
}

func endpointTarget(host string, port uint16) TargetScope {
	return TargetScope{Kind: TargetEndpoint, Endpoint: &Endpoint{Host: host, Port: port}}
}

func TestPathIDStableAcrossRenames(t *testing.T) {
	now := time.Now().UTC()
	a, err := NewPathInstance(testTemplate(t, "name-a"), endpointTarget("target.example", 443), nil, "host-ref-1", 1, now)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewPathInstance(testTemplate(t, "name-b"), endpointTarget("target.example", 443), nil, "host-ref-2", 1, now)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != b.ID {
		t.Fatalf("rename changed path identity: %s != %s", a.ID, b.ID)
	}
	if a.DisplayName == b.DisplayName {
		t.Fatal("test setup: display names should differ")
	}
}

func TestPathIDChangesWithTarget(t *testing.T) {
	now := time.Now().UTC()
	tpl := testTemplate(t, "p")
	a, err := NewPathInstance(tpl, endpointTarget("a.example", 443), nil, "ref", 1, now)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewPathInstance(tpl, endpointTarget("b.example", 443), nil, "ref", 1, now)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == b.ID || a.Fingerprint == b.Fingerprint {
		t.Fatal("different targets must produce different path ids")
	}
}

func TestPathIDChangesWithEntryAndTransport(t *testing.T) {
	now := time.Now().UTC()
	target := endpointTarget("target.example", 443)
	base := testTemplate(t, "p")
	a, _ := NewPathInstance(base, target, nil, "ref", 1, now)

	viaLAN := base
	viaLAN.Entry = EntryInterface{Kind: EntryKindInterface, Name: "eth0"}
	b, err := NewPathInstance(viaLAN, target, nil, "ref", 1, now)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == b.ID {
		t.Fatal("entry interface must be part of path id")
	}

	udp := base
	udp.Transport = Transport{Kind: "udp"}
	c, err := NewPathInstance(udp, target, nil, "ref", 1, now)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == c.ID {
		t.Fatal("transport must be part of path id")
	}
}

func TestPathIDChangesWithConstraints(t *testing.T) {
	now := time.Now().UTC()
	tpl := testTemplate(t, "p")
	target := endpointTarget("target.example", 443)
	a, _ := NewPathInstance(tpl, target, nil, "ref", 1, now)
	b, err := NewPathInstance(tpl, target, PathConstraints{"require_udp": "true"}, "ref", 1, now)
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == b.ID {
		t.Fatal("constraints must be part of path id")
	}
}

func TestMultiHopRoleOrder(t *testing.T) {
	now := time.Now().UTC()
	entry, _ := NewHop(HopEntry, HopDescriptor{Protocol: ProtocolTrojan, Endpoint: Endpoint{Host: "entry.example", Port: 443}, IdentityKey: "k1"}, "", "")
	middle, _ := NewHop(HopMiddle, HopDescriptor{Protocol: ProtocolTrojan, Endpoint: Endpoint{Host: "mid.example", Port: 443}, IdentityKey: "k2"}, "", "")
	exit, _ := NewHop(HopExit, HopDescriptor{Protocol: ProtocolTrojan, Endpoint: Endpoint{Host: "exit.example", Port: 443}, IdentityKey: "k3"}, "", "")
	tpl := PathTemplate{ID: "multi", Entry: EntryInterface{Kind: EntryKindDirect}, Hops: []Hop{entry, middle, exit}, Transport: Transport{Kind: "tcp"}}
	if _, err := NewPathInstance(tpl, endpointTarget("t.example", 443), nil, "ref", 1, now); err != nil {
		t.Fatalf("valid multi-hop path rejected: %v", err)
	}
	bad := tpl
	bad.Hops = []Hop{middle, entry, exit}
	if err := bad.Validate(); err == nil {
		t.Fatal("out-of-order hop roles must be rejected")
	}
	single := PathTemplate{ID: "single", Entry: EntryInterface{Kind: EntryKindDirect}, Hops: []Hop{entry}, Transport: Transport{Kind: "tcp"}}
	if err := single.Validate(); err == nil {
		t.Fatal("single-hop path with entry role must be rejected")
	}
}

func TestDuplicateHopRejected(t *testing.T) {
	hop, _ := NewHop(HopExit, HopDescriptor{Protocol: ProtocolTrojan, Endpoint: Endpoint{Host: "x.example", Port: 1}, IdentityKey: "k"}, "", "")
	f := hop
	f.Role = HopEntry
	tpl := PathTemplate{ID: "dup", Entry: EntryInterface{Kind: EntryKindDirect}, Hops: []Hop{f, hop}, Transport: Transport{Kind: "tcp"}}
	if err := tpl.Validate(); err == nil {
		t.Fatal("duplicate hop must be rejected")
	}
}

func TestPathSnapshotDiff(t *testing.T) {
	now := time.Now().UTC()
	tpl := testTemplate(t, "p")
	a, _ := NewPathInstance(tpl, endpointTarget("a.example", 443), nil, "ref", 1, now)
	b, _ := NewPathInstance(tpl, endpointTarget("b.example", 443), nil, "ref", 1, now)
	old, err := NewPathSnapshot("host", "r1", 1, now, time.Hour, []PathInstance{a})
	if err != nil {
		t.Fatal(err)
	}
	next, err := NewPathSnapshot("host", "r2", 2, now, time.Hour, []PathInstance{a.MarkValidated(now), b})
	if err != nil {
		t.Fatal(err)
	}
	diff := DiffPaths(old, next)
	if len(diff.Added) != 1 || diff.Added[0] != b.ID {
		t.Fatalf("added = %v", diff.Added)
	}
	if len(diff.Changed) != 1 || diff.Changed[0] != a.ID {
		t.Fatalf("changed = %v", diff.Changed)
	}
}

func TestPathValidationLifecycle(t *testing.T) {
	now := time.Now().UTC()
	p, _ := NewPathInstance(testTemplate(t, "p"), endpointTarget("a.example", 443), nil, "ref", 1, now)
	if p.Validation != ValidationUnknown {
		t.Fatalf("new path validation = %q", p.Validation)
	}
	valid := p.MarkValidated(now.Add(time.Second))
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	invalid := valid.MarkInvalid(InvalidationNetworkChanged, now.Add(2*time.Second))
	if err := invalid.Validate(); err != nil {
		t.Fatal(err)
	}
	if invalid.InvalidationReason != InvalidationNetworkChanged {
		t.Fatalf("reason = %q", invalid.InvalidationReason)
	}
	wrong := valid
	wrong.InvalidationReason = InvalidationNone
	wrong.Validation = ValidationInvalid
	if err := wrong.Validate(); err == nil {
		t.Fatal("invalid path without reason must fail validation")
	}
}

func TestPathIDValidationRejectsWrongStructure(t *testing.T) {
	now := time.Now().UTC()
	p, _ := NewPathInstance(testTemplate(t, "p"), endpointTarget("a.example", 443), nil, "ref", 1, now)
	tampered := p
	tampered.Target = endpointTarget("evil.example", 443)
	if err := tampered.Validate(); err == nil {
		t.Fatal("tampered path must fail identity validation")
	}
	if _, err := ParsePathID("not-a-uuid"); err == nil {
		t.Fatal("invalid path id must be rejected")
	}
}

func TestTargetScopeValidation(t *testing.T) {
	bad := TargetScope{Kind: TargetEndpoint, Endpoint: &Endpoint{Host: "a", Port: 1}, ASN: 1}
	if err := bad.Validate(); err == nil {
		t.Fatal("mixed target scope must be rejected")
	}
	asn := TargetScope{Kind: TargetASNPort, ASN: 64512, Port: 443}
	if err := asn.Validate(); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(asn.Canonical(), "asn_port:") {
		t.Fatalf("canonical = %q", asn.Canonical())
	}
}

func TestObservationStates(t *testing.T) {
	prov := Provenance{Source: SourceActiveProbe, Observer: "local", Scope: ScopeNodeConnectivity}
	now := time.Now().UTC()
	zero := NewMeasuredObservation("rtt.p50_ms", 0, "ms", now, prov)
	if zero.State != MetricZero || zero.Value == nil || *zero.Value != 0 {
		t.Fatalf("zero observation = %+v", zero)
	}
	if err := zero.Validate(); err != nil {
		t.Fatal(err)
	}
	unknown := NewUnknownObservation("rtt.p50_ms", now, prov, "not measured")
	if unknown.State != MetricUnknown || unknown.Value != nil {
		t.Fatalf("unknown observation = %+v", unknown)
	}
	if err := unknown.Validate(); err != nil {
		t.Fatal(err)
	}
	if (Observation{Metric: "x", State: MetricUnknown, Value: ptr(0), Timestamp: now, Provenance: prov}).Validate() == nil {
		t.Fatal("unknown with value must be rejected")
	}
	endToEnd := Provenance{Source: SourceActiveProbe, Observer: "local", Scope: ScopePathEndToEnd}
	if err := (Observation{Metric: "x", State: MetricUnknown, Timestamp: now, Provenance: endToEnd}).Validate(); err == nil {
		t.Fatal("end-to-end observation without path id must be rejected")
	}
	if !unknown.IsFresh(now.Add(time.Second), time.Minute) {
		t.Fatal("fresh observation reported stale")
	}
	if unknown.IsFresh(now.Add(2*time.Minute), time.Minute) {
		t.Fatal("stale observation reported fresh")
	}
}

func ptr(v float64) *float64 { return &v }

func TestWorkloadParsing(t *testing.T) {
	if _, err := ParseWorkload("voice"); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseWorkload("unknown-workload"); err == nil {
		t.Fatal("unknown workload must be rejected")
	}
}
