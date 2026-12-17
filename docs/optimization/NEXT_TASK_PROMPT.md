# NEXT_TASK_PROMPT — 第二阶段第六批:REMAINING C 组 P1 批量

前置状态: 第一至五批已完成,A/B 组与 C 组 P0 清零。基线 `go build/vet/test -count=1 ./...` 全绿(30 包),改动包 `-race` 干净。现场先读 `hub/docs/optimization/AUDIT_BASELINE.md`、`PHASE2_FIX_REPORT.md`、`PHASE2_REMAINING_ISSUES.md`(C 组)、`audit/02-session-export.md`、`audit/03-doctor-gc-status.md`。

执行纪律与前五批相同: 每问题先复现(RED)再加回归测试后修复;不改 CLI/MCP/数据格式兼容;不新增依赖;不为过测试弱化断言;批末 `go build ./... && go vet ./... && go test -count=1 ./...` + 改动包 `-race`;完成即停止等待确认。

## 任务 1(P1):doctor "不存在"与"无法读取"系统性混同(审计 03 D2)

- 位置: `doctor.go` existsDir/existsAny 吞 err;4 处 WalkDir 回调吞错;`doctor_p5.go:29/35/46` ReadDir 丢 err。探针:staging 不可读 → pass "no staging directory yet";sessions 根不可读 → 完整性检查给绿;shared chmod 000 → fail 指向 "run hub init"(对已有仓库重复初始化的危险指令)。
- 修复: 三态化(存在/不存在/不可读),不可读 → warn 显式"无法读取"并给出安全指令(绝不指向破坏性补救);保持检查项名称与条数(27 PASS + 2 WARN 基线)、rc 0/1/2 语义、真实根零新增 fail。

## 任务 2(P1):gc 删 lock 文件(宣称保护)+ 清扫失败写成成功(审计 03)

- 位置: `gc.go` sweep 路径(sweepTmp/Collect):isLock 判定与 atomicio.Sweep 的 `.tmp-*` 前缀删除存在口径差(lock 后缀孤儿名被删);清扫目录读失败被吞、报告照常成功。
- 修复: 删除集合与 isLock 口径对齐(宣称保护的一律不删);清扫失败显式传播/记入报告,不得静默成功。保持 gc --json 形状(103-f5 gate 断言字段零位移)。

## 任务 3(P1):export 三 High(审计 02)

- 位置: `internal/export/export.go`:测试子命令执行失败被吞(测试结果虚报)、输出文件写入失败被吞(交付包不完整但看起来成功)、manifest 自指哈希(SHA256SUMS 对 manifest 自身的哈希不正确)。
- 修复: 子命令失败反映进测试结论;写失败中断并显式报错,绝不产出"看起来成功"的交付包;自校验覆盖清单修正。不改交付包设计目标与格式。

## 任务 4(P1):session 索引并发、manifest 零校验、WalkDir 吞错(审计 02 D-S2/S3/S4)

- D-S2: Seal/Import 的索引 read-modify-write 无锁 → `hub/var/state/session.lock` 加 LOCK_EX 包住(8 并发 Import 探针:8 键只剩 1、4/8 直接 rename 失败;第三批 atomicio 已消 tmp 名竞态,本项补索引 RMW 原子性)。
- D-S3: Import 重算分片 sha 与 manifest 比对,不符 → note+跳过不索引(不覆盖不改文件;接收侧零校验 → 多校验)。
- D-S4: Import WalkDir 返回值接住,不可读目录逐个记 note(部分导入不再报成"成功、什么都没看到")。
- 事件格式/导入协议/包结构一律不变,修复只做"多校验、多报告"。

## 需要用户批准才动的项(本批不做,列入决策清单)

- C8 CLI extractFlags 静默丢未知 flag(拼错 `--dry-run` 会进真实执行;修复=未知 flag 报错,改 rc 语义,需批准)。
- C9 CLI `internal current-activate` 绕过激活审批门(建议接入 approval 检查+help 列出,属安全门变更,需批准)。

## 明确不在本批

P2 项(atomicio.Sweep mtime 门槛、gen.Activate 目录 fsync/target 校验、current 切换双实现、uplock RemoveStale 竞态、doctor p6 read-only 检查内写测试文件、mcp 审计痕迹)与 P3(冗余提取、删除候选执行含 `internal atomic-write`/`sweep` 子命令去留)→ 第七批。

## 交付物

更新 PHASE2_FIX_REPORT.md / PHASE2_TEST_REPORT.md / PHASE2_REMAINING_ISSUES.md / NEXT_TASK_PROMPT.md(第七批 = P2+P3)。提交按 AGENTS.md 内联身份,hub 源码变更同轮跑 `hub/integrations/hub-publish-public.sh`。
