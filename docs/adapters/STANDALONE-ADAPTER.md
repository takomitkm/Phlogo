# Standalone Adapter

> 状态：当前实现
> 证据基准：working tree 2026-12-11

`adapters/standalone` is PhlogoGnosis's reference host. It builds real, direct network
paths, optionally bound to a local source address or a specific IP family, and
implements the `generic.Host` contract. It also implements
`generic.SelectionApplier`, but only records the selection.

**Scope: direct paths only.** Every path this host creates dials the target
directly. It never creates a proxy tunnel, never imports a proxy engine and
never claims to validate proxy-tunnel end-to-end quality. A measurement made
through this host is a measurement of the local direct path, not of a proxy.

## Host surface

| Surface | Implementation |
|---|---|
| `generic.Host.Identity` | `engine.Identity{Name: "standalone-direct-host", Version: "1"}`. |
| `generic.Host.Capabilities` | `path_catalog`, `path_stream_dial`, `path_packet_dial`. Nothing else. |
| `generic.Host.Generation` | Configured generation plus a revision derived from the JSON config. |
| `generic.Host.Paths` | The configured paths, in configuration order. |
| `generic.Host.DialStream` | Real TCP-like direct dial, optional source bind and family selection. |
| `generic.Host.DialPacket` | Real UDP-like direct dial, optional source bind and family selection. |
| `generic.SelectionApplier` | `ApplyPathSelection` validates the path and records `targetID -> pathID`; it does not touch OS routes. |
| No `PathProbe` | Native probing is not implemented. |
| No `PassiveTelemetry` | No passive sample stream. |
| No `NetworkChangeSource` / `PathChangeSource` | No event feeds; callers refresh the catalog. |
| No `SelectionStatusSource` / `SelectionFeedbackSink` | The host exposes a plain `Selection(targetID)` accessor instead of the engine interfaces. |

The host revision is the hex encoding of the first 8 bytes of the SHA-256 of the
marshalled `Config`. Any change to the parsed configuration changes the
revision.

## Configuration reference

`standalone.LoadConfig` reads JSON, unmarshals into `standalone.Config` and runs
`Config.Validate`. `NewHost` validates again before building paths. The demo
does not call `LoadConfig` on the whole file: it unmarshals the nested `host`
object and then calls `Config.Validate` / `NewHost`.

### `standalone.Config`

| JSON field | Type | Required | Default | Meaning |
|---|---|---|---|---|
| `generation` | number (uint64) | Yes | none | Host configuration generation. Must be non-zero. Every built path receives this generation. |
| `paths` | array | Yes | none | At least one path is required. |

### `standalone.PathConfig` (`paths[]` entries)

| JSON field | Type | Required | Default | Meaning |
|---|---|---|---|---|
| `name` | string | Yes | none | Display name (`PathInstance.DisplayName`). Also used for template ID `standalone-<name>` and host reference `standalone:<name>`. Not part of path identity. |
| `target_host` | string | Yes | none | Target endpoint host. Enters the path target scope and the exit hop endpoint. |
| `target_port` | number (uint16) | Yes | none | Target endpoint port, 1-65535. Enters the target scope and the exit hop. |
| `entry` | string | No | `direct` | Entry identity: `direct`, `interface:<name>` or `host:<name>`. Parsed and validated; see the identity caveat below. |
| `transport` | string | No | `tcp` | Coarse transport label (`tcp`, `udp`, ...). Enters the path identity and the measurement request's `Protocol`. Not enforced by the dialer. |
| `network` | string | No | empty (treated as `tcp`) | `tcp`, `tcp4` or `tcp6`. Affects stream family and maps to `udp`, `udp4` or `udp6` for packet dials. |
| `local_ip` | string | No | none | Optional source address to bind. Must parse as an IP. Added to the path constraints, so it enters the fingerprint and path ID. |
| `capabilities` | object of booleans | No | when omitted: `{"stream": true, "packet": true}` | Per-path capability flags stored on `PathInstance.Capabilities`. A supplied map replaces the default; it is not merged. |

Validation rejects: zero generation, an empty path list, an empty path name, a
missing target host or port, an unparsable entry, a network outside
`{"", "tcp", "tcp4", "tcp6"}` and an unparsable `local_ip`.

Two identity caveats matter in practice:

1. `local_ip` and `network` are structural: `NewHost` adds both to
   `PathConstraints`, so they enter the fingerprint and `PathID`. Two paths that
   differ only in source address or IP family get distinct IDs (tested by
   `TestLocalIPAndNetworkArePartOfPathIdentity`). The demos also give each path a
   distinct `entry` label for readability.
2. `entry` is identity metadata in this host. `interface:<name>` does not attach
   a network interface, and `host:<name>` does not create or use a tunnel. The
   actual routing behavior comes from `local_ip` and `network`.

### Demo file wrapper

The demo JSON files wrap the host config in a scenario object
(`cmd/phlogognosis-demo/main.go`, type `demoFile`):

| JSON field | Type | Default | Meaning |
|---|---|---|---|
| `core` | object | `config.Default()` | Core runtime configuration. Validated before running. |
| `host` | object | none | `standalone.Config`; required for `-config` runs. |
| `workload` | string | `web` | `online_game`, `game_udp`, `voice`, `voice_video`, `video`, `streaming`, `download`, `web` or `general_vpn`. |
| `target` | string | `core.measurement.latency_url` | Probe URL. At least one of the two must be non-empty. |
| `cycles` | number | `10` | Number of measurement/decision cycles. |
| `interval_ms` | number | `1000` | Delay between cycles in milliseconds. |
| `repeats` | number | `core.measurement.repeat_count` | Probe repeats per matrix. |

Command-line overrides are applied after parsing: `-cycles`, `-interval`,
`-workload`, `-target` and `-data`.

### Core fields the demo reads

The `core` block is the full `config.Config` schema (see `config/config.go`).
This section lists the fields that affect the adapter demo; fields not listed
are still parsed and validated but do not change the demo loop.

| Core field | Effect in `cmd/phlogognosis-demo` |
|---|---|
| `storage.path` | Required by `config.Config.Validate`. **Not** used to choose the demo store file; the store path comes from `-data` or the temp default. |
| `storage.max_age_minutes`, `storage.max_records`, `storage.aux_max_age_minutes`, `storage.aux_max_records` | Applied to the JSON store retention. |
| `measurement.latency_url` | Fallback probe URL when `target` and `-target` are absent. |
| `measurement.timeout_seconds`, `max_bytes`, `max_duration_ms` | Passed as matrix parameters. |
| `measurement.repeat_count` | Fallback repeats when `repeats` is absent or non-positive. |
| `measurement.upload_bytes` | Not used: the demo runs latency matrices only, with no upload/download URLs. |
| `security.allow_loopback` | Required for the local demo; the guard denies loopback by default. |
| `budget.day_bytes`, `per_path_bytes`, `window_hours` | Build a `measurement.Budget` passed to the session. |
| `decision.*` | Mapped one-to-one into `selection.DecisionConfig`. |
| `scheduler.*`, `selection.*` | Validated but not used by the demo loop; the demo calls the measurement executor directly. |
| `scoring.*` | Carried by the config but not used by the path decision demo. |

## Path construction

Each `paths[]` entry becomes one `domain.PathInstance`:

| Path field | Value |
|---|---|
| Template ID | `standalone-<name>` |
| Display name | `<name>` |
| Entry | Parsed `entry` (default direct). |
| Hops | One exit hop: protocol `other`, endpoint `target_host:target_port`, identity key `standalone-direct`, display name `direct`. |
| Transport | `Transport{Kind: transport}`, default `tcp`. |
| Target scope | `TargetEndpoint{target_host, target_port}`. |
| Constraints | `{"standalone": "direct"}`, plus `network` and `local_ip` when set. |
| Host reference | `standalone:<name>`. |
| Generation | Configured generation. |
| Revision | Structural fingerprint (`domain.NewPathInstance`). |
| Validation | Starts `unknown`, with no invalidation reason and no `LastValidatedAt`. |

The path ID is the structural UUID derived by `domain.NewPathInstance`. It does
not depend on `name`, `capabilities` or `generation`; `local_ip` and `network` are included through the path constraints.

## Direct dial behavior

### Stream

`DialStream` looks up the built path, returns `standalone: unknown path <id>`
for an unknown ID, then:

- resolves the network: an empty caller network, or `"tcp"` when the path has a
  configured family, is replaced by the path's `network`; an explicit `tcp4` or
  `tcp6` from the caller wins;
- uses a 5 second `net.Dialer`;
- binds `LocalAddr` to `local_ip` when set;
- dials the **address argument** supplied by the measurement macro;
- records every stream attempt in the audit trail, including failed attempts.

The path's configured `target_host`/`target_port` is identity metadata; the
dialer uses the probe address. Keep the probe URL and the configured target
aligned so the path identity describes what is actually measured.

### Packet

`DialPacket` looks up the path and chooses `udp`, `udp4` or `udp6` from the
path's `network` suffix, ignoring the caller's network argument. It uses the
same 5 second dialer, binds `local_ip` when set, dials the address argument,
checks that the result is a `net.PacketConn` (closing and erroring otherwise),
and records successful packet dials only.

### Dial audit

`Dials()` returns a copy of `[]DialRecord{PathID, Network, Address, At,
LocalAddr}`. The trail is capped at the last 500 records. The final demo line
reports its length, so it counts stream attempts (including failures) and
successful packet dials.

## Selection semantics

`ApplyPathSelection` rejects an unknown path, then stores `targetID -> pathID`
under a mutex. It ignores the generation argument (`_ uint64`). `Selection`
returns the recorded path for a target. This host never changes OS routes,
firewall rules or any other system state; a production host decides whether and
how to enforce a recommendation.

## Embedded local demo

`go run ./cmd/phlogognosis-demo -local` starts an `httptest` server on loopback and
builds two real direct paths to it:

| Path | Entry | Source bind |
|---|---|---|
| `loopback-a` | `host:loopback-a` | `127.0.0.1` |
| `loopback-b` | `host:loopback-b` | `127.0.0.2` |

The server changes its response by client source IP and by an atomic phase. The
demo measures both paths with `TEST_PING_P50_RTT`, `TEST_PING_P95_RTT`,
`TEST_PING_JITTER`, `TEST_PING_LOSS` and `TEST_TTFB_P95`, recommends for the
selected workload and applies the recommendation.

Defaults: 20 cycles, 700 ms interval, 2 repeats, workload `web`, decision
settings `MinConfidence 0.3`, `SwitchMargin 0.2`, `MinDwell 2s`, `Cooldown 2s`,
`Confirmations 2`, `FailureThreshold 2`, `RecoveryThreshold 2`,
`ExplorationLimit 1`, `MaxObservationAge 2s`, `TopN 3`, `DecisionTTL 5s`.
Loopback is explicitly allowed in the guard.

### Phases

Cycle numbers below are the 1-based numbers printed by the demo. The phase
function in code is 0-based.

| Output cycles (default 20) | Phase | Server behavior | What it demonstrates / expected result |
|---|---|---|---|
| 1-5 | 0 | `127.0.0.2` answers in 5 ms; `127.0.0.1` in 80 ms. | Initial selection from measurement: `loopback-b` wins. No path is hardcoded as the default. |
| 6-11 | 1 | `127.0.0.1` answers in 5 ms; `127.0.0.2` in 80 ms. | Hysteresis: the better path must clear the relative switch margin, dwell and cooldown, and win two confirmations before the switch to `loopback-a`. |
| 12-14 | 2 | `127.0.0.1` hijacks and closes each probe connection; `127.0.0.2` answers in 5 ms. | Degradation and failover: loss reaches 1.00, derived reachability reaches 0, two failures mark the current path degraded and the engine fails over to `loopback-b`. |
| 15-20 | 3 | `127.0.0.1` answers in 5 ms again; `127.0.0.2` in 80 ms. | Recovery: the degraded path needs two successful probes, then a confirmed, margin-qualified switch returns to `loopback-a`. |

What each phase demonstrates:

- **Phase 0** proves the initial choice is measurement-driven.
- **Phase 1** proves the switch is not an immediate reaction to the first faster
  sample: margin, dwell, cooldown and confirmations all participate.
- **Phase 2** proves failure handling: the current path becomes ineligible and
  the engine fails over without waiting for a margin or confirmation quorum.
- **Phase 3** proves recovery is thresholded rather than flapping on the first
  successful sample.

### Observing hysteresis and failover in the output

- `switched=false` plus one of these reasons shows a held decision:
  `switch margin not met: ...`, `minimum dwell time not elapsed; current path
  retained`, `cooldown active after a recent switch; current path retained` or
  `candidate confirmation pending (<n>/<confirmations>)`.
- `switched=true` with `switched after <gain>% relative gain and <n>
  confirmations` shows a confirmed switch.
- `failover: current path became ineligible` is the recommendation reason for a
  failover; the selected ranked entry also carries `failover: previous path is
  no longer eligible`.
- `excluded <path>: path degraded: ...` lists the path removed by the runtime
  failure threshold.
- `ranked <path> weight=... [...]` exposes the rank keys used for the decision.
- `host selection: <path>` is printed **before** `Session.Apply` in each cycle,
  so it lags the recommendation by one cycle. In the cycle where a switch is
  recommended, it still shows the previously applied path.
- `VALIDATION` reflects `PathInstance.Validation`. The standalone host builds
  paths as `unknown` and the demo does not mark them valid, so this column stays
  `unknown`; path health is expressed through measured states and decision
  reasons, not this column.
- In the drop phase, the HTTP macro emits zeroed RTT statistics when all repeats
  fail, so `p50`, `p95` and `jitter` can read `0.0ms`. The failure signal is
  `loss=1.00` and the derived reachability, which drives `path degraded` and the
  failover. Read the recommendation reason and `excluded` lines, not the p50
  column alone.

### Output shape

Values vary per run; the labels and ordering are stable:

```text
history: <store path>
target: <probe URL> (direct paths only; this does not validate proxy-tunnel quality)

=== cycle 1: baseline: loopback-b is fast (server-side delay) ===
cycle 1  workload=web  policy=web-v1
  PATH        STATE     p50      p95      jitter   loss  VALIDATION
  loopback-a  <state>   <ms>     <ms>     <ms>     <0..1>  unknown
  loopback-b  <state>   <ms>     <ms>     <ms>     <0..1>  unknown
  recommendation: <path>  weight=<0..1> confidence=<0..1> switched=<bool> provisional=<bool>
  reason: <decision reason>
  valid until: <RFC3339 timestamp>
  host selection: <path>        (line omitted until the host records one)
  ranked <path> weight=<0..1> [<metric>=<value>; ...]
  missing metrics: <metric list, when present>

measurement dials: <count> (all through the configured direct paths)
```

## Config-driven runs

### `examples/config/local-demo.json`

This configuration targets a local HTTP server at `127.0.0.1:8080`, not the
embedded server:

```bash
python -m http.server 8080
go run ./cmd/phlogognosis-demo -config examples/config/local-demo.json
```

It uses 8 cycles, a 1000 ms interval, 2 repeats, loopback security enabled, and
the same two source addresses (`127.0.0.1`, `127.0.0.2`). Both paths reach the
same server; there is no scripted phase flip, so this mode demonstrates config
loading, real bound-source traffic and a decision over the configured paths
rather than the phase narrative of `-local`. Without the local server the
measurements fail and no healthy recommendation is produced.

### `examples/config/public-demo.json`

```bash
go run ./cmd/phlogognosis-demo -config examples/config/public-demo.json
```

This configuration probes `https://www.gstatic.com/generate_204` over two direct
paths:

| Path | Entry | Network | Meaning |
|---|---|---|---|
| `direct-tcp4` | `direct` | `tcp4` | Direct IPv4 path to `www.gstatic.com:443`. |
| `direct-tcp6` | `host:ipv6` | `tcp6` | Direct IPv6 path. `host:ipv6` is only an identity label; `network: tcp6` selects the family. |

Caveats:

- Outbound internet access and DNS resolution are required. Both paths are
  direct; no proxy is involved, so the output says nothing about any tunnel.
- IPv6 may legitimately fail on a host or network without IPv6 connectivity. The
  `direct-tcp6` path then produces failed/absent metrics and is degraded or
  excluded; that is a valid result, not an adapter bug.
- If both paths fail, the recommendation can be `none` (or the current path is
  retained); the demo does not invent a winner.
- The public decision settings are slower than the local demo: minimum dwell
  10 s, cooldown 30 s, observation age 180 s and decision TTL 60 s, with 10
  cycles at 3 s intervals. The run is short relative to the cooldown; expect the
  initial selection and few or no later switches.
- `-target` can override the probe URL; `-cycles` and `-interval` are useful for
  a quick connectivity check.

### Flags

| Flag | Default | Applies to | Meaning |
|---|---|---|---|
| `-local` | false | mode | Run the embedded loopback scenario. Takes precedence over `-config`. |
| `-config` | empty | mode | Path to a demo JSON file. Required when `-local` is not set. |
| `-cycles` | 0 | both | Override cycle count; 0 keeps the scenario/config value (20 local, config value or 10 for config mode). |
| `-interval` | 0 | both | Override cycle interval; 0 keeps the scenario/config value (700 ms local, `interval_ms` or 1 s for config mode). |
| `-workload` | empty | both | Override workload; empty keeps the scenario/config value (`web` by default). |
| `-target` | empty | `-config` only | Override probe URL. The `-local` scenario always uses its embedded server URL. |
| `-data` | empty | both | History file path; empty uses the temp default. |

Running with neither `-local` nor `-config` prints usage and exits with status 2.
Runtime errors print `demo: <error>` and exit with status 1.

## History file

- `-data <path>` selects the history file for both modes.
- Without `-data`, `-config` mode uses the config's `core.storage.path`; the
  embedded `-local` mode uses
  `filepath.Join(os.TempDir(), "phlogognosis-demo-history.json")` so it does not write
  into the repository.
- The chosen path is printed as the first line: `history: <path>`.
- The store is a JSON file opened with the retention limits from
  `core.storage`; multiple runs reuse the same file unless a different `-data`
  path is supplied.

## Tests

```bash
go test ./adapters/standalone -v
go test ./adapters/standalone -run TestStandaloneDirectPathsAndRecommendation -v
go test ./adapters/standalone -run TestConfigValidationAndLoad -v
```

`TestStandaloneDirectPathsAndRecommendation` proves real bound-source traffic:
one HTTP server sees requests from both `127.0.0.1` and `127.0.0.2`; the fast
path (`127.0.0.2`) wins the recommendation; `Apply` records it; and the dial
audit contains a local address starting with `127.0.0.2`. `TestConfigValidationAndLoad`
checks that an empty config and an invalid entry are rejected.
