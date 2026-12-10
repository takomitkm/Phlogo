package measurement

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Request asks Core to execute a set of matrices for one node.
type Request struct {
	NodeID      string
	CatalogID   string
	Generation  uint64
	Matrices    []string
	Params      map[string]any
	DialStream  func(context.Context) (netConn, error)
	DialPacket  func(context.Context) (packetConn, error)
	DialNetwork func(context.Context, string) (netConn, error)
}

// RunResult is a full node measurement pass.
type RunResult struct {
	NodeID     string
	Generation uint64
	StartedAt  time.Time
	Results    []MatrixResult
}

// Executor runs Matrix sets with shared Macro executions.
type Executor struct {
	registry *Registry
	mu       sync.Mutex
	locks    map[string]*sync.Mutex
}

// NewExecutor creates an Executor.
func NewExecutor(registry *Registry) *Executor {
	return &Executor{registry: registry, locks: map[string]*sync.Mutex{}}
}

func (e *Executor) lockFor(key string) *sync.Mutex {
	e.mu.Lock()
	defer e.mu.Unlock()
	lock := e.locks[key]
	if lock == nil {
		lock = &sync.Mutex{}
		e.locks[key] = lock
	}
	return lock
}

// Run executes requested matrices. One Macro execution is shared by all matrices
// that reference it (same macro/node/params/generation).
func (e *Executor) Run(ctx context.Context, req Request) (RunResult, error) {
	if req.NodeID == "" {
		return RunResult{}, errors.New("measurement: node id is required")
	}
	if len(req.Matrices) == 0 {
		return RunResult{}, errors.New("measurement: no matrices requested")
	}
	out := RunResult{NodeID: req.NodeID, Generation: req.Generation, StartedAt: time.Now().UTC()}
	cache := map[string]MacroOutput{}
	var cacheMu sync.Mutex
	errorsCh := make(chan error, len(req.Matrices))
	var wg sync.WaitGroup
	var resultMu sync.Mutex

	for _, id := range req.Matrices {
		m, ok := e.registry.Matrix(id)
		if !ok {
			return RunResult{}, fmt.Errorf("measurement: matrix %s not registered", id)
		}
		wg.Add(1)
		go func(matrix Matrix) {
			defer wg.Done()
			key, err := cacheKey(matrix.MacroID, req)
			if err != nil {
				errorsCh <- err
				return
			}
			lock := e.lockFor(key)
			lock.Lock()
			defer lock.Unlock()
			cacheMu.Lock()
			cached, hit := cache[key]
			cacheMu.Unlock()
			var macroOut MacroOutput
			if hit {
				macroOut = cached
			} else {
				macro, ok := e.registry.Macro(matrix.MacroID)
				if !ok {
					errorsCh <- fmt.Errorf("measurement: macro %s not registered", matrix.MacroID)
					return
				}
				input := MacroInput{
					NodeID:     req.NodeID,
					Endpoint:   fmt.Sprint(req.Params["endpoint"]),
					Params:     req.Params,
					DialStream: req.DialStream,
					DialPacket: req.DialPacket,
				}
				macroOut, err = macro.Execute(ctx, input)
				if err != nil {
					// Isolate macro failure into per-matrix errors; one bad macro
					// must not abort unrelated matrices.
					macroOut = MacroOutput{Errors: map[string]string{"macro": err.Error()}}
				}
				cacheMu.Lock()
				cache[key] = macroOut
				cacheMu.Unlock()
			}
			raw, exists := macroOut.Values[matrix.OutputKey]
			if matrix.OutputKey == "" {
				raw, exists = macroOut.Values[matrix.ID]
			}
			errText := macroOut.Errors[matrix.ID]
			if errText == "" {
				errText = macroOut.Errors[matrix.OutputKey]
			}
			if errText == "" && !exists {
				errText = macroOut.Errors["macro"]
			}
			if errText == "" && !exists {
				errText = "matrix result missing from macro output"
			}
			resultMu.Lock()
			out.Results = append(out.Results, MatrixResult{
				MatrixID: matrix.ID, NodeID: req.NodeID, Value: raw, Err: errText,
				MacroID: matrix.MacroID, Timestamp: time.Now().UTC().UnixNano(),
			})
			resultMu.Unlock()
		}(m)
	}
	wg.Wait()
	close(errorsCh)
	for err := range errorsCh {
		if err != nil {
			return RunResult{}, err
		}
	}
	sort.Slice(out.Results, func(i, j int) bool { return out.Results[i].MatrixID < out.Results[j].MatrixID })
	return out, nil
}

func cacheKey(macroID string, req Request) (string, error) {
	raw, err := json.Marshal(struct {
		MacroID    string
		NodeID     string
		Generation uint64
		Params     map[string]any
	}{macroID, req.NodeID, req.Generation, req.Params})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
