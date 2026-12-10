// Package xray is a production selection integration for Xray-core. Xray has no
// per-path SOCKS dialer; the agent therefore measures through one SOCKS inbound
// per node and applies the recommendation with `xray api bo` (balancer override).
package xray

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// Node is one selected VLESS outbound.
type Node struct {
	Label string `json:"label"`
	Tag   string `json:"tag"`
	Socks string `json:"socks"`
	Type  string `json:"type"`
}

// MapFile is the static per-node SOCKS map used by the agent.
type MapFile struct {
	Core  string `json:"core"`
	Nodes []Node `json:"nodes"`
}

type uriNode struct {
	tag      string
	uuid     string
	address  string
	port     int
	security string
	network  string
	sni      string
	fp       string
	host     string
	path     string
	flow     string
	service  string
	pbk      string
	sid      string
	spx      string
}

// DecodeURIList accepts the base64-encoded URI list emitted by the old Sub-Store
// converter (target=v2ray) or a plain URI list.
func DecodeURIList(raw []byte) ([]string, error) {
	text := strings.TrimSpace(string(raw))
	if decoded, err := base64.StdEncoding.DecodeString(text); err == nil && strings.Contains(string(decoded), "://") {
		text = string(decoded)
	}
	lines := []string{}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "vless://") {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return nil, errors.New("no vless:// URIs found")
	}
	return lines, nil
}

func parseVLESS(line string) (uriNode, error) {
	u, err := url.Parse(line)
	if err != nil {
		return uriNode{}, err
	}
	q := u.Query()
	port := 443
	if p := u.Port(); p != "" {
		port, err = strconv.Atoi(p)
		if err != nil {
			return uriNode{}, err
		}
	}
	node := uriNode{
		uuid: u.User.Username(), address: u.Hostname(), port: port,
		security: q.Get("security"), network: q.Get("type"),
		sni: q.Get("sni"), fp: q.Get("fp"), host: q.Get("host"),
		path: q.Get("path"), flow: q.Get("flow"), service: q.Get("serviceName"),
		pbk: q.Get("pbk"), sid: q.Get("sid"), spx: q.Get("spx"),
	}
	if node.security == "" {
		node.security = "none"
	}
	if node.network == "" {
		node.network = "tcp"
	}
	if node.sni == "" {
		node.sni = node.address
	}
	if node.uuid == "" || node.address == "" || node.port < 1 {
		return uriNode{}, errors.New("vless URI missing uuid/address/port")
	}
	return node, nil
}

func outboundFor(node uriNode, tag string) map[string]any {
	user := map[string]any{"id": node.uuid, "encryption": "none"}
	if node.flow != "" {
		user["flow"] = node.flow
	}
	out := map[string]any{
		"tag": tag, "protocol": "vless",
		"settings": map[string]any{"vnext": []map[string]any{{
			"address": node.address, "port": node.port, "users": []map[string]any{user},
		}}},
	}
	stream := map[string]any{"network": node.network}
	switch node.security {
	case "tls":
		tls := map[string]any{"serverName": node.sni, "allowInsecure": false}
		if node.fp != "" {
			tls["fingerprint"] = node.fp
		}
		stream["security"] = "tls"
		stream["tlsSettings"] = tls
	case "reality":
		reality := map[string]any{"serverName": node.sni, "fingerprint": node.fp, "publicKey": node.pbk, "shortId": node.sid}
		if node.spx != "" {
			reality["spiderX"] = node.spx
		}
		stream["security"] = "reality"
		stream["realitySettings"] = reality
	}
	switch node.network {
	case "ws":
		ws := map[string]any{"path": node.path}
		if node.host != "" {
			ws["headers"] = map[string]string{"Host": node.host}
		}
		if node.path == "" {
			ws["path"] = "/"
		}
		stream["wsSettings"] = ws
	case "grpc":
		stream["grpcSettings"] = map[string]any{"serviceName": node.service}
	}
	out["streamSettings"] = stream
	return out
}

// Derive builds a runnable Xray config with one measurement SOCKS inbound per
// node and a balancer for the live inbound. It returns the selected nodes.
func Derive(uriPath, configPath, mapPath, liveGroup, core string, livePort, measureBase, apiPort int, limit int, excludePattern string) ([]Node, error) {
	raw, err := os.ReadFile(uriPath)
	if err != nil {
		return nil, err
	}
	lines, err := DecodeURIList(raw)
	if err != nil {
		return nil, err
	}
	var exclude *regexp.Regexp
	if excludePattern != "" {
		if exclude, err = regexp.Compile(excludePattern); err != nil {
			return nil, err
		}
	}
	unique := map[string]bool{}
	nodes := []Node{}
	outbounds := []map[string]any{}
	for _, line := range lines {
		node, err := parseVLESS(line)
		if err != nil {
			continue
		}
		if node.network != "tcp" && node.network != "ws" && node.network != "grpc" {
			continue
		}
		key := fmt.Sprintf("%s|%s|%d|%s|%s|%s|%s", node.uuid, node.address, node.port, node.security, node.network, node.path, node.host)
		if unique[key] {
			continue
		}
		unique[key] = true
		label := fmt.Sprintf("node-%02d", len(nodes)+1)
		if exclude != nil && exclude.MatchString(label) {
			continue
		}
		tag := label
		nodes = append(nodes, Node{Label: label, Tag: tag, Socks: fmt.Sprintf("127.0.0.1:%d", measureBase+len(nodes)), Type: "vless"})
		outbounds = append(outbounds, outboundFor(node, tag))
		if limit > 0 && len(nodes) >= limit {
			break
		}
	}
	if len(nodes) == 0 {
		return nil, errors.New("no supported vless nodes selected")
	}
	inbounds := []map[string]any{
		{"tag": "api", "listen": "127.0.0.1", "port": apiPort, "protocol": "dokodemo-door", "settings": map[string]any{"address": "127.0.0.1"}},
		{"tag": "live-in", "listen": "127.0.0.1", "port": livePort, "protocol": "socks", "settings": map[string]any{"auth": "noauth", "udp": true}},
	}
	rules := []map[string]any{
		{"type": "field", "inboundTag": []string{"api"}, "outboundTag": "api"},
		{"type": "field", "inboundTag": []string{"live-in"}, "balancerTag": liveGroup},
	}
	for i, node := range nodes {
		inTag := fmt.Sprintf("measure-%02d", i+1)
		inbounds = append(inbounds, map[string]any{
			"tag": inTag, "listen": "127.0.0.1", "port": measureBase + i,
			"protocol": "socks", "settings": map[string]any{"auth": "noauth", "udp": true},
		})
		rules = append(rules, map[string]any{"type": "field", "inboundTag": []string{inTag}, "outboundTag": node.Tag})
	}
	config := map[string]any{
		"log":       map[string]any{"loglevel": "warning"},
		"api":       map[string]any{"tag": "api", "services": []string{"RoutingService"}},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"routing": map[string]any{
			"rules": rules,
			"balancers": []map[string]any{{
				"tag": liveGroup, "selector": []string{"node-"},
				"strategy": map[string]any{"type": "roundRobin"},
			}},
		},
	}
	cfgRaw, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return nil, err
	}
	mapRaw, err := json.MarshalIndent(MapFile{Core: core, Nodes: nodes}, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(configPath, append(cfgRaw, '\n'), 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(mapPath, append(mapRaw, '\n'), 0o600); err != nil {
		return nil, err
	}
	return nodes, nil
}
