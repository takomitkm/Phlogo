# Examples

- `config/local-demo.json` — two loopback direct paths against a local HTTP
  server. Start `python -m http.server 8080` first, then:
  `go run ./cmd/phlogognosis-demo -config examples/config/local-demo.json`.
  The built-in `-local` scenario needs no server and also demonstrates failover.
- `config/public-demo.json` — two real direct paths (IPv4/IPv6) against
  `https://www.gstatic.com/generate_204`. Requires internet access; an IPv6 path
  may legitimately fail, which is reported as a failed measurement, not faked.
- `integrations/generic_host.go` — a minimal, compilable `generic.Host`
  implementation for embedding Phlogo in an application. It dials directly;
  replace the dial methods with your engine's path-aware dialers.

All examples validate **direct paths only**. They do not validate proxy-tunnel
end-to-end quality, and they never fall back to a different path than the one
being measured.