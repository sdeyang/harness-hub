# NEXT_TASK_PROMPT — 第二阶段第八批(最后批):P3 冗余提取与删除候选

前置状态: 第一至七批已完成。A/B 组清零;C 组 P0/P1/P2 清零,仅剩 CLI 两项(需用户批准,持续挂起)。基线 `go build/vet/test -count=1 ./...` 全绿(30 包),改动包 `-race` 干净。现场先读 `hub/docs/optimization/PHASE2_REMAINING_ISSUES.md`(16-19)、`audit/04-cli.md`、`audit/06-fs-core.md`、`audit/07-data-modules.md`。

执行纪律与前七批相同: 每问题先复现(RED)再加回归测试后修复;不改 CLI/MCP/数据格式兼容;不新增依赖;不为过测试弱化断言;批末 `go build ./... && go vet ./... && go test -count=1 ./...` + 改动包 `-race`;完成即停止等待确认。

## 任务 1(P3):冗余提取(行为零变化的收编,逐项现场证明)

- 哈希计算 7 处 → 2 处收口(sha256 文件哈希家族;注意各调用点的 size/流式差异)。
- `runSQL` 收编(kbindex/kbvec 重复的 sql.DB 打开/关闭样板)。
- CLI 参数解析器 7 套 → 1 套(保持每命令现有接受面与 rc 完全一致,extractFlags 语义不动——其未知 flag 问题属 C8 需批准)。
- JSON 输出块 28 处 → 统一助手(输出字节序不变,用现有测试快照锁定)。
- unquote 去重、LoadTable 合并(现场核实调用者后)。

## 任务 2(P3):删除候选执行(每项先证明:无调用者、无外部兼容依赖、无隐含安全职责、删除不影响他模块;证不了就保留只优化)

- `update.WriteJSON`(审计:零调用者)。
- `gen.NewStagingID`/`NewStagingDir`(现场 grep 证明)。
- `pathsec.SafeJoin`(被 Within/EvalSymlinks 取代后是否零调用)。
- 条件项: `gen.SweepOrphanLinkTemp`、`uplock.RemoveStale`(第七批已修实现,确认生产调用者后再定去留)。
- `internal atomic-write`/`sweep` 子命令去留(若删除=CLI 面收缩,须用户批准;默认保留)。

## 任务 3(P3):文档与测试缺口

- 帮助文本补全(8 子命令 + 5 参数)、STATE.md rc=3 清单补全(注意 AGENTS.md 受保护,写入需用户授权流程)。
- mcp toolList 拆分(410 行单函数 → 按区块,行为零变化)、双重 REJECT 前缀修复(cas 包去前缀或 MCP 剥前缀,择一,文本面行为)。
- 测试缺口补强: project.Archive 确定性、integration.Verify 四态、mcp 并发/ServeStdio、doctor --fix 路径(已有部分,补缺口)。

## 需要用户批准才动的项(持续挂起)

- C8 CLI `extractFlags` 静默丢未知 flag(修复改 rc 语义)。
- C9 CLI `internal current-activate` 接入激活审批门(安全门变更)。

## 交付物

更新 PHASE2_FIX_REPORT.md / PHASE2_TEST_REPORT.md / PHASE2_REMAINING_ISSUES.md(收口:全清单终态)/ NEXT_TASK_PROMPT.md(改为「第二阶段完成,遗留决策清单」)。提交按 AGENTS.md 内联身份,hub 源码变更同轮跑 `hub/integrations/hub-publish-public.sh`。批末附第二阶段总结:22 项缺陷基线 → 修复统计、兼容性清单、挂起决策项。
