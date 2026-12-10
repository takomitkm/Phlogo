// Command live_check drives a real MiaoSpeed server through the adapter.
//
// Usage: live_check <ws-url> <secret> <vendor> <clash-payload-json>...
// Vendors: Clash (payload = one Clash proxy object) or Local.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/google/uuid"

	miaospeed "github.com/takomitkm/Phlogo/checker-miaospeed"
)

func main() {
	args := os.Args[1:]
	if len(args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: live_check <ws-url> <secret> <vendor> <payload>...")
		os.Exit(2)
	}
	url, secret, vendor := args[0], args[1], args[2]
	payloads := args[3:]
	if len(payloads) == 0 {
		fmt.Fprintln(os.Stderr, "need at least one payload")
		os.Exit(2)
	}
	nodes := make([]miaospeed.VendorNode, 0, len(payloads))
	for i, p := range payloads {
		var payload any
		if err := json.Unmarshal([]byte(p), &payload); err != nil {
			payload = p
		}
		nodes = append(nodes, miaospeed.VendorNode{
			InternalNodeID: uuid.New(),
			VendorID:       fmt.Sprintf("phlogo-live-%d", i),
			Payload:        payload,
		})
	}
	req := miaospeed.SubmitRequest{
		RunID:      uuid.New(),
		CheckerTag: "live",
		Vendor:     vendor,
		Presets:    []string{"TEST_PING_RTT"},
		Nodes:      nodes,
	}
	results, err := miaospeed.NewMiaoSpeedAdapter(url, secret).Check(context.Background(), &req)
	if err != nil {
		fmt.Fprintln(os.Stderr, "check failed:", err)
		os.Exit(1)
	}
	fmt.Printf("vendor=%s url=%s results=%d\n", vendor, url, len(results))
	for _, r := range results {
		fmt.Printf("node=%s latency_ms=%d deep=%v\n", r.InternalNodeID, r.Initial.LatencyMs, r.Deep != nil)
	}
	if len(results) == 0 {
		fmt.Fprintln(os.Stderr, "server returned no results")
		os.Exit(1)
	}
}
