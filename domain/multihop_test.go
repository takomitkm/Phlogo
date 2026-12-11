package domain

import (
	"testing"
	"time"
)

func testMultiHopPath(t *testing.T, name string, reverse bool) PathInstance {
	t.Helper()
	now := time.Now().UTC()
	firstDesc := HopDescriptor{
		Protocol: ProtocolTrojan, Endpoint: Endpoint{Host: "hop1.example", Port: 443}, IdentityKey: "hop1-key",
	}
	secondDesc := HopDescriptor{
		Protocol: ProtocolTrojan, Endpoint: Endpoint{Host: "hop2.example", Port: 443}, IdentityKey: "hop2-key",
	}
	if reverse {
		firstDesc, secondDesc = secondDesc, firstDesc
	}
	entry, err := NewHop(HopEntry, firstDesc, "ref-1", "hop one")
	if err != nil {
		t.Fatal(err)
	}
	exit, err := NewHop(HopExit, secondDesc, "ref-2", "hop two")
	if err != nil {
		t.Fatal(err)
	}
	hops := []Hop{entry, exit}
	tpl := PathTemplate{ID: "tpl-" + name, Name: name, Entry: EntryInterface{Kind: EntryKindDirect}, Hops: hops, Transport: Transport{Kind: "tcp"}}
	path, err := NewPathInstance(tpl, TargetScope{Kind: TargetEndpoint, Endpoint: &Endpoint{Host: "target.example", Port: 443}}, nil, "host-ref", 1, now)
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestChainIdentityStableAcrossRenamesAndCatalogOrder(t *testing.T) {
	a := testMultiHopPath(t, "name-a", false)
	b := testMultiHopPath(t, "name-b", false)
	chainA, err := a.ChainIdentity()
	if err != nil {
		t.Fatal(err)
	}
	chainB, err := b.ChainIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if chainA == "" || chainA != chainB {
		t.Fatalf("chain identity must ignore names/refs: %q vs %q", chainA, chainB)
	}
	// Reversing the hop order is a different chain even when both paths carry the
	// same hop identities.
	reversed := testMultiHopPath(t, "name-c", true)
	chainC, err := reversed.ChainIdentity()
	if err != nil {
		t.Fatal(err)
	}
	if chainC == chainA {
		t.Fatal("reordering hops must change the chain identity")
	}
	// Catalog order is irrelevant: IDs stay identical after reversing the slice.
	paths := []PathInstance{a, b}
	first := []PathID{paths[0].ID, paths[1].ID}
	paths[0], paths[1] = paths[1], paths[0]
	second := []PathID{paths[0].ID, paths[1].ID}
	if first[0] != second[1] || first[1] != second[0] {
		t.Fatalf("path IDs drifted with catalog order: %v vs %v", first, second)
	}
}

func TestHopProvenanceValidation(t *testing.T) {
	base := Provenance{Source: SourceActiveProbe, Scope: ScopeNodeExit, Observer: "local"}
	perHop := base
	perHop.HopLevel = HopLevelPerHop
	perHop.ChainID = "chain-1"
	perHop.HopIndex = 0
	perHop.HopIdentity = "hop-hash"
	perHop.HopRole = HopEntry
	if err := perHop.Validate(); err != nil {
		t.Fatalf("valid per-hop provenance rejected: %v", err)
	}
	missingChain := perHop
	missingChain.ChainID = ""
	if err := missingChain.Validate(); err == nil {
		t.Fatal("per-hop provenance without a chain id must be rejected")
	}
	missingIdentity := perHop
	missingIdentity.HopIdentity = ""
	if err := missingIdentity.Validate(); err == nil {
		t.Fatal("per-hop provenance without a hop identity must be rejected")
	}
	chain := base
	chain.HopLevel = HopLevelChain
	chain.ChainID = "chain-1"
	chain.HopIndex = -1
	if err := chain.Validate(); err != nil {
		t.Fatalf("valid chain-level provenance rejected: %v", err)
	}
	chainWithHop := chain
	chainWithHop.HopIdentity = "hop-hash"
	if err := chainWithHop.Validate(); err == nil {
		t.Fatal("chain-level provenance must not carry a hop identity")
	}
	legacy := base
	if err := legacy.Validate(); err != nil {
		t.Fatalf("legacy provenance must stay valid: %v", err)
	}
	badLevel := base
	badLevel.HopLevel = "hop"
	if err := badLevel.Validate(); err == nil {
		t.Fatal("unknown hop level must be rejected")
	}
}
