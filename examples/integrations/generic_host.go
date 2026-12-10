// Package integrations contains copy-paste integration examples. This file is a
// minimal, compilable generic.Host that the built-in adapter can drive. It dials
// directly; replace the dial methods with your engine's path-aware dialers.
package integrations

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/engine"
)

// DirectHost is an example host. It validates that the requested path exists and
// then dials the target directly. It never substitutes another path.
type DirectHost struct {
	// ConfigGeneration is the host configuration generation; every path must
	// match it.
	ConfigGeneration uint64
	// Catalog is the host's path list.
	Catalog []domain.PathInstance
	// Revision is an opaque host revision string.
	Revision string

	mu    sync.Mutex
	dials []string
}

// Identity implements generic.Host.
func (h *DirectHost) Identity() engine.Identity {
	return engine.Identity{Name: "example-direct-host", Version: "1"}
}

// Capabilities implements generic.Host.
func (h *DirectHost) Capabilities() engine.Capabilities {
	return engine.Capabilities{
		engine.CapPathCatalog: true, engine.CapPathStreamDial: true,
		engine.CapPathPacketDial: true,
	}
}

// Generation implements generic.Host.
func (h *DirectHost) Generation(context.Context) (uint64, string, error) {
	return h.ConfigGeneration, h.Revision, nil
}

// Paths implements generic.Host.
func (h *DirectHost) Paths(context.Context) ([]domain.PathInstance, error) {
	return append([]domain.PathInstance(nil), h.Catalog...), nil
}

// DialStream implements generic.Host. Replace this with the engine's own
// DialContext(path, network, address) so traffic really traverses the path.
func (h *DirectHost) DialStream(ctx context.Context, pathID domain.PathID, network, address string) (net.Conn, error) {
	if err := h.check(pathID); err != nil {
		return nil, err
	}
	h.mu.Lock()
	h.dials = append(h.dials, string(pathID)+" "+network+" "+address)
	h.mu.Unlock()
	return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, address)
}

// DialPacket implements generic.Host.
func (h *DirectHost) DialPacket(ctx context.Context, pathID domain.PathID, network, address string) (net.PacketConn, error) {
	if err := h.check(pathID); err != nil {
		return nil, err
	}
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "udp", address)
	if err != nil {
		return nil, err
	}
	pc, ok := conn.(net.PacketConn)
	if !ok {
		_ = conn.Close()
		return nil, errors.New("example host: udp dial did not return a packet connection")
	}
	return pc, nil
}

// Dials returns the audit trail of real dials.
func (h *DirectHost) Dials() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.dials...)
}

func (h *DirectHost) check(pathID domain.PathID) error {
	if _, err := domain.ParsePathID(string(pathID)); err != nil {
		return err
	}
	for _, path := range h.Catalog {
		if path.ID == pathID {
			return nil
		}
	}
	return fmt.Errorf("example host: unknown path %s", pathID)
}
