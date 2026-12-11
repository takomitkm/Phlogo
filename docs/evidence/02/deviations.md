# 02 偏差台账

| id | 类别 | 说明 | 处置 |
|---|---|---|---|
| D-01 | ENV-BLOCKED | 102（Debian 13）无 `tc`、无 sudo 密码，无法本地施加 netem | 二进制在 102 上按设计 skip；内核级验证改在 GitHub Actions ubuntu runner 完成（run 48680864159） |
| D-02 | ENV-BLOCKED | 本机为 Windows，无 netns/tc | 仅作为构建/脚本宿主；所有编译与 netem 执行在 Actions |
