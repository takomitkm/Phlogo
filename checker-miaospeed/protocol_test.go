package miaospeed

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

func goldenRequest(t *testing.T) map[string]any {
	t.Helper()
	var req map[string]any
	body := `{
		"Basics": {"ID":"spike-0001","Slave":"","SlaveName":"phlogo-spike","Invoker":"phlogo","Version":"0.1.0"},
		"Options": {"Filter":"","Matrices":[{"Type":"TEST_PING_RTT","Params":""},{"Type":"TEST_PING_CONN","Params":""}]},
		"Configs": {"STUNURL":"","DownloadURL":"","DownloadDuration":3,"DownloadThreading":1,"PingAverageOver":1,
			"PingAddress":"http://gstatic.com/generate_204","TaskRetry":3,"DNSServers":[],"TaskTimeout":5000,"Scripts":[],
			"ApiVersion":3,"UploadURL":"","UploadDuration":0,"UploadThreading":0},
		"Vendor":"Local","Nodes":[{"Name":"direct-gstatic","Payload":""}],"RandomSequence":"","Challenge":""}`
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("json: %v", err)
	}
	return req
}

func TestGoldenSignatureMatchesP002(t *testing.T) {
	sig := SignRequest("SPIKETOKEN", goldenRequest(t))
	const want = "fKdMhefuCZz2RmiaQxar5SLkAMnLd5i7D1_ZUYSHCpQykOT_smWDJ-pnhmTgSyOnJl7c97mR90bw6UIe4hMJ9Q=="
	if sig != want {
		t.Fatalf("golden signature mismatch:\n got %s\nwant %s", sig, want)
	}
}

func TestVendorQuirkSignatureDiffers(t *testing.T) {
	req := map[string]any{
		"Basics":  map[string]any{"ID": "x", "Slave": "", "SlaveName": "n", "Invoker": "i", "Version": "v"},
		"Options": map[string]any{"Filter": "", "Matrices": []any{}},
		"Configs": map[string]any{"STUNURL": "", "DownloadURL": "", "DownloadDuration": 0, "DownloadThreading": 0,
			"PingAverageOver": 0, "PingAddress": "", "TaskRetry": 0, "DNSServers": []any{}, "TaskTimeout": 0,
			"Scripts": []any{}, "ApiVersion": 3, "UploadURL": "", "UploadDuration": 0, "UploadThreading": 0},
		"Vendor": "Local", "Nodes": []any{}, "RandomSequence": "", "Challenge": "",
	}
	withVendor := HashMiaoSpeed("t", []byte(BuildRequestBody(req, "Local")))
	without := SignRequest("t", req)
	if withVendor == without {
		t.Fatalf("vendor must be empty in the signed clone")
	}
}

func TestURLSafeBase64WithPadding(t *testing.T) {
	out := HashMiaoSpeed("t", []byte("x"))
	if !strings.HasSuffix(out, "=") && len(out)%4 != 0 {
		t.Fatalf("not padded/4-aligned: %s", out)
	}
	if strings.ContainsAny(out, "+/") {
		t.Fatalf("not URL-safe: %s", out)
	}
	if _, err := base64.URLEncoding.DecodeString(out); err != nil {
		t.Fatalf("decode: %v", err)
	}
}
