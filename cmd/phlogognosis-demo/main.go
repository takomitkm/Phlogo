// Command phlogo-demo is PhlogoGnosis's runnable reference demo. It never fakes
// measurements: every probe opens a real socket through the selected direct
// path. The embedded local scenario controls server-side behavior (delay,
// connection drop) to demonstrate hysteresis, failover and recovery, and states
// explicitly that it validates direct paths only.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/takomitkm/PhlogoGnosis/adapters/generic"
	"github.com/takomitkm/PhlogoGnosis/adapters/standalone"
	"github.com/takomitkm/PhlogoGnosis/config"
	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/measurement/defaults"
	"github.com/takomitkm/PhlogoGnosis/security"
	"github.com/takomitkm/PhlogoGnosis/selection"
	"github.com/takomitkm/PhlogoGnosis/storage"
)

// demoFile is the JSON shape accepted by -config.
type demoFile struct {
	Core       config.Config     `json:"core"`
	Host       standalone.Config `json:"host"`
	Workload   string            `json:"workload"`
	Target     string            `json:"target"`
	Cycles     int               `json:"cycles"`
	IntervalMS int               `json:"interval_ms"`
	Repeats    int               `json:"repeats"`
}

// demoMatrices are the matrices fed into the decision contract.
var demoMatrices = []string{
	"TEST_PING_P50_RTT", "TEST_PING_P95_RTT", "TEST_PING_JITTER",
	"TEST_PING_LOSS", "TEST_TTFB_P95",
}

func main() {
	var (
		configPath = flag.String("config", "", "standalone host + core config JSON")
		local      = flag.Bool("local", false, "run the embedded loopback scenario (direct paths only)")
		cycles     = flag.Int("cycles", 0, "override cycle count")
		interval   = flag.Duration("interval", 0, "override cycle interval")
		workload   = flag.String("workload", "", "override workload (online_game|voice|video|download|web|general_vpn)")
		target     = flag.String("target", "", "override probe URL")
		dataPath   = flag.String("data", "", "history file path (default: temp dir)")
	)
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *local {
		if err := runLocal(ctx, *cycles, *interval, *workload, *dataPath); err != nil {
			fmt.Fprintln(os.Stderr, "demo:", err)
			os.Exit(1)
		}
		return
	}
	if *configPath == "" {
		fmt.Fprintln(os.Stderr, "usage: phlogognosis-demo -local | -config examples/config/public-demo.json")
		flag.PrintDefaults()
		os.Exit(2)
	}
	if err := runFromConfig(ctx, *configPath, *cycles, *interval, *workload, *target, *dataPath); err != nil {
		fmt.Fprintln(os.Stderr, "demo:", err)
		os.Exit(1)
	}
}

type scenario struct {
	core     config.Config
	hostCfg  standalone.Config
	target   string
	workload domain.Workload
	cycles   int
	interval time.Duration
	repeats  int
	dataPath string
	phase    func(cycle int) int
	phaseSet func(int)
	// fromConfig selects the config's storage path as the default history file.
	fromConfig bool
}

func runLocal(ctx context.Context, cyclesOverride int, intervalOverride time.Duration, workloadOverride, dataPath string) error {
	var phase atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		p := phase.Load()
		delay := 80 * time.Millisecond
		switch p {
		case 0:
			if host == "127.0.0.2" {
				delay = 5 * time.Millisecond
			}
		case 1:
			if host == "127.0.0.1" {
				delay = 5 * time.Millisecond
			}
		case 2:
			if host == "127.0.0.1" {
				if hj, ok := w.(http.Hijacker); ok {
					if conn, _, err := hj.Hijack(); err == nil {
						_ = conn.Close()
					}
				}
				return
			}
			delay = 5 * time.Millisecond
		case 3:
			if host == "127.0.0.1" {
				delay = 5 * time.Millisecond
			}
		}
		time.Sleep(delay)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		return err
	}
	port, _ := strconv.Atoi(u.Port())

	core := config.Default()
	core.Security.AllowLoopback = true
	core.Decision = config.DecisionConfig{
		MinConfidence: 0.3, SwitchMargin: 0.2, MinDwellSeconds: 2, CooldownSeconds: 2,
		Confirmations: 2, FailureThreshold: 2, RecoveryThreshold: 2, ExplorationLimit: 1,
		MaxObservationAgeSeconds: 2, TopN: 3, DecisionTTLSeconds: 5,
	}
	hostCfg := standalone.Config{Generation: 1, Paths: []standalone.PathConfig{
		{Name: "loopback-a", TargetHost: u.Hostname(), TargetPort: uint16(port), Entry: "host:loopback-a", Network: "tcp", LocalIP: "127.0.0.1"},
		{Name: "loopback-b", TargetHost: u.Hostname(), TargetPort: uint16(port), Entry: "host:loopback-b", Network: "tcp", LocalIP: "127.0.0.2"},
	}}
	cycles := cyclesOverride
	if cycles <= 0 {
		cycles = 20
	}
	interval := 700 * time.Millisecond
	if intervalOverride > 0 {
		interval = intervalOverride
	}
	workload := domain.WorkloadWeb
	if workloadOverride != "" {
		w, err := domain.ParseWorkload(workloadOverride)
		if err != nil {
			return err
		}
		workload = w
	}
	s := scenario{
		core: core, hostCfg: hostCfg, target: srv.URL, workload: workload,
		cycles: cycles, interval: interval, repeats: 2, dataPath: dataPath,
		phase: func(cycle int) int {
			switch {
			case cycle < 5:
				return 0
			case cycle < 11:
				return 1
			case cycle < 14:
				return 2
			default:
				return 3
			}
		},
		phaseSet: func(p int) { phase.Store(int32(p)) },
	}
	return runScenario(ctx, s, map[int]string{
		0: "baseline: loopback-b is fast (server-side delay)",
		1: "flip: loopback-a becomes fast",
		2: "failure: loopback-a drops probes (the current path)",
		3: "recovery: loopback-a is fast again",
	})
}

func runFromConfig(ctx context.Context, path string, cyclesOverride int, intervalOverride time.Duration, workloadOverride, targetOverride, dataPath string) error {
	file, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	demo := demoFile{Core: config.Default()}
	if err := json.Unmarshal(file, &demo); err != nil {
		return err
	}
	if err := demo.Core.Validate(); err != nil {
		return err
	}
	if err := demo.Host.Validate(); err != nil {
		return err
	}
	target := demo.Target
	if targetOverride != "" {
		target = targetOverride
	}
	if target == "" {
		target = demo.Core.Measure.LatencyURL
	}
	if target == "" {
		return fmt.Errorf("config: target url is required (demo target or core.measurement.latency_url)")
	}
	workloadName := demo.Workload
	if workloadOverride != "" {
		workloadName = workloadOverride
	}
	if workloadName == "" {
		workloadName = "web"
	}
	workload, err := domain.ParseWorkload(workloadName)
	if err != nil {
		return err
	}
	cycles := demo.Cycles
	if cyclesOverride > 0 {
		cycles = cyclesOverride
	}
	if cycles <= 0 {
		cycles = 10
	}
	interval := time.Duration(demo.IntervalMS) * time.Millisecond
	if intervalOverride > 0 {
		interval = intervalOverride
	}
	if interval <= 0 {
		interval = time.Second
	}
	repeats := demo.Repeats
	if repeats <= 0 {
		repeats = demo.Core.Measure.RepeatCount
	}
	s := scenario{
		core: demo.Core, hostCfg: demo.Host, target: target, workload: workload,
		cycles: cycles, interval: interval, repeats: repeats, dataPath: dataPath,
		phase: func(int) int { return 0 }, fromConfig: true,
	}
	return runScenario(ctx, s, map[int]string{0: "configured paths (direct)"})
}

func runScenario(ctx context.Context, s scenario, phaseLabels map[int]string) error {
	guard, err := security.NewGuard(s.core.Security.Policy())
	if err != nil {
		return err
	}
	budget := measurement.NewBudget(s.core.Budget.DayBytes, s.core.Budget.PerPathBytes, s.core.Budget.BudgetWindow())
	dataPath := s.dataPath
	if dataPath == "" {
		if s.fromConfig && s.core.Storage.Path != "" {
			dataPath = s.core.Storage.Path
		} else {
			dataPath = filepath.Join(os.TempDir(), "phlogognosis-demo-history.json")
		}
	}
	store, err := storage.Open(dataPath, s.core.Storage.MaxAge(), s.core.Storage.MaxRecords)
	if err != nil {
		return err
	}
	store.WithAuxRetention(s.core.Storage.AuxMaxAge(), s.core.Storage.AuxMaxRecords)
	fmt.Printf("history: %s\n", dataPath)

	host, err := standalone.NewHost(s.hostCfg)
	if err != nil {
		return err
	}
	adapter, err := generic.New(host)
	if err != nil {
		return err
	}
	registry, err := defaults.New(nil)
	if err != nil {
		return err
	}
	decisionCfg := selection.DecisionConfig{
		MinConfidence: s.core.Decision.MinConfidence, SwitchMargin: s.core.Decision.SwitchMargin,
		MinDwell:         time.Duration(s.core.Decision.MinDwellSeconds) * time.Second,
		Cooldown:         time.Duration(s.core.Decision.CooldownSeconds) * time.Second,
		Confirmations:    s.core.Decision.Confirmations,
		FailureThreshold: s.core.Decision.FailureThreshold, RecoveryThreshold: s.core.Decision.RecoveryThreshold,
		ExplorationLimit: s.core.Decision.ExplorationLimit,
		MaxAge:           time.Duration(s.core.Decision.MaxObservationAgeSeconds) * time.Second,
		TopN:             s.core.Decision.TopN,
		DecisionTTL:      time.Duration(s.core.Decision.DecisionTTLSeconds) * time.Second,
	}
	decisions := selection.NewDecisionEngine(selection.NewPolicyRegistry(), decisionCfg)
	session, err := generic.NewSession(adapter, measurement.NewExecutor(registry), decisions, generic.SessionOptions{
		TargetID: "demo", Store: store, Guard: guard, Budget: budget,
	})
	if err != nil {
		return err
	}
	params := map[string]any{
		"url": s.target, "repeats": s.repeats,
		"timeout_ms":      s.core.Measure.TimeoutSeconds * 1000,
		"max_bytes":       s.core.Measure.MaxBytes,
		"max_duration_ms": s.core.Measure.MaxDurationMS,
	}
	fmt.Printf("target: %s (direct paths only; this does not validate proxy-tunnel quality)\n", s.target)
	lastPhase := -1
	for cycle := 0; cycle < s.cycles; cycle++ {
		if ctx.Err() != nil {
			return nil
		}
		phase := s.phase(cycle)
		if s.phaseSet != nil {
			s.phaseSet(phase)
		}
		if phase != lastPhase {
			fmt.Printf("\n=== cycle %d: %s ===\n", cycle+1, phaseLabels[phase])
			lastPhase = phase
		}
		paths, err := host.Paths(ctx)
		if err != nil {
			return err
		}
		for _, path := range paths {
			if _, err := session.Measure(ctx, path.ID, demoMatrices, params); err != nil {
				fmt.Printf("  measure %s: %v\n", path.DisplayName, err)
			}
		}
		rec, err := session.Recommend(ctx, s.workload)
		if err != nil {
			return err
		}
		printCycle(cycle+1, paths, session, rec, host)
		if rec.Selected != nil {
			if err := session.Apply(ctx, rec); err != nil {
				fmt.Printf("  apply: %v\n", err)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(s.interval):
		}
	}
	fmt.Printf("\nmeasurement dials: %d (all through the configured direct paths)\n", len(host.Dials()))
	return nil
}

func printCycle(cycle int, paths []domain.PathInstance, session *generic.Session, rec selection.Recommendation, host *standalone.Host) {
	fmt.Printf("cycle %d  workload=%s  policy=%s\n", cycle, rec.Workload, rec.PolicyID)
	w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, "  PATH\tSTATE\tp50\tp95\tjitter\tloss\tVALIDATION")
	for _, path := range paths {
		series := session.Series(path.ID)
		p50, s1 := latest(series, selection.MetricRTTp50)
		p95, s2 := latest(series, selection.MetricRTTp95)
		jitter, s3 := latest(series, selection.MetricJitter)
		loss, s4 := latest(series, selection.MetricLossRate)
		state := firstNonMeasured(s1, s2, s3, s4)
		fmt.Fprintf(w, "  %s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			path.DisplayName, state, msIf(p50, s1), msIf(p95, s2), msIf(jitter, s3), ratioIf(loss, s4), path.Validation)
	}
	_ = w.Flush()
	if rec.Selected == nil {
		fmt.Printf("  recommendation: none (%s)\n", rec.Reason)
	} else {
		fmt.Printf("  recommendation: %s  weight=%.2f confidence=%.2f switched=%v provisional=%v\n",
			rec.Selected.Path.DisplayName, rec.Selected.Weight, rec.Confidence, rec.Switched, rec.Provisional)
		fmt.Printf("  reason: %s\n", rec.Reason)
		if !rec.DecisionValidUntil.IsZero() {
			fmt.Printf("  valid until: %s\n", rec.DecisionValidUntil.Format(time.RFC3339))
		}
		if host.Selection("demo") != "" {
			fmt.Printf("  host selection: %s\n", host.Selection("demo"))
		}
	}
	for _, ex := range rec.Excluded {
		fmt.Printf("  excluded %s: %s\n", ex.DisplayName, joinReasons(ex.Reasons))
	}
	for _, ranked := range rec.Ranked {
		keys := make([]string, 0, len(ranked.RankKey))
		for _, k := range ranked.RankKey {
			if k.Present {
				keys = append(keys, fmt.Sprintf("%s=%.3f", k.Metric, k.Value))
			}
		}
		fmt.Printf("  ranked %s weight=%.2f [%s]\n", ranked.Path.DisplayName, ranked.Weight, joinReasons(keys))
	}
	if len(rec.MissingMetrics) > 0 {
		fmt.Printf("  missing metrics: %s\n", joinReasons(rec.MissingMetrics))
	}
	fmt.Println()
}

func latest(series map[string][]domain.Observation, metric string) (float64, domain.MetricState) {
	observations := series[metric]
	if len(observations) == 0 {
		return 0, domain.MetricUnknown
	}
	o := observations[len(observations)-1]
	if o.State.HasValue() && o.Value != nil {
		return *o.Value, o.State
	}
	return 0, o.State
}

func firstNonMeasured(states ...domain.MetricState) string {
	for _, s := range states {
		if s != domain.MetricMeasured && s != domain.MetricZero {
			return string(s)
		}
	}
	return string(domain.MetricMeasured)
}

func msIf(v float64, state domain.MetricState) string {
	if !state.HasValue() {
		return "-"
	}
	return fmt.Sprintf("%.1fms", v)
}

func ratioIf(v float64, state domain.MetricState) string {
	if !state.HasValue() {
		return "-"
	}
	return fmt.Sprintf("%.2f", v)
}

func joinReasons(reasons []string) string {
	out := ""
	for i, r := range reasons {
		if i > 0 {
			out += "; "
		}
		out += r
	}
	return out
}
