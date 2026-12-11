// Package defaults builds the default Matrix/Macro registry.
package defaults

import (
	"context"

	"github.com/takomitkm/PhlogoGnosis/measurement"
	"github.com/takomitkm/PhlogoGnosis/measurement/netmacro"
	"github.com/takomitkm/PhlogoGnosis/measurement/pmtu"
	"github.com/takomitkm/PhlogoGnosis/measurement/quicprobe"
	"github.com/takomitkm/PhlogoGnosis/measurement/scriptmacro"
)

// New builds the default registry. geoLookup may be nil; the GeoIP macro then
// reports a measurement error rather than inventing data.
func New(geoLookup func(context.Context, string) (netmacro.GeoInfo, error)) (*measurement.Registry, error) {
	r := measurement.NewRegistry()
	for _, macro := range []measurement.MacroExecutor{
		netmacro.HTTPMacro{},
		netmacro.SpeedMacro{},
		netmacro.UDPMacro{},
		netmacro.UDPBurstMacro{},
		netmacro.GeoIPMacro{Lookup: geoLookup},
		netmacro.IPStackMacro{},
		quicprobe.Macro{},
		pmtu.Macro{},
		scriptmacro.Runner{},
	} {
		if err := r.RegisterMacro(macro); err != nil {
			return nil, err
		}
	}
	matrices := []measurement.Matrix{
		{ID: "TEST_PING_RTT", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "rtt.avg_ms", Description: "Average measured RTT"},
		{ID: "TEST_PING_CONN", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "connect.avg_ms", Description: "Average connection establishment time"},
		{ID: "TEST_PING_MAX_RTT", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "rtt.max_ms", Description: "Maximum RTT"},
		{ID: "TEST_PING_MAX_CONN", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "connect.max_ms", Description: "Maximum connection time"},
		{ID: "TEST_PING_TOTAL_RTT", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "rtt.total_ms", Description: "Total RTT across samples"},
		{ID: "TEST_PING_TOTAL_CONN", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "connect.total_ms", Description: "Total connection time across samples"},
		{ID: "TEST_PING_SD_RTT", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "rtt.sd_ms", Description: "Standard deviation of RTT"},
		{ID: "TEST_PING_SD_CONN", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "connect.sd_ms", Description: "Standard deviation of connection time"},
		{ID: "TEST_HTTP_CODE", Version: "1", Unit: "code", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "http.status", Description: "HTTP status code"},
		{ID: "TEST_PING_SUCCESS_RATE", Version: "1", Unit: "ratio", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "http.success_rate", Description: "Successful probe ratio"},
		{ID: "TEST_PING_FAILURE_RATE", Version: "1", Unit: "ratio", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "http.failure_rate", Description: "Failed probe ratio"},
		{ID: "SPEED_DOWNLOAD_AVG", Version: "1", Unit: "bytes/s", Kind: measurement.ValueKindFloat, MacroID: "http_speed", OutputKey: "speed.download_avg_bps", Description: "Average download speed"},
		{ID: "SPEED_UPLOAD_AVG", Version: "1", Unit: "bytes/s", Kind: measurement.ValueKindFloat, MacroID: "http_speed", OutputKey: "speed.upload_avg_bps", Description: "Average upload speed"},
		{ID: "SPEED_DOWNLOAD_BYTES", Version: "1", Unit: "bytes", Kind: measurement.ValueKindFloat, MacroID: "http_speed", OutputKey: "transfer.download_bytes", Description: "Downloaded byte count"},
		{ID: "SPEED_UPLOAD_BYTES", Version: "1", Unit: "bytes", Kind: measurement.ValueKindFloat, MacroID: "http_speed", OutputKey: "transfer.upload_bytes", Description: "Uploaded byte count"},
		{ID: "SPEED_DOWNLOAD_DURATION", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_speed", OutputKey: "duration.download_ms", Description: "Download duration"},
		{ID: "SPEED_DOWNLOAD_MAX", Version: "1", Unit: "bytes/s", Kind: measurement.ValueKindFloat, MacroID: "http_speed", OutputKey: "speed.download_max_bps", Description: "Maximum per-second download speed"},
		{ID: "SPEED_DOWNLOAD_PER_SECOND", Version: "1", Unit: "series", Kind: measurement.ValueKindSeries, MacroID: "http_speed", OutputKey: "speed.download_per_second", Description: "Download bytes per second"},
		{ID: "SPEED_UPLOAD_MAX", Version: "1", Unit: "bytes/s", Kind: measurement.ValueKindFloat, MacroID: "http_speed", OutputKey: "speed.upload_max_bps", Description: "Maximum per-second upload speed"},
		{ID: "SPEED_UPLOAD_PER_SECOND", Version: "1", Unit: "series", Kind: measurement.ValueKindSeries, MacroID: "http_speed", OutputKey: "speed.upload_per_second", Description: "Upload bytes per second"},
		{ID: "SPEED_AVERAGE", Version: "1", Unit: "bytes/s", Kind: measurement.ValueKindFloat, MacroID: "http_speed", OutputKey: "speed.download_avg_bps", Description: "Alias: average download speed"},
		{ID: "SPEED_MAX", Version: "1", Unit: "bytes/s", Kind: measurement.ValueKindFloat, MacroID: "http_speed", OutputKey: "speed.download_max_bps", Description: "Alias: maximum download speed"},
		{ID: "SPEED_PER_SECOND", Version: "1", Unit: "series", Kind: measurement.ValueKindSeries, MacroID: "http_speed", OutputKey: "speed.download_per_second", Description: "Alias: download bytes per second"},
		{ID: "TEST_PING_RTT_SAMPLES", Version: "1", Unit: "ms", Kind: measurement.ValueKindSeries, MacroID: "http_stream", OutputKey: "rtt.samples_ms", Description: "Raw RTT samples in probe order"},
		{ID: "TEST_PING_P50_RTT", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "rtt.p50_ms", Description: "Median RTT"},
		{ID: "TEST_PING_P95_RTT", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "rtt.p95_ms", Description: "P95 RTT"},
		{ID: "TEST_PING_JITTER", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "rtt.jitter_ms", Description: "RTT jitter (mean absolute difference)"},
		{ID: "TEST_PING_LOSS", Version: "1", Unit: "ratio", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "http.loss_rate", Description: "Probe loss ratio"},
		{ID: "TEST_PING_LOSS_SEQUENCE", Version: "1", Unit: "series", Kind: measurement.ValueKindSeries, MacroID: "http_stream", OutputKey: "http.loss_sequence", Description: "Per-probe loss sequence (true = lost)"},
		{ID: "TEST_TTFB_AVG", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "ttfb.avg_ms", Description: "Average time to first byte"},
		{ID: "TEST_TTFB_P95", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "ttfb.p95_ms", Description: "P95 time to first byte"},
		{ID: "TEST_TLS_HANDSHAKE_AVG", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "tls.handshake_avg_ms", Description: "Average TLS handshake time"},
		{ID: "TEST_DNS_LOOKUP_AVG", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "dns.lookup_avg_ms", Description: "Average local DNS lookup time; absent when the proxy resolves the name"},
		{ID: "TEST_DNS_LOOKUP_P95", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "http_stream", OutputKey: "dns.lookup_p95_ms", Description: "P95 local DNS lookup time; absent when the proxy resolves the name"},
		{ID: "SPEED_DOWNLOAD_TRUNCATED", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "http_speed", OutputKey: "transfer.download_truncated", Description: "Download stopped at the byte budget"},
		{ID: "UDP_CONNECTIVITY", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "udp_packet", OutputKey: "udp.connectivity", Description: "UDP request succeeded"},
		{ID: "UDP_RTT", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "udp_packet", OutputKey: "udp.rtt_ms", Description: "UDP request/response RTT"},
		{ID: "UDP_RESPONSE_BYTES", Version: "1", Unit: "bytes", Kind: measurement.ValueKindFloat, MacroID: "udp_packet", OutputKey: "udp.response_bytes", Description: "UDP response size"},
		{ID: "UDP_LOSS_SEQUENCE", Version: "1", Unit: "series", Kind: measurement.ValueKindSeries, MacroID: "udp_burst", OutputKey: "udp.loss_sequence", Description: "Per-probe UDP loss sequence (true = lost)"},
		{ID: "UDP_LOSS_RATE", Version: "1", Unit: "ratio", Kind: measurement.ValueKindFloat, MacroID: "udp_burst", OutputKey: "udp.loss_rate", Description: "UDP probe loss ratio"},
		{ID: "UDP_RTT_P50", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "udp_burst", OutputKey: "udp.rtt.p50_ms", Description: "Median UDP RTT"},
		{ID: "UDP_RTT_P95", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "udp_burst", OutputKey: "udp.rtt.p95_ms", Description: "P95 UDP RTT"},
		{ID: "UDP_JITTER", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "udp_burst", OutputKey: "udp.rtt.jitter_ms", Description: "Mean absolute UDP RTT difference"},
		{ID: "STUN_BINDING_SUCCESS", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "udp_packet", OutputKey: "stun.binding_success", Description: "STUN binding success"},
		{ID: "STUN_MAPPED_ADDR", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "udp_packet", OutputKey: "stun.mapped_addr", Description: "STUN XOR-MAPPED-ADDRESS"},
		{ID: "STUN_MAPPING_BEHAVIOR", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "udp_packet", OutputKey: "stun.mapping_behavior", Description: "RFC 5780 NAT mapping behavior"},
		{ID: "STUN_FILTERING_BEHAVIOR", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "udp_packet", OutputKey: "stun.filtering_behavior", Description: "RFC 5780 NAT filtering behavior"},
		{ID: "STUN_NAT_TYPE", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "udp_packet", OutputKey: "stun.nat_type", Description: "NAT type; unknown when conditions are insufficient"},
		{ID: "STUN_NAT_UNKNOWN_REASON", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "udp_packet", OutputKey: "stun.nat_unknown_reason", Description: "Why the NAT type could not be determined"},
		{ID: "STUN_IP_FAMILY", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "udp_packet", OutputKey: "stun.ip_family", Description: "Address family of the STUN mapped address"},
		{ID: "STUN_IPV6_NAT_CLASS", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "udp_packet", OutputKey: "stun.ipv6_nat_class", Description: "IPv6 NAT class (no_nat / nat66 / unknown); unknown without an alternate endpoint"},
		{ID: "GEOIP_COUNTRY", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "geoip", OutputKey: "geoip.country", Description: "GeoIP country"},
		{ID: "GEOIP_ISP", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "geoip", OutputKey: "geoip.isp", Description: "GeoIP ISP"},
		{ID: "GEOIP_ASN", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "geoip", OutputKey: "geoip.asn", Description: "GeoIP ASN"},
		{ID: "GEOIP_TIMEZONE", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "geoip", OutputKey: "geoip.timezone", Description: "GeoIP timezone"},
		{ID: "GEOIP_IPV6", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "geoip", OutputKey: "geoip.ipv6", Description: "GeoIP address is IPv6"},
		{ID: "GEOIP_ENTRY_IP", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "geoip", OutputKey: "geoip.entry_ip", Description: "Entry IP supplied by engine/probe"},
		{ID: "GEOIP_EXIT_IP", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "geoip", OutputKey: "geoip.exit_ip", Description: "Exit IP observed through node"},
		{ID: "GEOIP_REGION", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "geoip", OutputKey: "geoip.region", Description: "GeoIP region"},
		{ID: "GEOIP_CITY", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "geoip", OutputKey: "geoip.city", Description: "GeoIP city"},
		{ID: "GEOIP_ASN_ORG", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "geoip", OutputKey: "geoip.asn_org", Description: "GeoIP ASN organization"},
		{ID: "IPSTACK_IPV4", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "ip_stack", OutputKey: "ipstack.ipv4", Description: "IPv4 reachability"},
		{ID: "IPSTACK_IPV6", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "ip_stack", OutputKey: "ipstack.ipv6", Description: "IPv6 reachability"},
		{ID: "IPSTACK_PREFER_IPV6", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "ip_stack", OutputKey: "ipstack.prefer_ipv6", Description: "IPv6-only preference"},
		{ID: "QUIC_HANDSHAKE_OK", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "quic_probe", OutputKey: "quic.handshake_ok", RequiredCapability: "quic_probe", Description: "QUIC handshake completed via the host dialer"},
		{ID: "QUIC_HANDSHAKE_MS", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "quic_probe", OutputKey: "quic.handshake_ms", RequiredCapability: "quic_probe", Description: "QUIC handshake duration reported by the host"},
		{ID: "QUIC_ZERO_RTT", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "quic_probe", OutputKey: "quic.zero_rtt", RequiredCapability: "quic_probe", Description: "Whether 0-RTT was used"},
		{ID: "QUIC_VERSION", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "quic_probe", OutputKey: "quic.version", RequiredCapability: "quic_probe", Description: "Negotiated QUIC version"},
		{ID: "QUIC_RETRY", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "quic_probe", OutputKey: "quic.retry", RequiredCapability: "quic_probe", Description: "Whether a Retry packet was observed"},
		{ID: "QUIC_FAILURE_KIND", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "quic_probe", OutputKey: "quic.failure_kind", RequiredCapability: "quic_probe", Description: "QUIC failure classification (blocked/timeout/certificate/version/other)"},
		{ID: "PMTU_ESTIMATED", Version: "1", Unit: "bytes", Kind: measurement.ValueKindFloat, MacroID: "pmtu_probe", OutputKey: "pmtu.estimated_bytes", RequiredCapability: "pmtu", Description: "Estimated path MTU (payload + IP/UDP overhead)"},
		{ID: "PMTU_PAYLOAD", Version: "1", Unit: "bytes", Kind: measurement.ValueKindFloat, MacroID: "pmtu_probe", OutputKey: "pmtu.payload_bytes", RequiredCapability: "pmtu", Description: "Largest confirmed UDP payload"},
		{ID: "PMTU_AT_LEAST_MAX", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "pmtu_probe", OutputKey: "pmtu.at_least_max", RequiredCapability: "pmtu", Description: "Maximum configured payload was delivered; estimate is a lower bound"},
		{ID: "PMTU_ROUNDS", Version: "1", Unit: "count", Kind: measurement.ValueKindFloat, MacroID: "pmtu_probe", OutputKey: "pmtu.rounds", RequiredCapability: "pmtu", Description: "Number of probes used by the search"},
		{ID: "PMTU_UNKNOWN_REASON", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "pmtu_probe", OutputKey: "pmtu.unknown_reason", RequiredCapability: "pmtu", Description: "Why the PMTU is unknown (filtered/black hole/invalid)"},
		{ID: "SCRIPT_RESULT", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "script_measure", OutputKey: "script.result", Description: "Custom script result"},
	}
	for i := range matrices {
		if matrices[i].RequiredCapability == "" {
			switch matrices[i].MacroID {
			case "http_stream", "http_speed", "ip_stack":
				matrices[i].RequiredCapability = "stream"
			case "udp_packet", "udp_burst":
				matrices[i].RequiredCapability = "packet"
			}
		}
		if err := r.RegisterMatrix(matrices[i]); err != nil {
			return nil, err
		}
	}
	return r, nil
}
