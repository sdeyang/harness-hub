# NEXT_TASK_PROMPT — 第二阶段第二批:Skillpipe 安全 + Upcache scheme 门

前置状态: 第一批(update AppendHistory/backupState/CompareSemver + bundle 测试竞态)已完成,基线 `go build/vet/test -count=1 ./...` 与 `-race` 全绿,HEAD 见 git log(提交信息 `fix(update): phase2 batch1 ...`)。现场先读 `hub/docs/optimization/AUDIT_BASELINE.md`、`PHASE2_FIX_REPORT.md`、`PHASE2_REMAINING_ISSUES.md` 与 `audit/06-fs-core.md`、`audit/07-data-modules.md`。

执行纪律与第一批相同: 每问题先复现再加回归测试后修复;不改 CLI/MCP/数据格式兼容;不新增依赖;不为过测试弱化断言;批末 `go build ./... && go vet ./... && go test -count=1 ./...` + 改动包 `-race`;完成即停止等待确认。

## 任务 1(P0):filesUnder 符号链接不追链

- 位置: `internal/skillpipe/skillpipe.go` `filesUnder`(:180-200,Walk+Lstat 把 symlink 条目过 `!fi.IsDir()` 当正文),`Import`(:442)/`Adopt`(:774) 的 `os.ReadFile` 追链;`atomicio.go:52` 只查目标不查源。
- 修复: 文件枚举逐条 Lstat 判定,`ModeSymlink` 跳过(不列不读);顶层 `SkillDirs` 的 EvalSymlinks 行为保持文档化现状。约 5 行。
- 测试: 源树内 `references/leak.txt -> 外部私钥` 导入后不得落地;普通文件/目录树行为不变;目录符号链接(整技能)按现有语义处理并记录决策。

## 任务 2(P0):AdoptCheck FromPath 边界校验

- 位置: `skillpipe.go` `AdoptCheck` 读 `.adopt.json` 的 `FromPath` 零校验(实测 6 个 `..` 越出 HUB_ROOT 读任意文件;单条硬错中断整份报告;peer 可投递该文件)。
- 修复: `.adopt.json` 视为不可信输入;FromPath 解析后必须落在 HUB_ROOT(复用 `pathsec`/`domain` 现成能力,不新写解析);处理绝对路径、`..` 段、符号链接(逐段 EvalSymlinks 或 EvalSymlinks 后 Within 复检)、空路径;非法记录 → 该条目标注诊断(报告继续处理其余合法条目),绝不读 HUB_ROOT 外文件。
- 测试: 正常相对路径 / 单层与多层 `..` / 绝对路径 / 符号链接逃逸 / 不存在文件 / 恶意 .adopt.json / 合法+非法混合报告。

## 任务 3(P0):upcache CloneAt scheme 白名单

- 位置: `internal/upcache/upcache.go` `CloneAt` 对 manifest `repo` 无 scheme 白名单,`ext::` 让 git 执行外部命令(manifest 经 peer 同步,内容半可信)。
- 修复: 白名单 = 现有合法来源(HTTPS `https://`、scp 式 `git@host:path`、绝对/相对本地路径——以 `resolveRepoURL`(update.go)现行为与 fixture 实测为准;`file://` 是否放行须对照现业务用法判定并写明理由);拒绝 `ext::`/`config::`/其他 `scheme::` 与含 `-c`/`--upload-pack` 注入形态的参数;非法 → 明确错误,不落任何 clone。不改 manifest 格式。git 命令参数保持 argv 传递(无 shell 插值,已实测确认,测试锁定)。
- 测试: 合法 https / scp 式 / 本地路径 / `ext::sh -c touch PWNED` / `file://` / 空 URL / `--upload-pack=` 注入形态 / 恶意 host 形态。

## 任务 4(P1):Import/Adopt 一致性与 provenance

- Import/Adopt 中途失败留半套技能且碰撞门随后永久 REJECT 该名(M7):实现"全部暂存→一次性落地"或在失败路径清理本次新写文件(选择改动最小者并说明);不得丢用户已有正文;不得覆盖已有技能(现碰撞语义保持)。
- Adopt 正文成功 + provenance 写失败:失败时不得报告完整成功;按现有数据结构选择安全恢复(回滚本次新写正文,或删除技能目录整体——注意不得删已存在技能的旧版;写明选择依据)。
- 测试: 正文成功+元数据失败 / 第 N 个文件写失败 / 碰撞中断,断言无半套残留、无假成功、既有技能逐字节不变。

## 明确不在本批

cas.Put 复验、conflict.MachineID、kbvec meta、atomicio 收编(=第四/五批);doctor --fix、session Import、dirHash、Rollback 系列(见 REMAINING C 组,需上层排期);任何 CLI 帮助文本与冗余提取(第六批)。

## 交付物

更新 PHASE2_FIX_REPORT.md / PHASE2_TEST_REPORT.md / PHASE2_REMAINING_ISSUES.md / NEXT_TASK_PROMPT.md(第二批验收 + 第三批=upcache 余量+中风险批提示词)。提交按 AGENTS.md 内联身份,hub 源码变更同轮跑 `hub/integrations/hub-publish-public.sh`。
