// Connection-affecting identity options. Go port of `crates/vproxy-adapter/src/connection.rs`.
package vproxyadapter

// ConnectionOptions extracts connection-affecting options from a parsed proxy config.
// Returns nil when the protocol has no extra options (keeps v1 hashes unchanged).
func ConnectionOptions(protocol string, obj map[string]any) map[string]any {
	m := map[string]any{}
	switch protocol {
	case "ss", "shadowsocks", "ssr":
		if v, ok := firstStr(obj, []string{"cipher", "method"}); ok {
			m["cipher"] = v
		}
		if v, ok := firstStr(obj, []string{"plugin", "plugin_opts"}); ok {
			m["plugin"] = v
		}
	case "vmess":
		if v, ok := firstValue(obj, []string{"alterId", "aid"}); ok {
			m["alterId"] = v
		}
		if v, ok := firstStr(obj, []string{"cipher", "scy"}); ok {
			m["cipher"] = v
		}
	case "vless":
		if v, ok := firstStr(obj, []string{"flow"}); ok {
			m["flow"] = v
		}
	case "hysteria", "hysteria2":
		if v, ok := firstStr(obj, []string{"obfs"}); ok {
			m["obfs"] = v
		}
		if v, ok := firstStr(obj, []string{"obfs-password", "obfs_password"}); ok {
			m["obfs-password"] = v
		}
		if v, ok := firstStr(obj, []string{"ports", "port_range"}); ok {
			m["ports"] = v
		}
	case "tuic":
		if v, ok := firstStr(obj, []string{"congestion-control", "congestion_controller", "congestion-controller"}); ok {
			m["congestion"] = v
		}
	case "wireguard":
		if v, ok := firstStr(obj, []string{"peer-public-key", "peer_public_key"}); ok {
			m["peer"] = v
		}
		if v, ok := firstStr(obj, []string{"preshared-key", "preshared_key"}); ok {
			m["psk"] = v
		}
	case "snell":
		if v, ok := firstValue(obj, []string{"version", "snell-version"}); ok {
			m["version"] = v
		}
	case "mieru":
		if v, ok := firstStr(obj, []string{"port_range", "port-range"}); ok {
			m["ports"] = v
		}
		if v, ok := firstStr(obj, []string{"transport", "protocol"}); ok {
			m["transport"] = v
		}
	default:
		return nil
	}
	if len(m) == 0 {
		return nil
	}
	return m
}

func firstStr(v map[string]any, keys []string) (string, bool) {
	for _, k := range keys {
		if s, ok := v[k].(string); ok {
			return s, true
		}
	}
	return "", false
}

func firstValue(v map[string]any, keys []string) (any, bool) {
	for _, k := range keys {
		if val, ok := v[k]; ok {
			return val, true
		}
	}
	return nil, false
}
