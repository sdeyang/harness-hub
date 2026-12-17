# NEXT_TASK_PROMPT — 第二阶段第四批:update 调用点吞错与 smoke 恢复红线(REMAINING B 组)

前置状态: 第一至三批已完成(update 三缺陷+bundle 竞态;skillpipe 符号链接/FromPath/回滚+upcache transport 门;cas/conflict/kbvec 数据校验+atomicio 收编+SharedContentGuard)。基线 `go build/vet/test -count=1 ./...` 全绿(30 包),改动包 `-race` 干净。现场先读 `hub/docs/optimization/AUDIT_BASELINE.md`、`PHASE2_FIX_REPORT.md`、`PHASE2_REMAINING_ISSUES.md`(B 组)、`audit/01-update.md`。

执行纪律与前三批相同: 每问题先复现(RED)再加回归测试后修复;不改 CLI/MCP/数据格式兼容;不新增依赖;不为过测试弱化断言;批末 `go build ./... && go vet ./... && go test -count=1 ./...` + 改动包 `-race`;完成即停止等待确认。

## 任务 1(P1,红线优先):smoke 失败恢复三吞(C-2)

- 位置: `internal/update/transaction.go:392/394/397` — smoke 失败后回滚三动作(pointer 切换、锁写、状态记录)错误被 `_ =` 吞:恢复失败仍记 ROLLED_BACK、Detail 失真、current 可指向 smoke 失败代。任务书红线:「恢复失败,但最终结果仍然报告成功」禁止。
- 修复方向: 恢复动作错误传播进 result(ROLLED_BACK 只在恢复成功后报告;恢复失败 → 显式 RECOVERY_FAILED 状态/Detail)。先现场确认现有 smoke 失败路径的 rc 语义,不得改变 CLI 退出码契约。
- 测试: 注入 pointer 切换失败/锁写失败/状态记录失败 → 结果不得显示正常 ROLLED_BACK;全成功路径行为不变。

## 任务 2(P1):AppendHistory 调用点吞错

- 位置: `recordApplyVerdict`(transaction.go:423)、`Rollback`(:783)、stage(:181)、`Deactivate`(:981)对 AppendHistory 的 `_ =`。第一批已把函数本体修成"损坏历史拒绝覆盖",现在写失败完全无感知。
- 语义决策(现场评估后定,写入 FIX_REPORT): 历史是 Rollback 的功能依赖(找上一代)→ 关键化(失败阻止);纯记录用途 → 辅助化(report.Detail 记录可诊断信息,不阻止主操作)。禁止"静默不追加"。
- 测试: 历史目录只读 → 各调用点行为符合所定语义;Detail 含可诊断信息。

## 任务 3(P1):dirHash 内容化 + snapshotUserData 三分(任务书第一阶段点名,audit/01 C-4)

- 位置: `internal/update/update.go` dirHash(只哈希相对路径不哈希内容)、`transaction.go` snapshotUserData(吞读错)。
- 修复(任务书逐字要求): 文件顺序确定、相对路径参与摘要、**实际文件内容参与摘要**、读取错误与目录遍历错误显式处理、读取失败不得当目录不存在、校验失败不得伪装成功;snapshotUserData 区分"目录不存在/读取失败/真实变化"三态,消灭"用户数据已保全"假阳性。
- 测试: 内容变路径不变 → 摘要必须变;目录不可读 ≠ 不存在;回滚完整性校验在真实损坏时报警(第一批 TestRollbackIntegrity 已锁吞错路径,补内容化断言)。

## 明确不在本批

C 组 P0(doctor --fix 越界删用户数据、session Import 丢对端事件)属上层排期决策,未获用户点名不进;C4 Rollback 系列若任务 3 现场发现与 dirHash 强耦合,只记录不扩大。

## 交付物

更新 PHASE2_FIX_REPORT.md / PHASE2_TEST_REPORT.md / PHASE2_REMAINING_ISSUES.md / NEXT_TASK_PROMPT.md(第五批 = REMAINING C 组 P0 两项,待用户批准排期)。提交按 AGENTS.md 内联身份,hub 源码变更同轮跑 `hub/integrations/hub-publish-public.sh`。
