package generic

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/engine"
	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/measurement/defaults"
	"github.com/takomitkm/PhlogoGnosis/selection"
	"github.com/takomitkm/PhlogoGnosis/storage"
)

type testHost struct {
	mu      sync.Mutex
	gen     uint64
	paths   []domain.PathInstance
	addrs   map[domain.PathID]string
	dials   []string
	applied []domain.PathID
}

func (h *testHost) Identity() engine.Identity {
	return engine.Identity{Name: "generic-test-host", Version: "test"}
}
func (h *testHost) Capabilities() engine.Capabilities {
	return engine.Capabilities{engine.CapPathCatalog: true, engine.CapPathStreamDial: true, engine.CapPathPacketDial: true}
}
func (h *testHost) Generation(context.Context) (uint64, string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.gen, "rev-test", nil
}
func (h *testHost) Paths(context.Context) ([]domain.PathInstance, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]domain.PathInstance(nil), h.paths...), nil
}
func (h *testHost) DialStream(ctx context.Context, id domain.PathID, network, address string) (net.Conn, error) {
	h.mu.Lock()
	h.dials = append(h.dials, string(id)+"|"+address)
	target := h.addrs[id]
	h.mu.Unlock()
	if target == "" {
		return nil, ErrUnknownPath
	}
	return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, network, target)
}
func (h *testHost) DialPacket(context.Context, domain.PathID, string, string) (net.PacketConn, error) {
	return nil, engine.ErrCapabilityUnsupported
}
func (h *testHost) ApplyPathSelection(_ context.Context, _ string, id domain.PathID, _ uint64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.applied = append(h.applied, id)
	return nil
}

func makeGenericPath(t *testing.T, name, host string, generation uint64, entry domain.EntryInterface) domain.PathInstance {
	t.Helper()
	hop, err := domain.NewHop(domain.HopExit, domain.HopDescriptor{
		Protocol: domain.ProtocolTrojan, Endpoint: domain.Endpoint{Host: "exit.example", Port: 443}, IdentityKey: "key",
	}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	tpl := domain.PathTemplate{ID: "tpl-" + name, Name: name, Entry: entry, Hops: []domain.Hop{hop}, Transport: domain.Transport{Kind: "tcp"}}
	path, err := domain.NewPathInstance(tpl, domain.TargetScope{Kind: domain.TargetEndpoint, Endpoint: &domain.Endpoint{Host: host, Port: 80}}, nil, "host-ref-"+name, generation, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPathSpecificDialProvesRouting(t *testing.T) {
	var hitsA, hitsB atomic.Int64
	serverA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hitsA.Add(1)
		time.Sleep(time.Millisecond)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("A"))
	}))
	defer serverA.Close()
	serverB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hitsB.Add(1)
		time.Sleep(40 * time.Millisecond)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("B"))
	}))
	defer serverB.Close()

	pathA := makeGenericPath(t, "a", "target.example", 1, domain.EntryInterface{Kind: domain.EntryKindDirect})
	pathB := makeGenericPath(t, "b", "target.example", 1, domain.EntryInterface{Kind: domain.EntryKindHost, Name: "host-b"})
	host := &testHost{gen: 1, paths: []domain.PathInstance{pathA, pathB}, addrs: map[domain.PathID]string{
		pathA.ID: serverA.Listener.Addr().String(),
		pathB.ID: serverB.Listener.Addr().String(),
	}}
	adapter, err := New(host)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := defaults.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	decisions := selection.NewDecisionEngine(selection.NewPolicyRegistry(), selection.DefaultDecisionConfig())
	store, err := storage.Open(filepath.Join(t.TempDir(), "history.json"), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	session, err := NewSession(adapter, measurement.NewExecutor(registry), decisions, SessionOptions{TargetID: "t", Store: store})
	if err != nil {
		t.Fatal(err)
	}
	matrices := []string{"TEST_PING_P50_RTT", "TEST_PING_P95_RTT", "TEST_PING_JITTER", "TEST_PING_LOSS", "TEST_TTFB_P95", "TEST_HTTP_CODE"}
	params := map[string]any{"url": serverA.URL, "repeats": 2}

	if _, err := session.Measure(context.Background(), pathA.ID, matrices, params); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Measure(context.Background(), pathB.ID, matrices, params); err != nil {
		t.Fatal(err)
	}
	if hitsA.Load() != 2 || hitsB.Load() != 2 {
		t.Fatalf("hits A/B = %d/%d; the same URL must reach different servers per path", hitsA.Load(), hitsB.Load())
	}
	host.mu.Lock()
	dials := append([]string(nil), host.dials...)
	host.mu.Unlock()
	if len(dials) != 4 {
		t.Fatalf("dial calls = %v", dials)
	}
	if dials[0] != string(pathA.ID)+"|"+serverA.Listener.Addr().String() ||
		dials[2] != string(pathB.ID)+"|"+serverA.URL[len("http://"):] {
		t.Fatalf("dials = %v", dials)
	}

	rec, err := session.Recommend(context.Background(), domain.WorkloadWeb)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Selected == nil || rec.Selected.Path.ID != pathA.ID {
		t.Fatalf("faster path A should win: %+v", rec)
	}
	if err := session.Apply(context.Background(), rec); err != nil {
		t.Fatal(err)
	}
	host.mu.Lock()
	applied := append([]domain.PathID(nil), host.applied...)
	host.mu.Unlock()
	if len(applied) != 1 || applied[0] != pathA.ID {
		t.Fatalf("applied = %v", applied)
	}
	if got := store.Recommendations("t", 10); len(got) != 1 {
		t.Fatalf("recommendations persisted = %d", len(got))
	}
	if got := store.Feedback("t", 10); len(got) != 1 || !got[0].Applied {
		t.Fatalf("feedback persisted = %+v", got)
	}

	// Remove path B: refresh must report it removed and invalidate its record.
	host.mu.Lock()
	host.gen = 2
	pathA2 := pathA
	pathA2.Generation = 2
	host.paths = []domain.PathInstance{pathA2}
	host.mu.Unlock()
	diff, err := session.Refresh(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(diff.Removed) != 1 || diff.Removed[0] != pathB.ID {
		t.Fatalf("diff = %+v", diff)
	}
	if rec, ok := store.Path(pathB.ID); !ok || rec.Path.Validation != domain.ValidationInvalid {
		t.Fatalf("removed path record = %+v ok=%v", rec, ok)
	}
	rec, err = session.Recommend(context.Background(), domain.WorkloadWeb)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Selected == nil || rec.Selected.Path.ID != pathA.ID || len(rec.Excluded) != 0 {
		t.Fatalf("post-removal recommendation = %+v", rec)
	}
}

func TestUnknownPathAndNoDirectFallback(t *testing.T) {
	path := makeGenericPath(t, "a", "target.example", 1, domain.EntryInterface{Kind: domain.EntryKindDirect})
	host := &testHost{gen: 1, paths: []domain.PathInstance{path}, addrs: map[domain.PathID]string{path.ID: "127.0.0.1:1"}}
	adapter, err := New(host)
	if err != nil {
		t.Fatal(err)
	}
	unknown := domain.PathID("22222222-2222-2222-2222-222222222222")
	if _, err := adapter.DialPathStream(context.Background(), unknown, "tcp", "example.com:443"); !errors.Is(err, ErrUnknownPath) {
		t.Fatalf("unknown path must be rejected, got %v", err)
	}
	if _, err := adapter.DialPathStream(context.Background(), domain.PathID("not-a-uuid"), "tcp", "x:1"); err == nil {
		t.Fatal("malformed path id must be rejected")
	}
	host.mu.Lock()
	if len(host.dials) != 0 {
		t.Fatalf("host dial must not be called for an unknown path: %v", host.dials)
	}
	host.mu.Unlock()
}

func TestInvalidPathGenerationIsRejected(t *testing.T) {
	path := makeGenericPath(t, "a", "target.example", 1, domain.EntryInterface{Kind: domain.EntryKindDirect})
	host := &testHost{gen: 2, paths: []domain.PathInstance{path}, addrs: map[domain.PathID]string{path.ID: "127.0.0.1:1"}}
	adapter, _ := New(host)
	if _, _, err := adapter.Refresh(context.Background()); err == nil {
		t.Fatal("path generation mismatch must be rejected")
	}
}

func TestMarkValidatedUpdatesCachedSnapshot(t *testing.T) {
	path := makeGenericPath(t, "a", "target.example", 1, domain.EntryInterface{Kind: domain.EntryKindDirect})
	host := &testHost{gen: 1, paths: []domain.PathInstance{path}, addrs: map[domain.PathID]string{path.ID: "127.0.0.1:1"}}
	adapter, err := New(host)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := adapter.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, ok := adapter.MarkValidated(path.ID, time.Now().UTC()); !ok {
		t.Fatal("path not found")
	}
	cached := adapter.Cached()
	got, ok := cached.Get(path.ID)
	if !ok || got.Validation != domain.ValidationValid || got.LastValidatedAt.IsZero() {
		t.Fatalf("cached path = %+v ok=%v", got, ok)
	}
}

func TestPerPathCapabilityCanDisableStream(t *testing.T) {
	path := makeGenericPath(t, "a", "target.example", 1, domain.EntryInterface{Kind: domain.EntryKindDirect})
	path.Capabilities = map[string]bool{"stream": false, "packet": true}
	host := &testHost{gen: 1, paths: []domain.PathInstance{path}, addrs: map[domain.PathID]string{path.ID: "127.0.0.1:1"}}
	adapter, err := New(host)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := defaults.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	decisions := selection.NewDecisionEngine(selection.NewPolicyRegistry(), selection.DefaultDecisionConfig())
	session, err := NewSession(adapter, measurement.NewExecutor(registry), decisions, SessionOptions{TargetID: "t"})
	if err != nil {
		t.Fatal(err)
	}
	run, err := session.Measure(context.Background(), path.ID, []string{"TEST_PING_P50_RTT"}, map[string]any{"url": "http://target.example/"})
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Results) != 1 || run.Results[0].State != domain.MetricUnsupported {
		t.Fatalf("results = %+v", run.Results)
	}
	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.dials) != 0 {
		t.Fatalf("disabled stream capability must not dial: %v", host.dials)
	}
}
