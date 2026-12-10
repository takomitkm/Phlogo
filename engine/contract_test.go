package engine_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/engine"
)

// fakeEngine is a TEST-ONLY implementation. It is not a Mihomo/Xray/sing-box adapter.
type fakeEngine struct {
	snapshot domain.CatalogSnapshot
	current  domain.NodeID
	applied  []engine.SelectionDecision
}

func (f *fakeEngine) Identity() engine.Identity {
	return engine.Identity{Name: "fake", Version: "test"}
}
func (f *fakeEngine) Capabilities() engine.Capabilities {
	return engine.Capabilities{
		engine.CapCatalog: true, engine.CapStreamDial: true,
		engine.CapPacketDial: true, engine.CapOptimization: true,
		engine.CapConfigRevision: true,
	}
}
func (f *fakeEngine) Snapshot(context.Context) (domain.CatalogSnapshot, error) {
	return f.snapshot, nil
}
func (f *fakeEngine) DialStream(context.Context, domain.NodeID) (net.Conn, error) {
	return nil, engine.ErrCapabilityUnsupported
}
func (f *fakeEngine) DialPacket(context.Context, domain.NodeID) (net.PacketConn, error) {
	return nil, engine.ErrCapabilityUnsupported
}
func (f *fakeEngine) ConfigRevision(context.Context) (string, error)         { return "rev-fake", nil }
func (f *fakeEngine) Current(context.Context, string) (domain.NodeID, error) { return f.current, nil }
func (f *fakeEngine) Apply(_ context.Context, d engine.SelectionDecision) error {
	f.applied = append(f.applied, d)
	return nil
}

func testNode(t *testing.T) domain.Node {
	t.Helper()
	n, err := domain.NewNode(domain.NodeDescriptor{
		ExternalRef: "ext", IdentityKey: "key", Protocol: domain.ProtocolTrojan,
		Endpoint: domain.Endpoint{Host: "a.example", Port: 443},
	}, 1, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFakeEngineSupportsContract(t *testing.T) {
	n := testNode(t)
	snapshot, err := domain.NewCatalogSnapshot("fake", "r1", 1, time.Now().UTC(), time.Hour, []domain.Node{n})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeEngine{snapshot: snapshot, current: n.ID}
	var catalog engine.CatalogSource = f
	var sink engine.OptimizationSink = f
	var streams engine.StreamDialer = f
	_ = streams
	got, err := catalog.Snapshot(context.Background())
	if err != nil || len(got.Nodes) != 1 {
		t.Fatalf("snapshot = %+v err=%v", got, err)
	}
	decision := engine.SelectionDecision{TargetID: "target-1", NodeID: n.ID, CatalogGeneration: 1, DecidedAt: time.Now().UnixNano()}
	if err := sink.Apply(context.Background(), decision); err != nil {
		t.Fatal(err)
	}
	if len(f.applied) != 1 || f.applied[0].NodeID != n.ID {
		t.Fatalf("applied = %+v", f.applied)
	}
}

// fakePathEngine is a TEST-ONLY path host. It advertises the path catalog and
// stream dial capabilities but deliberately refuses actual dials.
type fakePathEngine struct{ paths []domain.PathInstance }

func (f *fakePathEngine) Identity() engine.Identity {
	return engine.Identity{Name: "fake-path", Version: "test"}
}
func (f *fakePathEngine) Capabilities() engine.Capabilities {
	return engine.Capabilities{engine.CapPathCatalog: true, engine.CapPathStreamDial: true}
}
func (f *fakePathEngine) Paths(context.Context) ([]domain.PathInstance, error) { return f.paths, nil }
func (f *fakePathEngine) DialPathStream(context.Context, domain.PathID, string, string) (net.Conn, error) {
	return nil, engine.ErrCapabilityUnsupported
}
func (f *fakePathEngine) DialPathPacket(context.Context, domain.PathID, string, string) (net.PacketConn, error) {
	return nil, engine.ErrCapabilityUnsupported
}

func TestPathContractAndUnsupportedDials(t *testing.T) {
	now := time.Now().UTC()
	hop, err := domain.NewHop(domain.HopExit, domain.HopDescriptor{
		Protocol: domain.ProtocolTrojan, Endpoint: domain.Endpoint{Host: "exit.example", Port: 443}, IdentityKey: "key",
	}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	tpl := domain.PathTemplate{ID: "t", Entry: domain.EntryInterface{Kind: domain.EntryKindDirect}, Hops: []domain.Hop{hop}, Transport: domain.Transport{Kind: "tcp"}}
	path, err := domain.NewPathInstance(tpl, domain.TargetScope{Kind: domain.TargetEndpoint, Endpoint: &domain.Endpoint{Host: "target.example", Port: 443}}, nil, "ref", 1, now)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakePathEngine{}
	var catalog engine.PathCatalog = f
	var dialer engine.PathStreamDialer = f
	paths, err := catalog.Paths(context.Background())
	if err != nil || len(paths) != 0 {
		t.Fatalf("paths = %v err = %v", paths, err)
	}
	if _, err := dialer.DialPathStream(context.Background(), path.ID, "tcp", "target.example:443"); !errors.Is(err, engine.ErrCapabilityUnsupported) {
		t.Fatalf("unsupported dial must return ErrCapabilityUnsupported, got %v", err)
	}
}
