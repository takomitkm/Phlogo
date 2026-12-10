package scheduler_test

import (
	"context"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/engine"
	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/scheduler"
)

type pathEngine struct {
	mu     sync.Mutex
	calls  []string
	packet bool
}

func (p *pathEngine) Identity() engine.Identity {
	return engine.Identity{Name: "fake-path", Version: "test"}
}
func (p *pathEngine) Capabilities() engine.Capabilities {
	caps := engine.Capabilities{engine.CapPathCatalog: true, engine.CapPathStreamDial: true}
	if p.packet {
		caps[engine.CapPathPacketDial] = true
	}
	return caps
}
func (p *pathEngine) Paths(context.Context) ([]domain.PathInstance, error) { return nil, nil }
func (p *pathEngine) DialPathStream(ctx context.Context, id domain.PathID, network, address string) (net.Conn, error) {
	p.mu.Lock()
	p.calls = append(p.calls, string(id)+"|"+network+"|"+address)
	p.mu.Unlock()
	return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, network, address)
}

func makePath(t *testing.T, host string) domain.PathInstance {
	t.Helper()
	hop, err := domain.NewHop(domain.HopExit, domain.HopDescriptor{
		Protocol: domain.ProtocolTrojan, Endpoint: domain.Endpoint{Host: "exit.example", Port: 443}, IdentityKey: "key",
	}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	tpl := domain.PathTemplate{ID: "tpl", Entry: domain.EntryInterface{Kind: domain.EntryKindDirect}, Hops: []domain.Hop{hop}, Transport: domain.Transport{Kind: "tcp"}}
	path, err := domain.NewPathInstance(tpl, domain.TargetScope{Kind: domain.TargetEndpoint, Endpoint: &domain.Endpoint{Host: host, Port: 80}}, nil, "ref", 1, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return path
}

type dialMacro struct{}

func (dialMacro) ID() string { return "dial_check" }
func (dialMacro) Execute(ctx context.Context, in measurement.MacroInput) (measurement.MacroOutput, error) {
	out := measurement.MacroOutput{Values: map[string]any{}, Errors: map[string]string{}}
	if in.DialStreamAddr == nil {
		out.Errors["dial"] = "no address dialer"
		return out, nil
	}
	target, _ := in.Params["target"].(string)
	conn, err := in.DialStreamAddr(ctx, "tcp", target)
	if err != nil {
		out.Errors["dial"] = err.Error()
		return out, nil
	}
	_ = conn.Close()
	out.Values["conn.ok"] = true
	return out, nil
}

type blockMacro struct {
	release chan struct{}
}

func (blockMacro) ID() string { return "block" }
func (b blockMacro) Execute(ctx context.Context, _ measurement.MacroInput) (measurement.MacroOutput, error) {
	select {
	case <-b.release:
		return measurement.MacroOutput{Values: map[string]any{"block.ok": true}}, nil
	case <-ctx.Done():
		return measurement.MacroOutput{}, ctx.Err()
	}
}

type waitMacro struct{ d time.Duration }

func (waitMacro) ID() string { return "wait" }
func (s waitMacro) Execute(ctx context.Context, _ measurement.MacroInput) (measurement.MacroOutput, error) {
	select {
	case <-time.After(s.d):
		return measurement.MacroOutput{Values: map[string]any{"sleep.ok": true}}, nil
	case <-ctx.Done():
		return measurement.MacroOutput{}, ctx.Err()
	}
}

func TestSubmitPathUsesPerPathDialer(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	path := makePath(t, "127.0.0.1")
	registry := measurement.NewRegistry()
	if err := registry.RegisterMacro(dialMacro{}); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterMatrix(measurement.Matrix{ID: "CONN", Version: "1", Kind: measurement.ValueKindBool, MacroID: "dial_check", OutputKey: "conn.ok", RequiredCapability: "stream"}); err != nil {
		t.Fatal(err)
	}
	eng := &pathEngine{}
	s := scheduler.NewWithOptions(measurement.NewExecutor(registry), eng, scheduler.Options{GlobalLimit: 2, PerPathLimit: 1})
	snapshot, err := domain.NewPathSnapshot("fake", "r", 1, time.Now().UTC(), time.Hour, []domain.PathInstance{path})
	if err != nil {
		t.Fatal(err)
	}
	job := scheduler.Job{ID: "p1", PathID: path.ID, Generation: 1, Matrices: []string{"CONN"}, Params: map[string]any{"target": listener.Addr().String()}, Timeout: 2 * time.Second}
	if err := s.SubmitPath(context.Background(), job, snapshot); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.WaitIdle(ctx); err != nil {
		t.Fatal(err)
	}
	res, ok := s.Result("p1")
	if !ok || res.Status != scheduler.StatusSucceeded {
		t.Fatalf("result = %+v", res)
	}
	if len(res.Run.Results) != 1 || res.Run.Results[0].State != domain.MetricMeasured {
		t.Fatalf("run results = %+v", res.Run.Results)
	}
	if res.Run.Results[0].Provenance.PathID != path.ID || res.Run.Results[0].Provenance.Scope != domain.ScopePathEndToEnd {
		t.Fatalf("provenance = %+v", res.Run.Results[0].Provenance)
	}
	eng.mu.Lock()
	defer eng.mu.Unlock()
	if len(eng.calls) != 1 || eng.calls[0] != string(path.ID)+"|tcp|"+listener.Addr().String() {
		t.Fatalf("dial calls = %v", eng.calls)
	}
}

func TestPathGenerationMismatchRejected(t *testing.T) {
	path := makePath(t, "127.0.0.1")
	snapshot, _ := domain.NewPathSnapshot("fake", "r", 2, time.Now().UTC(), time.Hour, []domain.PathInstance{path.MarkValidated(time.Now().UTC())})
	s := scheduler.New(measurement.NewExecutor(measurement.NewRegistry()), &pathEngine{}, 2, 1)
	err := s.SubmitPath(context.Background(), scheduler.Job{ID: "bad", PathID: path.ID, Generation: 2}, snapshot)
	if err == nil {
		t.Fatal("stale path generation must be rejected")
	}
}

func TestHeavyJobDoesNotStarveLightJob(t *testing.T) {
	release := make(chan struct{})
	registry := measurement.NewRegistry()
	if err := registry.RegisterMacro(blockMacro{release: release}); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterMacro(waitMacro{d: 10 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterMatrix(measurement.Matrix{ID: "BLOCK", Version: "1", Kind: measurement.ValueKindBool, MacroID: "block", OutputKey: "block.ok"}); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterMatrix(measurement.Matrix{ID: "QUICK", Version: "1", Kind: measurement.ValueKindBool, MacroID: "wait", OutputKey: "sleep.ok"}); err != nil {
		t.Fatal(err)
	}
	node := makeNode(t)
	snapshot, _ := domain.NewCatalogSnapshot("fake", "r", 1, time.Now().UTC(), time.Hour, []domain.Node{node})
	s := scheduler.NewWithOptions(measurement.NewExecutor(registry), &pathEngine{}, scheduler.Options{GlobalLimit: 2, PerPathLimit: 1, PerNodeLimit: 2, HeavyLimit: 1})
	heavy := scheduler.Job{ID: "heavy", NodeID: node.ID, Generation: 1, Matrices: []string{"BLOCK"}, Cost: scheduler.CostHeavy, Timeout: 2 * time.Second}
	light := scheduler.Job{ID: "light", NodeID: node.ID, Generation: 1, Matrices: []string{"QUICK"}, Cost: scheduler.CostLight, Timeout: 2 * time.Second, MaxRetries: 0}
	if err := s.Submit(context.Background(), heavy, snapshot); err != nil {
		t.Fatal(err)
	}
	if err := s.Submit(context.Background(), light, snapshot); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if res, ok := s.Result("light"); ok {
			if res.Status != scheduler.StatusSucceeded {
				t.Fatalf("light = %+v", res)
			}
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if res, ok := s.Result("light"); !ok || res.Status != scheduler.StatusSucceeded {
		t.Fatal("light job starved by heavy job")
	}
	close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.WaitIdle(ctx); err != nil {
		t.Fatal(err)
	}
	if res, ok := s.Result("heavy"); !ok || res.Status != scheduler.StatusSucceeded {
		t.Fatalf("heavy = %+v", res)
	}
}

func TestJobTimeoutCancels(t *testing.T) {
	registry := measurement.NewRegistry()
	if err := registry.RegisterMacro(waitMacro{d: time.Second}); err != nil {
		t.Fatal(err)
	}
	if err := registry.RegisterMatrix(measurement.Matrix{ID: "SLOW", Version: "1", Kind: measurement.ValueKindBool, MacroID: "wait", OutputKey: "sleep.ok"}); err != nil {
		t.Fatal(err)
	}
	node := makeNode(t)
	snapshot, _ := domain.NewCatalogSnapshot("fake", "r", 1, time.Now().UTC(), time.Hour, []domain.Node{node})
	s := scheduler.New(measurement.NewExecutor(registry), &pathEngine{}, 2, 1)
	job := scheduler.Job{ID: "t", NodeID: node.ID, Generation: 1, Matrices: []string{"SLOW"}, Timeout: 50 * time.Millisecond}
	if err := s.Submit(context.Background(), job, snapshot); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.WaitIdle(ctx); err != nil {
		t.Fatal(err)
	}
	res, _ := s.Result("t")
	if res.Status != scheduler.StatusCanceled {
		t.Fatalf("timeout status = %s err=%s", res.Status, res.Err)
	}
}

func makeNode(t *testing.T) domain.Node {
	t.Helper()
	node, err := domain.NewNode(domain.NodeDescriptor{ExternalRef: "n", IdentityKey: "k", Protocol: domain.ProtocolTrojan, Endpoint: domain.Endpoint{Host: "a.example", Port: 443}}, 1, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	return node
}
