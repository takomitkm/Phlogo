package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/engine"
	"github.com/takomitkm/PhlogoGnosis/internal/socks"
)

type proxyInfo struct {
	Type string   `json:"type"`
	Now  string   `json:"now"`
	All  []string `json:"all"`
}

type proxiesEnvelope struct {
	Proxies map[string]proxyInfo `json:"proxies"`
}

type mihomoAPI struct {
	base   string
	secret string
	client *http.Client
}

func newMihomoAPI(base, secret string) *mihomoAPI {
	base = strings.TrimRight(base, "/")
	if !strings.Contains(base, "://") {
		base = "http://" + base
	}
	return &mihomoAPI{base: base, secret: secret, client: &http.Client{Timeout: 10 * time.Second}}
}

func (a *mihomoAPI) request(ctx context.Context, method, path string, body []byte) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, strings.NewReader(string(body)))
	if err != nil {
		return nil, 0, err
	}
	if a.secret != "" {
		req.Header.Set("Authorization", "Bearer "+a.secret)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("mihomo api %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return raw, resp.StatusCode, fmt.Errorf("mihomo api %s %s: status %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return raw, resp.StatusCode, nil
}

func (a *mihomoAPI) Proxies(ctx context.Context) (map[string]proxyInfo, error) {
	raw, _, err := a.request(ctx, http.MethodGet, "/proxies", nil)
	if err != nil {
		return nil, err
	}
	var env proxiesEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("decode /proxies: %w", err)
	}
	return env.Proxies, nil
}

func (a *mihomoAPI) Version(ctx context.Context) (string, error) {
	raw, _, err := a.request(ctx, http.MethodGet, "/version", nil)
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

// Select switches a Selector group to node and verifies the reported selection.
func (a *mihomoAPI) Select(ctx context.Context, group, node string) error {
	body, err := json.Marshal(map[string]string{"name": node})
	if err != nil {
		return err
	}
	path := "/proxies/" + url.PathEscape(group)
	if _, _, err := a.request(ctx, http.MethodPut, path, body); err != nil {
		return err
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		proxies, err := a.Proxies(ctx)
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

var groupTypes = map[string]bool{
	"Selector": true, "URLTest": true, "Fallback": true, "LoadBalance": true, "Relay": true,
}

func chooseGroup(proxies map[string]proxyInfo, requested string) (string, proxyInfo, error) {
	if requested != "" {
		info, ok := proxies[requested]
		if !ok {
			return "", proxyInfo{}, fmt.Errorf("group %q not found", requested)
		}
		if info.Type != "Selector" {
			return "", proxyInfo{}, fmt.Errorf("group %q is %s, not Selector; manual selection is required", requested, info.Type)
		}
		return requested, info, nil
	}
	bestName := ""
	best := proxyInfo{}
	for name, info := range proxies {
		if info.Type != "Selector" || name == "GLOBAL" {
			continue
		}
		if len(info.All) > len(best.All) {
			bestName, best = name, info
		}
	}
	if bestName == "" {
		return "", proxyInfo{}, errors.New("no non-GLOBAL Selector group found; pass -group")
	}
	return bestName, best, nil
}

func leafCandidates(group proxyInfo, proxies map[string]proxyInfo, include, exclude *regexp.Regexp, limit int) []string {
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

func buildMihomoPaths(nodes []string, group string, target domain.TargetScope, generation uint64, now time.Time) ([]domain.PathInstance, map[domain.PathID]string, error) {
	paths := make([]domain.PathInstance, 0, len(nodes))
	byID := map[domain.PathID]string{}
	for _, node := range nodes {
		entry := domain.EntryInterface{Kind: domain.EntryKindHost, Name: "mihomo:" + group + "/" + node}
		tpl := domain.PathTemplate{ID: "mihomo-e2e", Name: node, Entry: entry, Transport: domain.Transport{Kind: "tcp"}}
		constraints := domain.PathConstraints{"mihomo_group": group, "mihomo_node": node}
		path, err := domain.NewPathInstance(tpl, target, constraints, "mihomo:"+node, generation, now)
		if err != nil {
			return nil, nil, err
		}
		path.Capabilities = map[string]bool{"stream": true, "packet": false}
		paths = append(paths, path)
		byID[path.ID] = node
	}
	return paths, byID, nil
}

type mihomoHost struct {
	api     *mihomoAPI
	group   string
	paths   []domain.PathInstance
	byID    map[domain.PathID]string
	socks   string
	user    string
	pass    string
	timeout time.Duration

	mu           sync.Mutex
	lastSelected string
}

func newMihomoHost(api *mihomoAPI, group string, paths []domain.PathInstance, byID map[domain.PathID]string, socks, user, pass string, timeout time.Duration) *mihomoHost {
	return &mihomoHost{api: api, group: group, paths: paths, byID: byID, socks: socks, user: user, pass: pass, timeout: timeout}
}

func (h *mihomoHost) Identity() engine.Identity {
	return engine.Identity{Name: "mihomo-e2e", Version: toolVersion}
}

func (h *mihomoHost) Capabilities() engine.Capabilities {
	return engine.Capabilities{
		engine.CapPathCatalog: true, engine.CapPathStreamDial: true, engine.CapPathPacketDial: true,
	}
}

func (h *mihomoHost) Generation(context.Context) (uint64, string, error) {
	return 1, "mihomo-e2e", nil
}

func (h *mihomoHost) Paths(context.Context) ([]domain.PathInstance, error) {
	return append([]domain.PathInstance(nil), h.paths...), nil
}

// DialStream selects the path's node in the Mihomo group and opens a SOCKS5
// connection through the mixed port. The selection is held until the SOCKS
// handshake completes, so another path cannot change the group mid-handshake.
func (h *mihomoHost) DialStream(ctx context.Context, pathID domain.PathID, network, address string) (net.Conn, error) {
	node, ok := h.byID[pathID]
	if !ok {
		return nil, fmt.Errorf("unknown path %s", pathID)
	}
	if network == "" {
		network = "tcp"
	}
	h.mu.Lock()
	if err := h.api.Select(ctx, h.group, node); err != nil {
		h.mu.Unlock()
		return nil, err
	}
	conn, err := dialSOCKS5(ctx, h.socks, address, h.user, h.pass, h.timeout)
	h.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("socks5 through %q: %w", node, err)
	}
	return conn, nil
}

func (h *mihomoHost) DialPacket(ctx context.Context, pathID domain.PathID, network, address string) (net.PacketConn, error) {
	node, ok := h.byID[pathID]
	if !ok {
		return nil, fmt.Errorf("unknown path %s", pathID)
	}
	h.mu.Lock()
	if err := h.api.Select(ctx, h.group, node); err != nil {
		h.mu.Unlock()
		return nil, err
	}
	conn, err := socks.DialPacket(ctx, h.socks, address, h.user, h.pass, h.timeout)
	h.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("socks5 udp through %q: %w", node, err)
	}
	return conn, nil
}

// dialSOCKS5 implements the client side of SOCKS5 CONNECT.
func dialSOCKS5(ctx context.Context, proxyAddr, targetAddr, user, pass string, timeout time.Duration) (net.Conn, error) {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	conn, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", proxyAddr)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = conn.Close()
		}
	}()
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetDeadline(deadline)
	watcherDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-watcherDone:
		}
	}()
	defer close(watcherDone)

	methods := []byte{0x00}
	if user != "" || pass != "" {
		methods = []byte{0x00, 0x02}
	}
	if _, err := conn.Write([]byte{0x05, byte(len(methods))}); err == nil {
		_, err = conn.Write(methods)
	}
	if err != nil {
		return nil, err
	}
	var resp [2]byte
	if _, err := io.ReadFull(conn, resp[:]); err != nil {
		return nil, err
	}
	if resp[0] != 0x05 {
		return nil, fmt.Errorf("socks5: bad version %d", resp[0])
	}
	switch resp[1] {
	case 0x00:
	case 0x02:
		if err := socks5Auth(conn, user, pass); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("socks5: no acceptable auth method (0x%02x)", resp[1])
	}
	if err := socks5Connect(conn, targetAddr); err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	ok = true
	return conn, nil
}

func socks5Auth(conn net.Conn, user, pass string) error {
	if len(user) > 255 || len(pass) > 255 {
		return errors.New("socks5: credentials too long")
	}
	msg := []byte{0x01, byte(len(user))}
	msg = append(msg, []byte(user)...)
	msg = append(msg, byte(len(pass)))
	msg = append(msg, []byte(pass)...)
	if _, err := conn.Write(msg); err != nil {
		return err
	}
	var resp [2]byte
	if _, err := io.ReadFull(conn, resp[:]); err != nil {
		return err
	}
	if resp[1] != 0x00 {
		return fmt.Errorf("socks5: authentication failed (status 0x%02x)", resp[1])
	}
	return nil
}

func socks5Connect(conn net.Conn, targetAddr string) error {
	host, portStr, err := net.SplitHostPort(targetAddr)
	if err != nil {
		return fmt.Errorf("socks5: invalid target %q: %w", targetAddr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("socks5: invalid port %q", portStr)
	}
	req := []byte{0x05, 0x01, 0x00}
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			req = append(req, 0x01)
			req = append(req, v4...)
		} else {
			req = append(req, 0x04)
			req = append(req, ip.To16()...)
		}
	} else {
		if len(host) > 255 {
			return errors.New("socks5: target host too long")
		}
		req = append(req, 0x03, byte(len(host)))
		req = append(req, []byte(host)...)
	}
	req = binary.BigEndian.AppendUint16(req, uint16(port))
	if _, err := conn.Write(req); err != nil {
		return err
	}
	var head [4]byte
	if _, err := io.ReadFull(conn, head[:]); err != nil {
		return err
	}
	if head[0] != 0x05 {
		return fmt.Errorf("socks5: bad reply version %d", head[0])
	}
	if head[1] != 0x00 {
		return fmt.Errorf("socks5: connect failed (reply 0x%02x)", head[1])
	}
	switch head[3] {
	case 0x01:
		_, err = io.ReadFull(conn, make([]byte, 4+2))
	case 0x04:
		_, err = io.ReadFull(conn, make([]byte, 16+2))
	case 0x03:
		var l [1]byte
		if _, err = io.ReadFull(conn, l[:]); err == nil {
			_, err = io.ReadFull(conn, make([]byte, int(l[0])+2))
		}
	default:
		return fmt.Errorf("socks5: unknown address type 0x%02x", head[3])
	}
	return err
}
