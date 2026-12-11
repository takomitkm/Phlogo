//go:build mptcp && linux

package mptcp

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// ipprotoMPTCP is IPPROTO_MPTCP (262). It is a literal because the syscall
// package does not expose it on every Go release.
const ipprotoMPTCP = 262

func mptcpSocket() (int, error) {
	return syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM, ipprotoMPTCP)
}

func requireMPTCP(t *testing.T) {
	t.Helper()
	raw, err := os.ReadFile("/proc/sys/net/mptcp/enabled")
	if err != nil {
		t.Skipf("net.mptcp.enabled not available: %v", err)
	}
	if strings.TrimSpace(string(raw)) != "1" {
		t.Skipf("net.mptcp.enabled=%q (kernel MPTCP disabled)", strings.TrimSpace(string(raw)))
	}
	fd, err := mptcpSocket()
	if err != nil {
		t.Skipf("IPPROTO_MPTCP socket unavailable: %v", err)
	}
	_ = syscall.Close(fd)
}

// TestMPTCPKernelSocket proves the kernel accepts an IPPROTO_MPTCP socket. It
// skips on kernels without MPTCP or with MPTCP disabled; it never falls back to
// a plain TCP socket and calls that MPTCP.
func TestMPTCPKernelSocket(t *testing.T) {
	requireMPTCP(t)
	fd, err := mptcpSocket()
	if err != nil {
		t.Fatalf("IPPROTO_MPTCP socket: %v", err)
	}
	if err := syscall.Close(fd); err != nil {
		t.Fatalf("close: %v", err)
	}
}

// TestMPTCPNegotiation connects two MPTCP sockets on loopback, verifies the
// data path, and requires the pair to appear in `ss -M`. The ss assertion is what
// prevents a plain TCP fallback from being reported as MPTCP.
func TestMPTCPNegotiation(t *testing.T) {
	requireMPTCP(t)
	if _, err := exec.LookPath("ss"); err != nil {
		t.Skipf("ss not found; cannot verify MPTCP visibility: %v", err)
	}

	listener, err := mptcpSocket()
	if err != nil {
		t.Fatalf("listener socket: %v", err)
	}
	defer syscall.Close(listener)
	if err := syscall.SetsockoptInt(listener, syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1); err != nil {
		t.Fatalf("SO_REUSEADDR: %v", err)
	}
	if err := syscall.Bind(listener, &syscall.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if err := syscall.Listen(listener, 1); err != nil {
		t.Fatalf("listen: %v", err)
	}
	sa, err := syscall.Getsockname(listener)
	if err != nil {
		t.Fatalf("getsockname: %v", err)
	}
	serverPort := sa.(*syscall.SockaddrInet4).Port

	client, err := mptcpSocket()
	if err != nil {
		t.Fatalf("client socket: %v", err)
	}
	defer syscall.Close(client)
	if err := syscall.Connect(client, &syscall.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}, Port: serverPort}); err != nil {
		t.Fatalf("connect: %v", err)
	}
	csa, err := syscall.Getsockname(client)
	if err != nil {
		t.Fatalf("client getsockname: %v", err)
	}
	clientPort := csa.(*syscall.SockaddrInet4).Port

	accepted, _, err := syscall.Accept(listener)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	defer syscall.Close(accepted)

	if _, err := syscall.Write(client, []byte("phlogo-mptcp")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, 32)
	if _, err := syscall.Read(accepted, buf); err != nil {
		t.Fatalf("read: %v", err)
	}

	// Give the kernel a moment to materialize the ss entry.
	deadline := time.Now().Add(2 * time.Second)
	var out string
	for {
		raw, err := exec.Command("ss", "-M", "-n", "-t").CombinedOutput()
		if err != nil {
			t.Fatalf("ss -M: %v: %s", err, raw)
		}
		out = string(raw)
		if strings.Contains(out, ":"+strconv.Itoa(serverPort)) && strings.Contains(out, ":"+strconv.Itoa(clientPort)) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("MPTCP socket pair %d/%d not visible in ss -M:\n%s", clientPort, serverPort, out)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !strings.Contains(out, "mptcp") {
		t.Fatalf("ss -M output has no mptcp socket:\n%s", out)
	}
}
