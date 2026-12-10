package measurement

import (
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrBudgetExhausted is returned when a probe would exceed a traffic budget.
var ErrBudgetExhausted = errors.New("measurement: probe traffic budget exhausted")

// Budget enforces a rolling byte budget for active probe traffic, globally and
// per path. Reservations are made before a transfer and unused bytes are
// refunded after it, so a cancelled probe does not permanently consume budget.
type Budget struct {
	mu       sync.Mutex
	now      func() time.Time
	window   time.Duration
	start    time.Time
	global   int64
	perPath  int64
	used     int64
	byPath   map[string]int64
	rejected int64
}

// NewBudget creates a budget. globalBytes or perPathBytes <= 0 disables that
// limit; window <= 0 defaults to 24h.
func NewBudget(globalBytes, perPathBytes int64, window time.Duration) *Budget {
	if window <= 0 {
		window = 24 * time.Hour
	}
	return &Budget{
		now:     func() time.Time { return time.Now().UTC() },
		window:  window,
		start:   time.Now().UTC(),
		global:  globalBytes,
		perPath: perPathBytes,
		byPath:  map[string]int64{},
	}
}

// Acquire reserves n bytes for a path. It returns ErrBudgetExhausted when the
// reservation would exceed either limit.
func (b *Budget) Acquire(pathID string, n int64) error {
	if b == nil || n <= 0 {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.resetLocked(b.now())
	if b.global > 0 && b.used+n > b.global {
		b.rejected++
		return fmt.Errorf("%w: global used=%d requested=%d limit=%d", ErrBudgetExhausted, b.used, n, b.global)
	}
	if b.perPath > 0 && b.byPath[pathID]+n > b.perPath {
		b.rejected++
		return fmt.Errorf("%w: path used=%d requested=%d limit=%d", ErrBudgetExhausted, b.byPath[pathID], n, b.perPath)
	}
	b.used += n
	b.byPath[pathID] += n
	return nil
}

// Release refunds unused bytes from a previous reservation. It never lowers a
// counter below zero.
func (b *Budget) Release(pathID string, n int64) {
	if b == nil || n <= 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	refund := n
	if b.used < refund {
		refund = b.used
	}
	b.used -= refund
	if used := b.byPath[pathID]; used >= refund {
		b.byPath[pathID] -= refund
	} else {
		delete(b.byPath, pathID)
	}
}

// Used returns the global bytes reserved in the current window.
func (b *Budget) Used() int64 {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.resetLocked(b.now())
	return b.used
}

// UsedByPath returns the bytes reserved for one path in the current window.
func (b *Budget) UsedByPath(pathID string) int64 {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.resetLocked(b.now())
	return b.byPath[pathID]
}

// Rejected returns the number of refused reservations.
func (b *Budget) Rejected() int64 {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.rejected
}

func (b *Budget) resetLocked(now time.Time) {
	if now.Sub(b.start) < b.window {
		return
	}
	b.start = now
	b.used = 0
	b.byPath = map[string]int64{}
}
