package generic

import (
	"context"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/measurement/defaults"
	"github.com/takomitkm/PhlogoGnosis/selection"
)

func newExtensionSession(t *testing.T, paths []domain.PathInstance) (*Session, *Adapter) {
	t.Helper()
	host := &testHost{gen: 1, paths: paths, addrs: map[domain.PathID]string{}}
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
	if _, _, err := adapter.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	return session, adapter
}

func TestBurstLossObservations(t *testing.T) {
	path := makeGenericPath(t, "a", "target.example", 1, domain.EntryInterface{Kind: domain.EntryKindDirect})
	session, _ := newExtensionSession(t, []domain.PathInstance{path})
	session.Observe(measurement.RunResult{
		PathID: string(path.ID),
		Results: []measurement.MatrixResult{{
			MatrixID: "TEST_PING_LOSS_SEQUENCE", State: domain.MetricMeasured,
			Value:     []bool{true, true, false, true, false, true, true, true},
			Timestamp: time.Now().UnixNano(),
			Provenance: domain.Provenance{
				PathID: path.ID, Source: domain.SourceActiveProbe, Observer: "test", Scope: domain.ScopePathEndToEnd,
			},
		}},
	})
	series := session.Series(path.ID)
	if len(series[selection.MetricLossBurstMax]) != 1 {
		t.Fatalf("burst max series = %+v", series[selection.MetricLossBurstMax])
	}
	if got := *series[selection.MetricLossBurstMax][0].Value; got != 3 {
		t.Fatalf("burst max = %v, want 3", got)
	}
	if got := *series[selection.MetricLossBurstCount][0].Value; got != 3 {
		t.Fatalf("burst count = %v, want 3", got)
	}
}

func TestUDPBurstAndReachabilityObservations(t *testing.T) {
	path := makeGenericPath(t, "a", "target.example", 1, domain.EntryInterface{Kind: domain.EntryKindDirect})
	session, _ := newExtensionSession(t, []domain.PathInstance{path})
	session.Observe(measurement.RunResult{
		PathID: string(path.ID),
		Results: []measurement.MatrixResult{
			{
				MatrixID: "UDP_LOSS_SEQUENCE", State: domain.MetricMeasured,
				Value: []bool{true, false, true, true}, Timestamp: time.Now().UnixNano(),
				Provenance: domain.Provenance{PathID: path.ID, Source: domain.SourceActiveProbe, Observer: "test", Scope: domain.ScopePathEndToEnd},
			},
			{
				MatrixID: "UDP_LOSS_RATE", State: domain.MetricMeasured,
				Value: 0.75, Timestamp: time.Now().UnixNano(),
				Provenance: domain.Provenance{PathID: path.ID, Source: domain.SourceActiveProbe, Observer: "test", Scope: domain.ScopePathEndToEnd},
			},
		},
	})
	series := session.Series(path.ID)
	if got := *series[selection.MetricUDPBurstMax][0].Value; got != 2 {
		t.Fatalf("udp burst max = %v, want 2", got)
	}
	if got := *series[selection.MetricUDPReachable][0].Value; got != 1 {
		t.Fatalf("udp reachable = %v, want 1 (partial loss still reachable)", got)
	}
}

func TestIngestPassiveKeepsActiveSeriesSeparate(t *testing.T) {
	path := makeGenericPath(t, "a", "target.example", 1, domain.EntryInterface{Kind: domain.EntryKindDirect})
	session, _ := newExtensionSession(t, []domain.PathInstance{path})
	err := session.IngestPassive(domain.PassiveSample{
		PathID: path.ID, Timestamp: time.Now().UTC(), Source: "host-telemetry",
		DownloadBPS: 1234, AppRTTMs: 20, TCPRetransmits: 3, DemandActive: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	series := session.Series(path.ID)
	if len(series["passive.download_bps"]) != 1 || len(series["passive.tcp_retransmits"]) != 1 {
		t.Fatalf("passive series missing: %+v", series)
	}
	if len(series[selection.MetricRTTp50]) != 0 || len(series[selection.MetricThroughputDown]) != 0 {
		t.Fatalf("passive data must not populate active metrics: %+v", series)
	}
	if series["passive.download_bps"][0].Provenance.Source != domain.SourcePassiveTelemetry {
		t.Fatalf("provenance source = %q", series["passive.download_bps"][0].Provenance.Source)
	}
}

type fakePathChanges struct{ ch chan domain.PathChange }

func (f *fakePathChanges) PathChanges(context.Context) (<-chan domain.PathChange, error) {
	return f.ch, nil
}

func TestConsumePathChangesUpsertsAndInvalidates(t *testing.T) {
	pathA := makeGenericPath(t, "a", "target.example", 1, domain.EntryInterface{Kind: domain.EntryKindDirect})
	pathB := makeGenericPath(t, "b", "target.example", 1, domain.EntryInterface{Kind: domain.EntryKindInterface, Name: "eth1"})
	session, adapter := newExtensionSession(t, []domain.PathInstance{pathA})
	source := &fakePathChanges{ch: make(chan domain.PathChange, 2)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() { errCh <- session.ConsumePathChanges(ctx, source) }()
	source.ch <- domain.PathChange{Type: domain.PathAdded, Path: pathB, At: time.Now().UTC()}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, ok := adapter.Path(pathB.ID); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("added path was not upserted")
		}
		time.Sleep(5 * time.Millisecond)
	}
	source.ch <- domain.PathChange{Type: domain.PathRemoved, Path: pathB, At: time.Now().UTC()}
	for {
		path, _ := adapter.Path(pathB.ID)
		if path.Validation == domain.ValidationInvalid && path.InvalidationReason == domain.InvalidationPathRemoved {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("removed path not invalidated: %+v", path)
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-errCh
}

type fakeNetworkEvents struct{ ch chan domain.NetworkEvent }

func (f *fakeNetworkEvents) NetworkEvents(context.Context) (<-chan domain.NetworkEvent, error) {
	return f.ch, nil
}

func TestConsumeNetworkEventsInvalidatesPaths(t *testing.T) {
	path := makeGenericPath(t, "a", "target.example", 1, domain.EntryInterface{Kind: domain.EntryKindDirect})
	session, adapter := newExtensionSession(t, []domain.PathInstance{path})
	source := &fakeNetworkEvents{ch: make(chan domain.NetworkEvent, 1)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() { errCh <- session.ConsumeNetworkEvents(ctx, source) }()
	source.ch <- domain.NetworkEvent{Type: domain.NetworkRouteChanged, At: time.Now().UTC()}
	deadline := time.Now().Add(2 * time.Second)
	for {
		p, _ := adapter.Path(path.ID)
		if p.Validation == domain.ValidationInvalid && p.InvalidationReason == domain.InvalidationNetworkChanged {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("path not invalidated: %+v", p)
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-errCh
}
