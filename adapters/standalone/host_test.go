package standalone

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/adapters/generic"
	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/measurement/defaults"
	"github.com/takomitkm/PhlogoGnosis/selection"
)

func TestStandaloneDirectPathsAndRecommendation(t *testing.T) {
	var slowHits, fastHits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if host == "127.0.0.2" {
			fastHits.Add(1)
			time.Sleep(2 * time.Millisecond)
		} else {
			slowHits.Add(1)
			time.Sleep(50 * time.Millisecond)
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(u.Port())
	host := u.Hostname()

	cfg := Config{Generation: 1, Paths: []PathConfig{
		{Name: "slow", TargetHost: host, TargetPort: uint16(port), Entry: "host:loopback-a", Network: "tcp", LocalIP: "127.0.0.1"},
		{Name: "fast", TargetHost: host, TargetPort: uint16(port), Entry: "host:loopback-b", Network: "tcp", LocalIP: "127.0.0.2"},
	}}
	ref, err := NewHost(cfg)
	if err != nil {
		t.Fatal(err)
	}
	adapter, err := generic.New(ref)
	if err != nil {
		t.Fatal(err)
	}
	registry, err := defaults.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	decisions := selection.NewDecisionEngine(selection.NewPolicyRegistry(), selection.DefaultDecisionConfig())
	session, err := generic.NewSession(adapter, measurement.NewExecutor(registry), decisions, generic.SessionOptions{TargetID: "t"})
	if err != nil {
		t.Fatal(err)
	}
	paths, err := ref.Paths(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 {
		t.Fatalf("paths = %d", len(paths))
	}
	matrices := []string{"TEST_PING_P50_RTT", "TEST_PING_P95_RTT", "TEST_PING_JITTER", "TEST_PING_LOSS", "TEST_TTFB_P95"}
	for _, path := range paths {
		if _, err := session.Measure(context.Background(), path.ID, matrices, map[string]any{"url": srv.URL, "repeats": 3}); err != nil {
			t.Fatal(err)
		}
	}
	if slowHits.Load() == 0 || fastHits.Load() == 0 {
		t.Fatalf("both direct paths must have real traffic: slow=%d fast=%d", slowHits.Load(), fastHits.Load())
	}
	rec, err := session.Recommend(context.Background(), domain.WorkloadWeb)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Selected == nil {
		t.Fatalf("no recommendation: %+v", rec)
	}
	var fastID domain.PathID
	for _, p := range paths {
		if p.DisplayName == "fast" {
			fastID = p.ID
		}
	}
	if rec.Selected.Path.ID != fastID {
		t.Fatalf("fast path should win: selected=%s fast=%s reason=%s", rec.Selected.Path.DisplayName, fastID, rec.Reason)
	}
	if err := session.Apply(context.Background(), rec); err != nil {
		t.Fatal(err)
	}
	if got := ref.Selection("t"); got != fastID {
		t.Fatalf("recorded selection = %s", got)
	}
	var sawBoundLocal bool
	for _, d := range ref.Dials() {
		if strings.HasPrefix(d.LocalAddr, "127.0.0.2") {
			sawBoundLocal = true
		}
	}
	if !sawBoundLocal {
		t.Fatalf("fast path must bind 127.0.0.2: %+v", ref.Dials())
	}
}

func TestConfigValidationAndLoad(t *testing.T) {
	if err := (Config{}).Validate(); err == nil {
		t.Fatal("empty config must fail")
	}
	bad := Config{Generation: 1, Paths: []PathConfig{{Name: "p", TargetHost: "h", TargetPort: 1, Entry: "bogus"}}}
	if err := bad.Validate(); err == nil {
		t.Fatal("invalid entry must fail")
	}
}

func TestLocalIPAndNetworkArePartOfPathIdentity(t *testing.T) {
	base := PathConfig{Name: "same-a", TargetHost: "127.0.0.1", TargetPort: 8080, Entry: "host:same", Network: "tcp", LocalIP: "127.0.0.1"}
	other := base
	other.Name = "same-b"
	other.LocalIP = "127.0.0.2"
	cfg := Config{Generation: 1, Paths: []PathConfig{base, other}}
	h, err := NewHost(cfg)
	if err != nil {
		t.Fatal(err)
	}
	paths, err := h.Paths(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 || paths[0].ID == paths[1].ID {
		t.Fatalf("paths differing only in local_ip must have distinct IDs: %+v", paths)
	}
	cfg4 := Config{Generation: 1, Paths: []PathConfig{
		{Name: "family4", TargetHost: "127.0.0.1", TargetPort: 8080, Entry: "host:same", Network: "tcp4"},
		{Name: "family6", TargetHost: "127.0.0.1", TargetPort: 8080, Entry: "host:same", Network: "tcp6"},
	}}
	h4, _ := NewHost(cfg4)
	paths4, _ := h4.Paths(context.Background())
	if len(paths4) != 2 || paths4[0].ID == paths4[1].ID {
		t.Fatalf("tcp4/tcp6 paths must have distinct IDs")
	}
}
