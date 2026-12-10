package measurement_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/measurement/defaults"
	"github.com/takomitkm/PhlogoGnosis/measurement/netmacro"
	"github.com/takomitkm/PhlogoGnosis/measurement/scriptmacro"
)

type countingMacro struct{ calls atomic.Int32 }

func (c *countingMacro) ID() string { return "counter" }
func (c *countingMacro) Execute(context.Context, measurement.MacroInput) (measurement.MacroOutput, error) {
	c.calls.Add(1)
	return measurement.MacroOutput{Values: map[string]any{"counter": 1.0}}, nil
}

func TestExecutorSharesMacroExecution(t *testing.T) {
	r := measurement.NewRegistry()
	m := &countingMacro{}
	if err := r.RegisterMacro(m); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"M1", "M2"} {
		if err := r.RegisterMatrix(measurement.Matrix{ID: id, Version: "1", Kind: measurement.ValueKindFloat, MacroID: "counter", OutputKey: "counter"}); err != nil {
			t.Fatal(err)
		}
	}
	exec := measurement.NewExecutor(r)
	out, err := exec.Run(context.Background(), measurement.Request{NodeID: "n1", Matrices: []string{"M1", "M2"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Results) != 2 || m.calls.Load() != 1 {
		t.Fatalf("results=%d calls=%d", len(out.Results), m.calls.Load())
	}
}

func directDialer(addr string) func(context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "tcp", addr)
	}
}

func TestHTTPMacroMeasuresRealRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
	defer srv.Close()
	out, err := netmacro.HTTPMacro{}.Execute(context.Background(), measurement.MacroInput{
		Params: map[string]any{"url": srv.URL, "repeats": 2}, DialStream: directDialer(strings.TrimPrefix(srv.URL, "http://")),
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Values["http.status"] != 200.0 || out.Values["rtt.avg_ms"] == nil {
		t.Fatalf("values = %#v errors=%#v", out.Values, out.Errors)
	}
}

func TestSpeedMacroDownloadsAndUploadsBytes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			_, _ = w.Write([]byte("ok"))
			return
		}
		_, _ = w.Write([]byte(strings.Repeat("x", 128*1024)))
	}))
	defer srv.Close()
	out, err := netmacro.SpeedMacro{}.Execute(context.Background(), measurement.MacroInput{
		Params:     map[string]any{"download_url": srv.URL, "upload_url": srv.URL, "upload_bytes": 4096},
		DialStream: directDialer(strings.TrimPrefix(srv.URL, "http://")),
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Values["transfer.download_bytes"].(float64) < 128*1024 || out.Values["transfer.upload_bytes"].(float64) != 4096 {
		t.Fatalf("values = %#v errors=%#v", out.Values, out.Errors)
	}
}

func TestUDPMacroAndSTUN(t *testing.T) {
	echo, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		buf := make([]byte, 64)
		n, addr, err := echo.ReadFrom(buf)
		if err == nil {
			_, _ = echo.WriteTo(buf[:n], addr)
		}
	}()
	out, err := netmacro.UDPMacro{}.Execute(context.Background(), measurement.MacroInput{
		Params: map[string]any{"udp_target": echo.LocalAddr().String()},
		DialPacket: func(context.Context) (net.PacketConn, error) {
			return net.ListenPacket("udp", "127.0.0.1:0")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Values["udp.connectivity"] != true || out.Values["udp.rtt_ms"].(float64) < 0 {
		t.Fatalf("values = %#v errors=%#v", out.Values, out.Errors)
	}
}

func TestUDPBurstMacroRecordsLossSequence(t *testing.T) {
	echo, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		buf := make([]byte, 64)
		for {
			n, addr, err := echo.ReadFrom(buf)
			if err != nil {
				return
			}
			_, _ = echo.WriteTo(buf[:n], addr)
		}
	}()
	out, err := netmacro.UDPBurstMacro{}.Execute(context.Background(), measurement.MacroInput{
		Params: map[string]any{"udp_target": echo.LocalAddr().String(), "udp_repeats": 5},
		DialPacket: func(context.Context) (net.PacketConn, error) {
			return net.ListenPacket("udp", "127.0.0.1:0")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	loss, ok := out.Values["udp.loss_sequence"].([]bool)
	if !ok || len(loss) != 5 {
		t.Fatalf("loss sequence = %#v", out.Values["udp.loss_sequence"])
	}
	for i, l := range loss {
		if l {
			t.Fatalf("probe %d lost on a local echo server", i)
		}
	}
	if out.Values["udp.rtt.p50_ms"] == nil || out.Values["udp.loss_rate"].(float64) != 0 {
		t.Fatalf("values = %#v", out.Values)
	}
}

func TestGeoIPMacroAndIPStack(t *testing.T) {
	geo := netmacro.GeoIPMacro{Lookup: func(context.Context, string) (netmacro.GeoInfo, error) {
		return netmacro.GeoInfo{Country: "JP", ISP: "Example", ASN: "AS1", Timezone: "Asia/Tokyo"}, nil
	}}
	out, err := geo.Execute(context.Background(), measurement.MacroInput{Params: map[string]any{"ip": "1.2.3.4"}})
	if err != nil || out.Values["geoip.country"] != "JP" {
		t.Fatalf("geo values=%#v err=%v", out.Values, err)
	}
	stack, err := netmacro.IPStackMacro{}.Execute(context.Background(), measurement.MacroInput{Params: map[string]any{"ipv4_ok": true, "ipv6_ok": false}})
	if err != nil || stack.Values["ipstack.prefer_ipv6"] != false {
		t.Fatalf("stack values=%#v err=%v", stack.Values, err)
	}
}

func TestScriptMacroIsRestrictedArithmetic(t *testing.T) {
	out, err := scriptmacro.Runner{}.Execute(context.Background(), measurement.MacroInput{
		Params: map[string]any{"program": "a := 1 + 2\nb := a * 3", "inputs": map[string]float64{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Values["b"] != 9.0 {
		t.Fatalf("values = %#v errors=%#v", out.Values, out.Errors)
	}
	bad, _ := scriptmacro.Runner{}.Execute(context.Background(), measurement.MacroInput{Params: map[string]any{"program": "a := exec('rm')"}})
	if bad.Errors["script"] == "" {
		t.Fatalf("unsupported expression must be rejected: %#v", bad)
	}
}

func TestDefaultRegistryContainsCoreMatrices(t *testing.T) {
	r, err := defaults.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Matrices()) < 25 {
		t.Fatalf("matrices = %d", len(r.Matrices()))
	}
}
