package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
)

type converterOutput struct {
	Outbounds []map[string]any `json:"outbounds"`
	Endpoints []map[string]any `json:"endpoints"`
}

// runBuildSingbox converts the old Sub-Store sidecar output (sing-box proxy
// outbounds) into a runnable sing-box configuration with one SOCKS inbound per
// selected node and a static map for phlogo-e2e -static.
func runBuildSingbox(o options) error {
	if o.buildSingbox == "" || o.outConfig == "" || o.outMap == "" {
		return errors.New("-build-singbox requires -out-config and -out-map")
	}
	raw, err := os.ReadFile(o.buildSingbox)
	if err != nil {
		return err
	}
	var conv converterOutput
	if err := json.Unmarshal(raw, &conv); err != nil {
		return fmt.Errorf("decode converter output: %w", err)
	}
	if len(conv.Outbounds) == 0 {
		return errors.New("converter output has no outbounds")
	}
	var exclude *regexp.Regexp
	if o.exclude != "" {
		if exclude, err = regexp.Compile(o.exclude); err != nil {
			return err
		}
	}
	selected := make([]map[string]any, 0)
	seenTags := map[string]bool{}
	for _, outbound := range conv.Outbounds {
		tag, _ := outbound["tag"].(string)
		typ, _ := outbound["type"].(string)
		if tag == "" || seenTags[tag] {
			continue
		}
		switch typ {
		case "selector", "urltest", "fallback", "loadbalance", "direct", "reject", "block":
			continue
		}
		if exclude != nil && exclude.MatchString(tag) {
			continue
		}
		seenTags[tag] = true
		selected = append(selected, outbound)
		if o.nodes > 0 && len(selected) >= o.nodes {
			break
		}
	}
	if len(selected) == 0 {
		return errors.New("no proxy outbounds selected")
	}
	inbounds := make([]map[string]any, 0, len(selected))
	rules := make([]map[string]any, 0, len(selected))
	staticNodes := make([]staticNode, 0, len(selected))
	for i, outbound := range selected {
		port := o.portBase + i
		label := fmt.Sprintf("node-%02d", i+1)
		inTag := fmt.Sprintf("in-%02d", i+1)
		inbounds = append(inbounds, map[string]any{
			"type": "socks", "tag": inTag, "listen": "127.0.0.1", "listen_port": port,
		})
		rules = append(rules, map[string]any{"inbound": []string{inTag}, "outbound": outbound["tag"]})
		staticNodes = append(staticNodes, staticNode{
			Label: label, Socks: fmt.Sprintf("127.0.0.1:%d", port), Type: fmt.Sprint(outbound["type"]),
		})
	}
	for _, outbound := range selected {
		cleanLegacyTLS(outbound)
	}
	outbounds := append([]map[string]any{}, selected...)
	outbounds = append(outbounds, map[string]any{"type": "direct", "tag": "direct"})
	config := map[string]any{
		"log":       map[string]any{"level": "info"},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"route":     map[string]any{"rules": rules, "final": "direct"},
	}
	if len(conv.Endpoints) > 0 {
		config["endpoints"] = conv.Endpoints
	}
	cfgRaw, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	mapRaw, err := json.MarshalIndent(staticMapFile{Core: o.coreLabel, Nodes: staticNodes}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(o.outConfig, append(cfgRaw, '\n'), 0o600); err != nil {
		return err
	}
	return os.WriteFile(o.outMap, append(mapRaw, '\n'), 0o600)
}

// cleanLegacyTLS removes fields that older converters emit but current sing-box
// rejects (for example tls.certificate_sha256).
func cleanLegacyTLS(value any) {
	switch v := value.(type) {
	case map[string]any:
		delete(v, "certificate_sha256")
		for _, child := range v {
			cleanLegacyTLS(child)
		}
	case []any:
		for _, child := range v {
			cleanLegacyTLS(child)
		}
	}
}
