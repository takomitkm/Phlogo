//go:build multihop

// Package multihop_test is the repository-internal chain-level test. Per the
// 2026-12-11 decision it uses a fake dialer and never sends real network traffic.
package multihop

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
)

type fakeChainDialer struct {
	hops   []string
	failAt int // 1-based hop index; 0 means success
}

func (f *fakeChainDialer) DialChain(_ context.Context, path domain.PathInstance) ([]string, error) {
	f.hops = nil
	for i, hop := range path.Hops {
		if f.failAt != 0 && i+1 == f.failAt {
			return append(f.hops, hop.DisplayName), errors.New("hop unavailable")
		}
		f.hops = append(f.hops, hop.DisplayName)
	}
	return f.hops, nil
}

func twoHopPath(t *testing.T) domain.PathInstance {
	t.Helper()
	entry, err := domain.NewHop(domain.HopEntry, domain.HopDescriptor{
		Protocol: domain.ProtocolTrojan, Endpoint: domain.Endpoint{Host: "hop1.example", Port: 443}, IdentityKey: "k1",
	}, "ref1", "hop-1")
	if err != nil {
		t.Fatal(err)
	}
	exit, err := domain.NewHop(domain.HopExit, domain.HopDescriptor{
		Protocol: domain.ProtocolTrojan, Endpoint: domain.Endpoint{Host: "hop2.example", Port: 443}, IdentityKey: "k2",
	}, "ref2", "hop-2")
	if err != nil {
		t.Fatal(err)
	}
	tpl := domain.PathTemplate{
		ID: "chain", Name: "chain", Entry: domain.EntryInterface{Kind: domain.EntryKindDirect},
		Hops: []domain.Hop{entry, exit}, Transport: domain.Transport{Kind: "tcp"},
	}
	path, err := domain.NewPathInstance(tpl, domain.TargetScope{Kind: domain.TargetEndpoint, Endpoint: &domain.Endpoint{Host: "target.example", Port: 443}}, nil, "host", 1, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestFakeChainDialerRecordsHopOrder(t *testing.T) {
	path := twoHopPath(t)
	dialer := &fakeChainDialer{}
	hops, err := dialer.DialChain(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if len(hops) != 2 || hops[0] != "hop-1" || hops[1] != "hop-2" {
		t.Fatalf("hop order = %v", hops)
	}
	chainID, err := path.ChainIdentity()
	if err != nil || chainID == "" {
		t.Fatalf("chain identity = %q err=%v", chainID, err)
	}
}

func TestChainAndPerHopProvenanceDoNotMix(t *testing.T) {
	path := twoHopPath(t)
	chainID, err := path.ChainIdentity()
	if err != nil {
		t.Fatal(err)
	}
	base := domain.Provenance{
		PathID: path.ID, PathRevision: path.Revision, Source: domain.SourceActiveProbe,
		Scope: domain.ScopePathEndToEnd, Observer: "local",
	}
	hopOne := base
	hopOne.HopLevel = domain.HopLevelPerHop
	hopOne.ChainID = chainID
	hopOne.HopIndex = 0
	hopOne.HopIdentity = path.Hops[0].Identity.Hash
	hopOne.HopRole = path.Hops[0].Role
	if err := hopOne.Validate(); err != nil {
		t.Fatalf("hop 1 provenance: %v", err)
	}
	hopTwo := hopOne
	hopTwo.HopIndex = 1
	hopTwo.HopIdentity = path.Hops[1].Identity.Hash
	hopTwo.HopRole = path.Hops[1].Role
	if err := hopTwo.Validate(); err != nil {
		t.Fatalf("hop 2 provenance: %v", err)
	}
	chain := base
	chain.HopLevel = domain.HopLevelChain
	chain.ChainID = chainID
	chain.HopIndex = -1
	if err := chain.Validate(); err != nil {
		t.Fatalf("chain provenance: %v", err)
	}
	// A hop-level failure must not be rewritten as a chain-level success: the
	// two carry different levels and different states.
	hopTwoFailed := domain.NewFailedObservation("hop.reachability", time.Now().UTC(), hopTwo, "hop unavailable")
	if hopTwoFailed.State != domain.MetricFailed || hopTwoFailed.Provenance.HopLevel != domain.HopLevelPerHop {
		t.Fatalf("hop failure = %+v", hopTwoFailed)
	}
	chainFailed := domain.NewFailedObservation("chain.reachability", time.Now().UTC(), chain, "hop-2 unavailable")
	if chainFailed.Provenance.HopLevel != domain.HopLevelChain {
		t.Fatalf("chain failure = %+v", chainFailed)
	}
}
