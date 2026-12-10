// Package netmacro implements real local measurement macros using stdlib net/http.
// It never imports a proxy engine; callers provide DialStream/DialPacket factories
// that route traffic through the intended path.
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
	"net/http/httptrace"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/takomitkm/PhlogoGnosis/measurement"
)

// HTTPMacro measures connection setup, HTTP status, TTFB and real response bytes.
// Partial failures are reported as a loss rate; a failed probe is never replaced
// by a fabricated latency.
type HTTPMacro struct{}

func (HTTPMacro) ID() string { return "http_stream" }

func (HTTPMacro) Execute(ctx context.Context, in measurement.MacroInput) (measurement.MacroOutput, error) {
	out := measurement.MacroOutput{Values: map[string]any{}, Errors: map[string]string{}}
	params := in.Params
	url, _ := params["url"].(string)
	if url == "" {
		return out, errors.New("netmacro: url is required")
	}
	if in.Guard != nil {
		if err := in.Guard.CheckURL(ctx, url); err != nil {
			out.Errors["http"] = err.Error()
			return out, nil
		}
	}
	client, recorder, err := httpClientFromInput(in, params)
	if err != nil {
		return out, err
	}
	repeats := intFrom(params, "repeats", 3)
	if repeats < 1 {
		repeats = 1
	}
	maxRepeats := intFrom(params, "max_repeats", 10)
	if maxRepeats > 0 && repeats > maxRepeats {
		repeats = maxRepeats
	}
	rtts := make([]float64, 0, repeats)
	connTimes := make([]float64, 0, repeats)
	ttfb := make([]float64, 0, repeats)
	tlsHandshakes := make([]float64, 0, repeats)
	dnsLookups := make([]float64, 0, repeats)
	statuses := make([]float64, 0, repeats)
	lossSeq := make([]bool, 0, repeats)
	failures := 0
	lastErr := ""
	for i := 0; i < repeats; i++ {
		if ctx.Err() != nil {
			break
		}
		start := time.Now()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			out.Errors["http"] = err.Error()
			return out, nil
		}
		var ttfbAt time.Time
		var tlsDone time.Time
		var dnsStart time.Time
		trace := &httptrace.ClientTrace{
			GotFirstResponseByte: func() { ttfbAt = time.Now() },
			TLSHandshakeDone:     func(tls.ConnectionState, error) { tlsDone = time.Now() },
			DNSStart:             func(httptrace.DNSStartInfo) { dnsStart = time.Now() },
			DNSDone: func(httptrace.DNSDoneInfo) {
				if !dnsStart.IsZero() {
					dnsLookups = append(dnsLookups, msSince(dnsStart, time.Now()))
					dnsStart = time.Time{}
				}
			},
		}
		resp, err := client.Do(req.WithContext(httptrace.WithClientTrace(ctx, trace)))
		if err != nil {
			failures++
			lossSeq = append(lossSeq, true)
			lastErr = err.Error()
			continue
		}
		_, copyErr := io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
		if copyErr != nil {
			failures++
			lossSeq = append(lossSeq, true)
			lastErr = copyErr.Error()
			continue
		}
		lossSeq = append(lossSeq, false)
		end := time.Now()
		rtts = append(rtts, msSince(start, end))
		statuses = append(statuses, float64(resp.StatusCode))
		if !ttfbAt.IsZero() {
			ttfb = append(ttfb, msSince(start, ttfbAt))
		}
		if !tlsDone.IsZero() {
			tlsHandshakes = append(tlsHandshakes, msSince(start, tlsDone))
		}
	}
	// Dial times are recorded per connection attempt; keep only the attempts that
	// belong to successful probes when the counts line up, otherwise all of them.
	allConn := recorder.snapshot()
	if len(allConn) >= len(rtts) {
		connTimes = append(connTimes, allConn[len(allConn)-len(rtts):]...)
	} else {
		connTimes = append(connTimes, allConn...)
	}
	if len(rtts) == 0 {
		if lastErr == "" {
			if err := ctx.Err(); err != nil {
				lastErr = err.Error()
			} else {
				lastErr = "no probe completed"
			}
		}
		return out, fmt.Errorf("netmacro: all %d probes failed: %s", repeats, lastErr)
	}
	rttStats := stats(rtts)
	out.Values["rtt.avg_ms"] = rttStats.avg()
	out.Values["rtt.max_ms"] = rttStats.max()
	out.Values["rtt.total_ms"] = rttStats.total()
	out.Values["rtt.sd_ms"] = rttStats.sd()
	out.Values["rtt.p50_ms"] = rttStats.percentile(0.50)
	out.Values["rtt.p95_ms"] = rttStats.percentile(0.95)
	out.Values["rtt.jitter_ms"] = jitter(rtts)
	out.Values["rtt.samples_ms"] = append([]float64(nil), rtts...)
	if len(connTimes) > 0 {
		connStats := stats(connTimes)
		out.Values["connect.avg_ms"] = connStats.avg()
		out.Values["connect.max_ms"] = connStats.max()
		out.Values["connect.total_ms"] = connStats.total()
		out.Values["connect.sd_ms"] = connStats.sd()
		out.Values["connect.p50_ms"] = connStats.percentile(0.50)
		out.Values["connect.p95_ms"] = connStats.percentile(0.95)
		out.Values["connect.samples_ms"] = append([]float64(nil), connTimes...)
	}
	if len(ttfb) > 0 {
		ttfbStats := stats(ttfb)
		out.Values["ttfb.avg_ms"] = ttfbStats.avg()
		out.Values["ttfb.p95_ms"] = ttfbStats.percentile(0.95)
		out.Values["ttfb.samples_ms"] = append([]float64(nil), ttfb...)
	}
	if len(tlsHandshakes) > 0 {
		tlsStats := stats(tlsHandshakes)
		out.Values["tls.handshake_avg_ms"] = tlsStats.avg()
	}
	if len(dnsLookups) > 0 {
		dnsStats := stats(dnsLookups)
		out.Values["dns.lookup_avg_ms"] = dnsStats.avg()
		out.Values["dns.lookup_p95_ms"] = dnsStats.percentile(0.95)
	}
	out.Values["http.status"] = statuses[len(statuses)-1]
	success := 0.0
	for _, s := range statuses {
		if s >= 200 && s < 400 {
			success++
		}
	}
	out.Values["http.success_rate"] = success / float64(repeats)
	out.Values["http.failure_rate"] = float64(repeats-len(rtts)) / float64(repeats)
	out.Values["http.loss_rate"] = float64(repeats-len(rtts)) / float64(repeats)
	out.Values["http.loss_sequence"] = append([]bool(nil), lossSeq...)
	if failures > 0 {
		out.Errors["http"] = fmt.Sprintf("%d/%d probes failed: %s", failures, repeats, lastErr)
	}
	return out, nil
}

// SpeedMacro performs real download/upload byte transfers over HTTP with hard
// byte and duration limits. Reaching the byte cap truncates the transfer and is
// reported, never hidden.
type SpeedMacro struct{}

func (SpeedMacro) ID() string { return "http_speed" }

func (SpeedMacro) Execute(ctx context.Context, in measurement.MacroInput) (measurement.MacroOutput, error) {
	out := measurement.MacroOutput{Values: map[string]any{}, Errors: map[string]string{}}
	downloadURL, _ := in.Params["download_url"].(string)
	uploadURL, _ := in.Params["upload_url"].(string)
	if in.Guard != nil {
		for _, u := range []string{downloadURL, uploadURL} {
			if u == "" {
				continue
			}
			if err := in.Guard.CheckURL(ctx, u); err != nil {
				out.Errors["speed"] = err.Error()
				return out, nil
			}
		}
	}
	client, _, err := httpClientFromInput(in, in.Params)
	if err != nil {
		return out, err
	}
	maxBytes := int64From(in.Params, "max_bytes", 256*1024)
	if maxBytes < 1 {
		maxBytes = 256 * 1024
	}
	maxDuration := time.Duration(intFrom(in.Params, "max_duration_ms", 4000)) * time.Millisecond
	if maxDuration <= 0 {
		maxDuration = 4 * time.Second
	}
	if downloadURL != "" {
		runCtx, cancel := context.WithTimeout(ctx, maxDuration)
		start := time.Now()
		req, _ := http.NewRequestWithContext(runCtx, http.MethodGet, downloadURL, nil)
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			out.Errors["download"] = err.Error()
		} else {
			if in.Budget != nil {
				if err := in.Budget.Acquire(in.PathID, maxBytes); err != nil {
					_ = resp.Body.Close()
					cancel()
					out.Errors["download"] = err.Error()
					return out, nil
				}
			}
			bytesRead, buckets, truncated, readErr := readWithBuckets(resp.Body, maxBytes)
			_ = resp.Body.Close()
			cancel()
			if in.Budget != nil {
				if unused := maxBytes - bytesRead; unused > 0 {
					in.Budget.Release(in.PathID, unused)
				}
			}
			if readErr != nil {
				out.Errors["download"] = readErr.Error()
			} else {
				secs := time.Since(start).Seconds()
				if secs <= 0 {
					secs = 1e-9
				}
				out.Values["speed.download_avg_bps"] = float64(bytesRead) / secs
				out.Values["speed.download_max_bps"] = maxFloat(buckets)
				out.Values["speed.download_per_second"] = buckets
				out.Values["transfer.download_bytes"] = float64(bytesRead)
				out.Values["duration.download_ms"] = secs * 1000
				out.Values["transfer.download_truncated"] = truncated
				out.Values["transfer.download_byte_limit"] = float64(maxBytes)
			}
		}
	}
	if uploadURL != "" && ctx.Err() == nil {
		payloadBytes := int64From(in.Params, "upload_bytes", 64*1024)
		if payloadBytes > maxBytes {
			payloadBytes = maxBytes
		}
		if payloadBytes < 1 {
			payloadBytes = 1
		}
		if in.Budget != nil {
			if err := in.Budget.Acquire(in.PathID, payloadBytes); err != nil {
				out.Errors["upload"] = err.Error()
				return out, nil
			}
		}
		payload := strings.Repeat("p", int(payloadBytes))
		runCtx, cancel := context.WithTimeout(ctx, maxDuration)
		start := time.Now()
		req, _ := http.NewRequestWithContext(runCtx, http.MethodPost, uploadURL, strings.NewReader(payload))
		resp, err := client.Do(req)
		if err != nil {
			cancel()
			if in.Budget != nil {
				in.Budget.Release(in.PathID, payloadBytes)
			}
			out.Errors["upload"] = err.Error()
		} else {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			cancel()
			secs := time.Since(start).Seconds()
			if secs <= 0 {
				secs = 1e-9
			}
			out.Values["speed.upload_avg_bps"] = float64(payloadBytes) / secs
			out.Values["speed.upload_max_bps"] = float64(payloadBytes) / secs
			out.Values["speed.upload_per_second"] = []float64{float64(payloadBytes) / secs}
			out.Values["transfer.upload_bytes"] = float64(payloadBytes)
			out.Values["duration.upload_ms"] = secs * 1000
		}
	}
	if len(out.Values) == 0 && len(out.Errors) == 0 {
		return out, errors.New("netmacro: no speed endpoint configured")
	}
	return out, nil
}

// UDPMacro performs a real UDP request/response and optional STUN binding. It
// returns raw NAT observations and only reports a NAT type when the measurements
// are sufficient to determine it.
type UDPMacro struct{}

func (UDPMacro) ID() string { return "udp_packet" }

func (UDPMacro) Execute(ctx context.Context, in measurement.MacroInput) (measurement.MacroOutput, error) {
	out := measurement.MacroOutput{Values: map[string]any{}, Errors: map[string]string{}}
	target, _ := in.Params["udp_target"].(string)
	primary, _ := in.Params["stun_primary"].(string)
	alt, _ := in.Params["stun_alt"].(string)
	mode, _ := in.Params["udp_mode"].(string)
	if mode == "stun_nat" && primary != "" {
		return udpSTUNNAT(ctx, in, primary, alt, out)
	}
	if target == "" && primary != "" {
		target = primary
		mode = "stun"
	}
	if target == "" {
		return out, errors.New("netmacro: udp_target is required")
	}
	if in.Guard != nil {
		host, _, err := net.SplitHostPort(target)
		if err == nil {
			if _, err := in.Guard.Resolve(ctx, host); err != nil {
				out.Errors["udp.guard"] = err.Error()
				return out, nil
			}
		}
	}
	conn, connected, err := packetConnFor(ctx, in, target)
	if err != nil {
		out.Errors["udp.connect"] = err.Error()
		return out, nil
	}
	defer conn.Close()
	addr, err := net.ResolveUDPAddr("udp", target)
	if err != nil {
		out.Errors["udp.resolve"] = err.Error()
		return out, nil
	}
	payload := []byte("PHLOGOGNOSIS-UDP-PROBE")
	if mode == "stun" {
		payload = stunBindingRequest(randomTxID())
	}
	start := time.Now()
	timeout := time.Duration(intFrom(in.Params, "udp_timeout_ms", 1500)) * time.Millisecond
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}
	_ = conn.SetReadDeadline(time.Now().Add(timeout))
	buf := make([]byte, 2048)
	var n int
	var remote net.Addr
	if connected {
		rw, ok := conn.(net.Conn)
		if !ok {
			out.Errors["udp.connect"] = "netmacro: connected packet dialer does not implement net.Conn"
			return out, nil
		}
		if _, err = rw.Write(payload); err != nil {
			out.Errors["udp.write"] = err.Error()
			return out, nil
		}
		n, err = rw.Read(buf)
	} else {
		if _, err = conn.WriteTo(payload, addr); err != nil {
			out.Errors["udp.write"] = err.Error()
			return out, nil
		}
		n, remote, err = conn.ReadFrom(buf)
	}
	if err != nil {
		out.Values["udp.connectivity"] = false
		out.Errors["udp.read"] = err.Error()
		return out, nil
	}
	out.Values["udp.connectivity"] = true
	out.Values["udp.rtt_ms"] = msSince(start, time.Now())
	out.Values["udp.response_bytes"] = float64(n)
	if remote != nil {
		out.Values["udp.remote_addr"] = remote.String()
	}
	if mode == "stun" {
		applySTUNResponse(out, buf[:n])
	}
	return out, nil
}

// UDPBurstMacro sends repeated UDP request/response probes through one path and
// returns the per-probe loss sequence plus latency/jitter summaries. It never
// fabricates a response; a timeout is recorded as a lost probe.
type UDPBurstMacro struct{}

func (UDPBurstMacro) ID() string { return "udp_burst" }

func (UDPBurstMacro) Execute(ctx context.Context, in measurement.MacroInput) (measurement.MacroOutput, error) {
	out := measurement.MacroOutput{Values: map[string]any{}, Errors: map[string]string{}}
	target, _ := in.Params["udp_target"].(string)
	if target == "" {
		return out, errors.New("netmacro: udp_target is required")
	}
	if in.Guard != nil {
		host, _, err := net.SplitHostPort(target)
		if err == nil {
			if _, err := in.Guard.Resolve(ctx, host); err != nil {
				out.Errors["udp.guard"] = err.Error()
				return out, nil
			}
		}
	}
	repeats := intFrom(in.Params, "udp_repeats", 5)
	if repeats < 1 {
		repeats = 1
	}
	if repeats > 20 {
		repeats = 20
	}
	timeout := time.Duration(intFrom(in.Params, "udp_timeout_ms", 1500)) * time.Millisecond
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}
	lost := make([]bool, 0, repeats)
	rtts := make([]float64, 0, repeats)
	payload := []byte("PHLOGOGNOSIS-UDP-BURST")
	if mode, _ := in.Params["udp_mode"].(string); mode == "stun" {
		payload = stunBindingRequest(randomTxID())
	}
	for i := 0; i < repeats; i++ {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		conn, connected, err := packetConnFor(ctx, in, target)
		if err != nil {
			lost = append(lost, true)
			continue
		}
		addr, err := net.ResolveUDPAddr("udp", target)
		if err != nil {
			_ = conn.Close()
			out.Errors["udp.resolve"] = err.Error()
			return out, nil
		}
		_ = conn.SetReadDeadline(time.Now().Add(timeout))
		start := time.Now()
		buf := make([]byte, 2048)
		var n int
		if connected {
			rw, ok := conn.(net.Conn)
			if !ok {
				_ = conn.Close()
				out.Errors["udp.connect"] = "netmacro: connected packet dialer does not implement net.Conn"
				return out, nil
			}
			if _, err = rw.Write(payload); err == nil {
				n, err = rw.Read(buf)
			}
		} else {
			if _, err = conn.WriteTo(payload, addr); err == nil {
				n, _, err = conn.ReadFrom(buf)
			}
		}
		_ = conn.Close()
		if err != nil || n == 0 {
			lost = append(lost, true)
			continue
		}
		lost = append(lost, false)
		rtts = append(rtts, msSince(start, time.Now()))
	}
	if len(lost) == 0 {
		return out, errors.New("netmacro: no UDP burst probe executed")
	}
	lostCount := 0
	for _, l := range lost {
		if l {
			lostCount++
		}
	}
	out.Values["udp.loss_sequence"] = append([]bool(nil), lost...)
	out.Values["udp.loss_rate"] = float64(lostCount) / float64(len(lost))
	if len(rtts) > 0 {
		rttStats := stats(rtts)
		out.Values["udp.rtt.avg_ms"] = rttStats.avg()
		out.Values["udp.rtt.p50_ms"] = rttStats.percentile(0.50)
		out.Values["udp.rtt.p95_ms"] = rttStats.percentile(0.95)
		out.Values["udp.rtt.max_ms"] = rttStats.max()
		out.Values["udp.rtt.jitter_ms"] = jitter(rtts)
		out.Values["udp.rtt.samples_ms"] = append([]float64(nil), rtts...)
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
	out.Values["geoip.region"] = info.Region
	out.Values["geoip.city"] = info.City
	out.Values["geoip.isp"] = info.ISP
	out.Values["geoip.asn"] = info.ASN
	out.Values["geoip.asn_org"] = info.ASNOrg
	out.Values["geoip.timezone"] = info.Timezone
	out.Values["geoip.ipv6"] = info.IPv6
	out.Values["geoip.exit_ip"] = ip
	if entry, ok := in.Params["entry_ip"].(string); ok && entry != "" {
		out.Values["geoip.entry_ip"] = entry
	}
	return out, nil
}

// IPStackMacro compares IPv4/IPv6 reachability from supplied probes. A local
// stack result must not be presented as the exit's IPv6 capability.
type IPStackMacro struct{}

func (IPStackMacro) ID() string { return "ip_stack" }

func (IPStackMacro) Execute(ctx context.Context, in measurement.MacroInput) (measurement.MacroOutput, error) {
	out := measurement.MacroOutput{Values: map[string]any{}, Errors: map[string]string{}}
	v4, v6 := false, false
	measured := false
	if in.DialNetwork != nil || in.DialStreamAddr != nil {
		for _, family := range []string{"tcp4", "tcp6"} {
			var conn net.Conn
			var err error
			if in.DialNetwork != nil {
				conn, err = in.DialNetwork(ctx, family)
			} else {
				hostPort, _ := in.Params["stack_target"].(string)
				if hostPort == "" {
					hostPort = in.Endpoint
				}
				conn, err = in.DialStreamAddr(ctx, family, hostPort)
			}
			if err == nil {
				_ = conn.Close()
				if family == "tcp4" {
					v4 = true
				} else {
					v6 = true
				}
				measured = true
			}
		}
	} else {
		var ok4, ok6 bool
		v4, ok4 = in.Params["ipv4_ok"].(bool)
		v6, ok6 = in.Params["ipv6_ok"].(bool)
		if !ok4 || !ok6 {
			return out, errors.New("netmacro: ipv4_ok/ipv6_ok or DialNetwork required")
		}
		measured = true
	}
	if !measured {
		return out, errors.New("netmacro: ip stack probe did not run")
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
	d.times = append(d.times, msSince(start, time.Now()))
	d.mu.Unlock()
}

func (d *dialRecorder) snapshot() []float64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]float64(nil), d.times...)
}

func httpClientFromInput(in measurement.MacroInput, params map[string]any) (*http.Client, *dialRecorder, error) {
	if in.DialStream == nil && in.DialStreamAddr == nil {
		return nil, nil, errors.New("netmacro: stream dialer unavailable")
	}
	rec := &dialRecorder{}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			start := time.Now()
			var conn net.Conn
			var err error
			if in.DialStreamAddr != nil {
				conn, err = in.DialStreamAddr(ctx, network, address)
			} else {
				conn, err = in.DialStream(ctx)
			}
			if err == nil {
				rec.record(start)
			}
			return conn, err
		},
		TLSClientConfig:   &tls.Config{ServerName: serverName(params)},
		DisableKeepAlives: true,
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   time.Duration(intFrom(params, "timeout_ms", 5000)) * time.Millisecond,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return client, rec, nil
}

func packetConnFor(ctx context.Context, in measurement.MacroInput, target string) (net.PacketConn, bool, error) {
	if in.DialPacketAddr != nil {
		conn, err := in.DialPacketAddr(ctx, "udp", target)
		return conn, true, err
	}
	if in.DialPacket != nil {
		conn, err := in.DialPacket(ctx)
		return conn, false, err
	}
	return nil, false, errors.New("netmacro: packet dialer unavailable")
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

// readWithBuckets reads at most limit bytes, recording per-second byte counts.
// It reports whether the byte cap truncated the transfer.
func readWithBuckets(r io.Reader, limit int64) (int64, []float64, bool, error) {
	buf := make([]byte, 32*1024)
	var total int64
	buckets := []float64{}
	start := time.Now()
	reader := r
	if limit > 0 {
		reader = io.LimitReader(r, limit)
	}
	for {
		n, err := reader.Read(buf)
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
			return total, buckets, false, err
		}
	}
	truncated := limit > 0 && total >= limit
	return total, buckets, truncated, nil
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

func int64From(m map[string]any, key string, def int64) int64 {
	if v, ok := m[key].(int64); ok {
		return v
	}
	if v, ok := m[key].(int); ok {
		return int64(v)
	}
	if v, ok := m[key].(float64); ok {
		return int64(v)
	}
	return def
}

func msSince(start, end time.Time) float64 {
	return float64(end.Sub(start).Microseconds()) / 1000.0
}

func jitter(values []float64) float64 {
	if len(values) < 2 {
		return 0
	}
	var sum float64
	for i := 1; i < len(values); i++ {
		sum += math.Abs(values[i] - values[i-1])
	}
	return sum / float64(len(values)-1)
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
func (s sampleStats) percentile(p float64) float64 {
	if len(s.values) == 0 {
		return 0
	}
	rank := int(math.Ceil(p*float64(len(s.values)))) - 1
	if rank < 0 {
		rank = 0
	}
	if rank >= len(s.values) {
		rank = len(s.values) - 1
	}
	return s.values[rank]
}

// Compile-time interface checks.
var (
	_ measurement.MacroExecutor = HTTPMacro{}
	_ measurement.MacroExecutor = SpeedMacro{}
	_ measurement.MacroExecutor = UDPMacro{}
	_ measurement.MacroExecutor = GeoIPMacro{}
	_ measurement.MacroExecutor = IPStackMacro{}
)
