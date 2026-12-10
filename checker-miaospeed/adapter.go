// MiaoSpeedAdapter: Checker implementation over WebSocket (P0-02 protocol).
package miaospeed

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// MiaoSpeedAdapter is the WebSocket adapter.
type MiaoSpeedAdapter struct {
	wsURL   string
	secret  string
	mu      sync.Mutex
	idMap   map[string]uuid.UUID
	invoker string
}

// NewMiaoSpeedAdapter constructs an adapter.
func NewMiaoSpeedAdapter(wsURL, secret string) *MiaoSpeedAdapter {
	return &MiaoSpeedAdapter{wsURL: wsURL, secret: secret, idMap: map[string]uuid.UUID{}, invoker: "phlogo"}
}

func (a *MiaoSpeedAdapter) roundtrip(ctx context.Context, req map[string]any, vendor string) ([]map[string]any, error) {
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, _, err := dialer.DialContext(ctx, a.wsURL, nil)
	if err != nil {
		return nil, checkerError(ErrConnect, "%v", err)
	}
	defer conn.Close()

	body := FinalizeRequest(a.secret, req, vendor)
	if err := conn.WriteMessage(websocket.TextMessage, []byte(body)); err != nil {
		return nil, checkerError(ErrWS, "%v", err)
	}
	var out []map[string]any
	sawTerminal := false
	for {
		msgType, payload, err := conn.ReadMessage()
		if err != nil {
			break
		}
		if msgType != websocket.TextMessage {
			continue
		}
		var v map[string]any
		if err := json.Unmarshal(payload, &v); err != nil {
			return nil, checkerError(ErrProtocol, "%v", err)
		}
		debugFrame(v)
		if errStr, ok := v["Error"].(string); ok && errStr != "" {
			return nil, checkerError(ErrAuth, "%s", errStr)
		}
		out = append(out, v)
		if _, ok := v["Result"].(map[string]any); ok {
			sawTerminal = true
			break
		}
	}
	if !sawTerminal {
		return nil, checkerError(ErrProtocol, "connection closed before the terminal Result frame")
	}
	return out, nil
}

func (a *MiaoSpeedAdapter) newRequest(id string, matrices []string, nodes []map[string]any) map[string]any {
	matrixList := make([]any, 0, len(matrices))
	for _, m := range matrices {
		matrixList = append(matrixList, map[string]any{"Type": m, "Params": ""})
	}
	nodeList := make([]any, 0, len(nodes))
	for _, n := range nodes {
		nodeList = append(nodeList, n)
	}
	return map[string]any{
		"Basics": map[string]any{
			"ID": id, "Slave": "", "SlaveName": "phlogo-gnosis-worker",
			"Invoker": a.invoker, "Version": "0.1.0",
		},
		"Options": map[string]any{"Filter": "", "Matrices": matrixList},
		"Configs": map[string]any{
			"STUNURL": "", "DownloadURL": "", "DownloadDuration": 0,
			"DownloadThreading": 0, "PingAverageOver": 1,
			"PingAddress": "http://gstatic.com/generate_204", "TaskRetry": 3,
			"DNSServers": []any{}, "TaskTimeout": 5000, "Scripts": []any{},
			"ApiVersion": 3, "UploadURL": "", "UploadDuration": 0, "UploadThreading": 0,
		},
		"Vendor": "Local", "Nodes": nodeList, "RandomSequence": "", "Challenge": "",
	}
}

func (a *MiaoSpeedAdapter) wireNodes(nodes []VendorNode) []map[string]any {
	out := make([]map[string]any, 0, len(nodes))
	for _, n := range nodes {
		payload := ""
		switch p := n.Payload.(type) {
		case nil:
			payload = ""
		case map[string]any:
			cp := make(map[string]any, len(p)+1)
			for k, v := range p {
				cp[k] = v
			}
			cp["name"] = n.VendorID
			payload = marshalNoEscape(cp)
		default:
			payload = marshalNoEscape(p)
		}
		out = append(out, map[string]any{"Name": n.VendorID, "Payload": payload})
	}
	return out
}

func (a *MiaoSpeedAdapter) mapResults(frames []map[string]any) []CheckResult {
	a.mu.Lock()
	defer a.mu.Unlock()
	results := []CheckResult{}
	for _, frame := range frames {
		result, _ := frame["Result"].(map[string]any)
		slot, _ := result["Results"].([]any)
		for _, item := range slot {
			entry, _ := item.(map[string]any)
			proxyInfo, _ := entry["ProxyInfo"].(map[string]any)
			name, _ := proxyInfo["Name"].(string)
			internal, ok := a.idMap[name]
			if !ok {
				continue
			}
			raw := i64Of(entry["InvokeDuration"])
			latency := int32(raw)
			if raw <= 0 {
				latency = -1
			}
			results = append(results, CheckResult{
				InternalNodeID: internal,
				Initial:        InitialResult{LatencyMs: latency},
			})
		}
	}
	return results
}

// Submit submits a task (one roundtrip) and returns a task handle.
func (a *MiaoSpeedAdapter) Submit(ctx context.Context, job SubmitRequest) (CheckJobID, error) {
	taskID := uuid.NewString()
	nodes := a.wireNodes(job.Nodes)
	a.mu.Lock()
	a.idMap = map[string]uuid.UUID{}
	for _, n := range job.Nodes {
		a.idMap[n.VendorID] = n.InternalNodeID
	}
	a.mu.Unlock()
	req := a.newRequest(taskID, job.Presets, nodes)
	if _, err := a.roundtrip(ctx, req, job.Vendor); err != nil {
		return CheckJobID{}, err
	}
	return CheckJobID{ID: taskID}, nil
}

// Collect re-issues the stored task (MiaoSpeed has no replay).
func (a *MiaoSpeedAdapter) Collect(ctx context.Context, jobID CheckJobID) ([]CheckResult, error) {
	req := a.newRequest(jobID.ID, []string{"TEST_PING_RTT"}, []map[string]any{})
	frames, err := a.roundtrip(ctx, req, "Local")
	if err != nil {
		return nil, err
	}
	return a.mapResults(frames), nil
}

// Status probes the endpoint; auth errors are fatal, other errors mean offline.
func (a *MiaoSpeedAdapter) Status(ctx context.Context) (CheckerStatus, error) {
	req := a.newRequest(uuid.NewString(), nil, []map[string]any{})
	if _, err := a.roundtrip(ctx, req, "Local"); err != nil {
		if ce, ok := err.(*CheckerError); ok && ce.Kind == ErrAuth {
			return CheckerStatus{}, err
		}
		return CheckerStatus{Online: false}, nil
	}
	return CheckerStatus{Online: true}, nil
}

// Check runs one task to completion and maps the terminal result.
func (a *MiaoSpeedAdapter) Check(ctx context.Context, job *SubmitRequest) ([]CheckResult, error) {
	taskID := uuid.NewString()
	nodes := a.wireNodes(job.Nodes)
	a.mu.Lock()
	a.idMap = map[string]uuid.UUID{}
	for _, n := range job.Nodes {
		a.idMap[n.VendorID] = n.InternalNodeID
	}
	a.mu.Unlock()
	req := a.newRequest(taskID, job.Presets, nodes)
	frames, err := a.roundtrip(ctx, req, job.Vendor)
	if err != nil {
		return nil, err
	}
	return a.mapResults(frames), nil
}

var debugCount atomic.Int32

// debugFrame is the redacted frame dump (same behavior as the Rust port: capped at 40).
func debugFrame(v map[string]any) {
	if debugCount.Load() >= 40 {
		return
	}
	debugCount.Add(1)
	errStr, _ := v["Error"].(string)
	_, hasResult := v["Result"].(map[string]any)
	progress, _ := v["Progress"].(map[string]any)
	queuing := i64Of(progress["Queuing"])
	idx := i64Of(progress["Index"])
	line := fmt.Sprintf("frame: id=%s terminal=%v error=%s", s(v["ID"]), hasResult, defaultDash(errStr))
	if progress["Queuing"] != nil {
		line += fmt.Sprintf(" queuing=%d", queuing)
	}
	if progress["Index"] != nil {
		line += fmt.Sprintf(" index=%d", idx)
	}
	if rec, ok := progress["Record"].(map[string]any); ok {
		name := ""
		if pi, ok := rec["ProxyInfo"].(map[string]any); ok {
			name = s(pi["Name"])
		}
		dur := i64Of(rec["InvokeDuration"])
		if name != "" {
			line += fmt.Sprintf(" record=%s duration=%d", name, dur)
		}
	}
	if hasResult {
		if result, ok := v["Result"].(map[string]any); ok {
			if arr, ok := result["Results"].([]any); ok {
				line += fmt.Sprintf(" results=%d", len(arr))
			}
		}
	}
	_, _ = fmt.Fprintln(os.Stderr, line)
}

func defaultDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}
