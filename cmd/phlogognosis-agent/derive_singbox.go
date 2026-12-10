package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
)

type converterDoc struct {
	Outbounds []map[string]any `json:"outbounds"`
	Endpoints []map[string]any `json:"endpoints"`
}

// deriveSingboxAgent turns converter output into a runnable sing-box config with
// a live selector, a measurement selector, two SOCKS inbounds and a Clash API.
// It returns the number of selected proxy nodes.
func deriveSingboxAgent(srcPath, dstPath, liveGroup, measureGroup string, livePort, measurePort, apiPort int, secret string, limit int, excludePattern string) (int, error) {
	raw, err := os.ReadFile(srcPath)
	if err != nil {
		return 0, err
	}
	var src converterDoc
	if err := json.Unmarshal(raw, &src); err != nil {
		return 0, fmt.Errorf("decode converter output: %w", err)
	}
	if len(src.Outbounds) == 0 {
		return 0, errors.New("converter output has no outbounds")
	}
	if liveGroup == "" || measureGroup == "" || liveGroup == measureGroup {
		return 0, errors.New("live and measure groups must be non-empty and distinct")
	}
	if livePort < 1 || measurePort < 1 || apiPort < 1 || livePort == measurePort {
		return 0, errors.New("invalid or duplicate ports")
	}
	if secret == "" {
		return 0, errors.New("secret is required")
	}
	var exclude *regexp.Regexp
	if excludePattern != "" {
		if exclude, err = regexp.Compile(excludePattern); err != nil {
			return 0, err
		}
	}
	selected := []map[string]any{}
	tags := []string{}
	seen := map[string]bool{}
	for _, outbound := range src.Outbounds {
		tag, _ := outbound["tag"].(string)
		typ, _ := outbound["type"].(string)
		if tag == "" || seen[tag] {
			continue
		}
		switch typ {
		case "selector", "urltest", "fallback", "loadbalance", "direct", "reject", "block":
			continue
		}
		if exclude != nil && exclude.MatchString(tag) {
			continue
		}
		seen[tag] = true
		selected = append(selected, outbound)
		tags = append(tags, tag)
		if limit > 0 && len(selected) >= limit {
			break
		}
	}
	if len(selected) == 0 {
		return 0, errors.New("no proxy outbounds selected")
	}
	for _, outbound := range selected {
		cleanLegacyTLS(outbound)
	}
	selector := func(tag string) map[string]any {
		return map[string]any{"type": "selector", "tag": tag, "outbounds": tags, "default": tags[0]}
	}
	outbounds := append([]map[string]any{}, selected...)
	outbounds = append(outbounds, selector(liveGroup), selector(measureGroup), map[string]any{"type": "direct", "tag": "direct"})
	config := map[string]any{
		"log": map[string]any{"level": "info"},
		"inbounds": []map[string]any{
			{"type": "socks", "tag": "live-in", "listen": "127.0.0.1", "listen_port": livePort},
			{"type": "socks", "tag": "measure-in", "listen": "127.0.0.1", "listen_port": measurePort},
		},
		"outbounds": outbounds,
		"route": map[string]any{
			"rules": []map[string]any{
				{"inbound": []string{"live-in"}, "outbound": liveGroup},
				{"inbound": []string{"measure-in"}, "outbound": measureGroup},
			},
			"final": "direct",
		},
		"experimental": map[string]any{
			"clash_api": map[string]any{"external_controller": fmt.Sprintf("127.0.0.1:%d", apiPort), "secret": secret},
		},
	}
	if len(src.Endpoints) > 0 {
		config["endpoints"] = src.Endpoints
	}
	rawOut, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(dstPath, append(rawOut, '\n'), 0o600); err != nil {
		return 0, err
	}
	return len(selected), nil
}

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
