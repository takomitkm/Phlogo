package agentapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/takomitkm/PhlogoGnosis/domain"
	"github.com/takomitkm/PhlogoGnosis/selection"
)

type testProvider struct {
	observed int
}

func (p *testProvider) Health() map[string]any {
	return map[string]any{"status": "ok", "api_version": "v1"}
}
func (p *testProvider) Paths() []domain.PathInstance { return nil }
func (p *testProvider) Recommendation() *selection.Recommendation {
	return nil
}
func (p *testProvider) Observe(observations []domain.Observation, passive []domain.PassiveSample) error {
	p.observed += len(observations) + len(passive)
	return nil
}

func TestServerRequiresLoopbackAndToken(t *testing.T) {
	if _, err := NewServer(&testProvider{}, "0.0.0.0:18080", "x"); err == nil {
		t.Fatal("non-loopback address must be rejected")
	}
	if _, err := NewServer(&testProvider{}, "127.0.0.1:18080", ""); err == nil {
		t.Fatal("empty token must be rejected")
	}
}

func TestServerAuthAndObserve(t *testing.T) {
	provider := &testProvider{}
	server, err := NewServer(provider, "127.0.0.1:18080", "secret")
	if err != nil {
		t.Fatal(err)
	}
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()

	resp, err := http.Get(httpServer.URL + "/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("health without token = %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	req, _ := http.NewRequest(http.MethodGet, httpServer.URL+"/v1/health", nil)
	req.Header.Set("Authorization", "Bearer secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("health with token = %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	body, _ := json.Marshal(map[string]any{
		"passive_samples": []domain.PassiveSample{{
			PathID: "11111111-1111-1111-1111-111111111111", Timestamp: time.Now().UTC(),
			Source: "test", DownloadBPS: 1, DemandActive: true,
		}},
	})
	req, _ = http.NewRequest(http.MethodPost, httpServer.URL+"/v1/observe", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("observe = %d", resp.StatusCode)
	}
	_ = resp.Body.Close()
	if provider.observed != 1 {
		t.Fatalf("observed = %d", provider.observed)
	}

	req, _ = http.NewRequest(http.MethodGet, httpServer.URL+"/v1/observe", nil)
	req.Header.Set("Authorization", "Bearer secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET observe = %d", resp.StatusCode)
	}
	_ = resp.Body.Close()
}
