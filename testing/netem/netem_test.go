//go:build netem && linux

package netem

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"sort"
	"strings"
	"testing"
	"time"
)

type scenario struct {
	name    string
	qdisc   []string // tc netem arguments after "dev lo root"
	probes  int
	payload int
	timeout time.Duration
	// optional scenarios skip when the kernel/qdisc rejects the parameters.
	optional bool
	assert   func(t *testing.T, m udpMeasurement)
}

type udpMeasurement struct {
	sent     int
	received int
	loss     float64
	p50      time.Duration
	elapsed  time.Duration
}

func scenarios() []scenario {
	return []scenario{
		{
			name: "steady", probes: 30, payload: 128, timeout: 200 * time.Millisecond,
			assert: func(t *testing.T, m udpMeasurement) {
				t.Helper()
				if m.loss != 0 {
					t.Fatalf("steady path lost %.2f%% of probes", m.loss*100)
				}
				if m.p50 > 50*time.Millisecond {
					t.Fatalf("steady path p50 = %s, want <= 50ms", m.p50)
				}
			},
		},
		{
			name: "loss-10", qdisc: []string{"loss", "10%"}, probes: 60, payload: 128, timeout: 120 * time.Millisecond,
			assert: func(t *testing.T, m udpMeasurement) {
				t.Helper()
				if m.loss == 0 {
					t.Fatalf("10%% loss qdisc produced no observed loss")
				}
				if m.loss > 0.6 {
					t.Fatalf("10%% loss qdisc produced %.1f%% observed loss (unexpected)", m.loss*100)
				}
				if m.loss < 0.02 {
					t.Fatalf("observed loss %.2f%% is below the online_game 2%% bound; decision layer would not exclude this path", m.loss*100)
				}
			},
		},
		{
			name: "delay-30ms", qdisc: []string{"delay", "30ms", "5ms"}, probes: 20, payload: 128, timeout: 500 * time.Millisecond,
			assert: func(t *testing.T, m udpMeasurement) {
				t.Helper()
				if m.loss != 0 {
					t.Fatalf("delay qdisc lost %.1f%% of probes", m.loss*100)
				}
				if m.p50 < 20*time.Millisecond {
					t.Fatalf("delay qdisc p50 = %s, want >= 20ms", m.p50)
				}
			},
		},
		{
			name: "correlated-loss", qdisc: []string{"loss", "20%", "50%"}, probes: 60, payload: 128, timeout: 120 * time.Millisecond,
			assert: func(t *testing.T, m udpMeasurement) {
				t.Helper()
				if m.loss == 0 {
					t.Fatalf("correlated loss qdisc produced no observed loss")
				}
				if m.loss > 0.85 {
					t.Fatalf("correlated loss observed %.1f%%, qdisc may be misapplied", m.loss*100)
				}
			},
		},
		{
			name: "rate-2mbit", qdisc: []string{"rate", "2mbit"}, probes: 160, payload: 1200, timeout: time.Second,
			optional: true,
			assert: func(t *testing.T, m udpMeasurement) {
				t.Helper()
				if m.loss > 0.5 {
					t.Fatalf("rate qdisc lost %.1f%% of probes", m.loss*100)
				}
				if m.elapsed < 300*time.Millisecond {
					t.Fatalf("rate limit elapsed = %s, want >= 300ms for ~384KB round trip at 2mbit", m.elapsed)
				}
			},
		},
	}
}

func runTC(args ...string) (string, error) {
	out, err := exec.Command("tc", args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func addQdisc(args ...string) error {
	cmdArgs := append([]string{"qdisc", "add", "dev", "lo", "root", "netem"}, args...)
	out, err := runTC(cmdArgs...)
	if err != nil {
		return fmt.Errorf("tc %s: %w: %s", strings.Join(cmdArgs, " "), err, out)
	}
	return nil
}

func delQdisc() {
	_, _ = runTC("qdisc", "del", "dev", "lo", "root")
}

func requireNetem(t *testing.T) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skipf("netem scenarios require root/CAP_NET_ADMIN (euid=%d)", os.Geteuid())
	}
	if _, err := exec.LookPath("tc"); err != nil {
		t.Skipf("tc not found: %v", err)
	}
	// Capability probe: add and immediately remove a harmless qdisc.
	if err := addQdisc("loss", "0%"); err != nil {
		t.Skipf("netem qdisc unavailable: %v", err)
	}
	delQdisc()
}

// TestNetemScenarios applies kernel-level impairments on loopback and asserts
// observable loss/delay. It is compiled only with the netem tag and skips when
// root/tc/netem is unavailable. It never changes another interface.
func TestNetemScenarios(t *testing.T) {
	requireNetem(t)
	for _, sc := range scenarios() {
		sc := sc
		t.Run(sc.name, func(t *testing.T) {
			delQdisc()
			t.Cleanup(delQdisc)
			if len(sc.qdisc) > 0 {
				if err := addQdisc(sc.qdisc...); err != nil {
					if sc.optional {
						t.Skipf("optional qdisc rejected: %v", err)
					}
					t.Fatalf("apply qdisc: %v", err)
				}
			}
			m := measureUDP(t, sc.probes, sc.payload, sc.timeout)
			t.Logf("scenario=%s qdisc=%v sent=%d received=%d loss=%.2f%% p50=%s elapsed=%s",
				sc.name, sc.qdisc, m.sent, m.received, m.loss*100, m.p50, m.elapsed)
			sc.assert(t, m)
		})
	}
	delQdisc()
	out, err := runTC("qdisc", "show", "dev", "lo")
	if err != nil {
		t.Fatalf("tc qdisc show: %v", err)
	}
	if strings.Contains(out, "netem") {
		t.Fatalf("netem qdisc residue on lo: %s", out)
	}
}

func measureUDP(t *testing.T, probes, payload int, timeout time.Duration) udpMeasurement {
	t.Helper()
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	go func() {
		buf := make([]byte, 65535)
		for {
			n, addr, err := server.ReadFromUDP(buf)
			if err != nil {
				return
			}
			_, _ = server.WriteToUDP(buf[:n], addr)
		}
	}()
	client, err := net.DialUDP("udp4", nil, server.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	body := make([]byte, payload)
	rtts := make([]time.Duration, 0, probes)
	start := time.Now()
	for i := 0; i < probes; i++ {
		_ = client.SetDeadline(time.Now().Add(timeout))
		probeStart := time.Now()
		if _, err := client.Write(body); err != nil {
			continue
		}
		buf := make([]byte, 65535)
		if _, err := client.Read(buf); err != nil {
			continue
		}
		rtts = append(rtts, time.Since(probeStart))
	}
	elapsed := time.Since(start)
	m := udpMeasurement{sent: probes, received: len(rtts), elapsed: elapsed}
	if probes > 0 {
		m.loss = float64(probes-len(rtts)) / float64(probes)
	}
	if len(rtts) > 0 {
		sort.Slice(rtts, func(i, j int) bool { return rtts[i] < rtts[j] })
		m.p50 = rtts[len(rtts)/2]
	}
	return m
}
