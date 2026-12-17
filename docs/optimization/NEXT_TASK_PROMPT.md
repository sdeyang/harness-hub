# NEXT_TASK_PROMPT — 第二阶段第五批:REMAINING C 组 P0 两项(需用户点名批准后启动)

前置状态: 第一至四批已完成,REMAINING A/B 组清零。基线 `go build/vet/test -count=1 ./...` 全绿(30 包),改动包 `-race` 干净,update 46 测试。现场先读 `hub/docs/optimization/AUDIT_BASELINE.md`、`PHASE2_FIX_REPORT.md`、`PHASE2_REMAINING_ISSUES.md`(C 组)、`audit/02-session-export.md`、`audit/03-doctor-gc-status.md`。

执行纪律与前四批相同: 每问题先复现(RED)再加回归测试后修复;不改 CLI/MCP/数据格式兼容;不新增依赖;不为过测试弱化断言;批末 `go build ./... && go vet ./... && go test -count=1 ./...` + 改动包 `-race`;完成即停止等待确认。

## 任务 1(P0):doctor --fix 越界 sweep 用户数据

- 位置(审计 03 Critical): `internal/doctor/doctor_p5.go`/`doctor_p6.go` 的 --fix 路径对 hub/+projects/ 每目录执行 sweep 类清理,越出 gc 白名单,可删用户数据。
- 修复方向: --fix 只允许修改明确白名单对象(与 gc 白名单对齐);越界清理逻辑移除或降级为只报告;修复失败必须显式反馈。保持 doctor 检查覆盖与退出码语义。
- 测试: --fix 对非白名单用户文件零删除(RED 实证删除在先)/ 白名单对象正常修复 / 检查覆盖与 rc 语义不变。

## 任务 2(P0):session Import 分片冲突丢对端事件

- 位置(审计 02 Critical): `internal/session/session.go` Import — 本机已有同名 sealed 分片与对端内容冲突时,丢对端事件并把该 shard key 标已摄取 → 对端数据永久不可达。
- 修复方向: 冲突(同 key 不同内容)不得静默丢弃+标记;按现有 manifest/事件格式给出可诊断冲突报告,对端数据以不覆盖本机 sealed 数据的方式保全(具体策略现场评估:落冲突命名分片或显式拒绝,保持导入协议兼容)。
- 测试: 同 key 异内容冲突 → 对端事件零丢失+显式报告(RED 实证丢失在先)/ 正常导入与幂等路径零变化 / sealed 数据不可变性保持。

## 明确不在本批

C 组其余 P1/P2(gc 删 lock、export 三 High、session 并发/manifest、CLI extractFlags/current-activate、atomicio.Sweep mtime、gen.Activate、uplock 竞态、doctor p6 写测试文件、mcp 审计痕迹)按 REMAINING 顺序列第六批起;P3 冗余提取与删除候选执行(第六批,含 internal atomic-write/sweep 子命令去留评估)。

## 交付物

更新 PHASE2_FIX_REPORT.md / PHASE2_TEST_REPORT.md / PHASE2_REMAINING_ISSUES.md / NEXT_TASK_PROMPT.md(第六批 = C 组 P1 批量)。提交按 AGENTS.md 内联身份,hub 源码变更同轮跑 `hub/integrations/hub-publish-public.sh`。
