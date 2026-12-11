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
	scale    float64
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
		scale:   1,
		byPath:  map[string]int64{},
	}
}

// SetScale tightens (scale < 1) or restores (scale >= 1) the effective limits.
// It only ever reduces the configured hard limit; a profile can never raise it.
func (b *Budget) SetScale(scale float64) {
	if b == nil {
		return
	}
	if scale <= 0 || scale > 1 {
		scale = 1
	}
	b.mu.Lock()
	b.scale = scale
	b.mu.Unlock()
}

func (b *Budget) effectiveLimitsLocked() (int64, int64) {
	scale := b.scale
	if scale <= 0 || scale > 1 {
		scale = 1
	}
	global, perPath := b.global, b.perPath
	if global > 0 {
		global = int64(float64(global) * scale)
		if global < 1 {
			global = 1
		}
	}
	if perPath > 0 {
		perPath = int64(float64(perPath) * scale)
		if perPath < 1 {
			perPath = 1
		}
	}
	return global, perPath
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
	global, perPath := b.effectiveLimitsLocked()
	if global > 0 && b.used+n > global {
		b.rejected++
		return fmt.Errorf("%w: global used=%d requested=%d limit=%d", ErrBudgetExhausted, b.used, n, global)
	}
	if perPath > 0 && b.byPath[pathID]+n > perPath {
		b.rejected++
		return fmt.Errorf("%w: path used=%d requested=%d limit=%d", ErrBudgetExhausted, b.byPath[pathID], n, perPath)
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
