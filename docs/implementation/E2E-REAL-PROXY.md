# Real Proxy End-to-End Validation

> 状态：当前实现（Mihomo 实测完成；其他核尚未实测）
> 证据基准：2026-12-11；学校机器 `WIN11-HV1`；Actions 构建提交 `b046512`，Mihomo v1.19.34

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

## 5. Repeat the run

```bash
# 1. Build the harness and bundle Mihomo in GitHub Actions
gh workflow run e2e-build.yml
gh run watch <run-id> --exit-status
gh run download <run-id> -D e2e-bundle

# 2. Copy to the school machine (config is supplied separately; never commit it)
scp e2e-bundle/phlogo-e2e-bundle/* school-guest:D:/yzd/phlogo-e2e/

# 3. Run (the script uses absolute paths; auto-detects the Selector group)
ssh school-guest "cmd /c D:\\yzd\\phlogo-e2e\\run-e2e.cmd"

# 4. Fetch evidence
scp school-guest:D:/yzd/phlogo-e2e/evidence.json ./evidence.json
```

`run-e2e.cmd` is a two-line wrapper around:

```text
phlogo-e2e.exe -spawn mihomo.exe -config config\mihomo-real.yaml -workdir run \
  -nodes 6 -workload general_vpn -url https://www.gstatic.com/generate_204 \
  -out evidence.json -reveal-ips
```

## 6. What this proves and what it does not

Proved:

- Real sockets through real Mihomo nodes; per-path selection is effective.
- Exit IPs differ from direct egress and across nodes.
- Phlogo measures real latency/loss/jitter/throughput and ranks real paths.
- An isolated derived config avoids touching the user's live instance and the
  original selection is restored.
- Credentials stay out of Core and out of the repository.

Not proved / not done:

- Other proxy cores (sing-box, Xray) are **not** tested in this round.
- No kernel-level impairment (netem) on the school machine.
- No long-running stability or battery measurement.
- The school machine is a Windows host; results do not generalize to mobile.
- The harness is not a production adapter; a production host must implement
  `generic.Host` and own its credential handling.

## 7. Other cores and the old conversion tool

The old branch used the Sub-Store conversion sidecar
(`deploy/substore-sidecar/` at commit `44341ec`): a thin POST wrapper around
`tbxark/sub-store-convert`'s bundle, accepting Clash/mihomo YAML and producing
proxy lines for `singbox`, `v2ray`, `uri` and client-specific formats. It was
validated on the same kind of real subscription.

It is **not resurrected or executed in this round**:

- Its output is proxy lines, not a complete sing-box/Xray config; a runnable
  other-core test needs per-core inbound/outbound and routing assembly.
- The current tree has no `deploy/` directory; the sidecar lives only in git
  history (`git show 44341ec:deploy/substore-sidecar/README.md`).
- Docker is unavailable on the school machine; Node 22 + pnpm are available, so
  running the sidecar would be possible after restoring its bundle and
  dependencies.

If a future round tests sing-box/Xray, the expected path is: convert the real
Mihomo YAML with that sidecar → wrap the produced outbounds into a full
per-core config with one SOCKS inbound per node → reuse `cmd/phlogo-e2e`'s
measurement/report layer with a static per-path SOCKS map. Until then, the
Mihomo result above is the only real-proxy evidence.