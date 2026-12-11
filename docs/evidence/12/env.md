# 12 环境与权限探测

- 本机开发环境：Windows 11，普通用户；默认套件不依赖 root/ICMP。
- GitHub Actions `ubuntu-latest`：`go test ./...` 不跑 netns/root 用例；`testing/pmtu` 仅在 `-tags pmtu` 且 Linux 下编译。
- 真实瓶颈验证计划在执行机上用 `ip netns` + veth（MTU 1300）做，运行前检查 `id -u` / `sudo -n true`；无权限则记 `ENV-BLOCKED`，不把模拟结果写成真实部署验证。
- 代理/TUN 可能改变 MTU 与 ICMP 行为，执行时记录环境。
