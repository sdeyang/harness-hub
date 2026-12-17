# NEXT_TASK_PROMPT — 第二阶段第三批:中风险数据校验 + 原子写收编

前置状态: 第一批(update 三缺陷+bundle 竞态)与第二批(skillpipe 符号链接/FromPath 边界/失败回滚、upcache transport 门)已完成。基线 `go build/vet/test -count=1 ./...` 全绿(30 包),改动包 `-race` 干净。现场先读 `hub/docs/optimization/AUDIT_BASELINE.md`、`PHASE2_FIX_REPORT.md`、`PHASE2_REMAINING_ISSUES.md` 与 `audit/06-fs-core.md`、`audit/07-data-modules.md`。

执行纪律与前两批相同: 每问题先复现(RED)再加回归测试后修复;不改 CLI/MCP/数据格式兼容;不新增依赖;不为过测试弱化断言;批末 `go build ./... && go vet ./... && go test -count=1 ./...` + 改动包 `-race`;完成即停止等待确认。

## 任务 1(P1):cas.Put 去重复验内容

- 位置: `internal/cas/cas.go` `Put` — 去重仅比 size,同名已存在 blob 内容损坏时被当命中返回,内容寻址契约被破坏。
- 修复: 命中路径对已存在 blob 复算 sha256 与期望哈希比对;不一致 → 明确错误(报告 blob 损坏),绝不静默覆盖有效数据、绝不返回假命中;保持 CAS 现有协议与目录布局。
- 测试: 正常 put / 重复 put 同内容命中 / 已存在 blob 内容被篡改(注入损坏)→ 错误且损坏 blob 不被覆盖 / blob 缺失竞态路径。

## 任务 2(P1):conflict.Scan MachineID 错误处理

- 位置: `internal/conflict/conflict.go` `Scan` — MachineID 读取失败被忽略,三方判定(本机/对端/基线)退化。
- 修复: MachineID 无效/读取失败 → 明确错误传播(该仓扫描结果标记不可信),不允许静默降级三方判定;保持冲突检测协议与拒绝 LWW 原则。
- 测试: 正常三方 / machine.toml 缺失 / 损坏 / 空 machine_id → Scan 明确失败,不产出误判。

## 任务 3(P1):kbvec.Search 模型一致性门

- 位置: `internal/kbvec/kbvec.go` `Search` — 不读 meta,embedding 模型更换后新旧向量混算静默劣化。
- 修复: 搜索前比对查询向量与库内 meta 的模型标识;meta 缺失 → 明确错误(要求 reindex);模型不匹配 → 明确错误(使用现有安全降级方式,不静默混算)。不改向量库 schema(先现场确认 meta 表现有字段)。
- 测试: 同模型正常搜索 / meta 缺失 / 模型 A 库 + 模型 B 查询 → 明确拒绝 / 空库行为不变。

## 任务 4(P2):手写 tmp+rename 收编 atomicio

- 位置(audit/07 清点): `cas` ref 写、`bundle` manifest 写、`conflict` 记录写、`session`×2(seen/index)、`cli/p5`×2。
- 要求: 逐处确认语义等价(权限位、备份需求、目录位置)后替换为 `atomicio.Write`(必要时 Options 零备份);不能替换处(如需要 O_EXCL 创建、目录 fsync 语义)写明原因保留并加注释。必须检查 write/fsync/rename 全链错误;临时文件清理交 atomicio。
- 测试: 每处至少一条"写失败不留 .tmp 残留且原文件不变"回归。

## 任务 5(P2):skillpipe 写 shared 过 SharedContentGuard

- 位置(audit/06 M8): `Import`/`Adopt` 写 shared 域正文与 .adopt.json 不经 MCP 侧 `SharedContentGuard`(实证 HUB_ROOT 与 /home/user token 可入库)。
- 修复: 复用现有守卫(先确认其导出面与 MCP policy.go 实现;不新建第二套);技能正文含机器绝对路径/token 形态 → 按现有守卫语义拒绝或告警,与 MCP `hub_shared_write` 行为对齐。保持技能格式兼容。
- 测试: 含 token 形态正文导入被拒 / 干净技能不受扰 / 与 MCP 路径行为一致性断言。

## 明确不在本批

doctor --fix 越界、session Import 三缺陷、dirHash 内容化、Rollback 系列、export 三 High(见 REMAINING B/C 组,属上层排期决策);CLI 解析器统一与帮助补全(第六批);删除候选执行(第六批)。

## 交付物

更新 PHASE2_FIX_REPORT.md / PHASE2_TEST_REPORT.md / PHASE2_REMAINING_ISSUES.md / NEXT_TASK_PROMPT.md(第四批 = REMAINING B 组:update 调用点吞错与 smoke 恢复红线)。提交按 AGENTS.md 内联身份,hub 源码变更同轮跑 `hub/integrations/hub-publish-public.sh`。
