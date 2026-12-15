# 功能收口链 F1–F7 终态收口说明

日期:2026-12-13。链:hub-func-01 … hub-func-07(笔记本 primary cron 自治链)。

## 终态判定(STATE「功能收口链 F1–F7 路线图与终止条件」节五条逐一)

1. **未实现命令族清空** ✅:`canary`/`memory seal`/`project archive`/`skills` 已实现(F7);rc=3 仅剩刻意保留项——激活族 `integration activate|deactivate|stage|apply`(未获用户批准,只出 dry-run)+ 裸族 `hub mcp`/`--version`/`update`/`session`(P1 不变量)+ P1 不变量裸 `knowledge`/`integration`/`memory`。
2. **检索能力** ✅(F3/F6):hub/docs 入 FTS5 两域索引、读检索计入审计、语义入口 `knowledge embed` + `search` 门面(FTS5→向量回落)。
3. **双机一致性** ✅(F2 起持续):只读对账 `reconcile-peers.py` + 信箱对齐配方;终态 verdict=DRIFT,唯一残留=主机侧 doctor_warns 组件缺口(basic-memory-env/project-repo,属 F8 待批准,非链失败)。
4. **交付包刷新** ✅(F7):`hub/dist/deliverables/20261213-0.9.0-f7/`(全量 export,含 go test);105-f7-gate 全过 + SHA256SUMS 封存。
5. **证据落位 + 链终止** ✅:证据 `hub/var/log/acceptance/func07/`;STATE 标 `FUNC_DELIVERED`;**链终止,不排任何后续任务**。

## 唯一可选后续(非链阶段,需用户批准)

- **F8:主机侧 basic-memory + embedding 部署**(主机侧下载/组件安装属 REQUIRES_USER_APPROVAL;当前只出 dry-run)。
- 激活族 `integration activate|deactivate|stage|apply` 的实现与激活(需用户批准)。

## 链存活机制回顾(供后续链参考)

收尾顺序硬规则(commit→sums→排链→回复最后)+ STATE 路线图节唯一事实源 + 每轮向主机发对齐任务。watchdog 已废除(2026-12-13 用户指令);断链恢复=用户知会后人工排 CONTINUE one-shot。