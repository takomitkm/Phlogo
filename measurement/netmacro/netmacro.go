// Package netmacro implements real local measurement macros using stdlib net/http.
// It never imports a proxy engine; callers provide DialStream/DialPacket factories.
package netmacro

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/takomitkm/Phlogo/measurement"
)

// HTTPMacro measures connection setup, HTTP status and real response bytes.
type HTTPMacro struct{}

func (HTTPMacro) ID() string { return "http_stream" }

func (HTTPMacro) Execute(ctx context.Context, in measurement.MacroInput) (measurement.MacroOutput, error) {
	out := measurement.MacroOutput{Values: map[string]any{}, Errors: map[string]string{}}
	params := in.Params
	url, _ := params["url"].(string)
	if url == "" {
		return out, errors.New("netmacro: url is required")
	}
	client, recorder, err := httpClientFromInput(in, params)
	if err != nil {
		return out, err
	}
	repeats := intFrom(params, "repeats", 3)
	if repeats < 1 {
		repeats = 1
	}
	rtts := make([]float64, 0, repeats)
	statuses := make([]float64, 0, repeats)
	for i := 0; i < repeats; i++ {
		start := time.Now()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			out.Errors["http"] = err.Error()
			return out, nil
		}
		resp, err := client.Do(req)
		if err != nil {
			out.Errors["http"] = err.Error()
			return out, nil
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		rtts = append(rtts, float64(time.Since(start).Microseconds())/1000.0)
		statuses = append(statuses, float64(resp.StatusCode))
	}
	connTimes := recorder.snapshot()
	rttStats := stats(rtts)
	connStats := stats(connTimes)
	out.Values["rtt.avg_ms"] = rttStats.avg()
	out.Values["rtt.max_ms"] = rttStats.max()
	out.Values["rtt.total_ms"] = rttStats.total()
	out.Values["rtt.sd_ms"] = rttStats.sd()
	out.Values["connect.avg_ms"] = connStats.avg()
	out.Values["connect.max_ms"] = connStats.max()
	out.Values["connect.total_ms"] = connStats.total()
	out.Values["connect.sd_ms"] = connStats.sd()
	if len(statuses) > 0 {
		out.Values["http.status"] = statuses[len(statuses)-1]
		success := 0.0
		for _, s := range statuses {
			if s >= 200 && s < 400 {
				success++
			}
		}
		out.Values["http.success_rate"] = success / float64(len(statuses))
		out.Values["http.failure_rate"] = 1 - success/float64(len(statuses))
	}
	return out, nil
}

// SpeedMacro performs real download/upload byte transfers over HTTP.
type SpeedMacro struct{}

func (SpeedMacro) ID() string { return "http_speed" }

func (SpeedMacro) Execute(ctx context.Context, in measurement.MacroInput) (measurement.MacroOutput, error) {
	out := measurement.MacroOutput{Values: map[string]any{}, Errors: map[string]string{}}
	downloadURL, _ := in.Params["download_url"].(string)
	uploadURL, _ := in.Params["upload_url"].(string)
	client, _, err := httpClientFromInput(in, in.Params)
	if err != nil {
		return out, err
	}
	if downloadURL != "" {
		start := time.Now()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
		resp, err := client.Do(req)
		if err != nil {
			out.Errors["download"] = err.Error()
		} else {
			bytes, buckets, err := readWithBuckets(ctx, resp.Body)
			_ = resp.Body.Close()
			if err != nil {
				out.Errors["download"] = err.Error()
			} else {
				secs := time.Since(start).Seconds()
				if secs <= 0 {
					secs = 1e-9
				}
				out.Values["speed.download_avg_bps"] = float64(bytes) / secs
				out.Values["speed.download_max_bps"] = maxFloat(buckets)
				out.Values["speed.download_per_second"] = buckets
				out.Values["transfer.download_bytes"] = float64(bytes)
				out.Values["duration.download_ms"] = secs * 1000
			}
		}
	}
	if uploadURL != "" {
		payloadBytes := intFrom(in.Params, "upload_bytes", 64*1024)
		payload := strings.Repeat("p", payloadBytes)
		start := time.Now()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, uploadURL, strings.NewReader(payload))
		resp, err := client.Do(req)
		if err != nil {
			out.Errors["upload"] = err.Error()
		} else {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			secs := time.Since(start).Seconds()
			if secs <= 0 {
				secs = 1e-9
			}
			out.Values["speed.upload_avg_bps"] = float64(len(payload)) / secs
			out.Values["speed.upload_max_bps"] = float64(len(payload)) / secs
			out.Values["speed.upload_per_second"] = []float64{float64(len(payload)) / secs}
			out.Values["transfer.upload_bytes"] = float64(len(payload))
			out.Values["duration.upload_ms"] = secs * 1000
		}
	}
	if len(out.Values) == 0 && len(out.Errors) == 0 {
		return out, errors.New("netmacro: no speed endpoint configured")
	}
	return out, nil
}

// UDPMacro performs a real UDP request/response and optional STUN binding.
// It returns raw NAT observations, never a guessed NAT type.
type UDPMacro struct{}

func (UDPMacro) ID() string { return "udp_packet" }

func (UDPMacro) Execute(ctx context.Context, in measurement.MacroInput) (measurement.MacroOutput, error) {
	out := measurement.MacroOutput{Values: map[string]any{}, Errors: map[string]string{}}
	if in.DialPacket == nil {
		return out, errors.New("netmacro: packet dialer unavailable")
	}
	conn, err := in.DialPacket(ctx)
	if err != nil {
		out.Errors["udp.connect"] = err.Error()
		return out, nil
	}
	defer conn.Close()
	target, _ := in.Params["udp_target"].(string)
	if target == "" {
		return out, errors.New("netmacro: udp_target is required")
	}
	addr, err := net.ResolveUDPAddr("udp", target)
	if err != nil {
		out.Errors["udp.resolve"] = err.Error()
		return out, nil
	}
	payload := []byte("PHLOGO-UDP-PROBE")
	if mode, _ := in.Params["udp_mode"].(string); mode == "stun" {
		payload = stunBindingRequest()
	}
	start := time.Now()
	if _, err := conn.WriteTo(payload, addr); err != nil {
		out.Errors["udp.write"] = err.Error()
		return out, nil
	}
	_ = conn.SetReadDeadline(time.Now().Add(time.Duration(intFrom(in.Params, "udp_timeout_ms", 1500)) * time.Millisecond))
	buf := make([]byte, 2048)
	n, remote, err := conn.ReadFrom(buf)
	if err != nil {
		out.Values["udp.connectivity"] = false
		out.Errors["udp.read"] = err.Error()
		return out, nil
	}
	out.Values["udp.connectivity"] = true
	out.Values["udp.rtt_ms"] = float64(time.Since(start).Microseconds()) / 1000.0
	out.Values["udp.response_bytes"] = float64(n)
	if remote != nil {
		out.Values["udp.remote_addr"] = remote.String()
	}
	if ok, _ := parseSTUNBindingSuccess(buf[:n]); ok {
		out.Values["stun.binding_success"] = true
		if mapped, err := stunMappedAddress(buf[:n]); err == nil && mapped != nil {
			out.Values["stun.mapped_addr"] = mapped.String()
		}
	}
	return out, nil
}

// GeoIPMacro wraps a replaceable provider function. Failure never marks the node
// unhealthy; it is an independent measurement error.
type GeoIPMacro struct {
	Lookup func(ctx context.Context, ip string) (GeoInfo, error)
}

// GeoInfo is provider output.
type GeoInfo struct {
	IP, Country, Region, City, ISP, ASN, ASNOrg, Timezone string
	IPv6                                                  bool
}

func (g GeoIPMacro) ID() string { return "geoip" }

func (g GeoIPMacro) Execute(ctx context.Context, in measurement.MacroInput) (measurement.MacroOutput, error) {
	out := measurement.MacroOutput{Values: map[string]any{}, Errors: map[string]string{}}
	ip, _ := in.Params["ip"].(string)
	if ip == "" {
		return out, errors.New("netmacro: geoip ip is required")
	}
	if g.Lookup == nil {
		return out, errors.New("netmacro: geoip provider not configured")
	}
	info, err := g.Lookup(ctx, ip)
	if err != nil {
		out.Errors["geoip"] = err.Error()
		return out, nil
	}
	out.Values["geoip.country"] = info.Country
	out.Values["geoip.isp"] = info.ISP
	out.Values["geoip.asn"] = info.ASN
	out.Values["geoip.timezone"] = info.Timezone
	out.Values["geoip.ipv6"] = info.IPv6
	out.Values["geoip.exit_ip"] = ip
	if entry, ok := in.Params["entry_ip"].(string); ok && entry != "" {
		out.Values["geoip.entry_ip"] = entry
	}
	return out, nil
}

// IPStackMacro compares IPv4/IPv6 reachability from supplied probe results.
type IPStackMacro struct{}

func (IPStackMacro) ID() string { return "ip_stack" }

func (IPStackMacro) Execute(ctx context.Context, in measurement.MacroInput) (measurement.MacroOutput, error) {
	out := measurement.MacroOutput{Values: map[string]any{}, Errors: map[string]string{}}
	v4, v6 := false, false
	if in.DialNetwork != nil {
		if conn, err := in.DialNetwork(ctx, "tcp4"); err == nil {
			v4 = true
			_ = conn.Close()
		}
		if conn, err := in.DialNetwork(ctx, "tcp6"); err == nil {
			v6 = true
			_ = conn.Close()
		}
	} else {
		var ok4, ok6 bool
		v4, ok4 = in.Params["ipv4_ok"].(bool)
		v6, ok6 = in.Params["ipv6_ok"].(bool)
		if !ok4 || !ok6 {
			return out, errors.New("netmacro: ipv4_ok/ipv6_ok or DialNetwork required")
		}
	}
	out.Values["ipstack.ipv4"] = v4
	out.Values["ipstack.ipv6"] = v6
	out.Values["ipstack.prefer_ipv6"] = v6 && !v4
	return out, nil
}

type dialRecorder struct {
	mu    sync.Mutex
	times []float64
}

func (d *dialRecorder) record(start time.Time) {
	d.mu.Lock()
	d.times = append(d.times, float64(time.Since(start).Microseconds())/1000.0)
	d.mu.Unlock()
}

func (d *dialRecorder) snapshot() []float64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]float64(nil), d.times...)
}

func httpClientFromInput(in measurement.MacroInput, params map[string]any) (*http.Client, *dialRecorder, error) {
	if in.DialStream == nil {
		return nil, nil, errors.New("netmacro: stream dialer unavailable")
	}
	rec := &dialRecorder{}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			start := time.Now()
			conn, err := in.DialStream(ctx)
			if err == nil {
				rec.record(start)
			}
			return conn, err
		},
		TLSClientConfig:   &tls.Config{ServerName: serverName(params)},
		DisableKeepAlives: true,
	}
	client := &http.Client{Transport: transport, Timeout: time.Duration(intFrom(params, "timeout_ms", 5000)) * time.Millisecond}
	return client, rec, nil
}

func serverName(params map[string]any) string {
	if host, ok := params["tls_server_name"].(string); ok && host != "" {
		return host
	}
	if url, ok := params["url"].(string); ok {
		parts := strings.Split(strings.TrimPrefix(strings.TrimPrefix(url, "https://"), "http://"), "/")
		if len(parts) > 0 {
			return strings.Split(parts[0], ":")[0]
		}
	}
	return ""
}

func readWithBuckets(ctx context.Context, r io.Reader) (int64, []float64, error) {
	buf := make([]byte, 32*1024)
	var total int64
	buckets := []float64{}
	start := time.Now()
	for {
		n, err := r.Read(buf)
		if n > 0 {
			total += int64(n)
			idx := int(time.Since(start).Seconds())
			for len(buckets) <= idx {
				buckets = append(buckets, 0)
			}
			buckets[idx] += float64(n)
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			if ctx.Err() != nil {
				return total, buckets, ctx.Err()
			}
			return total, buckets, err
		}
	}
	return total, buckets, nil
}

func maxFloat(v []float64) float64 {
	m := 0.0
	for _, x := range v {
		if x > m {
			m = x
		}
	}
	return m
}

func intFrom(m map[string]any, key string, def int) int {
	if v, ok := m[key].(int); ok {
		return v
	}
	if v, ok := m[key].(float64); ok {
		return int(v)
	}
	return def
}

type sampleStats struct{ values []float64 }

func stats(values []float64) sampleStats {
	cp := append([]float64(nil), values...)
	sort.Float64s(cp)
	return sampleStats{cp}
}
func (s sampleStats) avg() float64 {
	if len(s.values) == 0 {
		return 0
	}
	var total float64
	for _, v := range s.values {
		total += v
	}
	return total / float64(len(s.values))
}
func (s sampleStats) max() float64 {
	if len(s.values) == 0 {
		return 0
	}
	return s.values[len(s.values)-1]
}
func (s sampleStats) total() float64 {
	var total float64
	for _, v := range s.values {
		total += v
	}
	return total
}
func (s sampleStats) sd() float64 {
	if len(s.values) < 2 {
		return 0
	}
	avg := s.avg()
	var sum float64
	for _, v := range s.values {
		sum += (v - avg) * (v - avg)
	}
	return math.Sqrt(sum / float64(len(s.values)-1))
}

// Compile-time interface checks.
var (
	_ measurement.MacroExecutor = HTTPMacro{}
	_ measurement.MacroExecutor = SpeedMacro{}
	_ measurement.MacroExecutor = UDPMacro{}
	_ measurement.MacroExecutor = GeoIPMacro{}
	_ measurement.MacroExecutor = IPStackMacro{}
)

func stunBindingRequest() []byte {
	return []byte{0x00, 0x01, 0x00, 0x00, 0x21, 0x12, 0xa4, 0x42, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c}
}

func parseSTUNBindingSuccess(b []byte) (bool, error) {
	if len(b) < 20 || b[0] != 0x01 || b[1] != 0x01 {
		return false, errors.New("not a STUN binding success response")
	}
	return true, nil
}

func stunMappedAddress(b []byte) (net.Addr, error) {
	length := int(b[2])<<8 | int(b[3])
	for pos := 20; pos+4 <= 20+length && pos+4 <= len(b); {
		attrType := int(b[pos])<<8 | int(b[pos+1])
		attrLen := int(b[pos+2])<<8 | int(b[pos+3])
		if pos+4+attrLen > len(b) {
			break
		}
		if attrType == 0x0020 && attrLen >= 8 {
			body := b[pos+4 : pos+4+attrLen]
			port := (int(body[2])<<8 | int(body[3])) ^ 0x2112
			ip := net.IP(append([]byte(nil), body[4:8]...))
			for i := range ip {
				ip[i] ^= []byte{0x21, 0x12, 0xa4, 0x42}[i]
			}
			return &net.UDPAddr{IP: ip, Port: port}, nil
		}
		if attrType == 0x0001 && attrLen >= 8 {
			body := b[pos+4 : pos+4+attrLen]
			port := int(body[2])<<8 | int(body[3])
			return &net.UDPAddr{IP: net.IP(append([]byte(nil), body[4:8]...)), Port: port}, nil
		}
		pos += 4 + attrLen
		if rem := attrLen % 4; rem != 0 {
			pos += 4 - rem
		}
	}
	return nil, errors.New("no mapped address attribute")
}

var _ = fmt.Sprintf
