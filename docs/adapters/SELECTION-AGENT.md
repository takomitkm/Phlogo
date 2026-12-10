# Selection Agent (Mihomo / sing-box / Xray)

> 状态：当前实现（Mihomo、sing-box、Xray 已在真机验证）
> 证据基准：2026-12-11；学校机器 `WIN11-HV1`

`phlogognosis-agent` replaces a host's native selection logic for one **Selector
group** (Mihomo/sing-box) or one **balancer** (Xray). It does not proxy traffic:
it measures a dedicated measurement surface, runs the Phlogo decision engine,
and pins the live selection to the recommended node through the host's own API.

## Why a separate measurement group

Switching the live group for every probe would disturb real traffic. The agent
therefore requires:

- a **live group** used by routing (`live_group`);
- a **measurement group** used only by the agent (`measure_group`);
- a **measurement SOCKS listener** bound to the measurement group
  (`measure_socks`).

The agent switches only the measurement group while probing. The live group is
changed once per cycle, only to apply the final recommendation. Existing
connections are not migrated or terminated.

For Mihomo, the dedicated listener is a `listeners:` entry with `proxy:
__phlogo_measure`. For sing-box, it is a SOCKS inbound routed to a `selector`
outbound. For Xray, the derived config contains one SOCKS inbound per node; each
inbound routes directly to that node's outbound, and the live inbound routes to
the `phlogo-live` balancer. `-derive-config` / `-derive-singbox` / `-derive-xray`
create these from a real config.

## Commands

Mihomo (real YAML → derived config + agent config):

```bash
phlogognosis-agent -derive-config real-mihomo.yaml \
  -live-group '<SelectorGroup>' \
  -derived mihomo-agent.yaml \
  -agent-config-out agent.json \
  -mixed-port 17897 -measure-port 17898 -api-port 19097

mihomo -d <dir> -f mihomo-agent.yaml -ext-ctl 127.0.0.1:19097
phlogognosis-agent -config agent.json -once -status-out status.json
```

sing-box (old Sub-Store converter output → live/measure selectors + Clash API):

```bash
# converter output for target=singbox
phlogognosis-agent -derive-singbox singbox-outbounds.json \
  -live-group phlogo-live -measure-group phlogo-measure \
  -singbox-config singbox-agent.json -agent-config-out agent.json \
  -live-port 17897 -measure-port 17898 -api-port 19097 -nodes 6

sing-box run -c singbox-agent.json
phlogognosis-agent -config agent.json -once -status-out status.json
```

Xray (old Sub-Store converter `v2ray` URI list → per-node SOCKS inbounds + live
balancer; `live_group` is the balancer tag):

```bash
phlogognosis-agent -derive-xray v2ray.out \
  -xray-config xray-agent.json -xray-map map.json \
  -agent-config-out agent.json -xray-binary xray.exe \
  -balancer phlogo-live -nodes 6 -manage=true \
  -live-port 17897 -measure-base-port 22001 -api-port 19097

xray run -c xray-agent.json
phlogognosis-agent -xray -config agent.json -once -status-out status.json
```

`-once` applies one recommendation. Without `-once`, the agent loops every
`interval_seconds`, exposes the local API (if `listen`/`token` are set) and never
touches the live selection on failure (fail-open).

## Agent config

| Field | Meaning |
|---|---|
| `controller`, `secret` | Host API endpoint and secret (Mihomo/sing-box) |
| `live_group` | Selector group (Mihomo/sing-box) or balancer tag (Xray) |
| `measure_group` | Dedicated Selector group used only for probing (Mihomo/sing-box) |
| `measure_socks` | SOCKS listener bound to `measure_group` (Mihomo/sing-box) |
| `xray_binary`, `api_server`, `balancer`, `map_path`, `live_socks` | Xray binary, RoutingService address, balancer tag, static node map and live SOCKS listener |
| `manage` | Apply recommendations to the live selection (false = dry run) |
| `workload`, `target`, `download_url`, `udp_target`, `udp_mode` | Decision policy and probe targets (`udp_target` required for `game_udp`; `udp_mode=stun` sends STUN binding requests; `download_url` for streaming/download) |
| `nodes`, `include`, `exclude` | Candidate selection |
| `interval_seconds`, `repeats`, `timeout_seconds` | Probe cadence |
| `switch_margin`, `min_dwell_seconds`, `cooldown_seconds`, `confirmations` | Hysteresis |
| `failure_threshold`, `recovery_threshold` | Degradation/recovery |
| `top_n`, `max_age_seconds`, `decision_ttl_seconds` | Output/freshness |
| `listen`, `token` | Local API (`/v1/health`, `/v1/paths`, `/v1/recommend`, `POST /v1/observe`); loopback only, Bearer token required |
| `data_path` | Optional history/recommendation store |
| `allow_local`, `allow_same_group` | Test-only relaxations |

## Verification (school machine, 2026-12-11)

Mihomo v1.19.34, six real nodes from the user's config:

- selected `node-02`; `status.json`: `applied=true`, `live_now` = same node;
- live mixed-port egress `95.85.94.15`, direct school egress `183.11.219.30`.

sing-box v1.14.8 (converted from the same real config), six nodes:

- selected `node-02`; `status.json`: `applied=true`, `live_now` = same node;
- live SOCKS egress through the live selector: `95.85.94.15`.

Xray v26.11.9 (converted `v2ray` URI list, six VLESS nodes):

- selected `node-03`; `status.json`: `applied=true`, `live_exit` =
  `85.234.83.223`, matching the selected node's measured exit;
- the live balancer override was applied with `xray api bo`; the process was run
  and stopped in one SSH session to avoid the Windows SSH job cleanup.
- `game_udp` run with STUN probes (`stun.cloudflare.com:3478`, five UDP probes per
  path): all six paths measured; only `node-05`/`node-06` returned UDP traffic in
  this subscription, and the policy selected `node-05` (`applied=true`, live exit
  `23.237.50.27`). The other nodes were excluded for missing UDP metrics, not
  silently ranked as zero. A static `phlogo-e2e` run recorded the same UDP
  measurements (`xray-udp-evidence.json`).

Raw evidence: `$PHLOGO_WORK/evidence/e2e-school-agent-status.json`,
`e2e-school-agent-live.txt`, `e2e-school-sb-agent-status.json`,
`e2e-school-sb-agent-live.txt`, `e2e-school-sb-live-evidence.json`,
`xray-school-agent.out`, `xray-school-status.json`,
`xray-school-gameudp-agent.out`, `xray-school-gameudp-status.json`,
`xray-udp-evidence.json`.
Node names are kept only in local evidence; the repository records labels.

## What it replaces — and what it does not

Replaces, for the managed Selector group / Xray balancer:

- periodic URLTest/Fallback-style single-metric switching (Mihomo/sing-box) and
  Xray's round-robin/least-load balancer choice;
- the host's auto-selected node inside that group (the group is pinned to a node,
  or the balancer override points at it);
- simple tolerance-based switching with workload constraints, relative
  hysteresis, dwell/cooldown, confirmation and failure/recovery state.

Does not replace:

- the host's data plane or proxy protocols;
- existing-connection migration (only new connections follow a changed selector);
- the host's own native groups that are not managed; they can remain but are
  bypassed if routing points at the managed Selector/balancer.

## Limits

- The Mihomo/sing-box live group must be a Selector; URLTest/Fallback groups
  cannot be pinned. For Xray the target must be a balancer with an override API.
- The measurement group/listener (Mihomo/sing-box) or per-node inbounds (Xray)
  must exist in the host config; the agent derives them for test instances but
  does not edit a running host's config.
- Measurement is sequential because selection is group-global; a cycle takes
  roughly `nodes × repeats × RTT`.
- Fail-open means a failed cycle keeps the previous selection; it is not a
  guarantee that the previous selection is healthy.
- Xray currently selects only VLESS URIs from the converter output; Hysteria2
  and other protocols are not converted by this path.
- `game_udp` requires SOCKS5 UDP ASSOCIATE support in the core and UDP-capable
  nodes. If no measured path has UDP reachability, the policy excludes all
  candidates and the live selection stays fail-open (it does not guess).
- No connection migration; no multi-hop orchestration.
- The local API is loopback-only and agent-scoped; it is not a shared daemon and
  `POST /v1/paths` is not applicable to agent mode.