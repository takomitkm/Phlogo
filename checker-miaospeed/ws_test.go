package miaospeed_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	. "github.com/takomitkm/Phlogo/checker-miaospeed"
)

type MockResult struct {
	VendorID string
	Latency  int64
}

func startMock(t *testing.T, token string, results []MockResult) string {
	t.Helper()
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		for {
			mt, payload, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if mt != websocket.TextMessage {
				continue
			}
			var req map[string]any
			if err := json.Unmarshal(payload, &req); err != nil {
				continue
			}
			claimed, _ := req["Challenge"].(string)
			expected := HashMiaoSpeed(token, []byte(BuildRequestBody(req, "")))
			if claimed != expected {
				_ = conn.WriteJSON(map[string]any{"Error": "cannot verify the request, please check your token"})
				return
			}
			taskID := uuid.NewString()
			_ = conn.WriteJSON(map[string]any{"ID": taskID, "MiaoSpeedVersion": "4.7.9", "Error": "", "Result": nil,
				"Progress": map[string]any{"Index": 0, "Record": nil, "Queuing": len(results)}})
			for i, r := range results {
				_ = conn.WriteJSON(map[string]any{"ID": taskID, "MiaoSpeedVersion": "4.7.9", "Error": "", "Result": nil,
					"Progress": map[string]any{"Index": i, "Queuing": 0, "Record": map[string]any{
						"Grouping": "", "InvokeDuration": r.Latency,
						"ProxyInfo": map[string]any{"Name": r.VendorID, "Address": "127.0.0.1", "Type": "Invalid"},
						"Matrices":  []any{map[string]any{"Type": "TEST_PING_RTT", "Payload": `{"Value":0}`}},
					}}})
			}
			slots := make([]any, 0, len(results))
			for _, r := range results {
				slots = append(slots, map[string]any{
					"Grouping": "", "InvokeDuration": r.Latency,
					"ProxyInfo": map[string]any{"Name": r.VendorID, "Address": "127.0.0.1", "Type": "Invalid"},
					"Matrices":  []any{map[string]any{"Type": "TEST_PING_RTT", "Payload": `{"Value":0}`}},
				})
			}
			_ = conn.WriteJSON(map[string]any{"ID": taskID, "MiaoSpeedVersion": "4.7.9", "Error": "",
				"Result": map[string]any{"Request": req, "Results": slots}, "Progress": nil})
		}
	}))
	t.Cleanup(srv.Close)
	return "ws://" + strings.TrimPrefix(srv.URL, "http://")
}

func submitReq(vendorID string, n int) SubmitRequest {
	nodes := make([]VendorNode, 0, n)
	for i := 0; i < n; i++ {
		nodes = append(nodes, VendorNode{InternalNodeID: uuid.New(), VendorID: vendorID + "-" + itoa(i), Payload: ""})
	}
	return SubmitRequest{RunID: uuid.New(), CheckerTag: "default", Vendor: "Local", Presets: []string{"TEST_PING_RTT", "TEST_PING_CONN"}, Nodes: nodes}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	out := ""
	for n > 0 {
		out = string(rune('0'+n%10)) + out
		n /= 10
	}
	return out
}

func TestHandshakeAndAuth(t *testing.T) {
	token := "TESTTOKEN"
	url := startMock(t, token, []MockResult{{VendorID: "n-0", Latency: 42}})
	okAdapter := NewMiaoSpeedAdapter(url, token)
	st, err := okAdapter.Status(t.Context())
	if err != nil || !st.Online {
		t.Fatalf("status = %+v err=%v", st, err)
	}
	bad := NewMiaoSpeedAdapter(url, "WRONG")
	_, err = bad.Status(t.Context())
	if err == nil {
		t.Fatalf("wrong token must fail")
	}
	ce, isCheckerErr := err.(*CheckerError)
	if !isCheckerErr || ce.Kind != ErrAuth || !strings.Contains(ce.Message, "cannot verify") {
		t.Fatalf("got %v", err)
	}
}

func TestSubmitSingleAndBatch(t *testing.T) {
	token := "TESTTOKEN"
	url := startMock(t, token, []MockResult{{VendorID: "one-0", Latency: 30}})
	adapter := NewMiaoSpeedAdapter(url, token)
	id, err := adapter.Submit(t.Context(), submitReq("one", 1))
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	out, err := adapter.Collect(t.Context(), id)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if len(out) != 1 || out[0].Initial.LatencyMs != 30 {
		t.Fatalf("out = %+v", out)
	}

	results5 := make([]MockResult, 0, 5)
	for i := 0; i < 5; i++ {
		results5 = append(results5, MockResult{VendorID: "many-" + itoa(i), Latency: int64(100 + i)})
	}
	url5 := startMock(t, token, results5)
	adapter5 := NewMiaoSpeedAdapter(url5, token)
	id5, err := adapter5.Submit(t.Context(), submitReq("many", 5))
	if err != nil {
		t.Fatalf("submit5: %v", err)
	}
	out5, err := adapter5.Collect(t.Context(), id5)
	if err != nil || len(out5) != 5 {
		t.Fatalf("out5 = %+v err=%v", out5, err)
	}
}

func TestVendorIDMapsBackToNodeID(t *testing.T) {
	token := "TESTTOKEN"
	req := submitReq("map", 3)
	expected := make([]uuid.UUID, 0, len(req.Nodes))
	for _, n := range req.Nodes {
		expected = append(expected, n.InternalNodeID)
	}
	results := make([]MockResult, 0, len(req.Nodes))
	for i, n := range req.Nodes {
		results = append(results, MockResult{VendorID: n.VendorID, Latency: int64(1000 + i)})
	}
	url := startMock(t, token, results)
	adapter := NewMiaoSpeedAdapter(url, token)
	id, err := adapter.Submit(t.Context(), req)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	out, err := adapter.Collect(t.Context(), id)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	got := make([]uuid.UUID, 0, len(out))
	for _, r := range out {
		got = append(got, r.InternalNodeID)
	}
	sort.Slice(expected, func(i, j int) bool { return expected[i].String() < expected[j].String() })
	sort.Slice(got, func(i, j int) bool { return got[i].String() < got[j].String() })
	if len(got) != len(expected) {
		t.Fatalf("length got=%d want=%d", len(got), len(expected))
	}
	for i := range expected {
		if got[i] != expected[i] {
			t.Fatalf("mapping mismatch at %d", i)
		}
	}
}

func TestStatusReturns(t *testing.T) {
	url := startMock(t, "TESTTOKEN", nil)
	adapter := NewMiaoSpeedAdapter(url, "TESTTOKEN")
	st, err := adapter.Status(t.Context())
	if err != nil || !st.Online {
		t.Fatalf("status = %+v err=%v", st, err)
	}
}
