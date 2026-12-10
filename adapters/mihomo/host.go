package mihomo

import (
	"context"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/engine"
	"github.com/takomitkm/PhlogoGnosis/internal/socks"
)

// Host implements generic.Host for a measurement group. DialStream selects the
// path's node in the measurement group, then opens a SOCKS5 connection through
// the measurement listener. The live group is never touched here.
type Host struct {
	client  *Client
	group   string
	socks   string
	paths   []domain.PathInstance
	byID    map[domain.PathID]string
	timeout time.Duration

	mu sync.Mutex
}

// NewHost creates a measurement host.
func NewHost(client *Client, group, socks string, paths []domain.PathInstance, byID map[domain.PathID]string, timeout time.Duration) *Host {
	return &Host{client: client, group: group, socks: socks, paths: paths, byID: byID, timeout: timeout}
}

func (h *Host) Identity() engine.Identity {
	return engine.Identity{Name: "mihomo", Version: "1"}
}

func (h *Host) Capabilities() engine.Capabilities {
	return engine.Capabilities{engine.CapPathCatalog: true, engine.CapPathStreamDial: true, engine.CapPathPacketDial: true}
}

func (h *Host) Generation(context.Context) (uint64, string, error) {
	return 1, h.group, nil
}

func (h *Host) Paths(context.Context) ([]domain.PathInstance, error) {
	return append([]domain.PathInstance(nil), h.paths...), nil
}

// DialStream selects the node in the measurement group and dials through the
// dedicated measurement listener. The lock is held through the handshake so two
// paths cannot interleave their selection.
func (h *Host) DialStream(ctx context.Context, pathID domain.PathID, network, address string) (net.Conn, error) {
	node, ok := h.byID[pathID]
	if !ok {
		return nil, fmt.Errorf("unknown path %s", pathID)
	}
	if network == "" {
		network = "tcp"
	}
	h.mu.Lock()
	if err := h.client.Select(ctx, h.group, node); err != nil {
		h.mu.Unlock()
		return nil, err
	}
	conn, err := socks.Dial(ctx, h.socks, address, "", "", h.timeout)
	h.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("socks5 through %q: %w", node, err)
	}
	return conn, nil
}

// DialPacket selects the node in the measurement group and opens a SOCKS5 UDP
// association through the dedicated measurement listener.
func (h *Host) DialPacket(ctx context.Context, pathID domain.PathID, network, address string) (net.PacketConn, error) {
	node, ok := h.byID[pathID]
	if !ok {
		return nil, fmt.Errorf("unknown path %s", pathID)
	}
	h.mu.Lock()
	if err := h.client.Select(ctx, h.group, node); err != nil {
		h.mu.Unlock()
		return nil, err
	}
	conn, err := socks.DialPacket(ctx, h.socks, address, "", "", h.timeout)
	h.mu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("socks5 udp through %q: %w", node, err)
	}
	return conn, nil
}

// BuildPaths builds one PathInstance per node. The measurement listener and group
// are part of the path constraints so different measurement setups do not share
// identity accidentally.
func BuildPaths(nodes []string, group, socks string, target domain.TargetScope, generation uint64, now time.Time) ([]domain.PathInstance, map[domain.PathID]string, error) {
	paths := make([]domain.PathInstance, 0, len(nodes))
	byID := map[domain.PathID]string{}
	for _, node := range nodes {
		entry := domain.EntryInterface{Kind: domain.EntryKindHost, Name: "mihomo:" + group + "/" + node}
		tpl := domain.PathTemplate{ID: "mihomo-measure", Name: node, Entry: entry, Transport: domain.Transport{Kind: "tcp"}}
		constraints := domain.PathConstraints{"mihomo_group": group, "mihomo_node": node, "measure_socks": socks}
		path, err := domain.NewPathInstance(tpl, target, constraints, "mihomo:"+node, generation, now)
		if err != nil {
			return nil, nil, err
		}
		path.Capabilities = map[string]bool{"stream": true, "packet": true}
		paths = append(paths, path)
		byID[path.ID] = node
	}
	return paths, byID, nil
}
