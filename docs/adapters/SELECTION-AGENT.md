# Selection Agent (Mihomo / sing-box)

> 状态：当前实现（Mihomo 与 sing-box 已在真机验证；Xray 尚未实现）
> 证据基准：2026-12-11；学校机器 `WIN11-HV1`

`phlogognosis-agent` replaces a host's native selection logic for one **Selector
group**. It does not proxy traffic: it measures a dedicated measurement group,
runs the Phlogo decision engine, and pins the live Selector group to the
recommended node through the host's own API.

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
outbound. `-derive-config` / `-derive-singbox` create both from a real config.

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

`-once` applies one recommendation. Without `-once`, the agent loops every
`interval_seconds`, exposes the local API (if `listen`/`token` are set) and never
touches the live group on failure (fail-open).

## Agent config

| Field | Meaning |
|---|---|
| `controller`, `secret` | Host API endpoint and secret |
| `live_group` | Selector group used by routing; must be a Selector |
| `measure_group` | Dedicated Selector group used only for probing |
| `measure_socks` | SOCKS listener bound to `measure_group` |
| `manage` | Apply recommendations to `live_group` (false = dry run) |
| `workload`, `target`, `download_url` | Decision policy and probe target |
| `nodes`, `include`, `exclude` | Candidate selection |
| `interval_seconds`, `repeats`, `timeout_seconds` | Probe cadence |
| `switch_margin`, `min_dwell_seconds`, `cooldown_seconds`, `confirmations` | Hysteresis |
| `failure_threshold`, `recovery_threshold` | Degradation/recovery |
| `top_n`, `max_age_seconds`, `decision_ttl_seconds` | Output/freshness |
| `listen`, `token` | Local read-only API (`/v1/health`, `/v1/paths`, `/v1/recommend`); loopback only, Bearer token required |
| `data_path` | Optional history/recommendation store |
| `allow_local`, `allow_same_group` | Test-only relaxations |

## Verification (school machine, 2026-12-11)

Mihomo v1.19.34, six real nodes from the user's config:

- selected `node-02`; `status.json`: `applied=true`, `live_now` = same node;
- live mixed-port egress `95.85.94.15`, direct school egress `183.11.219.30`.

sing-box v1.14.8 (converted from the same real config), six nodes:

- selected `node-02`; `status.json`: `applied=true`, `live_now` = same node;
- live SOCKS egress through the live selector: `95.85.94.15`.

Raw evidence: `$PHLOGO_WORK/evidence/e2e-school-agent-status.json`,
`e2e-school-agent-live.txt`, `e2e-school-sb-agent-status.json`,
`e2e-school-sb-agent-live.txt`, `e2e-school-sb-live-evidence.json`.
Node names are kept only in local evidence; the repository records labels.

## What it replaces — and what it does not

Replaces, for the managed Selector group:

- periodic URLTest/Fallback-style single-metric switching;
- the host's auto-selected node inside that group (the group is pinned to a node);
- simple tolerance-based switching with workload constraints, relative
  hysteresis, dwell/cooldown, confirmation and failure/recovery state.

Does not replace:

- the host's data plane or proxy protocols;
- existing-connection migration (only new connections follow a changed selector);
- Xray (not implemented; Xray has a different API — see
  `docs/implementation/ROADMAP.md`);
- the host's own native groups that are not managed; they can remain but are
  bypassed if routing points at the managed Selector.

## Limits

- The live group must be a Selector; URLTest/Fallback groups cannot be pinned.
- The measurement group and listener must exist in the host config; the agent
  derives them for test instances but does not edit a running host's config.
- Measurement is sequential because selection is group-global; a cycle takes
  roughly `nodes × repeats × RTT`.
- Fail-open means a failed cycle keeps the previous selection; it is not a
  guarantee that the previous selection is healthy.
- No Xray yet; no connection migration; no multi-hop orchestration.
- The local API is read-only and loopback-only; it is not the full V1-5 daemon
  protocol (`POST /v1/paths`, `POST /v1/observe`).