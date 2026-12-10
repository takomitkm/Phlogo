package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/engine"
	"github.com/takomitkm/PhlogoGnosis/internal/socks"
)

// staticMapFile describes pre-created per-node SOCKS listeners. It is used for
// cores that cannot switch a group at runtime (sing-box/Xray): each node gets its
// own listener and path.
type staticMapFile struct {
	Core  string       `json:"core"`
	Nodes []staticNode `json:"nodes"`
}

type staticNode struct {
	Label string `json:"label"`
	Socks string `json:"socks"`
	Type  string `json:"type"`
}

type staticHost struct {
	paths   []domain.PathInstance
	byID    map[domain.PathID]staticNode
	timeout time.Duration
}

func newStaticHost(paths []domain.PathInstance, byID map[domain.PathID]staticNode, timeout time.Duration) *staticHost {
	return &staticHost{paths: paths, byID: byID, timeout: timeout}
}

func (h *staticHost) Identity() engine.Identity {
	return engine.Identity{Name: "static-e2e", Version: toolVersion}
}

func (h *staticHost) Capabilities() engine.Capabilities {
	return engine.Capabilities{engine.CapPathCatalog: true, engine.CapPathStreamDial: true, engine.CapPathPacketDial: true}
}

func (h *staticHost) Generation(context.Context) (uint64, string, error) { return 1, "static-e2e", nil }
func (h *staticHost) Paths(context.Context) ([]domain.PathInstance, error) {
	return append([]domain.PathInstance(nil), h.paths...), nil
}

func (h *staticHost) DialStream(ctx context.Context, pathID domain.PathID, network, address string) (net.Conn, error) {
	node, ok := h.byID[pathID]
	if !ok {
		return nil, fmt.Errorf("unknown path %s", pathID)
	}
	if network == "" {
		network = "tcp"
	}
	return dialSOCKS5(ctx, node.Socks, address, "", "", timeoutOr(h.timeout, 10*time.Second))
}

func (h *staticHost) DialPacket(ctx context.Context, pathID domain.PathID, network, address string) (net.PacketConn, error) {
	node, ok := h.byID[pathID]
	if !ok {
		return nil, fmt.Errorf("unknown path %s", pathID)
	}
	return socks.DialPacket(ctx, node.Socks, address, "", "", timeoutOr(h.timeout, 10*time.Second))
}

func buildStaticPaths(core string, nodes []staticNode, target domain.TargetScope, generation uint64, now time.Time) ([]domain.PathInstance, map[domain.PathID]staticNode, error) {
	paths := make([]domain.PathInstance, 0, len(nodes))
	byID := map[domain.PathID]staticNode{}
	for _, node := range nodes {
		entry := domain.EntryInterface{Kind: domain.EntryKindHost, Name: "static:" + core + "/" + node.Label}
		tpl := domain.PathTemplate{ID: "static-e2e", Name: node.Label, Entry: entry, Transport: domain.Transport{Kind: "tcp"}}
		constraints := domain.PathConstraints{"static_core": core, "static_node": node.Label, "socks": node.Socks}
		path, err := domain.NewPathInstance(tpl, target, constraints, "static:"+node.Label, generation, now)
		if err != nil {
			return nil, nil, err
		}
		path.Capabilities = map[string]bool{"stream": true, "packet": true}
		paths = append(paths, path)
		byID[path.ID] = node
	}
	return paths, byID, nil
}

func runStatic(ctx context.Context, o options) error {
	started := time.Now()
	raw, err := os.ReadFile(o.staticMap)
	if err != nil {
		return err
	}
	var mf staticMapFile
	if err := json.Unmarshal(raw, &mf); err != nil {
		return fmt.Errorf("decode static map: %w", err)
	}
	if mf.Core == "" {
		return errors.New("static map: core is required")
	}
	if len(mf.Nodes) == 0 {
		return errors.New("static map: at least one node is required")
	}
	seen := map[string]bool{}
	for i := range mf.Nodes {
		node := &mf.Nodes[i]
		if node.Label == "" || node.Socks == "" {
			return fmt.Errorf("static map: node %d needs label and socks", i)
		}
		if seen[node.Label] {
			return fmt.Errorf("static map: duplicate label %q", node.Label)
		}
		seen[node.Label] = true
		host, port, err := net.SplitHostPort(node.Socks)
		if err != nil || host == "" || port == "" {
			return fmt.Errorf("static map: invalid socks address %q", node.Socks)
		}
	}
	target, _, err := targetFromURL(o.probeURL)
	if err != nil {
		return err
	}
	paths, byID, err := buildStaticPaths(mf.Core, mf.Nodes, target, 1, time.Now().UTC())
	if err != nil {
		return err
	}
	host := newStaticHost(paths, byID, o.timeout)
	session, err := newCoreSession(host, o, len(paths), "static-e2e")
	if err != nil {
		return err
	}
	directIP, directErr := directExitIP(ctx, o)
	ev := evidence{
		Schema: "phlogo-e2e/v1", ToolVersion: toolVersion, GeneratedAt: started.UTC(),
		Mode: "static", CoreVersion: mf.Core, Target: o.probeURL,
		DirectExitIP: maskedIP(directIP, o.revealIPs), Restored: true,
	}
	if directErr != nil {
		ev.DirectExitError = directErr.Error()
	}
	meta := map[domain.PathID]nodeMeta{}
	labelByPath := map[domain.PathID]string{}
	for id, node := range byID {
		meta[id] = nodeMeta{Label: node.Label, Type: node.Type}
		labelByPath[id] = node.Label
	}
	results, err := measurePaths(ctx, o, session, host, paths, byIDLabel(byID), meta)
	if err != nil {
		return err
	}
	ev.Paths = results
	rec, recErr := attachRecommendation(ctx, o, session, labelByPath)
	if recErr != nil {
		ev.Notes = append(ev.Notes, "recommendation failed: "+recErr.Error())
	} else {
		ev.Recommendation = rec
	}
	ev.DurationMS = time.Since(started).Milliseconds()
	_ = recErr
	printReport(ev, o, results)
	if o.out != "" {
		if err := writeEvidence(o.out, ev); err != nil {
			return err
		}
		fmt.Printf("evidence: %s\n", o.out)
	}
	return recErr
}

func byIDLabel(byID map[domain.PathID]staticNode) map[domain.PathID]string {
	out := map[domain.PathID]string{}
	for id, node := range byID {
		out[id] = node.Label
	}
	return out
}
