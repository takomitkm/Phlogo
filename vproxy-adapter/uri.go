// URI share-link parsing (ss / vmess / vless / trojan / hysteria2 / tuic / socks5 / http).
// Go port of `crates/vproxy-adapter/src/uri.rs`.
package vproxyadapter

import (
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/takomitkm/Phlogo/domain"
)

// pctDecode tolerates malformed escapes (passes them through verbatim).
func pctDecode(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			hi := hexVal(s[i+1])
			lo := hexVal(s[i+2])
			if hi >= 0 && lo >= 0 {
				out.WriteByte(byte(hi*16 + lo))
				i += 2
				continue
			}
		}
		out.WriteByte(s[i])
	}
	return out.String()
}

func hexVal(b byte) int {
	switch {
	case b >= '0' && b <= '9':
		return int(b - '0')
	case b >= 'a' && b <= 'f':
		return int(b-'a') + 10
	case b >= 'A' && b <= 'F':
		return int(b-'A') + 10
	default:
		return -1
	}
}

type urlParts struct {
	userinfo *string
	host     string
	port     uint16
	query    [][2]string
	fragment string
}

func splitURL(rest string) (urlParts, bool) {
	fragment := ""
	if i := strings.Index(rest, "#"); i >= 0 {
		fragment = pctDecode(rest[i+1:])
		rest = rest[:i]
	}
	queryStr := ""
	if i := strings.Index(rest, "?"); i >= 0 {
		queryStr = rest[i+1:]
		rest = rest[:i]
	}
	query := [][2]string{}
	for _, pair := range strings.Split(queryStr, "&") {
		if pair == "" {
			continue
		}
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			v = ""
		}
		query = append(query, [2]string{pctDecode(k), pctDecode(v)})
	}
	authority := rest
	if i := strings.Index(rest, "/"); i >= 0 {
		authority = rest[:i]
	}
	userinfo := (*string)(nil)
	hostport := authority
	if i := strings.LastIndex(authority, "@"); i >= 0 {
		u := pctDecode(authority[:i])
		userinfo = &u
		hostport = authority[i+1:]
	}
	var host, portStr string
	if start := strings.Index(hostport, "["); start >= 0 {
		end := strings.Index(hostport, "]")
		if end < 0 {
			return urlParts{}, false
		}
		host = hostport[start+1 : end]
		restPort := hostport[end+1:]
		if !strings.HasPrefix(restPort, ":") {
			return urlParts{}, false
		}
		portStr = restPort[1:]
	} else if i := strings.LastIndex(hostport, ":"); i >= 0 {
		host = hostport[:i]
		portStr = hostport[i+1:]
	} else {
		host = hostport
	}
	var port uint16
	if portStr == "" {
		port = 443
	} else {
		n, err := parseUint16(portStr)
		if err != nil {
			return urlParts{}, false
		}
		port = n
	}
	return urlParts{userinfo: userinfo, host: host, port: port, query: query, fragment: fragment}, true
}

func parseUint16(s string) (uint16, error) {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, errBadPort
		}
		n = n*10 + int(r-'0')
		if n > 65535 {
			return 0, errBadPort
		}
	}
	if n == 0 {
		return 0, errBadPort
	}
	return uint16(n), nil
}

func qGet(query [][2]string, key string) (string, bool) {
	for _, pair := range query {
		if pair[0] == key {
			return pair[1], true
		}
	}
	return "", false
}

func transportFromQuery(query [][2]string) *domain.Transport {
	kind, ok := qGet(query, "type")
	if !ok {
		kind = "tcp"
	}
	if kind == "tcp" || kind == "" {
		return nil
	}
	t := &domain.Transport{Kind: kind}
	if v, ok := qGet(query, "path"); ok {
		t.Path = &v
	}
	if v, ok := qGet(query, "host"); ok {
		t.Host = &v
	}
	if v, ok := qGet(query, "serviceName"); ok {
		t.ServiceName = &v
	}
	return t
}

func tlsFromQuery(query [][2]string) *domain.TLSSettings {
	security, _ := qGet(query, "security")
	sni, sniOK := qGet(query, "sni")
	if !sniOK {
		sni, sniOK = qGet(query, "peer")
	}
	reality, realityOK := qGet(query, "pbk")
	tlsOn := security == "tls" || security == "reality" || sniOK || realityOK
	if !tlsOn {
		return nil
	}
	t := &domain.TLSSettings{Enabled: true, ALPN: []string{}}
	if sniOK {
		t.SNI = &sni
	}
	if realityOK {
		t.Reality = &reality
	}
	if alpn, ok := qGet(query, "alpn"); ok && alpn != "" {
		t.ALPN = strings.Split(alpn, ",")
	}
	return t
}

func fpFromQuery(query [][2]string) (string, bool) {
	v, ok := qGet(query, "fp")
	return v, ok && v != ""
}

func displayName(fragment string) *string {
	if fragment == "" {
		return nil
	}
	return &fragment
}

func buildNode(protocol string, parts urlParts, credentials domain.Credential, ctx domain.SourceContext) *domain.NormalizedNode {
	transport := transportFromQuery(parts.query)
	tls := tlsFromQuery(parts.query)
	raw := map[string]any{
		"name": parts.fragment, "type": protocol, "server": parts.host, "port": parts.port,
	}
	if sid, ok := qGet(parts.query, "sid"); ok && sid != "" {
		raw["reality-opts"] = map[string]any{"short-id": sid}
	}
	if fp, ok := fpFromQuery(parts.query); ok {
		raw["client-fingerprint"] = fp
	}
	n := &domain.NormalizedNode{
		Protocol:           protocol,
		Server:             parts.host,
		Port:               parts.port,
		Credentials:        credentials,
		Transport:          transport,
		TLS:                tls,
		DisplayName:        displayName(parts.fragment),
		SourceContext:      ctx,
		RawConfigReference: marshalNoEscape(raw),
	}
	rebuildRaw(n)
	return n
}

func marshalNoEscape(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

// rebuildRaw rebuilds the persisted Clash-shaped payload from normalized fields.
func rebuildRaw(n *domain.NormalizedNode) {
	var obj map[string]any
	if err := json.Unmarshal([]byte(n.RawConfigReference), &obj); err != nil {
		return
	}
	if n.Transport != nil {
		obj["network"] = n.Transport.Kind
		if n.Transport.Kind == "ws" {
			ws := map[string]any{}
			if n.Transport.Path != nil {
				ws["path"] = *n.Transport.Path
			}
			if n.Transport.Host != nil {
				ws["headers"] = map[string]any{"Host": *n.Transport.Host}
			}
			if len(ws) > 0 {
				obj["ws-opts"] = ws
			}
		} else if n.Transport.Kind == "grpc" && n.Transport.ServiceName != nil {
			obj["grpc-opts"] = map[string]any{"grpc-service-name": *n.Transport.ServiceName}
		}
	}
	if n.TLS != nil {
		obj["tls"] = n.TLS.Enabled
		if n.TLS.SNI != nil {
			obj["servername"] = *n.TLS.SNI
		}
		if len(n.TLS.ALPN) > 0 {
			obj["alpn"] = n.TLS.ALPN
		}
		if n.TLS.Reality != nil {
			ro := map[string]any{}
			if existing := asMap(obj["reality-opts"]); existing != nil {
				for k, v := range existing {
					ro[k] = v
				}
			}
			ro["public-key"] = *n.TLS.Reality
			obj["reality-opts"] = ro
		}
	}
	switch n.Credentials.Kind {
	case domain.CredentialUUID:
		obj["uuid"] = n.Credentials.UUID
	case domain.CredentialPassword:
		obj["password"] = n.Credentials.Password
	case domain.CredentialTUIC:
		obj["uuid"] = n.Credentials.UUID
		obj["password"] = n.Credentials.Password
	case domain.CredentialUsernamePassword:
		obj["username"] = n.Credentials.Username
		obj["password"] = n.Credentials.Password
	}
	n.RawConfigReference = marshalNoEscape(obj)
}

// ParseURILine parses one URI line. nil = unknown/unsupported/malformed.
func ParseURILine(line string, ctx domain.SourceContext) *domain.NormalizedNode {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "#") {
		return nil
	}
	scheme, rest, ok := strings.Cut(line, "://")
	if !ok {
		return nil
	}
	switch strings.ToLower(scheme) {
	case "ss":
		return parseSS(rest, ctx)
	case "vmess":
		return parseVmess(rest, ctx)
	case "vless":
		return parseVless(rest, ctx)
	case "trojan":
		return parseTrojan(rest, ctx)
	case "hysteria2", "hy2":
		return parseHysteria2(rest, ctx)
	case "tuic":
		return parseTuic(rest, ctx)
	case "socks5", "socks":
		return parseSocks5(rest, ctx)
	case "http":
		return parseHTTP(rest, ctx)
	default:
		return nil
	}
}

func parseSS(rest string, ctx domain.SourceContext) *domain.NormalizedNode {
	userinfo, hostport, ok := strings.Cut(rest, "@")
	if !ok {
		return nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(pctDecode(userinfo))
	if err != nil {
		return nil
	}
	cipher, password, ok := strings.Cut(string(decoded), ":")
	if !ok {
		return nil
	}
	parts, ok := splitURL(hostport)
	if !ok {
		return nil
	}
	parts.userinfo = nil
	if parts.port == 0 {
		parts.port = 443
	}
	n := buildNode("ss", parts, domain.Credential{Kind: domain.CredentialPassword, Password: password}, ctx)
	if n == nil {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(n.RawConfigReference), &obj); err == nil {
		obj["cipher"] = cipher
		n.RawConfigReference = marshalNoEscape(obj)
	}
	n.Transport = nil
	n.TLS = nil
	return n
}

func parseVmess(rest string, ctx domain.SourceContext) *domain.NormalizedNode {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(rest))
	if err != nil {
		decoded, err = base64.RawURLEncoding.DecodeString(strings.TrimSpace(rest))
		if err != nil {
			return nil
		}
	}
	var v map[string]any
	if err := json.Unmarshal(decoded, &v); err != nil {
		return nil
	}
	uuid, ok := getStr(v, "id")
	if !ok {
		return nil
	}
	server, ok := getStr(v, "add")
	if !ok {
		return nil
	}
	portStr, ok := getStr(v, "port")
	if !ok {
		return nil
	}
	port, err := parseUint16(portStr)
	if err != nil {
		return nil
	}
	net, _ := getStr(v, "net")
	if net == "" {
		net = "tcp"
	}
	tlsStr, _ := getStr(v, "tls")
	tlsOn := tlsStr == "tls"
	sni, sniOK := getStr(v, "sni")
	if sni == "" {
		sniOK = false
	}
	var wsPath, wsHost *string
	if net == "ws" {
		if p, ok := getStr(v, "path"); ok && p != "" {
			wsPath = &p
		}
	}
	if h, ok := getStr(v, "host"); ok && h != "" {
		wsHost = &h
	}
	var transport *domain.Transport
	if net != "tcp" {
		transport = &domain.Transport{Kind: net, Path: wsPath, Host: wsHost}
	}
	var alpn []string
	if a, ok := getStr(v, "alpn"); ok && a != "" {
		alpn = strings.Split(a, ",")
	}
	fp, fpOK := getStr(v, "fp")
	if fp == "" {
		fpOK = false
	}
	var tls *domain.TLSSettings
	if tlsOn || sniOK || len(alpn) > 0 {
		tls = &domain.TLSSettings{Enabled: tlsOn, ALPN: alpn}
		if sniOK {
			tls.SNI = &sni
		}
	}
	aid := 0
	if a, ok := getStr(v, "aid"); ok {
		aid = atoiSafe(a)
	}
	scy, _ := getStr(v, "scy")
	if scy == "" {
		scy = "auto"
	}
	raw := map[string]any{
		"name": func() string { s, _ := getStr(v, "ps"); return s }(),
		"type": "vmess", "server": server, "port": port,
		"uuid": uuid, "alterId": aid, "cipher": scy, "network": net, "tls": tlsOn,
	}
	if fpOK {
		raw["client-fingerprint"] = fp
	}
	if len(alpn) > 0 {
		raw["alpn"] = alpn
	}
	n := &domain.NormalizedNode{
		Protocol: "vmess", Server: server, Port: port,
		Credentials: domain.Credential{Kind: domain.CredentialUUID, UUID: uuid},
		Transport:   transport,
		TLS:         tls,
		DisplayName: func() *string {
			s, ok := getStr(v, "ps")
			if ok {
				return &s
			}
			return nil
		}(),
		SourceContext:      ctx,
		RawConfigReference: marshalNoEscape(raw),
	}
	if n.Transport != nil && n.Transport.Path != nil {
		var obj map[string]any
		if err := json.Unmarshal([]byte(n.RawConfigReference), &obj); err == nil {
			obj["ws-opts"] = map[string]any{"path": *n.Transport.Path, "headers": map[string]any{"Host": strOr(n.Transport.Host)}}
			n.RawConfigReference = marshalNoEscape(obj)
		}
	}
	return n
}

func strOr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func atoiSafe(s string) int {
	n := 0
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0
		}
		n = n*10 + int(r-'0')
	}
	if neg {
		return -n
	}
	return n
}

func parseVless(rest string, ctx domain.SourceContext) *domain.NormalizedNode {
	userinfo, rest, ok := strings.Cut(rest, "@")
	if !ok {
		return nil
	}
	uuid := pctDecode(userinfo)
	if uuid == "" {
		return nil
	}
	parts, ok := splitURL(rest)
	if !ok {
		return nil
	}
	parts.userinfo = nil
	n := buildNode("vless", parts, domain.Credential{Kind: domain.CredentialUUID, UUID: uuid}, ctx)
	if n == nil {
		return nil
	}
	if flow, ok := qGet(parts.query, "flow"); ok {
		var obj map[string]any
		if err := json.Unmarshal([]byte(n.RawConfigReference), &obj); err == nil {
			obj["flow"] = flow
			n.RawConfigReference = marshalNoEscape(obj)
		}
	}
	return n
}

func parseTrojan(rest string, ctx domain.SourceContext) *domain.NormalizedNode {
	userinfo, rest, ok := strings.Cut(rest, "@")
	if !ok {
		return nil
	}
	password := pctDecode(userinfo)
	if password == "" {
		return nil
	}
	parts, ok := splitURL(rest)
	if !ok {
		return nil
	}
	parts.userinfo = nil
	return buildNode("trojan", parts, domain.Credential{Kind: domain.CredentialPassword, Password: password}, ctx)
}

func parseHysteria2(rest string, ctx domain.SourceContext) *domain.NormalizedNode {
	userinfo, rest, ok := strings.Cut(rest, "@")
	if !ok {
		return nil
	}
	password := pctDecode(userinfo)
	if password == "" {
		return nil
	}
	parts, ok := splitURL(rest)
	if !ok {
		return nil
	}
	parts.userinfo = nil
	n := buildNode("hysteria2", parts, domain.Credential{Kind: domain.CredentialPassword, Password: password}, ctx)
	if n == nil {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(n.RawConfigReference), &obj); err == nil {
		if o, ok := qGet(parts.query, "obfs"); ok {
			obj["obfs"] = o
		}
		if p, ok := qGet(parts.query, "obfs-password"); ok {
			obj["obfs-password"] = p
		}
		if v, ok := qGet(parts.query, "insecure"); ok && v == "1" {
			obj["skip-cert-verify"] = true
		}
		n.RawConfigReference = marshalNoEscape(obj)
	}
	return n
}

func parseTuic(rest string, ctx domain.SourceContext) *domain.NormalizedNode {
	userinfo, rest, ok := strings.Cut(rest, "@")
	if !ok {
		return nil
	}
	uuid, password, ok := strings.Cut(userinfo, ":")
	if !ok {
		return nil
	}
	parts, ok := splitURL(rest)
	if !ok {
		return nil
	}
	parts.userinfo = nil
	n := buildNode("tuic", parts, domain.Credential{Kind: domain.CredentialTUIC, UUID: pctDecode(uuid), Password: pctDecode(password)}, ctx)
	if n == nil {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(n.RawConfigReference), &obj); err == nil {
		if c, ok := qGet(parts.query, "congestion_control"); ok {
			obj["congestion-controller"] = c
		}
		if m, ok := qGet(parts.query, "udp_relay_mode"); ok {
			obj["udp-relay-mode"] = m
		}
		n.RawConfigReference = marshalNoEscape(obj)
	}
	return n
}

func parseSocks5(rest string, ctx domain.SourceContext) *domain.NormalizedNode {
	return parseUserPass("socks5", rest, ctx)
}

func parseHTTP(rest string, ctx domain.SourceContext) *domain.NormalizedNode {
	return parseUserPass("http", rest, ctx)
}

func parseUserPass(protocol, rest string, ctx domain.SourceContext) *domain.NormalizedNode {
	userinfo := ""
	hostport := rest
	if u, h, ok := strings.Cut(rest, "@"); ok {
		userinfo = pctDecode(u)
		hostport = h
	}
	username, password, _ := strings.Cut(userinfo, ":")
	if username == "" && password == "" {
		return nil
	}
	parts, ok := splitURL(hostport)
	if !ok {
		return nil
	}
	parts.userinfo = nil
	return buildNode(protocol, parts, domain.Credential{Kind: domain.CredentialUsernamePassword, Username: username, Password: password}, ctx)
}

// ParseURIList parses a URI-list subscription body.
func ParseURIList(text string, ctx domain.SourceContext) []domain.NormalizedNode {
	nodes := []domain.NormalizedNode{}
	for _, line := range strings.Split(text, "\n") {
		if n := ParseURILine(line, ctx); n != nil {
			if n.NetworkOptions == nil {
				var obj map[string]any
				if err := json.Unmarshal([]byte(n.RawConfigReference), &obj); err == nil {
					n.NetworkOptions = ConnectionOptions(n.Protocol, obj)
				}
			}
			nodes = append(nodes, *n)
		}
	}
	return nodes
}

// LooksLikeURIList reports whether every non-empty/non-comment line starts with scheme://.
func LooksLikeURIList(text string) bool {
	sawAny := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		sawAny = true
		scheme, rest, ok := strings.Cut(line, "://")
		if !ok || rest == "" || len(scheme) > 16 {
			return false
		}
		for _, r := range scheme {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '+') {
				return false
			}
		}
	}
	return sawAny
}

var errBadPort = &AdapterError{Kind: "bad_port"}
