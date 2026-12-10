// Package vproxyadapter parses Clash YAML / sing-box JSON / Base64 / URI subscriptions
// into domain.NormalizedNode. Go port of `crates/vproxy-adapter` (minimal VProxy port;
// VProxy itself is not a dependency).
package vproxyadapter

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"

	"github.com/takomitkm/Phlogo/domain"
)

// AdapterError is a typed adapter error.
type AdapterError struct{ Kind string }

func (e *AdapterError) Error() string {
	switch e.Kind {
	case "unrecognized":
		return "unrecognized subscription format"
	case "no_supported_nodes":
		return "no supported nodes (all entries skipped)"
	default:
		return e.Kind
	}
}

func asMap(v any) map[string]any {
	switch m := v.(type) {
	case map[string]any:
		return m
	case map[any]any:
		out := make(map[string]any, len(m))
		for k, val := range m {
			out[fmt.Sprint(k)] = val
		}
		return out
	default:
		return nil
	}
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func getStr(v map[string]any, key string) (string, bool) {
	s, ok := v[key].(string)
	return s, ok
}

func getU16(v map[string]any, key string) (uint16, bool) {
	switch n := v[key].(type) {
	case int:
		if n >= 0 && n <= 65535 {
			return uint16(n), true
		}
	case int64:
		if n >= 0 && n <= 65535 {
			return uint16(n), true
		}
	case uint64:
		if n <= 65535 {
			return uint16(n), true
		}
	case float64:
		if n >= 0 && n <= 65535 {
			return uint16(n), true
		}
	}
	return 0, false
}

func alpnList(v map[string]any) []string {
	arr, _ := v["alpn"].([]any)
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func credFor(protocol string, obj map[string]any) (domain.Credential, bool) {
	str := func(key string) (string, bool) { return getStr(obj, key) }
	switch protocol {
	case "vmess", "vless":
		if u, ok := str("uuid"); ok {
			return domain.Credential{Kind: domain.CredentialUUID, UUID: u}, true
		}
		return domain.Credential{}, false
	case "trojan", "anytls", "hysteria2":
		if p, ok := str("password"); ok {
			return domain.Credential{Kind: domain.CredentialPassword, Password: p}, true
		}
		return domain.Credential{}, false
	case "hysteria":
		for _, key := range []string{"password", "auth-str", "auth_str", "auth"} {
			if p, ok := str(key); ok {
				return domain.Credential{Kind: domain.CredentialPassword, Password: p}, true
			}
		}
		return domain.Credential{}, false
	case "ss", "shadowsocks", "ssr":
		p, _ := str("password")
		return domain.Credential{Kind: domain.CredentialPassword, Password: p}, true
	case "tuic":
		p, _ := str("password")
		if u, ok := str("uuid"); ok && u != "" {
			return domain.Credential{Kind: domain.CredentialTUIC, UUID: u, Password: p}, true
		}
		if p != "" {
			return domain.Credential{Kind: domain.CredentialTUIC, Password: p}, true
		}
		return domain.Credential{}, false
	case "wireguard":
		for _, key := range []string{"private-key", "private_key"} {
			if k, ok := str(key); ok {
				return domain.Credential{Kind: domain.CredentialPrivateKey, PrivateKey: k}, true
			}
		}
		return domain.Credential{}, false
	case "snell":
		if p, ok := str("psk"); ok {
			return domain.Credential{Kind: domain.CredentialPSK, PSK: p}, true
		}
		return domain.Credential{}, false
	case "socks5", "socks", "http", "https", "mieru":
		u, _ := str("username")
		p, _ := str("password")
		if u == "" && p == "" {
			return domain.Credential{}, false
		}
		return domain.Credential{Kind: domain.CredentialUsernamePassword, Username: u, Password: p}, true
	case "sudoku":
		if k, ok := str("key"); ok {
			return domain.Credential{Kind: domain.CredentialKey, Key: k}, true
		}
		return domain.Credential{}, false
	default:
		return domain.Credential{}, false
	}
}

func fromClash(p map[string]any, ctx domain.SourceContext) *domain.NormalizedNode {
	protocol, ok := getStr(p, "type")
	if !ok {
		return nil
	}
	protocol = strings.ToLower(protocol)
	server, ok := getStr(p, "server")
	if !ok {
		return nil
	}
	port, ok := getU16(p, "port")
	if !ok {
		return nil
	}
	credentials, ok := credFor(protocol, p)
	if !ok {
		return nil
	}

	var transport *domain.Transport
	if kind, ok := getStr(p, "network"); ok {
		t := &domain.Transport{Kind: kind}
		if kind == "ws" {
			if ws := asMap(p["ws-opts"]); ws != nil {
				if path, ok := getStr(ws, "path"); ok {
					t.Path = &path
				}
				if headers := asMap(ws["headers"]); headers != nil {
					if host, ok := getStr(headers, "Host"); ok {
						t.Host = &host
					} else if host, ok := getStr(headers, "host"); ok {
						t.Host = &host
					}
				}
			}
		} else if kind == "grpc" {
			if grpc := asMap(p["grpc-opts"]); grpc != nil {
				if sn, ok := getStr(grpc, "grpc-service-name"); ok {
					t.ServiceName = &sn
				}
			}
		}
		transport = t
	}

	tlsFlag, _ := p["tls"].(bool)
	var sniPtr *string
	if sni, ok := getStr(p, "sni"); ok {
		sniPtr = &sni
	}
	alpn := alpnList(p)
	var reality *string
	if ro := asMap(p["reality-opts"]); ro != nil {
		if pk, ok := getStr(ro, "public-key"); ok {
			reality = &pk
		}
	}
	var tls *domain.TLSSettings
	if tlsFlag || sniPtr != nil || len(alpn) > 0 || reality != nil {
		tls = &domain.TLSSettings{Enabled: tlsFlag, SNI: sniPtr, ALPN: alpn, Reality: reality}
	}

	netOpts := ConnectionOptions(protocol, p)
	raw, _ := json.Marshal(p)
	var display *string
	if name, ok := getStr(p, "name"); ok {
		display = &name
	}
	return &domain.NormalizedNode{
		Protocol:           protocol,
		Server:             server,
		Port:               port,
		Credentials:        credentials,
		Transport:          transport,
		TLS:                tls,
		NetworkOptions:     netOpts,
		DisplayName:        display,
		SourceContext:      ctx,
		RawConfigReference: string(raw),
	}
}

func fromSingbox(o map[string]any, ctx domain.SourceContext) *domain.NormalizedNode {
	protocol, ok := getStr(o, "type")
	if !ok {
		return nil
	}
	protocol = strings.ToLower(protocol)
	server, ok := getStr(o, "server")
	if !ok {
		return nil
	}
	port, ok := getU16(o, "server_port")
	if !ok {
		return nil
	}
	credentials, ok := credFor(protocol, o)
	if !ok {
		return nil
	}

	var transport *domain.Transport
	if t := asMap(o["transport"]); t != nil {
		if kind, ok := getStr(t, "type"); ok {
			tr := &domain.Transport{Kind: kind}
			if path, ok := getStr(t, "path"); ok {
				tr.Path = &path
			}
			if headers := asMap(t["headers"]); headers != nil {
				if host, ok := getStr(headers, "Host"); ok {
					tr.Host = &host
				} else if host, ok := getStr(headers, "host"); ok {
					tr.Host = &host
				}
			}
			if sn, ok := getStr(t, "service_name"); ok {
				tr.ServiceName = &sn
			}
			transport = tr
		}
	}

	var tls *domain.TLSSettings
	if tm := asMap(o["tls"]); tm != nil {
		enabled, _ := tm["enabled"].(bool)
		var sniPtr *string
		if sni, ok := getStr(tm, "server_name"); ok {
			sniPtr = &sni
		}
		tls = &domain.TLSSettings{Enabled: enabled, SNI: sniPtr, ALPN: alpnList(tm)}
	}

	netOpts := ConnectionOptions(protocol, o)
	raw, _ := json.Marshal(o)
	var display *string
	if tag, ok := getStr(o, "tag"); ok {
		display = &tag
	}
	return &domain.NormalizedNode{
		Protocol:           protocol,
		Server:             server,
		Port:               port,
		Credentials:        credentials,
		Transport:          transport,
		TLS:                tls,
		NetworkOptions:     netOpts,
		DisplayName:        display,
		SourceContext:      ctx,
		RawConfigReference: string(raw),
	}
}

func parseClash(text string, ctx domain.SourceContext) ([]domain.NormalizedNode, bool) {
	var raw any
	if err := yaml.Unmarshal([]byte(text), &raw); err != nil {
		return nil, false
	}
	root := asMap(raw)
	if root == nil {
		return nil, false
	}
	proxies := asSlice(root["proxies"])
	if proxies == nil {
		return nil, false
	}
	nodes := make([]domain.NormalizedNode, 0, len(proxies))
	for _, item := range proxies {
		if m := asMap(item); m != nil {
			if n := fromClash(m, ctx); n != nil {
				nodes = append(nodes, *n)
			}
		}
	}
	return nodes, true
}

func parseSingbox(raw []byte, ctx domain.SourceContext) ([]domain.NormalizedNode, bool) {
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, false
	}
	outbounds := asSlice(root["outbounds"])
	if outbounds == nil {
		return nil, false
	}
	nodes := make([]domain.NormalizedNode, 0, len(outbounds))
	for _, item := range outbounds {
		if m := asMap(item); m != nil {
			if n := fromSingbox(m, ctx); n != nil {
				nodes = append(nodes, *n)
			}
		}
	}
	return nodes, true
}

func tryBase64(text string) ([]byte, bool) {
	t := strings.TrimSpace(text)
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding,
	} {
		if d, err := enc.DecodeString(t); err == nil && len(d) > 0 {
			return d, true
		}
	}
	return nil, false
}

// ParseSubscription parses a subscription blob into normalized nodes.
func ParseSubscription(raw []byte, ctx domain.SourceContext) ([]domain.NormalizedNode, error) {
	nodes, err := parseSubscriptionInner(raw, ctx)
	if err != nil {
		return nil, err
	}
	for i := range nodes {
		fillConnectionOptions(&nodes[i])
	}
	return nodes, nil
}

func fillConnectionOptions(n *domain.NormalizedNode) {
	if n.NetworkOptions != nil {
		return
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(n.RawConfigReference), &obj); err == nil {
		n.NetworkOptions = ConnectionOptions(n.Protocol, obj)
	}
}

func parseSubscriptionInner(raw []byte, ctx domain.SourceContext) ([]domain.NormalizedNode, error) {
	text := string(raw)
	if LooksLikeURIList(text) {
		if nodes := ParseURIList(text, ctx); len(nodes) > 0 {
			return nodes, nil
		}
	}
	if nodes, ok := parseClash(text, ctx); ok && len(nodes) > 0 {
		return nodes, nil
	}
	if nodes, ok := parseSingbox(raw, ctx); ok && len(nodes) > 0 {
		return nodes, nil
	}
	if decoded, ok := tryBase64(text); ok {
		decodedText := string(decoded)
		if LooksLikeURIList(decodedText) {
			if nodes := ParseURIList(decodedText, ctx); len(nodes) > 0 {
				return nodes, nil
			}
		}
		if nodes, ok := parseClash(decodedText, ctx); ok && len(nodes) > 0 {
			return nodes, nil
		}
		if nodes, ok := parseSingbox(decoded, ctx); ok && len(nodes) > 0 {
			return nodes, nil
		}
	}
	return nil, &AdapterError{Kind: "unrecognized"}
}

// ReparseRawNode re-parses one persisted raw config reference into a NormalizedNode.
func ReparseRawNode(raw string, ctx domain.SourceContext) *domain.NormalizedNode {
	var obj map[string]any
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return nil
	}
	if n := fromClash(obj, ctx); n != nil {
		return n
	}
	return fromSingbox(obj, ctx)
}

// NewSourceContext is a small convenience mirroring the Rust context constructor.
func NewSourceContext(sourceID, fetchRunID uuid.UUID) domain.SourceContext {
	return domain.SourceContext{SourceID: sourceID, FetchRunID: fetchRunID}
}
