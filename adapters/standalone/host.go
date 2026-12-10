// Package standalone is PhlogoGnosis's reference host. It builds real, direct network
// paths (optionally bound to a local address or an IP family) and implements the
// generic adapter's host contract. It never claims to validate proxy-tunnel
// end-to-end quality: every path it creates is a direct path.
package standalone

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/engine"
)

// Config is a standalone host configuration.
type Config struct {
	Generation uint64       `json:"generation"`
	Paths      []PathConfig `json:"paths"`
}

// PathConfig describes one real direct path.
type PathConfig struct {
	Name         string          `json:"name"`
	TargetHost   string          `json:"target_host"`
	TargetPort   uint16          `json:"target_port"`
	Entry        string          `json:"entry"`        // direct | interface:<name> | host:<name>
	Transport    string          `json:"transport"`    // tcp (default)
	Network      string          `json:"network"`      // tcp | tcp4 | tcp6
	LocalIP      string          `json:"local_ip"`     // optional source address bind
	Capabilities map[string]bool `json:"capabilities"` // stream/packet
}

// LoadConfig reads a JSON configuration file.
func LoadConfig(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("standalone: read config: %w", err)
	}
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, fmt.Errorf("standalone: parse config: %w", err)
	}
	return cfg, cfg.Validate()
}

// Validate checks the configuration.
func (c Config) Validate() error {
	if c.Generation == 0 {
		return errors.New("standalone: generation is required")
	}
	if len(c.Paths) == 0 {
		return errors.New("standalone: at least one path is required")
	}
	for _, p := range c.Paths {
		if p.Name == "" {
			return errors.New("standalone: path name is required")
		}
		if p.TargetHost == "" || p.TargetPort == 0 {
			return errors.New("standalone: each path needs target_host and target_port")
		}
		if _, err := parseEntry(p.Entry); err != nil {
			return err
		}
		switch p.Network {
		case "", "tcp", "tcp4", "tcp6":
		default:
			return fmt.Errorf("standalone: path %s has invalid network %q", p.Name, p.Network)
		}
		if p.LocalIP != "" && net.ParseIP(p.LocalIP) == nil {
			return fmt.Errorf("standalone: path %s has invalid local_ip %q", p.Name, p.LocalIP)
		}
	}
	return nil
}

func parseEntry(s string) (domain.EntryInterface, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "direct" {
		return domain.EntryInterface{Kind: domain.EntryKindDirect}, nil
	}
	if name, ok := strings.CutPrefix(s, "interface:"); ok {
		if strings.TrimSpace(name) == "" {
			return domain.EntryInterface{}, errors.New("standalone: interface entry needs a name")
		}
		return domain.EntryInterface{Kind: domain.EntryKindInterface, Name: name}, nil
	}
	if name, ok := strings.CutPrefix(s, "host:"); ok {
		if strings.TrimSpace(name) == "" {
			return domain.EntryInterface{}, errors.New("standalone: host entry needs a name")
		}
		return domain.EntryInterface{Kind: domain.EntryKindHost, Name: name}, nil
	}
	return domain.EntryInterface{}, fmt.Errorf("standalone: invalid entry %q", s)
}

// DialRecord is one real dial performed by a path.
type DialRecord struct {
	PathID    domain.PathID
	Network   string
	Address   string
	At        time.Time
	LocalAddr string
}

// Host is a reference host with real direct paths.
type Host struct {
	cfg       Config
	paths     map[domain.PathID]builtPath
	order     []domain.PathID
	revision  string
	mu        sync.Mutex
	dials     []DialRecord
	selection map[string]domain.PathID
}

type builtPath struct {
	path    domain.PathInstance
	network string
	localIP net.IP
}

// NewHost builds a host from a validated configuration.
func NewHost(cfg Config) (*Host, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	h := &Host{cfg: cfg, paths: map[domain.PathID]builtPath{}, revision: hex.EncodeToString(sum[:8]), selection: map[string]domain.PathID{}}
	now := time.Now().UTC()
	for _, pc := range cfg.Paths {
		entry, err := parseEntry(pc.Entry)
		if err != nil {
			return nil, err
		}
		transport := pc.Transport
		if transport == "" {
			transport = "tcp"
		}
		hop, err := domain.NewHop(domain.HopExit, domain.HopDescriptor{
			Protocol: domain.ProtocolOther, Endpoint: domain.Endpoint{Host: pc.TargetHost, Port: pc.TargetPort},
			IdentityKey: "standalone-direct",
		}, "", "direct")
		if err != nil {
			return nil, err
		}
		tpl := domain.PathTemplate{ID: "standalone-" + pc.Name, Name: pc.Name, Entry: entry, Hops: []domain.Hop{hop}, Transport: domain.Transport{Kind: transport}}
		target := domain.TargetScope{Kind: domain.TargetEndpoint, Endpoint: &domain.Endpoint{Host: pc.TargetHost, Port: pc.TargetPort}}
		// Source binding and family are structural: two paths that differ only in
		// local address or tcp4/tcp6 must not share a path ID.
		constraints := domain.PathConstraints{"standalone": "direct"}
		if pc.Network != "" {
			constraints["network"] = pc.Network
		}
		if pc.LocalIP != "" {
			constraints["local_ip"] = pc.LocalIP
		}
		path, err := domain.NewPathInstance(tpl, target, constraints, "standalone:"+pc.Name, cfg.Generation, now)
		if err != nil {
			return nil, err
		}
		caps := pc.Capabilities
		if caps == nil {
			caps = map[string]bool{"stream": true, "packet": true}
		}
		path.Capabilities = caps
		var localIP net.IP
		if pc.LocalIP != "" {
			localIP = net.ParseIP(pc.LocalIP)
		}
		h.paths[path.ID] = builtPath{path: path, network: pc.Network, localIP: localIP}
		h.order = append(h.order, path.ID)
	}
	return h, nil
}

// Identity implements generic.Host.
func (h *Host) Identity() engine.Identity {
	return engine.Identity{Name: "standalone-direct-host", Version: "1"}
}

// Capabilities implements generic.Host.
func (h *Host) Capabilities() engine.Capabilities {
	return engine.Capabilities{
		engine.CapPathCatalog: true, engine.CapPathStreamDial: true,
		engine.CapPathPacketDial: true,
	}
}

// Generation implements generic.Host.
func (h *Host) Generation(context.Context) (uint64, string, error) {
	return h.cfg.Generation, h.revision, nil
}

// Paths implements generic.Host.
func (h *Host) Paths(context.Context) ([]domain.PathInstance, error) {
	out := make([]domain.PathInstance, 0, len(h.order))
	for _, id := range h.order {
		out = append(out, h.paths[id].path)
	}
	return out, nil
}

// Path returns a built path by ID.
func (h *Host) Path(id domain.PathID) (domain.PathInstance, bool) {
	bp, ok := h.paths[id]
	return bp.path, ok
}

// DialStream dials the target directly (optionally with a bound local address).
// The address argument is the real target; this host has no proxy hop.
func (h *Host) DialStream(ctx context.Context, pathID domain.PathID, network, address string) (net.Conn, error) {
	bp, ok := h.paths[pathID]
	if !ok {
		return nil, fmt.Errorf("standalone: unknown path %s", pathID)
	}
	nw := network
	if nw == "" || (nw == "tcp" && bp.network != "") {
		nw = bp.network
		if nw == "" {
			nw = "tcp"
		}
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if bp.localIP != nil {
		dialer.LocalAddr = &net.TCPAddr{IP: bp.localIP}
	}
	conn, err := dialer.DialContext(ctx, nw, address)
	h.record(pathID, nw, address, dialer.LocalAddr)
	return conn, err
}

// DialPacket dials a UDP target directly.
func (h *Host) DialPacket(ctx context.Context, pathID domain.PathID, network, address string) (net.PacketConn, error) {
	bp, ok := h.paths[pathID]
	if !ok {
		return nil, fmt.Errorf("standalone: unknown path %s", pathID)
	}
	nw := "udp"
	if strings.HasSuffix(bp.network, "4") {
		nw = "udp4"
	} else if strings.HasSuffix(bp.network, "6") {
		nw = "udp6"
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	if bp.localIP != nil {
		dialer.LocalAddr = &net.UDPAddr{IP: bp.localIP}
	}
	conn, err := dialer.DialContext(ctx, nw, address)
	if err != nil {
		return nil, err
	}
	pc, ok := conn.(net.PacketConn)
	if !ok {
		_ = conn.Close()
		return nil, errors.New("standalone: udp dial did not return a packet connection")
	}
	h.record(pathID, nw, address, dialer.LocalAddr)
	return pc, nil
}

// ApplyPathSelection records the host's actual selection. It never changes system
// routes; a real host decides whether and how to enforce the recommendation.
func (h *Host) ApplyPathSelection(_ context.Context, targetID string, pathID domain.PathID, _ uint64) error {
	if _, ok := h.paths[pathID]; !ok {
		return fmt.Errorf("standalone: cannot select unknown path %s", pathID)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.selection[targetID] = pathID
	return nil
}

// Selection returns the recorded selection for a target.
func (h *Host) Selection(targetID string) domain.PathID {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.selection[targetID]
}

// Dials returns a copy of the dial audit trail.
func (h *Host) Dials() []DialRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]DialRecord(nil), h.dials...)
}

func (h *Host) record(id domain.PathID, network, address string, local net.Addr) {
	h.mu.Lock()
	defer h.mu.Unlock()
	localAddr := ""
	if local != nil {
		localAddr = local.String()
	}
	h.dials = append(h.dials, DialRecord{PathID: id, Network: network, Address: address, At: time.Now().UTC(), LocalAddr: localAddr})
	if len(h.dials) > 500 {
		h.dials = append([]DialRecord(nil), h.dials[len(h.dials)-500:]...)
	}
}
