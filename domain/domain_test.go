package domain

import (
	"testing"
	"time"
)

func desc(name string) NodeDescriptor {
	return NodeDescriptor{
		ExternalRef: "ext-" + name,
		IdentityKey: "key-" + name,
		DisplayName: "Display " + name,
		Protocol:    ProtocolTrojan,
		Endpoint:    Endpoint{Host: "a.example", Port: 443},
		Attributes:  map[string]string{"cipher": "aes-256-gcm"},
		Source:      "source-a",
	}
}

func TestIdentityIgnoresDisplayNameAndRef(t *testing.T) {
	a := desc("a")
	b := desc("a")
	b.DisplayName = "renamed"
	b.ExternalRef = "different-ref"
	b.Source = "source-b"
	ia, err := ComputeIdentity(a)
	if err != nil {
		t.Fatal(err)
	}
	ib, err := ComputeIdentity(b)
	if err != nil {
		t.Fatal(err)
	}
	if ia != ib {
		t.Fatalf("display/ref/source must not change identity: %+v %+v", ia, ib)
	}
}

func TestIdentityChangesWithConnectionAttributes(t *testing.T) {
	a := desc("a")
	b := desc("a")
	b.Attributes = map[string]string{"cipher": "chacha20-poly1305"}
	ia, _ := ComputeIdentity(a)
	ib, _ := ComputeIdentity(b)
	if ia.Hash == ib.Hash {
		t.Fatalf("connection attribute change must change identity")
	}
}

func TestNodeIDStableFromIdentity(t *testing.T) {
	identity, _ := ComputeIdentity(desc("stable"))
	id := NodeIDFromIdentity(identity)
	if id != NodeIDFromIdentity(identity) || id == "" {
		t.Fatalf("node id must be stable and non-empty")
	}
}

func TestCatalogDiff(t *testing.T) {
	now := time.Now().UTC()
	makeNode := func(name string, gen uint64) Node {
		n, err := NewNode(desc(name), gen, now)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	a := makeNode("a", 1)
	aNext := makeNode("a", 2)
	b := makeNode("b", 1)
	old, err := NewCatalogSnapshot("fake", "r1", 1, now, time.Hour, []Node{a})
	if err != nil {
		t.Fatal(err)
	}
	next, err := NewCatalogSnapshot("fake", "r2", 2, now, time.Hour, []Node{aNext, b})
	if err != nil {
		t.Fatal(err)
	}
	diff := DiffCatalog(old, next)
	if len(diff.Added) != 1 || diff.Added[0] != b.ID {
		t.Fatalf("added = %v", diff.Added)
	}
	if len(diff.Changed) != 1 || diff.Changed[0] != a.ID {
		t.Fatalf("changed = %v", diff.Changed)
	}
}

func TestSnapshotExpired(t *testing.T) {
	now := time.Now().UTC()
	s, err := NewCatalogSnapshot("fake", "r", 1, now, time.Minute, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s.Expired(now.Add(30 * time.Second)) {
		t.Fatalf("snapshot expired too early")
	}
	if !s.Expired(now.Add(2 * time.Minute)) {
		t.Fatalf("snapshot must expire")
	}
}
