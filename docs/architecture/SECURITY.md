# Security

> 状态：当前架构
> 证据基准：working tree 2026-12-11

## Target validation (SSRF guard)

`security/guard.go` implements the probe target guard.

- `DefaultPolicy` denies loopback, RFC 1918/ULA, CGNAT, link-local, multicast and
  unspecified addresses, and explicitly denies cloud metadata CIDRs
  (`169.254.169.254/32`, `100.100.100.200/32`, `fd00:ec2::254/128`). Deny CIDRs
  win even when a broader allow flag is set.
- `AllowLoopback`, `AllowPrivate`, `AllowLinkLocal`, `AllowMulticast` are explicit
  opt-ins (the loopback demo sets `AllowLoopback`). `AllowedHosts`/`DeniedHosts`/
  `AllowedPorts` add host/port restrictions.
- Hostnames are resolved and **every** answer is validated before dialing; the
  dialer receives a validated IP literal, so a second DNS answer cannot bypass the
  check (DNS-rebinding guard). `AllowUnresolvable` is opt-in and off by default.
- Probe URLs must be `http`/`https`, must not carry userinfo, and are rejected
  before any request.
- HTTP probes do not follow redirects (`http.ErrUseLastResponse`) and never set
  `InsecureSkipVerify`; TLS verification stays on.

These checks are exercised by `security/guard_test.go` (including a simulated
rebinding answer and a real loopback dial) and by the security configuration tests
in `config/config_test.go`.

## Resource limits

- `measurement.Budget` enforces global and per-path byte budgets over a rolling
  window. Defaults: 50 MiB/day global, 8 MiB/day per path (`config.Default`).
- Speed probes also have byte and duration caps (256 KiB / 4000 ms defaults).
- Scheduler budgets: global concurrency 8, per path 2, heavy probes 1; heavy jobs
  can never occupy every slot, so latency probes are not starved.
- All probe operations accept a context and are cancellable; HTTP requests have a
  client timeout.

## Credentials and privacy

- Credentials, private keys and proxy configuration never enter Core. Dialers take
  opaque IDs; `domain.NodeDescriptor.IdentityKey` is a non-sensitive stable token.
- Path IDs are opaque UUIDs derived from a structural hash; they reveal no host,
  credential or hop detail.
- `observability/redact` detects secret-named log fields, masks secrets/DSNs/URL
  queries/userinfo, and hashes hosts/socket addresses for display
  (`RedactHost`, `RedactAddress`, `RedactTarget`, `RedactProvenance`).
- Storage is local and per embedding application; there is no cross-user
  aggregation. Retention is explicit and conservative by default (90 days,
  500k run records); zero disables pruning, and no user database is deleted
  automatically.

## Path identity validation

`domain.ParsePathID` and `PathInstance.Validate` reject malformed IDs and instances
whose structure no longer matches their ID. Adapters reject unknown, invalid and
expired paths; the generic adapter returns `ErrUnknownPath` and never falls back
to a direct connection. Stale generations are rejected at submit and execution
time.

## Scripts

`measurement/scriptmacro` is a restricted arithmetic DSL with no I/O surface and
hard step/output/size limits. It is **not** a security sandbox and is not described
as one. It cannot access files, processes or the network because those helpers do
not exist; memory safety relies on the Go runtime.

## Daemon / IPC (deferred)

The production agents expose a small loopback HTTP API with a mandatory Bearer
token; it is not a shared daemon. If a shared local daemon is added later, the
minimum bar is: Unix domain socket `0600` plus peer-credential checks, Named Pipe
with a restrictive DACL, or local HTTP with a mandatory Bearer token (`127.0.0.1`
alone is not an authorization boundary). Fail-open behavior must be specified so
a Core crash cannot take down the host. See `docs/implementation/ROADMAP.md`.

## What is not claimed

- No sandboxing of scripts beyond the absence of I/O helpers.
- No protection against a malicious host that lies about its dialers; the contract
  requires the host to route traffic through the requested path, and adapter tests
  detect a host that ignores the path ID.
- No encrypted local storage in this version; storage security relies on file
  system permissions and the embedding application's environment.