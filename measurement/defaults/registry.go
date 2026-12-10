// Package defaults builds the default Matrix/Macro registry.
package defaults

import (
	"context"

	"github.com/takomitkm/Phlogo/measurement"
	"github.com/takomitkm/Phlogo/measurement/netmacro"
	"github.com/takomitkm/Phlogo/measurement/scriptmacro"
)

// New builds the default registry. geoLookup may be nil; the GeoIP macro then
// reports a measurement error rather than inventing data.
func New(geoLookup func(context.Context, string) (netmacro.GeoInfo, error)) (*measurement.Registry, error) {
	r := measurement.NewRegistry()
	for _, macro := range []measurement.MacroExecutor{
		netmacro.HTTPMacro{},
		netmacro.SpeedMacro{},
		netmacro.UDPMacro{},
		netmacro.GeoIPMacro{Lookup: geoLookup},
		netmacro.IPStackMacro{},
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
		{ID: "UDP_CONNECTIVITY", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "udp_packet", OutputKey: "udp.connectivity", Description: "UDP request succeeded"},
		{ID: "UDP_RTT", Version: "1", Unit: "ms", Kind: measurement.ValueKindFloat, MacroID: "udp_packet", OutputKey: "udp.rtt_ms", Description: "UDP request/response RTT"},
		{ID: "UDP_RESPONSE_BYTES", Version: "1", Unit: "bytes", Kind: measurement.ValueKindFloat, MacroID: "udp_packet", OutputKey: "udp.response_bytes", Description: "UDP response size"},
		{ID: "STUN_BINDING_SUCCESS", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "udp_packet", OutputKey: "stun.binding_success", Description: "STUN binding success"},
		{ID: "STUN_MAPPED_ADDR", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "udp_packet", OutputKey: "stun.mapped_addr", Description: "STUN XOR-MAPPED-ADDRESS"},
		{ID: "GEOIP_COUNTRY", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "geoip", OutputKey: "geoip.country", Description: "GeoIP country"},
		{ID: "GEOIP_ISP", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "geoip", OutputKey: "geoip.isp", Description: "GeoIP ISP"},
		{ID: "GEOIP_ASN", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "geoip", OutputKey: "geoip.asn", Description: "GeoIP ASN"},
		{ID: "GEOIP_TIMEZONE", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "geoip", OutputKey: "geoip.timezone", Description: "GeoIP timezone"},
		{ID: "GEOIP_IPV6", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "geoip", OutputKey: "geoip.ipv6", Description: "GeoIP address is IPv6"},
		{ID: "GEOIP_ENTRY_IP", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "geoip", OutputKey: "geoip.entry_ip", Description: "Entry IP supplied by engine/probe"},
		{ID: "GEOIP_EXIT_IP", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "geoip", OutputKey: "geoip.exit_ip", Description: "Exit IP observed through node"},
		{ID: "IPSTACK_IPV4", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "ip_stack", OutputKey: "ipstack.ipv4", Description: "IPv4 reachability"},
		{ID: "IPSTACK_IPV6", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "ip_stack", OutputKey: "ipstack.ipv6", Description: "IPv6 reachability"},
		{ID: "IPSTACK_PREFER_IPV6", Version: "1", Unit: "bool", Kind: measurement.ValueKindBool, MacroID: "ip_stack", OutputKey: "ipstack.prefer_ipv6", Description: "IPv6-only preference"},
		{ID: "SCRIPT_RESULT", Version: "1", Unit: "text", Kind: measurement.ValueKindString, MacroID: "script_measure", OutputKey: "script.result", Description: "Custom script result"},
	}
	for _, matrix := range matrices {
		if err := r.RegisterMatrix(matrix); err != nil {
			return nil, err
		}
	}
	return r, nil
}
