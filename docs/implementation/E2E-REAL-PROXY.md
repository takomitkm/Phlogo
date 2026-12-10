# Real Proxy End-to-End Validation

> 状态：当前实现（Mihomo、sing-box、Xray 均已实测）
> 证据基准：2026-12-11；学校机器 `WIN11-HV1`；Actions 构建提交 `b046512`（Mihomo）与 `8254760`（sing-box），Mihomo v1.19.34 / sing-box v1.14.8

## 1. 目标与边界

This validation answers one question that unit tests cannot: **does Phlogo's
measurement traffic actually traverse the requested proxy path, and does the
decision engine rank real paths sensibly?**

It is deliberately a **host validation harness**, not a production adapter:

- `cmd/phlogo-e2e` derives a minimal Mihomo configuration from a real YAML,
  starts an isolated Mihomo instance, switches a Selector group to one real node
  per path, dials through the mixed-port SOCKS5 listener, measures the standard
  matrices and probes the public exit IP.
- It never modifies the user's running Mihomo instance or system routes.
- The original group selection is restored after the run.
- No proxy credentials are written to the repository or to evidence output.

## 2. Test environment

| Item | Value |
|---|---|
| Host | School machine `WIN11-HV1`, Windows 11, AMD64 |
| Access | SSH as `YiZhidi` through the existing reverse tunnel (`school-guest`) |
| Mihomo | v1.19.34 (downloaded and bundled by the Actions workflow) |
| sing-box | v1.14.8 (same Actions bundle); config produced by the old Sub-Store sidecar |
| Converter | Sub-Store sidecar `deploy/substore-sidecar` at commit `44341ec`, pinned bundle `cddcab9c…` (SHA-256 verified) |
| Real config | User's Clash Verge runtime YAML: 48 inline proxies (3 informational pseudo-nodes + 45 real Vless/Hysteria2 nodes) and 3 groups |
| Group | the largest non-`GLOBAL` Selector group (auto-detected) |
| Probe | `https://www.gstatic.com/generate_204`, 3 repeats, 15 s per path |
| Workload | `general_vpn` (the real RTTs exceed the strict `web` 300 ms bound) |
| Nodes measured | 6 real leaf nodes (`-nodes 6`) |

The config was copied to the school machine only for the run; it is not in the
repository. The derived config lives under `D:\yzd\phlogo-e2e\run\` on that
machine and contains the same credentials, so it is removed after validation.

## 3. Method

1. `phlogo-e2e` reads the real YAML and extracts only `proxies:` and
   `proxy-groups:` (byte-for-byte), dropping TUN, DNS, controller pipe and the
   original ports. It writes a minimal config with a random API secret and a
   `MATCH,<selector-group>` rule.
2. It starts `mihomo -d <workdir> -f <derived> -ext-ctl 127.0.0.1:<port>` and
   waits for `/version`.
3. For each leaf node: `PUT /proxies/<group>` selects that node, `/proxies`
   verifies `now == node`, then the HTTP probe opens a SOCKS5 CONNECT through the
   mixed port. The selection lock is held through the handshake, so another path
   cannot switch the group mid-connect.
4. The standard matrices (`TEST_PING_P50_RTT`, `TEST_PING_P95_RTT`,
   `TEST_PING_JITTER`, `TEST_PING_LOSS`, `TEST_TTFB_P95`) run with
   `ScopePathEndToEnd` and the path ID/revision in provenance.
5. An exit-IP request (`https://api.ipify.org`, fallbacks `ifconfig.me`,
   `icanhazip.com`) is made through the same path and directly, to compare the
   public egress.
6. The decision engine ranks the measured paths; the recommendation and
   exclusions are recorded. The original group selection is restored.

## 4. Result (school machine, 2026-12-11)

The authoritative run used the **GitHub Actions artifact** for commit
`b046512` (`phlogo-e2e.exe -version` printed the full SHA) and the Mihomo binary
bundled by the same workflow (v1.19.34). An earlier local-build preflight with
v1.19.33 produced the same shape of result and is not used below.

Direct egress of the school machine: `183.11.219.30`.

| Path | Type | p50 | p95 | jitter | loss | exit IP (masked) |
|---|---|---|---|---|---|---|
| node-01 | Vless | 365.1 ms | 1328.7 ms | 966.1 ms | 0.00 | 85.234.83.x |
| node-02 | Vless | 698.4 ms | 969.4 ms | 488.2 ms | 0.00 | 95.85.94.x |
| node-03 | Vless | 932.8 ms | 1021.8 ms | 132.5 ms | 0.00 | 85.234.83.x |
| node-04 | Vless | 941.2 ms | 957.3 ms | 31.9 ms | 0.00 | 18.163.15.x |
| node-05 | Vless | 1098.2 ms | 1224.2 ms | 190.5 ms | 0.00 | 16.163.165.x |
| node-06 | Vless | 1238.1 ms | 2151.1 ms | 1061.2 ms | 0.00 | 16.163.203.x |

Recommendation: **node-01**, policy `general-vpn-v1`, confidence 1.00,
reason `initial selection: best eligible candidate`. Ranked weights:
node-01 0.341, node-02 0.178, node-03 0.134, node-04 0.132, node-05 0.113,
node-06 0.101. No exclusions, no missing metrics, no loss.

**Path proof:** every measured node's exit IP differs from the direct school
egress, and node-02/node-04/node-05/node-06 have distinct public exits. The probes
therefore traversed the configured proxy nodes, not a local direct path. Two nodes
share a `/24` after masking; the unmasked addresses in the private evidence are
distinct.

The original Selector was restored (`restored=true`). The isolated instance was
stopped and its derived config (which contains credentials) was removed from the
school machine after the run.

Raw evidence (outside the repository):

- `$PHLOGO_WORK/evidence/e2e-school-actions-evidence.json` (full IPs)
- `$PHLOGO_WORK/evidence/e2e-school-actions-run.log`
- `$PHLOGO_WORK/evidence/e2e-school-evidence.json` (earlier local-build run)

## 5. sing-box through the old conversion tool

The old branch's conversion sidecar (`deploy/substore-sidecar` at commit
`44341ec`) was restored from git history and run locally with its pinned upstream
bundle (`cddcab9c…`, 503,527 bytes, SHA-256 verified). It accepts the real
Clash/mihomo YAML and returns a sing-box `outbounds` document (48 outbounds:
35 vless + 13 hysteria2, including the same three informational pseudo-nodes).

`phlogo-e2e -build-singbox` selected six leaf outbounds, emitted six SOCKS
inbounds with one `route` rule per inbound, added a `direct` final outbound and
stripped the legacy `tls.certificate_sha256` field rejected by sing-box v1.14.8.
The resulting config passes `sing-box check`.

The school run used the Actions artifact (tool version `8254760`, sing-box
v1.14.8 from the same bundle). Direct egress: `183.11.219.30`.

| Path | p50 | p95 | jitter | loss | exit IP (masked) |
|---|---|---|---|---|---|
| node-01 | 558.3 ms | 1376.9 ms | 433.2 ms | 0.00 | 85.234.83.x |
| node-02 | 372.0 ms | 516.6 ms | 79.5 ms | 0.00 | 95.85.94.x |
| node-03 | 468.2 ms | 1022.8 ms | 631.6 ms | 0.00 | 85.234.83.x |
| node-04 | 934.3 ms | 1188.7 ms | 153.4 ms | 0.00 | 18.162.160.x |
| node-05 | 908.7 ms | 961.3 ms | 44.5 ms | 0.00 | 16.163.165.x |
| node-06 | 924.8 ms | 1237.9 ms | 157.6 ms | 0.00 | 16.163.203.x |

Recommendation: **node-02**, policy `general-vpn-v1`, confidence 1.00. Ranked
weights: node-02 0.272, node-03 0.216, node-01 0.182, node-05 0.112, node-06
0.110, node-04 0.108. No exclusions, no loss.

The proxy exits overlap the Mihomo run where the same real nodes were selected
(same subscription), and differ from the direct school egress; node-04's exit
changed between runs, which is expected for a rotating provider pool.

Raw evidence (outside the repository):
`$PHLOGO_WORK/evidence/e2e-school-singbox-evidence.json` and
`$PHLOGO_WORK/evidence/e2e-school-singbox-run.log`.

## 6. Selection replacement (agent)

`cmd/phlogognosis-agent` was run on the school machine with the Actions-built
artifact (tool `871f9e3`) against both hosts. It measures a dedicated measurement
group and applies only the final recommendation to the live Selector group.

Mihomo v1.19.34 (derived config: live Selector + `__phlogo_measure` + listener):

- six nodes measured; selected node-02; `status.json` reports `applied=true` and
  `live_now` equal to the selected node;
- live mixed-port egress after the step: `95.85.94.15` (node-02), while the direct
  school egress is `183.11.219.30`.

sing-box v1.14.8 (converter output → live/measure selectors + two SOCKS inbounds +
Clash API):

- six nodes measured; selected node-02; `applied=true`, `live_now` = node-02;
- a static probe through the live SOCKS inbound returned `95.85.94.15`, matching
  the selected node's exit.

Xray v26.11.9 (converter `v2ray` output → six per-node SOCKS inbounds + live
SOCKS balancer + `RoutingService`, final Actions bundle `b486181`):

- six VLESS nodes measured; general run selected node-01; `applied=true`;
- live SOCKS exit after the step: `85.234.83.209`, matching the selected node's
  measured exit;
- `game_udp` with STUN probes: only node-05/node-06 returned UDP traffic in this
  subscription; selected node-06, `applied=true`, live exit `23.237.50.28`.

This is a real replacement of the managed Selector group's native choice: the
host's own url-test/fallback group is no longer deciding for that group. For
Xray, `xray api bo` replaces the live balancer's override target. Existing
connections are not migrated; only new connections follow the changed selector.

Raw evidence: `$PHLOGO_WORK/evidence/e2e-school-agent-status.json`,
`e2e-school-agent-live.txt`, `e2e-school-sb-agent-status.json`,
`e2e-school-sb-agent-live.txt`, `e2e-school-sb-live-evidence.json`,
`xray-school-agent.out`, `xray-school-status.json`.

## 7. Repeat both runs

Mihomo (Actions artifact + bundled Mihomo, auto-detected Selector):

```bash
gh workflow run e2e-build.yml
gh run watch <run-id> --exit-status
gh run download <run-id> -D e2e-bundle
scp e2e-bundle/phlogo-e2e-bundle/* school-guest:D:/yzd/phlogo-e2e/
scp real-mihomo.yaml school-guest:D:/yzd/phlogo-e2e/config/mihomo-real.yaml
ssh school-guest "cmd /c D:\yzd\phlogo-e2e\run-e2e.cmd"
scp school-guest:D:/yzd/phlogo-e2e/evidence.json ./evidence-mihomo.json
```

sing-box (converter output + static map):

```bash
# outside the repo: restore the old sidecar files from commit 44341ec and
# install its five pinned Node dependencies; verify the bundle SHA-256
node server.mjs   # SUBSTORE_PORT=13000
curl -X POST --data-binary @real-mihomo.yaml   "http://127.0.0.1:13000/convert?target=singbox" -o singbox-outbounds.json

phlogo-e2e -build-singbox singbox-outbounds.json -nodes 6   -out-config config.json -out-map map.json -core-label "sing-box v1.14.8"
# copy the sing-box binary/license from the same Actions bundle, start it, then:
phlogo-e2e -static map.json -workload general_vpn   -url https://www.gstatic.com/generate_204 -out evidence-singbox.json -reveal-ips
```

Xray (converter `v2ray` output → derived config/map/agent, then one-shot agent):

```bash
curl -X POST --data-binary @real-mihomo.yaml "http://127.0.0.1:13000/convert?target=v2ray" -o v2ray.out
phlogognosis-agent -derive-xray v2ray.out \
  -xray-config config.json -xray-map map.json -agent-config-out agent.json \
  -xray-binary xray.exe -nodes 6 -manage=true
# start xray with config.json, then in the same session:
phlogognosis-agent -xray -config agent.json -once -status-out status.json
```

The credential-bearing configs and derived files are removed from the school
machine after each run; only the tool/Mihomo binaries and a wrapper remain.

## 8. What this proves and what it does not

Proved:

- Real sockets through real Mihomo nodes, through sing-box nodes created from the
  same real subscription via the old converter, and through Xray VLESS nodes
  created from the converter's `v2ray` target; all are end-to-end paths.
- Exit IPs differ from direct school egress and across nodes; the proxy pool can
  rotate an exit between runs.
- Phlogo measures real latency/loss/jitter and ranks real paths under
  `general-vpn-v1`.
- An isolated derived config avoids touching the user's live instance and the
  original selection is restored (Mihomo) or left fail-open.
- Credentials stay out of Core and out of the repository; the school-machine
  copies were removed after validation.

Not proved / not done:

- No kernel-level impairment (netem) on the school machine.
- No long-running stability or battery measurement.
- The school machine is a Windows host; results do not generalize to mobile.
- The harness is not a production adapter; a production host must implement
  `generic.Host` and own its credential handling.
- sing-box/Xray coverage depends on the converter's per-protocol filtering and
  legacy-field cleanup; it is not full feature coverage. Xray selects only VLESS
  URIs, not Hysteria2.

## 9. Other cores

The old Sub-Store sidecar (`deploy/substore-sidecar` at commit `44341ec`) is the
conversion tool referenced by the user. It is restored from git history, not
committed as a runtime dependency:

- Its bundle is pinned by commit and SHA-256 (503,527 bytes).
- It emits proxy lines or a partial config, not a complete core config; the
  `-build-singbox` mode wraps those outbounds into a runnable sing-box config with
  one SOCKS inbound per node.
- sing-box and Xray were tested this round. Xray uses the `v2ray` target's URI
  lines and assembles a full config through `-derive-xray` (per-node SOCKS
  measurement inbounds + live balancer).
