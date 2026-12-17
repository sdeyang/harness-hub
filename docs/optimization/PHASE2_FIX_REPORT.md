# PHASE2_FIX_REPORT — 第二阶段修复报告(第一批:update 高风险缺陷)

基线: HEAD `4ab04ba` + 本批修改 · 环境 go 1.27.5 · 每批完成后停止等待确认

## 第一批(已完成):Update 高风险缺陷

### 1. AppendHistory — 损坏历史静默清空(审计 C-3,函数本体)

- 文件: `internal/update/update.go`
- 缺陷(现场复现): `json.Unmarshal` 错误被 `_ =` 吞,损坏的历史文件被当作空历史,新条目写入后 rename 覆盖原文件 → 审计轨迹整体丢失;而 Rollback 依赖历史链找 current/prev 代,恢复能力随之静默丧失。
- 修复: 非空文件解析失败 → 返回 `update history <path> is corrupt: ... (refusing to overwrite)` 且不写不碰原文件;空文件(含纯空白)= 合法空历史;读失败(非 NotExist)→ 返回错误。原有 tmp+rename 原子写保留,历史格式不变。
- 兼容性: 无 CLI/MCP/格式变化。新增行为 = 损坏文件时 rc 由"静默成功"变为报错(调用点见 REMAINING 第 1 条)。

### 2. backupState — 备份写失败全部吞掉(审计 C-1/M2)

- 文件: `internal/update/transaction.go`
- 缺陷: `write` 闭包 `_ = os.WriteFile` 吞全部写失败,manifest 读失败静默跳过,函数恒返 nil → 15 步事务在空回滚安全网上继续。
- 修复: 拆出 `backupStateTo(r, id, dir)`;每个写失败、manifest 读失败(NotExist 除外)→ 返回错误,调用点(applyExecute step 3)原本就 `return nil, fmt.Errorf("backup: %w", err)` 中止,事务不再带残缺备份继续。当前代 generation.lock 备份失败 = 辅助错误,记入 pointer-state.json 的 `current_lock_backup: FAILED: ...` 诊断字段(不阻断)。manifest 不存在 = 合法 pre-init 态,记 `manifest: ABSENT`。失败时保留部分备份目录作取证。
- 兼容性: 备份目录布局与文件名不变;pointer-state.json 只增可选诊断键(读方为 map[string]string,兼容)。

### 3. CompareSemver / BumpType — 远端 tag 越界 panic(审计 H/全树扫描)

- 文件: `internal/update/update.go`
- 缺陷: `strings.FieldsFunc(...)[0]` 在无数字段(GitHub tag 远端可控,如 `v1.x`、`release/2026-01-01`)直接下标 → panic 崩溃 `hub update check`。
- 修复: 新增 `firstNumber(s)`:取首个连续数字串,无数字→0,溢出 Atoi 失败→0(与原忽略错误的语义一致);CompareSemver 3 处 + BumpType getM 1 处统一替换。合法版本比较行为逐条测试锁定(含 `v` 前缀、`+build`、`0.9.2-s4` 后缀语义)。

### 4. 附带修复(第一批验证期间发现的基线例外):bundle 测试竞态

- 文件: `internal/bundle/bundle_test.go`
- 缺陷: `TestBundleExchangeConvergesHeads` 的 A/B 两根历史相关性是巧合(初始提交 SHA 仅在提交落入同一秒时相同),跨秒即 "unrelated histories" 随机失败;并行负载约 1/30,`-count=20` 必现。
- 修复: 测试 `commit()` 对 commit 固定 `GIT_AUTHOR_DATE/GIT_COMMITTER_DATE`,两根初始提交按设计逐字节相同。断言零削弱,生产码零改动。

## 新增测试(12 个,`internal/update/batch1_test.go`)

AppendHistory: 缺失文件追加 / 空文件视为空历史 / 损坏文件返错且原文件逐字节不变 / 状态目录不可写时返错且原历史不变。
CompareSemver: 合法序保留(7 组)/ 17 个恶意串两两组合 289 对无 panic 且返回 ∈{-1,0,1}。
BumpType: 恶意串组合无 panic + 语义抽查。
backupState: 正常备份内容断言 / manifest 不可读=错误 / manifest 缺失=合法 / 备份根不可写=错误 / 写失败不损伤既有完整备份(backupStateTo 受控目录)。

## 修改文件清单

- `src/internal/update/update.go`(AppendHistory、firstNumber、CompareSemver、BumpType、bytes 导入)
- `src/internal/update/transaction.go`(backupState→backupState+backupStateTo)
- `src/internal/update/batch1_test.go`(新增)
- `src/internal/bundle/bundle_test.go`(测试 harness 时间戳固定)
- `docs/optimization/`(本阶段文档 + 审计明细)
