# 04 Phase 0 baseline（只读）

- 日期：2026-12-11
- 仓库：`takomitkm/PhlogoGnosis`
- 分支：`plan/embedded-unfinished`（从 `main` 7527124 拉出）
- main 基线：`7527124`，与 `origin/main` 一致（`git rev-list --left-right --count HEAD...@{upstream}` = `0 0`）
- 文档上传提交：`ce7b441`（docs-only），GitHub Actions `Go verify` run `48664118973` 成功
- 本地环境：Windows 11，工作树干净；本机未安装 Go 工具链，编译与测试按用户要求全部由 GitHub Actions 执行
- 基线测试：`go test ./...` / `-race` 由 `go-verify.yml` 的 `verify` job 在 ubuntu-latest 执行，最近一次 main 提交为 success（46–49 秒级）

## 04 现状核对（只读代码）

- `measurement/netmacro/stun.go` 的 `decodeSTUNAddress` 已支持 IPv6 XOR-MAPPED-ADDRESS（family 0x02，16 字节 XOR）。
- `udpSTUNNAT` 在无 alternate endpoint 时把 `NATType` 置为 `unknown` 并给出 reason；本次新增 `stun.ip_family` 与 `stun.ipv6_nat_class`。
- `measurement/defaults/registry.go` 注册 STUN 矩阵；本次新增 `STUN_IP_FAMILY`、`STUN_IPV6_NAT_CLASS`。

## 证据

- 代码：`measurement/netmacro/stun.go`、`measurement/netmacro/stun_test.go`、`measurement/defaults/registry.go`
- CI：本分支 push 后 `Go verify`（见最终运行记录）
