# NEXT_TASK_PROMPT — 第二阶段第七批:C 组收尾 P1 + P2 批量

前置状态: 第一至六批已完成。A/B 组清零;C 组 P0 清零;C 组 P1 仅剩 CLI 两项(需用户批准,见下)与本批任务 1。基线 `go build/vet/test -count=1 ./...` 全绿(30 包),改动包 `-race` 干净。现场先读 `hub/docs/optimization/PHASE2_REMAINING_ISSUES.md`(C 组 4/10-15)、`audit/01-update.md`(H-1..H-4)、`audit/06-fs-core.md`(M1/M4/M5/M6)、`audit/03-doctor-gc-status.md`、`audit/05-mcp.md`(D-1/D-2)。

执行纪律与前六批相同: 每问题先复现(RED)再加回归测试后修复;不改 CLI/MCP/数据格式兼容;不新增依赖;不为过测试弱化断言;批末 `go build ./... && go vet ./... && go test -count=1 ./...` + 改动包 `-race`;完成即停止等待确认。

## 任务 1(P1):update Rollback 四缺陷(审计 01 H-1..H-4)

- 位置: `internal/update/transaction.go` Rollback 路径。
- H-1: `--to` 参数被忽略(回滚目标不受控);H-2: 失败路径静默假成功;H-3: symlink 切换失败 `return result, nil`(报告成功而数据受损);H-4: 硬编码 HOME(用户目录不可重定位,测试不可注入)。
- 修复: 目标校验(不存在/不匹配 → 显式错误,rc 语义按现有 CLI 契约);失败必带错误返回;symlink 失败传播;HOME 经 root/config 解析注入。回滚是数据安全红线路径,RED 逐条实证后修。

## 任务 2(P2):fs 核心四项(审计 06 M1/M4/M5/M6)

- M1: `atomicio.Sweep` 无 mtime 门槛(并发写入中的 temp 被扫走)→ 加最小年龄门槛(如 ≥1h,常量命名+注释;门槛内文件本轮不删,下次清扫)。
- M4: `gen.Activate` 无目录 fsync、不校验 target 完整性 → 补 fsync 与 target 校验(注意:激活后禁止对真实根跑 96/97 gate,单测覆盖)。
- M5: current 切换双实现且 temp symlink 名冲突 → 收编为单实现(原子 rename 语义不变)。
- M6: `uplock.RemoveStale` Probe→Remove 竞态 → 以 O_EXCL/原子语义消除 TOCTOU。

## 任务 3(P2):doctor p6 read-only 检查内写测试文件(审计 03)

- 位置: `doctor_p6.go` 在 read-only 检查中向 `var/backup` 写探针测试文件 → 改为只读探测(os.Access/Stat),不产生任何落盘副作用;检查项名与条数不变。

## 任务 4(P2):mcp 审计缺口(审计 05 D-1/D-2)

- 审计写失败仅 stderr 打印 → 结构化上报(工具结果 note 或 status 字段,不改工具 Schema);schema 校验拒绝的请求零审计痕迹 → 拒绝也入审计(记录 tool 名+拒绝原因,不记参数值)。

## 需要用户批准才动的项(持续挂起)

- C8 CLI `extractFlags` 静默丢未知 flag(修复=未知 flag 报错,改 rc 语义)。
- C9 CLI `internal current-activate` 接入激活审批门(安全门变更)。

## 明确不在本批

P3 全部(冗余提取:哈希 7→2/runSQL/CLI 解析器 7→1/JSON 输出块 28→助手;删除候选执行:update.WriteJSON、gen.NewStagingID/NewStagingDir、pathsec.SafeJoin,条件项 gen.SweepOrphanLinkTemp、uplock.RemoveStale;帮助文本补全;测试缺口补强)→ 第八批(最后批,须逐项证明调用者/兼容性/安全职责后方可删)。

## 交付物

更新 PHASE2_FIX_REPORT.md / PHASE2_TEST_REPORT.md / PHASE2_REMAINING_ISSUES.md / NEXT_TASK_PROMPT.md(第八批 = P3)。提交按 AGENTS.md 内联身份,hub 源码变更同轮跑 `hub/integrations/hub-publish-public.sh`。
