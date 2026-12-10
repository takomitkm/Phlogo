package xray

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/engine"
	"github.com/takomitkm/PhlogoGnosis/internal/socks"
)

// Host implements generic.Host over static per-node SOCKS inbounds.
type Host struct {
	paths   []domain.PathInstance
	byID    map[domain.PathID]Node
	timeout time.Duration
}

// NewHost builds a static SOCKS host.
func NewHost(paths []domain.PathInstance, byID map[domain.PathID]Node, timeout time.Duration) *Host {
	return &Host{paths: paths, byID: byID, timeout: timeout}
}

func (h *Host) Identity() engine.Identity {
	return engine.Identity{Name: "xray", Version: "1"}
}

func (h *Host) Capabilities() engine.Capabilities {
	return engine.Capabilities{engine.CapPathCatalog: true, engine.CapPathStreamDial: true, engine.CapPathPacketDial: true}
}

func (h *Host) Generation(context.Context) (uint64, string, error) { return 1, "xray", nil }
func (h *Host) Paths(context.Context) ([]domain.PathInstance, error) {
	return append([]domain.PathInstance(nil), h.paths...), nil
}

func (h *Host) DialStream(ctx context.Context, pathID domain.PathID, network, address string) (net.Conn, error) {
	node, ok := h.byID[pathID]
	if !ok {
		return nil, fmt.Errorf("unknown path %s", pathID)
	}
	if network == "" {
		network = "tcp"
	}
	return socks.Dial(ctx, node.Socks, address, "", "", h.timeout)
}

func (h *Host) DialPacket(ctx context.Context, pathID domain.PathID, network, address string) (net.PacketConn, error) {
	node, ok := h.byID[pathID]
	if !ok {
		return nil, fmt.Errorf("unknown path %s", pathID)
	}
	return socks.DialPacket(ctx, node.Socks, address, "", "", h.timeout)
}

// BuildPaths builds one path per node; the SOCKS port and Xray tag are structural.
func BuildPaths(nodes []Node, core string, target domain.TargetScope, generation uint64, now time.Time) ([]domain.PathInstance, map[domain.PathID]Node, error) {
	paths := make([]domain.PathInstance, 0, len(nodes))
	byID := map[domain.PathID]Node{}
	for _, node := range nodes {
		entry := domain.EntryInterface{Kind: domain.EntryKindHost, Name: "xray:" + core + "/" + node.Label}
		tpl := domain.PathTemplate{ID: "xray-measure", Name: node.Label, Entry: entry, Transport: domain.Transport{Kind: "tcp"}}
		constraints := domain.PathConstraints{"xray_tag": node.Tag, "measure_socks": node.Socks}
		path, err := domain.NewPathInstance(tpl, target, constraints, "xray:"+node.Label, generation, now)
		if err != nil {
			return nil, nil, err
		}
		path.Capabilities = map[string]bool{"stream": true, "packet": true}
		paths = append(paths, path)
		byID[path.ID] = node
	}
	return paths, byID, nil
}
