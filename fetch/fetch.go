// Package fetch provides controlled HTTP fetching: manual redirects with a per-hop
// SSRF check, size/timeouts limits, and connection pinning to validated IPs.
// Go port of `crates/fetch/src/lib.rs`.
package fetch

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/takomitkm/Phlogo/fetch/ssrf"
)

// Policy controls a fetch.
type Policy struct {
	ConnectTimeout   time.Duration
	TotalTimeout     time.Duration
	MaxResponseBytes int64
	MaxRedirects     int
	// Allowlist contains IPs allowed to bypass the blocklist (tests pin loopback here).
	Allowlist []netip.Prefix
}

// DefaultPolicy returns the production defaults.
func DefaultPolicy() Policy {
	allow := []netip.Prefix{}
	if os.Getenv("PHLOGO_FETCH_ALLOW_LOOPBACK") == "1" {
		allow = append(allow, netip.MustParsePrefix("127.0.0.0/8"))
	}
	return Policy{
		ConnectTimeout:   10 * time.Second,
		TotalTimeout:     60 * time.Second,
		MaxResponseBytes: 16 * 1024 * 1024,
		MaxRedirects:     5,
		Allowlist:        allow,
	}
}

// Error is a typed fetch failure. Kind: ssrf, http, timeout, too_many_redirects,
// redirect_without_location, response_too_large, invalid_url.
type Error struct {
	Kind string
	Msg  string
}

func (e *Error) Error() string { return e.Msg }

// Fetch fetches a URL with the default resolver.
func Fetch(ctx context.Context, rawURL string, policy Policy) ([]byte, error) {
	return FetchWithResolver(ctx, rawURL, policy, ssrf.DefaultResolver)
}

// FetchWithResolver fetches a URL with an injectable DNS resolver.
func FetchWithResolver(ctx context.Context, rawURL string, policy Policy, resolver ssrf.Resolver) ([]byte, error) {
	next := rawURL
	hops := 0
	for {
		host, port, ips, err := ssrf.ResolveAndGuardWith(ctx, next, policy.Allowlist, resolver)
		if err != nil {
			return nil, &Error{Kind: "ssrf", Msg: "ssrf: " + err.Error()}
		}

		transport := &http.Transport{
			TLSClientConfig: &tls.Config{ServerName: host},
			DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
				var lastErr error
				dialer := &net.Dialer{Timeout: policy.ConnectTimeout}
				for _, ip := range ips {
					conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), strconv.Itoa(int(port))))
					if err == nil {
						return conn, nil
					}
					lastErr = err
				}
				if lastErr == nil {
					lastErr = fmt.Errorf("no validated addresses")
				}
				return nil, lastErr
			},
		}
		client := &http.Client{
			Transport: transport,
			Timeout:   policy.TotalTimeout,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, next, nil)
		if err != nil {
			return nil, &Error{Kind: "invalid_url", Msg: "invalid url: " + err.Error()}
		}
		resp, err := client.Do(req)
		if err != nil {
			if isTimeout(err) {
				return nil, &Error{Kind: "timeout", Msg: "timeout"}
			}
			return nil, &Error{Kind: "http", Msg: "http: " + err.Error()}
		}

		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			_ = resp.Body.Close()
			if hops >= policy.MaxRedirects {
				return nil, &Error{Kind: "too_many_redirects", Msg: "too many redirects"}
			}
			loc := resp.Header.Get("Location")
			if loc == "" {
				return nil, &Error{Kind: "redirect_without_location", Msg: "redirect without location"}
			}
			base, err := url.Parse(next)
			if err != nil {
				return nil, &Error{Kind: "invalid_url", Msg: "invalid url: " + err.Error()}
			}
			ref, err := url.Parse(loc)
			if err != nil {
				return nil, &Error{Kind: "invalid_url", Msg: "invalid url: bad location header"}
			}
			next = base.ResolveReference(ref).String()
			hops++
			continue
		}

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			_ = resp.Body.Close()
			return nil, &Error{Kind: "http", Msg: fmt.Sprintf("http: status %d", resp.StatusCode)}
		}

		var out []byte
		buf := make([]byte, 32*1024)
		for {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				if int64(len(out))+int64(n) > policy.MaxResponseBytes {
					_ = resp.Body.Close()
					return nil, &Error{Kind: "response_too_large", Msg: fmt.Sprintf("response too large: %d", int64(len(out))+int64(n))}
				}
				out = append(out, buf[:n]...)
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				_ = resp.Body.Close()
				if isTimeout(err) {
					return nil, &Error{Kind: "timeout", Msg: "timeout"}
				}
				return nil, &Error{Kind: "http", Msg: "http: " + err.Error()}
			}
		}
		_ = resp.Body.Close()
		return out, nil
	}
}

func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}
