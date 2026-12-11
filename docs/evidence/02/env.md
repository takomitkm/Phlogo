# 02 环境探测

| 环境 | root/CAP_NET_ADMIN | tc / sch_netem | 结论 |
|---|---|---|---|
| 102 `debian-h61`（Debian 13，kernel 6.12.111） | 无 sudo 密码 | `tc` **未安装** | 本地 netem 运行 `ENV-BLOCKED`，测试按设计 skip |
| GitHub Actions `ubuntu-latest` | 有 passwordless sudo | `iproute2` 可用，`sch_netem` 可用 | **已验证**：run 48680864159 五个场景全 PASS（见 `run.md`） |

说明：本机开发环境为 Windows，无 netns/tc；Netem 仅作仓库内部测试工具，不是产品能力，产品运行时不需要任何特权。与 08/12 的 netns/sysctl 使用错开；本工具只改 `lo` 的 qdisc，不碰其他接口。
