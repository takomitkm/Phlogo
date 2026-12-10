package domain

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

// CatalogSnapshot is a versioned, immutable view of nodes from an engine catalog.
// A generation change invalidates measurements from older generations.
type CatalogSnapshot struct {
	Engine     string
	Generation uint64
	Revision   string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	Nodes      []Node
}

// NewCatalogSnapshot builds and validates a snapshot. Node IDs must be unique.
func NewCatalogSnapshot(engine, revision string, generation uint64, createdAt time.Time, ttl time.Duration, nodes []Node) (CatalogSnapshot, error) {
	if engine == "" {
		return CatalogSnapshot{}, errors.New("domain: catalog engine is empty")
	}
	if generation == 0 {
		return CatalogSnapshot{}, errors.New("domain: catalog generation is zero")
	}
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	seen := map[NodeID]bool{}
	for _, n := range nodes {
		if err := n.Validate(); err != nil {
			return CatalogSnapshot{}, err
		}
		if seen[n.ID] {
			return CatalogSnapshot{}, fmt.Errorf("domain: duplicate node id %s", n.ID)
		}
		seen[n.ID] = true
	}
	return CatalogSnapshot{
		Engine:     engine,
		Generation: generation,
		Revision:   revision,
		CreatedAt:  createdAt,
		ExpiresAt:  createdAt.Add(ttl),
		Nodes:      append([]Node(nil), nodes...),
	}, nil
}

// Expired reports whether the snapshot is expired at now.
func (s CatalogSnapshot) Expired(now time.Time) bool {
	return !s.ExpiresAt.IsZero() && !now.Before(s.ExpiresAt)
}

// GetNode returns a node by internal ID.
func (s CatalogSnapshot) GetNode(id NodeID) (Node, bool) {
	for _, n := range s.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return Node{}, false
}

// ByID returns nodes keyed by internal ID.
func (s CatalogSnapshot) ByID() map[NodeID]Node {
	out := make(map[NodeID]Node, len(s.Nodes))
	for _, n := range s.Nodes {
		out[n.ID] = n
	}
	return out
}

// Diff describes catalog changes between two snapshots.
type CatalogDiff struct {
	Added   []NodeID
	Removed []NodeID
	Changed []NodeID
}

// DiffCatalog compares two snapshots by node identity and attributes. Renames are
// ignored (display name is not identity).
func DiffCatalog(old, next CatalogSnapshot) CatalogDiff {
	o, n := old.ByID(), next.ByID()
	var d CatalogDiff
	for id := range n {
		prev, existed := o[id]
		if !existed {
			d.Added = append(d.Added, id)
			continue
		}
		cur := n[id]
		if prev.Identity != cur.Identity || prev.Generation != cur.Generation ||
			prev.Endpoint != cur.Endpoint || prev.Protocol != cur.Protocol ||
			!equalStringMap(prev.Attributes, cur.Attributes) {
			d.Changed = append(d.Changed, id)
		}
	}
	for id := range o {
		if _, exists := n[id]; !exists {
			d.Removed = append(d.Removed, id)
		}
	}
	sort.Slice(d.Added, func(i, j int) bool { return d.Added[i] < d.Added[j] })
	sort.Slice(d.Removed, func(i, j int) bool { return d.Removed[i] < d.Removed[j] })
	sort.Slice(d.Changed, func(i, j int) bool { return d.Changed[i] < d.Changed[j] })
	return d
}

func equalStringMap(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
