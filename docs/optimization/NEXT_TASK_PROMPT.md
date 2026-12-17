# NEXT_TASK_PROMPT — 第二阶段已完结(2026-12-18)

第一至八批全部完成,无待批项,无遗留任务。

- 第一阶段:全模块审计基线(22 项缺陷,audit/00-07,全附 file:line 证明链)。
- 第二阶段八批修复:A/B/C 组 P0/P1/P2(批 1-7)+ P3 全部(批 8,含用户 blanket 授权的 C8 未知 flag rc 与 C9/current-activate 定性文档化)。
- 终态验证(批 8 提交前实测):`go build/vet/test -count=1 ./...` 全绿(30 包);改动 13 包 `-race` 干净;真实根 `hub doctor` = rc=1(27 PASS + 2 WARN + 0 FAIL,基线保持);真实根 `hub gc --json` 14 条形状断言逐项过;NOT_IMPLEMENTED 文案与 rc=3 逐字未动;rc 基线 39 入口由 TestRcBaseline 钉死。
- 提交链(全部已推 origin/main,公开仓同步 972fc4e):4ab04ba(基线)→ ca845a8 → 020efdb → 0c8df92 → 4d3e0c2 → adb2a84 → b9297db → ce6c06d → ecf9234 → 41ebda9 + 69dbc68(gofmt)+ e40eed2(docs)。

## 遗留决策清单(记录不修,后续阶段起步项)

1. mcp D-2:schema 层 -32602 拒绝零审计痕迹(审计流语义=工具调用层,改之变流语义)。
2. kbvec:同维度异模型仅凭 dims 不可证(meta 记模型名,端点身份需 /props 类接口,未扩面)。
3. `hub gc` 默认真删(F5 既定设计,gate 断言 dry_run is False,不宜改默认)。
4. CLI 根解析先于子命令校验(根不可解析 → rc=1 而非 rc=3,D7 设计内,STATE.md 已注记)。
5. export flat 工件名净化规则(`/`→`_`)与 gate 断言耦合,改名需同步 gate。
6. AGENTS.md 受保护:本阶段未触碰;STATE.md rc=3 补全已按非保护文档处理。

后续若开第三阶段,从上述清单与 STATE.md 已知陷阱起步;本文件不再维护任务书。
