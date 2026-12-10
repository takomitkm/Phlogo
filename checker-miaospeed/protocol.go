// MiaoSpeed wire protocol, frozen by P0-02 (tag 4.7.9). Serialization must be
// byte-identical to Go jsoniter re-marshaling: Go field names, declaration order,
// inlined Configs, zero values always emitted, empty slices as [], no HTML escaping.
package miaospeed

import (
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"strings"
)

// BuildTokenKey is the embedded build token key.
const BuildTokenKey = "MIAOKO4|580JxAo049R|GEnERAl|1X571R930|T0kEN"

// HashMiaoSpeed is the chained SHA512 over request bytes + build tokens.
func HashMiaoSpeed(token string, requestBytes []byte) string {
	tokens := append([]string{token}, strings.Split(BuildTokenKey, "|")...)
	h := sha512.New()
	_, _ = h.Write(requestBytes)
	for _, t := range tokens {
		if t == "" {
			t = "SOME_TOKEN"
		}
		digest := h.Sum(nil)
		_, _ = h.Write([]byte(t))
		_, _ = h.Write(digest)
	}
	return base64.URLEncoding.EncodeToString(h.Sum(nil))
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func s(v any) string {
	s, _ := v.(string)
	return s
}

func i64Of(v any) int64 {
	switch n := v.(type) {
	case float64:
		return int64(n)
	case int:
		return int64(n)
	case int64:
		return n
	case uint64:
		return int64(n)
	default:
		return 0
	}
}

func stringSlice(v any, fallback []string) []string {
	arr, ok := v.([]any)
	if !ok {
		return fallback
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		out = append(out, s(item))
	}
	return out
}

func anySlice(v any) []any {
	arr, _ := v.([]any)
	if arr == nil {
		return []any{}
	}
	return arr
}

type basicsJSON struct {
	ID        string `json:"ID"`
	Slave     string `json:"Slave"`
	SlaveName string `json:"SlaveName"`
	Invoker   string `json:"Invoker"`
	Version   string `json:"Version"`
}

type matrixJSON struct {
	Type   string `json:"Type"`
	Params string `json:"Params"`
}

type optionsJSON struct {
	Filter   string       `json:"Filter"`
	Matrices []matrixJSON `json:"Matrices"`
}

type configsJSON struct {
	STUNURL           string   `json:"STUNURL"`
	DownloadURL       string   `json:"DownloadURL"`
	DownloadDuration  int64    `json:"DownloadDuration"`
	DownloadThreading int64    `json:"DownloadThreading"`
	PingAverageOver   int64    `json:"PingAverageOver"`
	PingAddress       string   `json:"PingAddress"`
	TaskRetry         int64    `json:"TaskRetry"`
	DNSServers        []string `json:"DNSServers"`
	TaskTimeout       int64    `json:"TaskTimeout"`
	Scripts           []any    `json:"Scripts"`
	ApiVersion        int64    `json:"ApiVersion"`
	UploadURL         string   `json:"UploadURL"`
	UploadDuration    int64    `json:"UploadDuration"`
	UploadThreading   int64    `json:"UploadThreading"`
}

type nodeJSON struct {
	Name    string `json:"Name"`
	Payload string `json:"Payload"`
}

type slaveRequest struct {
	Basics         basicsJSON  `json:"Basics"`
	Options        optionsJSON `json:"Options"`
	Configs        configsJSON `json:"Configs"`
	Vendor         string      `json:"Vendor"`
	Nodes          []nodeJSON  `json:"Nodes"`
	RandomSequence string      `json:"RandomSequence"`
	Challenge      string      `json:"Challenge"`
}

func marshalNoEscape(v any) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

func buildRequest(req map[string]any, vendorForSigning string) slaveRequest {
	basics := asMap(req["Basics"])
	options := asMap(req["Options"])
	configs := asMap(req["Configs"])
	nodesArr := anySlice(req["Nodes"])

	matrices := []matrixJSON{}
	if raw, ok := options["Matrices"].([]any); ok {
		for _, item := range raw {
			m := asMap(item)
			matrices = append(matrices, matrixJSON{Type: s(m["Type"]), Params: s(m["Params"])})
		}
	}
	scripts := anySlice(configs["Scripts"])
	if configs["Scripts"] == nil {
		scripts = []any{}
	}
	nodes := make([]nodeJSON, 0, len(nodesArr))
	for _, item := range nodesArr {
		m := asMap(item)
		nodes = append(nodes, nodeJSON{Name: s(m["Name"]), Payload: s(m["Payload"])})
	}
	return slaveRequest{
		Basics: basicsJSON{
			ID: s(basics["ID"]), Slave: s(basics["Slave"]), SlaveName: s(basics["SlaveName"]),
			Invoker: s(basics["Invoker"]), Version: s(basics["Version"]),
		},
		Options: optionsJSON{Filter: s(options["Filter"]), Matrices: matrices},
		Configs: configsJSON{
			STUNURL:           s(configs["STUNURL"]),
			DownloadURL:       s(configs["DownloadURL"]),
			DownloadDuration:  i64Of(configs["DownloadDuration"]),
			DownloadThreading: i64Of(configs["DownloadThreading"]),
			PingAverageOver:   i64Of(configs["PingAverageOver"]),
			PingAddress:       s(configs["PingAddress"]),
			TaskRetry:         i64Of(configs["TaskRetry"]),
			DNSServers:        stringSlice(configs["DNSServers"], []string{""}),
			TaskTimeout:       i64Of(configs["TaskTimeout"]),
			Scripts:           scripts,
			ApiVersion:        i64Of(configs["ApiVersion"]),
			UploadURL:         s(configs["UploadURL"]),
			UploadDuration:    i64Of(configs["UploadDuration"]),
			UploadThreading:   i64Of(configs["UploadThreading"]),
		},
		Vendor:         vendorForSigning,
		Nodes:          nodes,
		RandomSequence: s(req["RandomSequence"]),
		Challenge:      "",
	}
}

// BuildRequestBody builds the jsoniter-shaped SlaveRequest JSON (field order is load-bearing).
func BuildRequestBody(req map[string]any, vendorForSigning string) string {
	return marshalNoEscape(buildRequest(req, vendorForSigning))
}

// SignRequest computes the Challenge over the Vendor="" clone.
func SignRequest(token string, req map[string]any) string {
	return HashMiaoSpeed(token, []byte(BuildRequestBody(req, "")))
}

// FinalizeRequest returns the real wire body with the real vendor and Challenge filled in.
func FinalizeRequest(token string, req map[string]any, vendor string) string {
	body := buildRequest(req, vendor)
	body.Challenge = SignRequest(token, req)
	return marshalNoEscape(body)
}
