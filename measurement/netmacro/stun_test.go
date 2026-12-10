package netmacro

import (
	"context"
	"encoding/binary"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/measurement"
)

// testSTUNServer replies to binding requests. changeIP/changePort requests are
// answered from an alternate socket, which lets the macro classify filtering.
type testSTUNServer struct {
	primary  *net.UDPConn
	altPort  *net.UDPConn
	altIP    *net.UDPConn
	offset   func(socketName string) int
	closeAll func()
}

func newTestSTUNServer(t *testing.T, offset func(string) int) *testSTUNServer {
	t.Helper()
	primary, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	altPort, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: 0})
	if err != nil {
		primary.Close()
		t.Fatal(err)
	}
	altIP, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.2"), Port: primary.LocalAddr().(*net.UDPAddr).Port})
	if err != nil {
		primary.Close()
		altPort.Close()
		t.Fatal(err)
	}
	s := &testSTUNServer{primary: primary, altPort: altPort, altIP: altIP, offset: offset}
	s.closeAll = func() {
		_ = primary.Close()
		_ = altPort.Close()
		_ = altIP.Close()
	}
	go s.serve("primary", primary, primary, altPort, altIP)
	go s.serve("altPort", altPort, primary, altPort, altIP)
	go s.serve("altIP", altIP, primary, altPort, altIP)
	return s
}

func (s *testSTUNServer) serve(name string, listen, primary, altPort, altIP *net.UDPConn) {
	buf := make([]byte, 2048)
	for {
		n, client, err := listen.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if n < stunHeaderLen {
			continue
		}
		txid := make([]byte, 12)
		copy(txid, buf[8:20])
		flags := byte(0)
		length := int(binary.BigEndian.Uint16(buf[2:4]))
		for pos := stunHeaderLen; pos+8 <= stunHeaderLen+length && pos+8 <= n; {
			attrType := binary.BigEndian.Uint16(buf[pos : pos+2])
			attrLen := int(binary.BigEndian.Uint16(buf[pos+2 : pos+4]))
			if attrType == stunAttrChangeReq && attrLen >= 4 {
				flags = buf[pos+7]
			}
			pos += 4 + attrLen
			if rem := attrLen % 4; rem != 0 {
				pos += 4 - rem
			}
		}
		respondFrom := listen
		if flags&stunChangeIP != 0 {
			respondFrom = altIP
		} else if flags&stunChangePort != 0 {
			respondFrom = altPort
		}
		mappedPort := client.Port
		if s.offset != nil {
			mappedPort += s.offset(name)
		}
		response := buildTestSTUNResponse(txid, client.IP, mappedPort)
		_, _ = respondFrom.WriteToUDP(response, client)
	}
}

func buildTestSTUNResponse(txid []byte, ip net.IP, port int) []byte {
	msg := make([]byte, stunHeaderLen+12)
	binary.BigEndian.PutUint16(msg[0:2], stunTypeBindingSuccess)
	binary.BigEndian.PutUint16(msg[2:4], uint16(len(msg)-stunHeaderLen))
	binary.BigEndian.PutUint32(msg[4:8], stunMagicCookie)
	copy(msg[8:20], txid)
	binary.BigEndian.PutUint16(msg[20:22], stunAttrXORMapped)
	if v4 := ip.To4(); v4 != nil {
		binary.BigEndian.PutUint16(msg[22:24], 8)
		msg[25] = 0x01
		binary.BigEndian.PutUint16(msg[26:28], uint16(port^0x2112))
		magic := []byte{0x21, 0x12, 0xA4, 0x42}
		for i := 0; i < 4; i++ {
			msg[28+i] = v4[i] ^ magic[i]
		}
		return msg
	}
	// IPv6 XOR-MAPPED-ADDRESS: 20-byte value, family 0x02, address XORed with
	// the magic cookie followed by the transaction id (RFC 8489 §14.2).
	msg = make([]byte, stunHeaderLen+24)
	binary.BigEndian.PutUint16(msg[0:2], stunTypeBindingSuccess)
	binary.BigEndian.PutUint16(msg[2:4], uint16(len(msg)-stunHeaderLen))
	binary.BigEndian.PutUint32(msg[4:8], stunMagicCookie)
	copy(msg[8:20], txid)
	binary.BigEndian.PutUint16(msg[20:22], stunAttrXORMapped)
	binary.BigEndian.PutUint16(msg[22:24], 20)
	msg[25] = 0x02
	binary.BigEndian.PutUint16(msg[26:28], uint16(port^0x2112))
	magic := make([]byte, 16)
	binary.BigEndian.PutUint32(magic[0:4], stunMagicCookie)
	copy(magic[4:16], txid)
	ip16 := ip.To16()
	for i := 0; i < 16; i++ {
		msg[28+i] = ip16[i] ^ magic[i]
	}
	return msg
}

func runSTUNMacro(t *testing.T, primary, alt string, timeout int) measurement.MacroOutput {
	t.Helper()
	return runSTUNMacroNetwork(t, "udp4", "127.0.0.1:0", primary, alt, timeout)
}

func runSTUNMacroNetwork(t *testing.T, network, local, primary, alt string, timeout int) measurement.MacroOutput {
	t.Helper()
	out, err := UDPMacro{}.Execute(context.Background(), measurement.MacroInput{
		Params: map[string]any{
			"udp_mode": "stun_nat", "stun_primary": primary, "stun_alt": alt,
			"stun_timeout_ms": timeout,
		},
		DialPacket: func(context.Context) (net.PacketConn, error) {
			return net.ListenPacket(network, local)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// newTestSTUNServerV6 binds the primary and alternate endpoints on IPv6
// loopback. Alternate-IP change requests are answered from the alternate port,
// which is sufficient for the IPv6 NAT-class tests.
func newTestSTUNServerV6(t *testing.T, offset func(string) int) *testSTUNServer {
	t.Helper()
	primary, err := net.ListenUDP("udp6", &net.UDPAddr{IP: net.ParseIP("::1"), Port: 0})
	if err != nil {
		t.Skipf("IPv6 loopback unavailable: %v", err)
	}
	altPort, err := net.ListenUDP("udp6", &net.UDPAddr{IP: net.ParseIP("::1"), Port: 0})
	if err != nil {
		primary.Close()
		t.Skipf("IPv6 alternate loopback unavailable: %v", err)
	}
	s := &testSTUNServer{primary: primary, altPort: altPort, altIP: altPort, offset: offset}
	s.closeAll = func() {
		_ = primary.Close()
		_ = altPort.Close()
	}
	go s.serve("primary", primary, primary, altPort, altPort)
	go s.serve("altPort", altPort, primary, altPort, altPort)
	return s
}

func TestDecodeSTUNAddressIPv6(t *testing.T) {
	txid := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	want := net.ParseIP("2001:db8::1")
	port := 4242
	body := make([]byte, 20)
	body[1] = 0x02
	binary.BigEndian.PutUint16(body[2:4], uint16(port^0x2112))
	magic := make([]byte, 16)
	binary.BigEndian.PutUint32(magic[0:4], stunMagicCookie)
	copy(magic[4:16], txid)
	ip16 := want.To16()
	for i := 0; i < 16; i++ {
		body[4+i] = ip16[i] ^ magic[i]
	}
	addr, err := decodeSTUNAddress(body, true, txid)
	if err != nil {
		t.Fatal(err)
	}
	udp, ok := addr.(*net.UDPAddr)
	if !ok || !udp.IP.Equal(want) || udp.Port != port {
		t.Fatalf("decoded = %#v, want %s:%d", addr, want, port)
	}
}

func TestSTUNIPv6NoNAT(t *testing.T) {
	srv := newTestSTUNServerV6(t, nil)
	defer srv.closeAll()
	out := runSTUNMacroNetwork(t, "udp6", "[::1]:0", srv.primary.LocalAddr().String(), srv.altPort.LocalAddr().String(), 500)
	if out.Values["stun.binding_success"] != true {
		t.Fatalf("binding failed: %#v", out)
	}
	if out.Values["stun.ip_family"] != string(NATFamilyIPv6) {
		t.Fatalf("family = %v", out.Values["stun.ip_family"])
	}
	if out.Values["stun.ipv6_nat_class"] != string(IPv6NoNAT) {
		t.Fatalf("ipv6 nat class = %v (values %#v)", out.Values["stun.ipv6_nat_class"], out.Values)
	}
}

func TestSTUNIPv6NAT66(t *testing.T) {
	srv := newTestSTUNServerV6(t, func(string) int { return 1 })
	defer srv.closeAll()
	out := runSTUNMacroNetwork(t, "udp6", "[::1]:0", srv.primary.LocalAddr().String(), srv.altPort.LocalAddr().String(), 500)
	if out.Values["stun.ipv6_nat_class"] != string(IPv6NAT66) {
		t.Fatalf("ipv6 nat class = %v (values %#v)", out.Values["stun.ipv6_nat_class"], out.Values)
	}
}

func TestSTUNIPv6UnknownWithoutAlternateEndpoint(t *testing.T) {
	srv := newTestSTUNServerV6(t, nil)
	defer srv.closeAll()
	out := runSTUNMacroNetwork(t, "udp6", "[::1]:0", srv.primary.LocalAddr().String(), "", 300)
	if out.Values["stun.binding_success"] != true {
		t.Fatalf("binding failed: %#v", out)
	}
	if out.Values["stun.nat_type"] != string(NATUnknown) {
		t.Fatalf("nat type must be unknown, got %v", out.Values["stun.nat_type"])
	}
	if out.Values["stun.ipv6_nat_class"] != string(IPv6NATClassUnknown) {
		t.Fatalf("ipv6 nat class must be unknown without alternate, got %v", out.Values["stun.ipv6_nat_class"])
	}
}

func TestSTUNIPv4FamilyReported(t *testing.T) {
	srv := newTestSTUNServer(t, nil)
	defer srv.closeAll()
	out := runSTUNMacro(t, srv.primary.LocalAddr().String(), srv.altPort.LocalAddr().String(), 500)
	if out.Values["stun.ip_family"] != string(NATFamilyIPv4) {
		t.Fatalf("family = %v", out.Values["stun.ip_family"])
	}
	if _, ok := out.Values["stun.ipv6_nat_class"]; ok {
		t.Fatalf("ipv4 probes must not report an ipv6 nat class: %#v", out.Values)
	}
}

func TestSTUNClassifiesFullCone(t *testing.T) {
	srv := newTestSTUNServer(t, nil)
	defer srv.closeAll()
	out := runSTUNMacro(t, srv.primary.LocalAddr().String(), srv.altPort.LocalAddr().String(), 500)
	if out.Values["stun.binding_success"] != true {
		t.Fatalf("binding failed: %#v", out)
	}
	if out.Values["stun.mapping_behavior"] != string(MappingEndpointIndependent) {
		t.Fatalf("mapping = %v", out.Values["stun.mapping_behavior"])
	}
	if out.Values["stun.filtering_behavior"] != string(FilteringEndpointIndependent) {
		t.Fatalf("filtering = %v", out.Values["stun.filtering_behavior"])
	}
	if out.Values["stun.nat_type"] != string(NATFullCone) {
		t.Fatalf("nat type = %v", out.Values["stun.nat_type"])
	}
}

func TestSTUNClassifiesSymmetricOnPortDependentMapping(t *testing.T) {
	srv := newTestSTUNServer(t, func(name string) int {
		if name == "altPort" {
			return 1
		}
		return 0
	})
	defer srv.closeAll()
	out := runSTUNMacro(t, srv.primary.LocalAddr().String(), srv.altPort.LocalAddr().String(), 500)
	if out.Values["stun.mapping_behavior"] != string(MappingAddressDependent) {
		t.Fatalf("mapping = %v", out.Values["stun.mapping_behavior"])
	}
	if out.Values["stun.nat_type"] != string(NATSymmetric) {
		t.Fatalf("nat type = %v", out.Values["stun.nat_type"])
	}
}

func TestSTUNUnknownWithoutAlternateEndpoint(t *testing.T) {
	srv := newTestSTUNServer(t, nil)
	defer srv.closeAll()
	out := runSTUNMacro(t, srv.primary.LocalAddr().String(), "", 300)
	if out.Values["stun.binding_success"] != true {
		t.Fatalf("binding failed: %#v", out)
	}
	if out.Values["stun.nat_type"] != string(NATUnknown) {
		t.Fatalf("nat type must be unknown, got %v", out.Values["stun.nat_type"])
	}
	reason, _ := out.Values["stun.nat_unknown_reason"].(string)
	if reason == "" {
		t.Fatal("unknown NAT type must carry a reason")
	}
}

func TestSTUNUnreachableReportsFailure(t *testing.T) {
	out := runSTUNMacro(t, "127.0.0.1:1", "", 100)
	if out.Values["stun.binding_success"] == true {
		t.Fatalf("unreachable STUN must not report success: %#v", out)
	}
	if out.Errors["stun"] == "" {
		t.Fatalf("expected stun error, got %#v", out)
	}
}

func TestSTUNRequiresUnconnectedSocket(t *testing.T) {
	out, err := UDPMacro{}.Execute(context.Background(), measurement.MacroInput{
		Params: map[string]any{"udp_mode": "stun_nat", "stun_primary": "127.0.0.1:3478", "stun_alt": "127.0.0.1:3479"},
		DialPacketAddr: func(context.Context, string, string) (net.PacketConn, error) {
			return net.ListenPacket("udp", "127.0.0.1:0")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Errors["stun"] == "" {
		t.Fatalf("connected-only path must explain why NAT classification is unavailable: %#v", out)
	}
}

func TestHTTPMacroDoesNotFollowRedirects(t *testing.T) {
	mux := newRedirectTarget(t)
	out, err := HTTPMacro{}.Execute(context.Background(), measurement.MacroInput{
		Params:     map[string]any{"url": mux.URL, "repeats": 1},
		DialStream: directDialer(mux.URL),
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Values["http.status"] != 302.0 {
		t.Fatalf("redirect must not be followed, status = %v", out.Values["http.status"])
	}
}

func TestSpeedMacroByteCap(t *testing.T) {
	srv := bigServer(t, 512*1024)
	out, err := SpeedMacro{}.Execute(context.Background(), measurement.MacroInput{
		Params:     map[string]any{"download_url": srv.URL, "max_bytes": 64 * 1024, "max_duration_ms": 2000},
		DialStream: directDialer(srv.URL),
	})
	if err != nil {
		t.Fatal(err)
	}
	bytes, _ := out.Values["transfer.download_bytes"].(float64)
	if bytes <= 0 || bytes > 64*1024 {
		t.Fatalf("download bytes = %v", bytes)
	}
	if out.Values["transfer.download_truncated"] != true {
		t.Fatalf("truncation must be reported: %#v", out.Values)
	}
}

func directDialer(rawURL string) func(context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "tcp", strings.TrimPrefix(rawURL, "http://"))
	}
}

func bigServer(t *testing.T, size int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", size)))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newRedirectTarget(t *testing.T) *httptest.Server {
	t.Helper()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("target"))
	}))
	t.Cleanup(target.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return srv
}
