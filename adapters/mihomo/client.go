// Package mihomo is a production host integration for Mihomo. It exposes the
// controller API, per-path SOCKS dialing and a continuous agent that replaces a
// Selector group's native url-test/fallback choice with Phlogo recommendations.
package mihomo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Proxy is one entry from GET /proxies. Groups carry All and Now; leaf proxies
// usually carry only Type.
type Proxy struct {
	Type string   `json:"type"`
	Now  string   `json:"now"`
	All  []string `json:"all"`
}

// Client talks to a Mihomo external controller.
type Client struct {
	base   string
	secret string
	http   *http.Client
}

// NewClient creates a controller client. base may omit the scheme.
func NewClient(base, secret string) *Client {
	base = strings.TrimRight(base, "/")
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	return &Client{base: base, secret: secret, http: &http.Client{Timeout: 10 * time.Second}}
}

func (c *Client) request(ctx context.Context, method, path string, body []byte) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, strings.NewReader(string(body)))
	if err != nil {
		return nil, 0, err
	}
	if c.secret != "" {
		req.Header.Set("Authorization", "Bearer "+c.secret)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("mihomo api %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return raw, resp.StatusCode, fmt.Errorf("mihomo api %s %s: status %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return raw, resp.StatusCode, nil
}

// Proxies returns the full proxy/group map.
func (c *Client) Proxies(ctx context.Context) (map[string]Proxy, error) {
	raw, _, err := c.request(ctx, http.MethodGet, "/proxies", nil)
	if err != nil {
		return nil, err
	}
	var env struct {
		Proxies map[string]Proxy `json:"proxies"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("decode /proxies: %w", err)
	}
	return env.Proxies, nil
}

// Version returns the controller version string.
func (c *Client) Version(ctx context.Context) (string, error) {
	raw, _, err := c.request(ctx, http.MethodGet, "/version", nil)
	if err != nil {
		return "", err
	}
	var v struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	return v.Version, nil
}

// Select switches a Selector group and verifies the reported selection.
func (c *Client) Select(ctx context.Context, group, node string) error {
	body, err := json.Marshal(map[string]string{"name": node})
	if err != nil {
		return err
	}
	path := "/proxies/" + url.PathEscape(group)
	if _, _, err := c.request(ctx, http.MethodPut, path, body); err != nil {
		return err
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		proxies, err := c.Proxies(ctx)
		if err == nil {
			if info, ok := proxies[group]; ok && info.Now == node {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("selection of %q in group %q was not confirmed", node, group)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Current returns the group's current selection.
func (c *Client) Current(ctx context.Context, group string) (string, error) {
	proxies, err := c.Proxies(ctx)
	if err != nil {
		return "", err
	}
	info, ok := proxies[group]
	if !ok {
		return "", fmt.Errorf("group %q not found", group)
	}
	return info.Now, nil
}

var groupTypes = map[string]bool{
	"Selector": true, "URLTest": true, "Fallback": true, "LoadBalance": true, "Relay": true,
}

// ChooseGroup returns the requested Selector group or the largest non-GLOBAL
// Selector group when requested is empty.
func ChooseGroup(proxies map[string]Proxy, requested string) (string, Proxy, error) {
	if requested != "" {
		info, ok := proxies[requested]
		if !ok {
			return "", Proxy{}, fmt.Errorf("group %q not found", requested)
		}
		if info.Type != "Selector" {
			return "", Proxy{}, fmt.Errorf("group %q is %s, not Selector", requested, info.Type)
		}
		return requested, info, nil
	}
	bestName := ""
	best := Proxy{}
	for name, info := range proxies {
		if info.Type != "Selector" || name == "GLOBAL" {
			continue
		}
		if len(info.All) > len(best.All) {
			bestName, best = name, info
		}
	}
	if bestName == "" {
		return "", Proxy{}, errors.New("no non-GLOBAL Selector group found")
	}
	return bestName, best, nil
}

// LeafCandidates filters a group's members down to real proxy nodes. Group
// members, DIRECT/REJECT and the caller's exclude regexp are skipped.
func LeafCandidates(group Proxy, proxies map[string]Proxy, include, exclude *regexp.Regexp, limit int) []string {
	out := []string{}
	for _, name := range group.All {
		info, ok := proxies[name]
		if !ok {
			continue
		}
		if groupTypes[info.Type] || info.Type == "Direct" || info.Type == "Reject" {
			continue
		}
		if exclude != nil && exclude.MatchString(name) {
			continue
		}
		if include != nil && !include.MatchString(name) {
			continue
		}
		out = append(out, name)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}
