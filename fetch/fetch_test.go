package fetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
	"time"
)

func allowLoopback() Policy {
	return Policy{
		ConnectTimeout:   2 * time.Second,
		TotalTimeout:     5 * time.Second,
		MaxResponseBytes: 1024 * 1024,
		MaxRedirects:     5,
		Allowlist:        []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")},
	}
}

func TestBenignFetchOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("hello"))
	}))
	defer srv.Close()
	body, err := Fetch(context.Background(), srv.URL+"/", allowLoopback())
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if string(body) != "hello" {
		t.Fatalf("body = %q", body)
	}
}

// DNS rebinding regression: the guard resolves once and the connection is pinned to the
// validated IP, even if the URL host would not resolve via normal DNS.
func TestConnectionIsPinnedToValidatedIP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("pinned"))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	mockIP := netip.MustParseAddr("127.0.0.1")
	resolver := func(_ context.Context, _ string, _ uint16) ([]netip.Addr, error) {
		return []netip.Addr{mockIP}, nil
	}
	policy := Policy{ConnectTimeout: 2 * time.Second, TotalTimeout: 5 * time.Second, MaxResponseBytes: 1024, MaxRedirects: 5,
		Allowlist: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}}
	body, err := FetchWithResolver(context.Background(), "http://alias.example:"+u.Port()+"/", policy, resolver)
	if err != nil {
		t.Fatalf("fetch pinned: %v", err)
	}
	if string(body) != "pinned" {
		t.Fatalf("body = %q", body)
	}
}

func TestRedirectToMetadataBlocked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		http.Redirect(w, req, "http://169.254.169.254/", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	_, err := Fetch(context.Background(), srv.URL+"/", allowLoopback())
	assertKind(t, err, "ssrf")
}

func TestMetadataLiteralBlocked(t *testing.T) {
	_, err := Fetch(context.Background(), "http://169.254.169.254/latest/meta-data/", DefaultPolicy())
	assertKind(t, err, "ssrf")
}

func TestResponseTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))
	defer srv.Close()
	p := allowLoopback()
	p.MaxResponseBytes = 4
	_, err := Fetch(context.Background(), srv.URL+"/", p)
	assertKind(t, err, "response_too_large")
}

func TestTimeoutHit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(500 * time.Millisecond)
		_, _ = w.Write([]byte("late"))
	}))
	defer srv.Close()
	p := allowLoopback()
	p.TotalTimeout = 100 * time.Millisecond
	_, err := Fetch(context.Background(), srv.URL+"/", p)
	assertKind(t, err, "timeout")
}

func assertKind(t *testing.T, err error, kind string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s error, got nil", kind)
	}
	fe, ok := err.(*Error)
	if !ok || fe.Kind != kind {
		t.Fatalf("got %T %v, want kind %s", err, err, kind)
	}
}
