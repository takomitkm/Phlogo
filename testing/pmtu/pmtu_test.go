//go:build pmtu && linux

// Package pmtu_test contains the real path-MTU deployment check. It is compiled
// with -tags pmtu on Linux and executed against a target behind a known MTU
// bottleneck (for example a veth pair with MTU 1300). It skips when
// PHLOGO_PMTU_TARGET is not set.
package pmtu

import (
	"context"
	"errors"
	"net"
	"os"
	"strconv"
	"syscall"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/engine"
	pmtupkg "github.com/takomitkm/PhlogoGnosis/measurement/pmtu"
)

// Linux socket option constants used through the standard syscall package.
const (
	ipMTUDiscover = 10 // IP_MTU_DISCOVER
	ipPMTUDiscDo  = 2  // IP_PMTUDISC_DO
	ipMTU         = 14 // IP_MTU
)

// realProber sends a UDP payload with DF set and reports EMSGSIZE / timeout.
func realProber(ctx context.Context, payload int) (engine.PMTUProbeResult, error) {
	target := os.Getenv("PHLOGO_PMTU_TARGET")
	addr, err := net.ResolveUDPAddr("udp4", target)
	if err != nil {
		return engine.PMTUProbeResult{}, err
	}
	conn, err := net.DialUDP("udp4", nil, addr)
	if err != nil {
		return engine.PMTUProbeResult{}, err
	}
	defer conn.Close()
	raw, err := conn.SyscallConn()
	if err != nil {
		return engine.PMTUProbeResult{}, err
	}
	var sockErr error
	if err := raw.Control(func(fd uintptr) {
		sockErr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, ipMTUDiscover, ipPMTUDiscDo)
	}); err != nil {
		return engine.PMTUProbeResult{}, err
	}
	if sockErr != nil {
		return engine.PMTUProbeResult{}, sockErr
	}
	payloadBytes := make([]byte, payload)
	if _, err := conn.Write(payloadBytes); err != nil {
		if errors.Is(err, syscall.EMSGSIZE) {
			mtu := 0
			_ = raw.Control(func(fd uintptr) {
				mtu, _ = syscall.GetsockoptInt(int(fd), syscall.IPPROTO_IP, ipMTU)
			})
			return engine.PMTUProbeResult{TooBig: true, NextHopMTU: mtu}, nil
		}
		return engine.PMTUProbeResult{}, err
	}
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(2 * time.Second)
	}
	_ = conn.SetReadDeadline(deadline)
	buf := make([]byte, 64)
	n, err := conn.Read(buf)
	if err != nil {
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			return engine.PMTUProbeResult{TimedOut: true}, nil
		}
		return engine.PMTUProbeResult{}, err
	}
	return engine.PMTUProbeResult{Delivered: n > 0}, nil
}

func TestPMTURealBottleneck(t *testing.T) {
	target := os.Getenv("PHLOGO_PMTU_TARGET")
	if target == "" {
		t.Skip("PHLOGO_PMTU_TARGET not set")
	}
	want := 0
	if raw := os.Getenv("PHLOGO_PMTU_EXPECT_MTU"); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil {
			t.Fatalf("invalid PHLOGO_PMTU_EXPECT_MTU: %v", err)
		}
		want = v
	}
	estimate, err := pmtupkg.Search(context.Background(), pmtupkg.Config{
		MinPayload: 1200, MaxPayload: 1472, MaxRounds: 10, Timeout: 800 * time.Millisecond,
	}, realProber)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("estimate=%+v want=%d", estimate, want)
	if estimate.UnknownReason != "" {
		t.Fatalf("PMTU unknown: %s", estimate.UnknownReason)
	}
	if want > 0 && estimate.MTUBytes != want {
		t.Fatalf("estimated MTU = %d, want %d", estimate.MTUBytes, want)
	}
}
