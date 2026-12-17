# PHASE2_FIX_REPORT — 第二阶段修复报告(第一批 + 第二批)

基线: HEAD `4ab04ba` + 本阶段修改 · 环境 go 1.27.5 · 每批完成后停止等待确认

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

---

## 第二批(已完成):Skillpipe 安全 + Upcache scheme 门

### 1. filesUnder 符号链接不追链(审计 06 H1,P0)

- 文件: `internal/skillpipe/skillpipe.go`
- 缺陷(RED 实证): 源树内 `references/leak.txt -> 外部私钥` 经 `Import` 落地为 shared 域常规文件,内容 `TOPSECRET-PRIVATE-KEY` 进入 git 入库+Syncthing 同步面;`Adopt` 同样追链实证。
- 修复: `filesUnder` Walk 回调对 `ModeSymlink` 直接跳过(filepath.Walk 用 Lstat,符号链接目录天然不下降);Import/Adopt 的读与碰撞门共用同一列表,单点收口。顶层 `SkillDirs` 的 EvalSymlinks(设计行为,.agents store 链接安装)保持不变。
- 兼容性: 正常技能(纯常规文件)导入/采纳/碰撞门行为逐条由原有 25 个测试锁定,全过。

### 2. AdoptCheck FromPath 边界校验(审计 06 M9,P0)

- 缺陷(RED 实证): `.adopt.json`(peer 可投递)的 `from_path` 零校验,符号链接记录实测读到 HUB_ROOT 外 SKILL.md 并报 STALE;单条坏 from_scope 中断整份报告。
- 修复: 新增 `safeUnder`(空/绝对路径/空段/`.`/`..` 段拒绝 + Join-clean 后前缀复核);`EvalSymlinks` 后对源 scope 根做二次包含检查(逃逸 = INVALID,绝不读);非法记录 → `Status:"INVALID"` + `detail` 诊断,报告继续处理其余条目(合法条目照常 CURRENT/STALE/MISSING)。
- 兼容性: `AdoptCheckLine` 新增 `status:"INVALID"` 与可选 `detail` 字段(纯增量);CLI `skills adopt-check` JSON 消费方无字段破坏。

### 3. Import/Adopt 中途失败回滚(审计 06 M7,P1)

- 缺陷(RED 实证): 第 N 个文件写失败留下半套技能,碰撞门(文件集比对)随后对该名字永久 REJECT。
- 修复: 新增 `writeAborted` — 本次运行新建的技能目录在写失败时整体删除(运行前已存在的技能永不删除:atomicio 逐文件原子写,失败时原内容完好);Adopt 写路径按门语义目录必为新建,直接回滚。
- 测试: 正文首文件成功+次文件不可读 → 目录零残留、`res.Status` 不为 WROTE(无假成功)、瞬态故障清除后重试完整成功;`.adopt.json` 为目录(provenance 不可读)→ 正文零写入。
- 残余(记录于 REMAINING): 正文全部成功+provenance 写失败 → 返回错误(无假成功),技能暂时无记录;重试走 SKIP 分支刷新记录自愈(既有路径,已测)。

### 4. upcache CloneAt transport 门(审计 06 M10,P0)

- 文件: `internal/upcache/upcache.go`
- 缺陷: manifest `repo`(peer 同步,半可信)无 scheme 白名单,`ext::sh -c ...` 让 git 在两机执行外部命令。
- 修复: `allowedRepoURL` 白名单 = https/ssh/scp-style(user@host:path)/本地绝对相对路径;拒绝 `::` 家族(ext::/config::)、前导 `-`(git 选项注入)、空 URL、其他 scheme;`CloneAt` 入口第一道门,拒绝时不落任何 clone 目录。`file://` 拒绝并写明理由(业务本地源用纯路径,file 传输无支持用例只增面)。git 参数全程 argv 传递无 shell 插值(测试锁定)。
- 兼容性: 现有全部合法来源(manifest github https、fixture 本地路径、scp 式)通过;update 集成路径测试全过。

## 第二批新增测试(10 个)

skillpipe/batch2_test.go: 符号链接文件导入跳过+全根无泄密 / 符号链接目录跳过 / Adopt 符号链接跳过 / AdoptCheck 5 种恶意 from_path(多层 ..、绝对、空、内嵌 ..)全 INVALID 且合法条目不受扰 / 符号链接逃逸 INVALID / Adopt 中途失败零残留+重试自愈 / Import 中途失败零残留 / provenance 不可读时正文零写。
upcache/batch2_test.go: allowedRepoURL 9 允许 11 拒绝矩阵 / CloneAt 端到端拒绝 ext::(PWNED 文件不出现、无残留目录)。
