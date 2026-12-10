// Command phlogo-e2e validates Phlogo measurement and recommendation against a
// real proxy core. It is a host validation harness, not a production adapter: it
// switches a Mihomo Selector group to a real node, dials the probe target through
// the mixed-port SOCKS5 listener, and reports what actually happened.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/takomitkm/PhlogoGnosis/adapters/generic"
	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/measurement/defaults"
	"github.com/takomitkm/PhlogoGnosis/security"
	"github.com/takomitkm/PhlogoGnosis/selection"
)

var toolVersion = "dev"

type options struct {
	api         string
	socks       string
	secret      string
	group       string
	nodes       int
	include     string
	exclude     string
	probeURL    string
	exitURL     string
	downloadURL string
	workload    domain.Workload
	repeats     int
	timeout     time.Duration
	out         string
	spawn       string
	config      string
	workdir     string
	derived     string
	mixedPort   int
	apiPort     int
	allowLocal  bool
	revealNames bool
	revealIPs   bool
}

func main() {
	var o options
	flag.StringVar(&o.api, "api", "http://127.0.0.1:19097", "Mihomo external controller base URL")
	flag.StringVar(&o.socks, "socks", "127.0.0.1:17897", "Mihomo mixed-port address for SOCKS5")
	flag.StringVar(&o.secret, "secret", "", "Mihomo API secret (required for the derived instance)")
	flag.StringVar(&o.group, "group", "", "Selector group to switch (default: largest non-GLOBAL Selector)")
	flag.IntVar(&o.nodes, "nodes", 6, "maximum leaf nodes to measure (0 = all)")
	flag.StringVar(&o.include, "include", "", "optional regexp: only node names matching")
	flag.StringVar(&o.exclude, "exclude", `剩余流量|套餐到期|距离下次`, "regexp of node names to skip")
	flag.StringVar(&o.probeURL, "url", "https://www.gstatic.com/generate_204", "probe URL")
	flag.StringVar(&o.exitURL, "exit-url", "https://api.ipify.org", "exit-IP echo URL")
	flag.StringVar(&o.downloadURL, "download-url", "", "optional download URL for throughput matrices")
	workloadName := flag.String("workload", "general_vpn", "workload policy: online_game|voice|video|download|web|general_vpn")
	flag.IntVar(&o.repeats, "repeats", 3, "probe repeats per matrix")
	flag.DurationVar(&o.timeout, "timeout", 15*time.Second, "per-path measurement timeout")
	flag.StringVar(&o.out, "out", "", "write JSON evidence to this path")
	flag.StringVar(&o.spawn, "spawn", "", "Mihomo executable to start with a derived config")
	flag.StringVar(&o.config, "config", "", "real Mihomo YAML used with -spawn")
	flag.StringVar(&o.workdir, "workdir", "", "working directory for the spawned instance")
	flag.StringVar(&o.derived, "derived", "", "path for the derived config (default: workdir/derived.yaml)")
	flag.IntVar(&o.mixedPort, "mixed-port", 17897, "derived instance mixed port")
	flag.IntVar(&o.apiPort, "api-port", 19097, "derived instance controller port")
	flag.BoolVar(&o.allowLocal, "allow-local", false, "allow loopback/private probe targets")
	flag.BoolVar(&o.revealNames, "reveal-names", false, "print real node names instead of node-NN labels")
	flag.BoolVar(&o.revealIPs, "reveal-ips", false, "print full exit IPs instead of masking the last octet")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(toolVersion)
		return
	}
	workload, err := domain.ParseWorkload(*workloadName)
	if err != nil {
		fmt.Fprintln(os.Stderr, "phlogo-e2e:", err)
		os.Exit(2)
	}
	o.workload = workload
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := run(ctx, o); err != nil {
		fmt.Fprintln(os.Stderr, "phlogo-e2e:", err)
		os.Exit(1)
	}
}

type pathEvidence struct {
	Label        string                `json:"label"`
	NodeType     string                `json:"node_type"`
	PathID       string                `json:"path_id"`
	Validation   string                `json:"validation"`
	MeasureError string                `json:"measure_error,omitempty"`
	Measurements []measurementEvidence `json:"measurements"`
	ExitIP       string                `json:"exit_ip,omitempty"`
	ExitIPFull   string                `json:"-"`
	ExitError    string                `json:"exit_error,omitempty"`
}

type measurementEvidence struct {
	Matrix string `json:"matrix"`
	State  string `json:"state"`
	Value  any    `json:"value,omitempty"`
	Unit   string `json:"unit,omitempty"`
	Error  string `json:"error,omitempty"`
}

type rankedEvidence struct {
	Label      string   `json:"label"`
	Weight     float64  `json:"weight"`
	Confidence float64  `json:"confidence"`
	RankKey    []string `json:"rank_key,omitempty"`
}

type excludedEvidence struct {
	Label   string   `json:"label"`
	Reasons []string `json:"reasons"`
}

type recommendationEvidence struct {
	Selected    string             `json:"selected,omitempty"`
	Provisional bool               `json:"provisional"`
	Switched    bool               `json:"switched"`
	Confidence  float64            `json:"confidence"`
	PolicyID    string             `json:"policy_id"`
	Reason      string             `json:"reason"`
	ValidUntil  time.Time          `json:"valid_until,omitempty"`
	Ranked      []rankedEvidence   `json:"ranked,omitempty"`
	Excluded    []excludedEvidence `json:"excluded,omitempty"`
	Missing     []string           `json:"missing_metrics,omitempty"`
}

type evidence struct {
	Schema            string                  `json:"schema"`
	ToolVersion       string                  `json:"tool_version"`
	GeneratedAt       time.Time               `json:"generated_at"`
	DurationMS        int64                   `json:"duration_ms"`
	Mode              string                  `json:"mode"`
	MihomoVersion     string                  `json:"mihomo_version"`
	Group             string                  `json:"group"`
	OriginalSelection string                  `json:"original_selection,omitempty"`
	Restored          bool                    `json:"restored"`
	Target            string                  `json:"target"`
	DirectExitIP      string                  `json:"direct_exit_ip,omitempty"`
	DirectExitError   string                  `json:"direct_exit_error,omitempty"`
	Paths             []pathEvidence          `json:"paths"`
	Recommendation    *recommendationEvidence `json:"recommendation,omitempty"`
	Notes             []string                `json:"notes,omitempty"`
}

func run(ctx context.Context, o options) error {
	started := time.Now()
	if o.spawn != "" {
		if o.config == "" {
			return errors.New("-spawn requires -config pointing at the real Mihomo YAML")
		}
		workdir := o.workdir
		if workdir == "" {
			dir, err := os.MkdirTemp("", "phlogo-e2e-*")
			if err != nil {
				return err
			}
			workdir = dir
		}
		if err := os.MkdirAll(workdir, 0o755); err != nil {
			return err
		}
		if o.secret == "" {
			o.secret = randomSecret()
		}
		if abs, err := filepath.Abs(o.config); err == nil {
			o.config = abs
		}
		if abs, err := filepath.Abs(o.spawn); err == nil {
			o.spawn = abs
		}
		if o.group == "" {
			group, err := firstSelectorGroup(o.config)
			if err != nil {
				return err
			}
			o.group = group
		}
		derived := o.derived
		if derived == "" {
			derived = filepath.Join(workdir, "derived.yaml")
		}
		if abs, err := filepath.Abs(workdir); err == nil {
			workdir = abs
		}
		if abs, err := filepath.Abs(derived); err == nil {
			derived = abs
		}
		if err := deriveMihomoConfig(o.config, derived, o.mixedPort, o.apiPort, o.secret, o.group); err != nil {
			return err
		}
		logPath := filepath.Join(workdir, "mihomo.log")
		logFile, err := os.Create(logPath)
		if err != nil {
			return err
		}
		cmd := exec.Command(o.spawn, "-d", workdir, "-f", derived, "-ext-ctl", fmt.Sprintf("127.0.0.1:%d", o.apiPort))
		cmd.Stdout = logFile
		cmd.Stderr = logFile
		if err := cmd.Start(); err != nil {
			_ = logFile.Close()
			return fmt.Errorf("start mihomo: %w", err)
		}
		waitCh := make(chan error, 1)
		go func() { waitCh <- cmd.Wait() }()
		defer func() {
			_ = cmd.Process.Kill()
			select {
			case <-waitCh:
			case <-time.After(3 * time.Second):
			}
			_ = logFile.Close()
		}()
		o.api = fmt.Sprintf("http://127.0.0.1:%d", o.apiPort)
		o.socks = fmt.Sprintf("127.0.0.1:%d", o.mixedPort)
		readyCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		api := newMihomoAPI(o.api, o.secret)
		if _, err := waitAPI(readyCtx, api, waitCh, logPath); err != nil {
			return err
		}
		fmt.Printf("mihomo: %s (config %s, log %s)\n", o.spawn, derived, logPath)
	}
	api := newMihomoAPI(o.api, o.secret)
	version, err := api.Version(ctx)
	if err != nil {
		return err
	}
	proxies, err := api.Proxies(ctx)
	if err != nil {
		return err
	}
	group, info, err := chooseGroup(proxies, o.group)
	if err != nil {
		return err
	}
	if o.group != "" && group != o.group {
		return fmt.Errorf("resolved group %q does not match requested %q", group, o.group)
	}
	var include, exclude *regexp.Regexp
	if o.include != "" {
		if include, err = regexp.Compile(o.include); err != nil {
			return fmt.Errorf("include regexp: %w", err)
		}
	}
	if o.exclude != "" {
		if exclude, err = regexp.Compile(o.exclude); err != nil {
			return fmt.Errorf("exclude regexp: %w", err)
		}
	}
	nodes := leafCandidates(info, proxies, include, exclude, o.nodes)
	if len(nodes) == 0 {
		return fmt.Errorf("no leaf proxy nodes found in group %q", group)
	}
	target, _, err := targetFromURL(o.probeURL)
	if err != nil {
		return err
	}
	paths, byID, err := buildMihomoPaths(nodes, group, target, 1, time.Now().UTC())
	if err != nil {
		return err
	}
	labels := map[string]string{}
	for i, node := range nodes {
		labels[node] = fmt.Sprintf("node-%02d", i+1)
	}
	labelFor := func(node string) string {
		if o.revealNames {
			return node
		}
		return labels[node]
	}
	labelByPath := map[domain.PathID]string{}
	for id, node := range byID {
		labelByPath[id] = labelFor(node)
	}

	policy := security.DefaultPolicy()
	if o.allowLocal {
		policy.AllowLoopback = true
		policy.AllowPrivate = true
	}
	guard, err := security.NewGuard(policy)
	if err != nil {
		return err
	}
	registry, err := defaults.New(nil)
	if err != nil {
		return err
	}
	decisionCfg := selection.DefaultDecisionConfig()
	decisionCfg.MinDwell = 0
	decisionCfg.Cooldown = 0
	decisionCfg.Confirmations = 1
	decisionCfg.FailureThreshold = 2
	decisionCfg.RecoveryThreshold = 1
	decisionCfg.MaxAge = 10 * time.Minute
	decisionCfg.TopN = len(paths)
	decisionCfg.DecisionTTL = 5 * time.Minute
	decisions := selection.NewDecisionEngine(selection.NewPolicyRegistry(), decisionCfg)
	host := newMihomoHost(api, group, paths, byID, o.socks, "", "", o.timeout)
	adapter, err := generic.New(host)
	if err != nil {
		return err
	}
	session, err := generic.NewSession(adapter, measurement.NewExecutor(registry), decisions, generic.SessionOptions{
		TargetID: "mihomo-e2e", Guard: guard,
	})
	if err != nil {
		return err
	}
	original := info.Now
	restore := func() bool {
		if original == "" {
			return true
		}
		restoreCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return api.Select(restoreCtx, group, original) == nil
	}
	defer func() { _ = restore() }()

	matrices := []string{"TEST_PING_P50_RTT", "TEST_PING_P95_RTT", "TEST_PING_JITTER", "TEST_PING_LOSS", "TEST_TTFB_P95"}
	params := map[string]any{"url": o.probeURL, "repeats": o.repeats, "timeout_ms": int(o.timeout / time.Millisecond)}
	if o.downloadURL != "" {
		matrices = append(matrices, "SPEED_DOWNLOAD_AVG", "SPEED_DOWNLOAD_BYTES")
		params["download_url"] = o.downloadURL
		params["max_bytes"] = 256 * 1024
		params["max_duration_ms"] = 4000
	}
	directIP, directErr := probeExitIP(ctx, directDialer(timeoutOr(o.timeout, 10*time.Second)), o.exitURL, o.exitURLs(), 10*time.Second)
	ev := evidence{
		Schema: "phlogo-e2e/v1", ToolVersion: toolVersion, GeneratedAt: started.UTC(),
		Mode:          map[bool]string{true: "spawned", false: "external"}[o.spawn != ""],
		MihomoVersion: version, Group: group, Target: o.probeURL,
		DirectExitIP: maskedIP(directIP, o.revealIPs),
	}
	if original != "" {
		ev.OriginalSelection = labelFor(original)
	}
	if directErr != nil {
		ev.DirectExitError = directErr.Error()
	}
	results := make([]pathEvidence, 0, len(paths))
	for _, path := range paths {
		node := byID[path.ID]
		pe := pathEvidence{
			Label: labelFor(node), NodeType: proxies[node].Type,
			PathID: string(path.ID), Validation: string(path.Validation),
		}
		runCtx, cancel := context.WithTimeout(ctx, timeoutOr(o.timeout, 15*time.Second))
		run, err := session.Measure(runCtx, path.ID, matrices, params)
		cancel()
		if err != nil {
			pe.MeasureError = err.Error()
		}
		pe.Measurements = collectMeasurements(run)
		exitIP, exitErr := probeExitIP(ctx, func(ctx context.Context, network, addr string) (net.Conn, error) {
			return host.DialStream(ctx, path.ID, network, addr)
		}, o.exitURL, o.exitURLs(), 10*time.Second)
		pe.ExitIPFull = exitIP
		pe.ExitIP = maskedIP(exitIP, o.revealIPs)
		if exitErr != nil {
			pe.ExitError = exitErr.Error()
		}
		results = append(results, pe)
		fmt.Printf("measured %-9s state=%s p50=%s exit=%s\n", pe.Label, summarizeState(pe), formatMS(pe, "TEST_PING_P50_RTT"), pe.ExitIP)
	}
	ev.Paths = results
	ev.Restored = restore()
	rec, recErr := session.Recommend(ctx, o.workload)
	if recErr != nil {
		ev.Notes = append(ev.Notes, "recommendation failed: "+recErr.Error())
	} else {
		ev.Recommendation = convertRecommendation(rec, labelByPath)
	}
	ev.DurationMS = time.Since(started).Milliseconds()
	printReport(ev, o, results)
	if o.out != "" {
		if err := writeEvidence(o.out, ev); err != nil {
			return err
		}
		fmt.Printf("evidence: %s\n", o.out)
	}
	if recErr != nil {
		return recErr
	}
	return nil
}

func timeoutOr(v, fallback time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return fallback
}

func (o options) exitURLs() []string {
	urls := []string{}
	if o.exitURL != "" {
		urls = append(urls, o.exitURL)
	}
	urls = append(urls, "https://ifconfig.me/ip", "https://icanhazip.com")
	return urls
}

func randomSecret() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("phlogo-e2e-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func waitAPI(ctx context.Context, api *mihomoAPI, exited <-chan error, logPath string) (string, error) {
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-exited:
			tail := tailFile(logPath, 20)
			return "", fmt.Errorf("mihomo exited before becoming ready: %v\n%s", err, tail)
		case <-ctx.Done():
			return "", fmt.Errorf("mihomo did not become ready: %w", ctx.Err())
		case <-ticker.C:
			if version, err := api.Version(ctx); err == nil {
				return version, nil
			}
		}
	}
}

func tailFile(path string, lines int) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(parts) > lines {
		parts = parts[len(parts)-lines:]
	}
	return strings.Join(parts, "\n")
}

func targetFromURL(raw string) (domain.TargetScope, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return domain.TargetScope{}, "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return domain.TargetScope{}, "", fmt.Errorf("unsupported probe URL scheme %q", u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return domain.TargetScope{}, "", errors.New("probe URL has no host")
	}
	port := 443
	if u.Scheme == "http" {
		port = 80
	}
	if p := u.Port(); p != "" {
		parsed, err := strconv.Atoi(p)
		if err != nil {
			return domain.TargetScope{}, "", fmt.Errorf("invalid probe URL port %q", p)
		}
		port = parsed
	}
	ep := &domain.Endpoint{Host: host, Port: uint16(port)}
	target := domain.TargetScope{Kind: domain.TargetEndpoint, Endpoint: ep}
	return target, ep.String(), nil
}

func collectMeasurements(run measurement.RunResult) []measurementEvidence {
	out := make([]measurementEvidence, 0, len(run.Results))
	for _, r := range run.Results {
		out = append(out, measurementEvidence{
			Matrix: r.MatrixID, State: string(r.State), Value: r.Value, Unit: r.Unit, Error: r.Err,
		})
	}
	return out
}

func summarizeState(p pathEvidence) string {
	states := map[string]bool{}
	for _, m := range p.Measurements {
		if m.State != "measured" && m.State != "zero" {
			states[m.State] = true
		}
	}
	if len(states) == 0 {
		return "measured"
	}
	for s := range states {
		return s
	}
	return "unknown"
}

func formatMS(p pathEvidence, matrix string) string {
	for _, m := range p.Measurements {
		if m.Matrix == matrix {
			if v, ok := m.Value.(float64); ok {
				return fmt.Sprintf("%.1fms", v)
			}
			return m.State
		}
	}
	return "-"
}

func printReport(ev evidence, o options, results []pathEvidence) {
	fmt.Printf("\nMihomo %s | group %s | target %s\n", ev.MihomoVersion, ev.Group, ev.Target)
	if ev.DirectExitIP != "" {
		fmt.Printf("direct exit IP: %s\n", ev.DirectExitIP)
	}
	if ev.DirectExitError != "" {
		fmt.Printf("direct exit probe: %s\n", ev.DirectExitError)
	}
	w := tabwriter.NewWriter(os.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, "PATH\tSTATE\tp50\tp95\tjitter\tloss\texit IP")
	for _, p := range results {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", p.Label, summarizeState(p),
			formatMS(p, "TEST_PING_P50_RTT"), formatMS(p, "TEST_PING_P95_RTT"),
			formatMS(p, "TEST_PING_JITTER"), formatRatio(p, "TEST_PING_LOSS"), p.ExitIP)
	}
	_ = w.Flush()
	if ev.Recommendation != nil {
		r := ev.Recommendation
		fmt.Printf("recommendation: %s policy=%s confidence=%.2f provisional=%v\n", r.Selected, r.PolicyID, r.Confidence, r.Provisional)
		fmt.Printf("reason: %s\n", r.Reason)
		for _, ex := range r.Excluded {
			fmt.Printf("excluded %s: %s\n", ex.Label, strings.Join(ex.Reasons, "; "))
		}
	}
	if !ev.Restored {
		fmt.Println("warning: original group selection was not restored")
	}
}

func formatRatio(p pathEvidence, matrix string) string {
	for _, m := range p.Measurements {
		if m.Matrix == matrix {
			if v, ok := m.Value.(float64); ok {
				return fmt.Sprintf("%.2f", v)
			}
			return "-"
		}
	}
	return "-"
}

func convertRecommendation(rec selection.Recommendation, labelByPath map[domain.PathID]string) *recommendationEvidence {
	out := &recommendationEvidence{
		Provisional: rec.Provisional, Switched: rec.Switched, Confidence: rec.Confidence,
		PolicyID: rec.PolicyID, Reason: rec.Reason, ValidUntil: rec.DecisionValidUntil,
		Missing: rec.MissingMetrics,
	}
	if rec.Selected != nil {
		out.Selected = labelByPath[rec.Selected.Path.ID]
	}
	for _, r := range rec.Ranked {
		keys := []string{}
		for _, k := range r.RankKey {
			if k.Present {
				keys = append(keys, fmt.Sprintf("%s=%.4f", k.Metric, k.Value))
			}
		}
		out.Ranked = append(out.Ranked, rankedEvidence{Label: labelByPath[r.Path.ID], Weight: r.Weight, Confidence: r.Confidence, RankKey: keys})
	}
	for _, ex := range rec.Excluded {
		out.Excluded = append(out.Excluded, excludedEvidence{Label: labelByPath[ex.PathID], Reasons: ex.Reasons})
	}
	return out
}

func writeEvidence(path string, ev evidence) error {
	raw, err := json.MarshalIndent(ev, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(raw, '\n'), 0o644)
}

func maskedIP(ip string, reveal bool) string {
	ip = strings.TrimSpace(ip)
	if ip == "" || reveal {
		return ip
	}
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return ip
	}
	if v4 := parsed.To4(); v4 != nil {
		return fmt.Sprintf("%d.%d.%d.x", v4[0], v4[1], v4[2])
	}
	parts := strings.Split(ip, ":")
	if len(parts) > 1 {
		parts[len(parts)-1] = "x"
	}
	return strings.Join(parts, ":")
}

func probeExitIP(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), primary string, fallbacks []string, timeout time.Duration) (string, error) {
	urls := []string{}
	if primary != "" {
		urls = append(urls, primary)
	}
	for _, u := range fallbacks {
		if u != "" && u != primary {
			urls = append(urls, u)
		}
	}
	var lastErr error
	for _, raw := range urls {
		ip, err := fetchIP(ctx, dial, raw, timeout)
		if err == nil && ip != "" {
			return ip, nil
		}
		if err != nil {
			lastErr = err
		}
	}
	if lastErr == nil {
		lastErr = errors.New("no exit-IP URL configured")
	}
	return "", lastErr
}

func fetchIP(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), rawURL string, timeout time.Duration) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext:       dial,
			DisableKeepAlives: true,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("%s: status %d", rawURL, resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256))
	if err != nil {
		return "", err
	}
	return parseIP(string(raw))
}

func parseIP(s string) (string, error) {
	re := regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b|\b[0-9a-fA-F:]{6,}\b`)
	for _, candidate := range re.FindAllString(s, -1) {
		if ip := net.ParseIP(candidate); ip != nil {
			return ip.String(), nil
		}
	}
	return "", fmt.Errorf("no IP in response %q", strings.TrimSpace(s))
}

func directDialer(timeout time.Duration) func(context.Context, string, string) (net.Conn, error) {
	d := &net.Dialer{Timeout: timeout}
	return d.DialContext
}
