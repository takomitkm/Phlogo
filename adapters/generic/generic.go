// Package generic is PhlogoGnosis's host-neutral adapter. A host supplies a path
// catalog, per-path dialers and an optional selection applier; the adapter maps
// that surface onto the Core engine contract. It never imports a proxy engine and
// never falls back to local direct dialing when a path dial fails.
package generic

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

// ErrUnknownPath is returned for a path ID that is not in the current catalog.
var ErrUnknownPath = errors.New("generic: unknown path")

// Host is the embedding application's path surface. DialStream/DialPacket must
// send traffic through the requested path; returning a direct connection while
// claiming a path would be a contract violation.
type Host interface {
	Identity() engine.Identity
	Capabilities() engine.Capabilities
	// Generation reports the host configuration generation and revision.
	Generation(ctx context.Context) (generation uint64, revision string, err error)
	// Paths returns the current candidate paths. Every path must carry the same
	// generation reported by Generation.
	Paths(ctx context.Context) ([]domain.PathInstance, error)
	DialStream(ctx context.Context, pathID domain.PathID, network, address string) (net.Conn, error)
	DialPacket(ctx context.Context, pathID domain.PathID, network, address string) (net.PacketConn, error)
}

// SelectionApplier is an optional host surface for actually applying a
// recommendation. Returning an error is reported back to Core as feedback.
type SelectionApplier interface {
	ApplyPathSelection(ctx context.Context, targetID string, pathID domain.PathID, generation uint64) error
}

// Adapter implements engine.PathCatalog, engine.PathStreamDialer and
// engine.PathPacketDialer over a Host.
type Adapter struct {
	host Host

	mu      sync.RWMutex
	prev    domain.PathSnapshot
	current domain.PathSnapshot
	paths   map[domain.PathID]domain.PathInstance
}

// New creates an adapter. It does not require the host to be reachable yet; call
// Refresh/Snapshot before measuring.
func New(host Host) (*Adapter, error) {
	if host == nil {
		return nil, errors.New("generic: host is required")
	}
	if host.Identity().Name == "" {
		return nil, errors.New("generic: host identity name is required")
	}
	return &Adapter{host: host, paths: map[domain.PathID]domain.PathInstance{}}, nil
}

// Host returns the underlying host (for optional interfaces such as
// SelectionApplier).
func (a *Adapter) Host() Host { return a.host }

// Identity reports the host identity.
func (a *Adapter) Identity() engine.Identity { return a.host.Identity() }

// Capabilities reports the host capabilities plus the path-level capabilities
// this adapter can serve.
func (a *Adapter) Capabilities() engine.Capabilities {
	caps := engine.Capabilities{}
	for k, v := range a.host.Capabilities() {
		caps[k] = v
	}
	caps[engine.CapPathCatalog] = true
	caps[engine.CapPathStreamDial] = true
	caps[engine.CapPathPacketDial] = true
	return caps
}

// Refresh fetches the host catalog, validates it and returns the diff against the
// previous snapshot. Removed paths stay available via Previous for invalidation.
func (a *Adapter) Refresh(ctx context.Context) (domain.PathSnapshot, domain.PathDiff, error) {
	generation, revision, err := a.host.Generation(ctx)
	if err != nil {
		return domain.PathSnapshot{}, domain.PathDiff{}, err
	}
	paths, err := a.host.Paths(ctx)
	if err != nil {
		return domain.PathSnapshot{}, domain.PathDiff{}, err
	}
	for _, path := range paths {
		if err := path.Validate(); err != nil {
			return domain.PathSnapshot{}, domain.PathDiff{}, fmt.Errorf("generic: invalid path %s: %w", path.ID, err)
		}
		if path.Generation != generation {
			return domain.PathSnapshot{}, domain.PathDiff{}, fmt.Errorf("generic: path %s generation %d != host generation %d", path.ID, path.Generation, generation)
		}
	}
	snapshot, err := domain.NewPathSnapshot(a.host.Identity().Name, revision, generation, time.Now().UTC(), 0, paths)
	if err != nil {
		return domain.PathSnapshot{}, domain.PathDiff{}, err
	}
	a.mu.Lock()
	diff := domain.DiffPaths(a.current, snapshot)
	a.prev = a.current
	a.current = snapshot
	a.paths = snapshot.ByID()
	a.mu.Unlock()
	return snapshot, diff, nil
}

// Snapshot returns the current catalog, refreshing it first.
func (a *Adapter) Snapshot(ctx context.Context) (domain.PathSnapshot, error) {
	snapshot, _, err := a.Refresh(ctx)
	return snapshot, err
}

// Paths returns the current paths (engine.PathCatalog).
func (a *Adapter) Paths(ctx context.Context) ([]domain.PathInstance, error) {
	snapshot, err := a.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return snapshot.Paths, nil
}

// Cached returns the last snapshot without contacting the host.
func (a *Adapter) Cached() domain.PathSnapshot {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.current
}

// Previous returns the snapshot before the last Refresh.
func (a *Adapter) Previous() domain.PathSnapshot {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.prev
}

// Path returns one path from the cached snapshot.
func (a *Adapter) Path(id domain.PathID) (domain.PathInstance, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	p, ok := a.paths[id]
	return p, ok
}

// DialPathStream dials a target address through the requested path. Unknown or
// unvalidated path IDs are rejected; there is no direct-dial fallback.
func (a *Adapter) DialPathStream(ctx context.Context, pathID domain.PathID, network, address string) (net.Conn, error) {
	if err := a.checkPath(pathID); err != nil {
		return nil, err
	}
	if network == "" {
		network = "tcp"
	}
	return a.host.DialStream(ctx, pathID, network, address)
}

// DialPathPacket dials a UDP target address through the requested path.
func (a *Adapter) DialPathPacket(ctx context.Context, pathID domain.PathID, network, address string) (net.PacketConn, error) {
	if err := a.checkPath(pathID); err != nil {
		return nil, err
	}
	if network == "" {
		network = "udp"
	}
	return a.host.DialPacket(ctx, pathID, network, address)
}

func (a *Adapter) checkPath(pathID domain.PathID) error {
	if _, err := domain.ParsePathID(string(pathID)); err != nil {
		return err
	}
	a.mu.RLock()
	path, ok := a.paths[pathID]
	a.mu.RUnlock()
	if !ok {
		return fmt.Errorf("%w: %s", ErrUnknownPath, pathID)
	}
	if path.Validation == domain.ValidationInvalid || path.Validation == domain.ValidationExpired {
		return fmt.Errorf("generic: path %s is %s (%s)", pathID, path.Validation, path.InvalidationReason)
	}
	return nil
}

// UpsertPath applies one host path add/update notification to the cached
// catalog. A generation mismatch requires a full Refresh instead of silently
// mixing generations.
func (a *Adapter) UpsertPath(path domain.PathInstance) error {
	if err := path.Validate(); err != nil {
		return fmt.Errorf("generic: invalid path %s: %w", path.ID, err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.current.Generation != 0 && path.Generation != a.current.Generation {
		return fmt.Errorf("generic: path %s generation %d != cached generation %d; refresh required", path.ID, path.Generation, a.current.Generation)
	}
	a.paths[path.ID] = path
	replaced := false
	for i := range a.current.Paths {
		if a.current.Paths[i].ID == path.ID {
			a.current.Paths[i] = path
			replaced = true
			break
		}
	}
	if !replaced {
		a.current.Paths = append(a.current.Paths, path)
	}
	return nil
}

// MarkValidated records that a probe confirmed the path structure still exists.
// The cached snapshot is updated too, so the next recommendation sees it without
// a full catalog refresh.
func (a *Adapter) MarkValidated(pathID domain.PathID, now time.Time) (domain.PathInstance, bool) {
	return a.mark(pathID, func(p domain.PathInstance) domain.PathInstance { return p.MarkValidated(now) })
}

// MarkInvalid marks a cached path invalid (for example on a host path-change or
// network-change notification). The cached snapshot is updated too.
func (a *Adapter) MarkInvalid(pathID domain.PathID, reason domain.InvalidationReason, now time.Time) (domain.PathInstance, bool) {
	return a.mark(pathID, func(p domain.PathInstance) domain.PathInstance { return p.MarkInvalid(reason, now) })
}

func (a *Adapter) mark(pathID domain.PathID, mutate func(domain.PathInstance) domain.PathInstance) (domain.PathInstance, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	path, ok := a.paths[pathID]
	if !ok {
		return domain.PathInstance{}, false
	}
	path = mutate(path)
	a.paths[pathID] = path
	for i := range a.current.Paths {
		if a.current.Paths[i].ID == pathID {
			a.current.Paths[i] = path
		}
	}
	return path, true
}

// Compile-time contract checks.
var (
	_ engine.PathCatalog      = (*Adapter)(nil)
	_ engine.PathStreamDialer = (*Adapter)(nil)
	_ engine.PathPacketDialer = (*Adapter)(nil)
)
