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

---

# 第二阶段第三批:中风险数据校验 + 原子写收编(2026-12-18)

## 修复明细

### 1. cas.Put 去重复验内容(审计 07,P1)

- 文件: `internal/cas/cas.go`
- 缺陷: 去重仅 `st.Size() == size` 即报命中;blob 被篡改(同尺寸异内容)时返回假命中,内容寻址契约被破坏;尺寸不符时旧代码直接 rename **静默覆盖**损坏证据。
- 修复: 命中路径复算 sha256 比对——同尺寸异内容 → `REJECT ... corrupt (content hashes to ...)`;尺寸不符 → `REJECT ... size mismatch (corrupt blob; not overwritten)`;两条路径都不改动既有 blob(修复是可诊断的有意行为,不是静默副作用)。写入路径补 fsync 链(O_EXCL temp → write → Sync → verify → rename → fsync dir)。
- 收编说明: blob 落盘**不用** atomicio——其 `.<name>.lock` 锁文件会被 Verify/GC 的 WalkDir 当 blob 计数(该清单无点文件过滤),已在代码注释写明。
- 兼容性: 正常 put/重复 put 命中协议、0444 权限、目录布局零变化;仅损坏场景由假成功改为显式错误。

### 2. conflict.Scan MachineID 错误传播(审计 07,P1)

- 文件: `internal/conflict/conflict.go`
- 缺陷: `mid, _ := config.MachineID(r.Sys)` 吞错;machine.toml 缺失/损坏时 mid="" → 三方判定(base/peer/local)静默丢掉本机一侧,真实冲突被当 peer-only 更新放过。
- 修复: 读取失败 → `conflict scan: machine identity unreadable: %w`,Scan 整体失败,不产出误判报告。

### 3. kbvec.Search 模型一致性门(审计 07,P1)

- 文件: `internal/kbvec/kbvec.go`
- 缺陷: Search 从不读 `kb_vec_meta`,embedding 模型更换后新旧向量混算,排序静默劣化。
- 修复: 搜索前读 meta——`model`/`dims` 缺失(旧版索引)→ 显式要求 `hub knowledge embed` 重建;查询向量维 ≠ 索引声明维 → `embedding model mismatch` 显式拒绝;行级向量维与声明不符(混库)→ 显式拒绝。不改向量库 schema。
- 边界: 空库行为不变(先于门检查);同模型正常搜索路径零变化(测试锁定)。
- 已知局限(记录 REMAINING): 同维度异模型(如换同名维度模型)无法仅凭 dims 证明,meta 记录构建模型名,端点身份需 /props 类接口,未扩面。

### 4. 手写 tmp+rename 收编 atomicio(审计 07/06 M3,P2)

- 收编(5 处): cas ref 写、bundle writeManifest、conflict writeRecord、session saveIndex、session 分片落位(0444)。session 分片落位同时消除审计 02 High:固定名 `.tmp-` 并发 rename 竞态(atomicio CreateTemp 唯一名 + flock + fsync + verify)。
- atomicio 扩展: `Options.Mode`(零值=0600 保持既有语义;0444 供只读工件),verify 后 chmod 再 rename,`TestWriteModeOption`/`TestWriteDefaultModeUnchanged` 锁定。
- 不收编(3 处,注释写明原因): cas blob 落盘(锁文件污染 blob 清单,补内联 fsync 链)、cli p5 cas-get --out(锁文件污染用户工件输出目录,补内联 fsync 链)、cli p5 synclayer 流式写(Render 增量写非常驻内存,补 f.Sync)。
- 测试: cas ref/bundle manifest/session saveIndex 各一条"写失败不留 .tmp 残留且原文件不变"。

### 5. skillpipe 写 shared 过 SharedContentGuard(审计 06 M8,P2)

- 守卫迁移: `SharedContentGuard`+`machineIdentityTokens` 从 `internal/mcp/policy.go` 移至 `internal/domain/contentguard.go`(域策略,非 MCP 传输层职责;逐字移动,零逻辑改动)。MCP `hub_shared_write` 改调 `domain.SharedContentGuard`,工具名/参数/Schema/拒绝文案零变化(mcp 58 测试全过)。
- skillpipe: Import/Adopt 每个正文文件读后、落盘前过同一守卫;拒绝走 `writeAborted`(本次新建目录零残留)。`.adopt.json` 的 FromScope 含机器名属 agents 树结构键,不受守卫(与 MCP 语义一致:守卫管正文内容)。
- 测试: 正文含 HUB_ROOT 路径 → Import/Adopt 拒绝且零残留;干净技能不受扰。

## 第三批新增测试(11 个)

cas/batch3: 同尺寸损坏 blob 拒绝假命中且不覆盖 / 尺寸不符显式错误不覆盖 / ref 写失败零 .tmp 残留。conflict/batch3: machine.toml 删除 → Scan 显式失败 / base 目录零多余工件。kbvec/batch3: meta 清空 → 显式 reindex 错误 / dims 不符 → 显式模型不匹配 / 同模型搜索零影响。atomicio/batch3: Mode 0444 / 默认 0600 不变。session/batch3: saveIndex 失败原文件完好零残留。bundle/batch3: manifest 写失败原文件完好零残留。skillpipe/batch3: 含机器身份正文 Import 拒绝零残留 / 干净技能通过 / Adopt 同拒。

---

# 第二阶段第四批:update 调用点吞错与 smoke 恢复红线(REMAINING B 组,2026-12-18)

## 修复明细

### 1. smoke 失败恢复三吞(审计 01 C-2,P1,任务书红线)

- 文件: `internal/update/transaction.go` step 14
- 缺陷(RED 实证): smoke 失败后 pointer 恢复 `atomicSwitch` 被 `_ =` 吞——恢复失败仍记 `ROLLED_BACK`、Detail 声称 "current switched back"、current 实际指向 smoke 失败代。任务书红线「恢复失败,但最终结果仍然报告成功」。
- 修复: 恢复动作错误收集进 `recoveryErrs`;任一失败 → `Result="RECOVERY_FAILED"` + Detail 含 `RECOVERY FAILED: <动作: 错误>`,绝不报 ROLLED_BACK。`os.Remove` 的 `ErrNotExist` 视为恢复成功(零激活态本已达成)。rolled-back 锁标记写失败为辅助错误(指针已安全):Detail 追加 `WARN: rolled-back marker write failed (release lock still says active)`,不改判定。
- 兼容性: CLI rc 契约不变(apply 现有 rc:无 err 即 0,`RECOVERY_FAILED` 走 report.Result/Detail,JSON 消费方纯增量状态值);健康恢复路径行为零变化(测试锁定 ROLLED_BACK + current 指回 old-gen)。

### 2. AppendHistory 四个调用点吞错(审计 B-1,P1)

- 语义决策(写入本批): 四个调用点(stage/recordApplyVerdict/Rollback/SelfUpdate)主操作均已先落盘(staging+generation.lock / current 指针+release 锁 / 检查结果直接返回),历史是持久记录 → 全部按**辅助错误**处理:主操作完成,`WARN: history append failed: <err>` 进入返回报告(apply→Detail、stage→新增 `Notes` 字段、rollback→Detail、self-update→Detail),消灭"静默不追加"。
- `StageResult` 新增 `notes`(omitempty)——JSON 纯增量。
- 说明: 历史同时是 Rollback 找 prevGen 的数据源,失败可诊断后用户可感知后续 Rollback 的代链可能缺一环;关键化(阻止主操作)会引入"指针已切换但整个命令报错"的更差语义,故不采用。

### 3. dirHash 内容化 + snapshotUserData 三分(审计 01 C-4,P1)

- 文件: `internal/update/transaction.go`
- 缺陷(RED 实证): dirHash 只哈希相对路径列表——内容原地修改摘要不变(Rollback 完整性校验对"用户数据受损"完全失明);WalkDir 回调吞遍历错误;snapshotUserData 把**一切错误**(含不可读)记成 `"absent"` → before==after 假阳性 "user data preserved"。
- 修复(任务书逐字要求): 文件顺序确定(sort);相对路径参与摘要;**实际文件内容参与摘要**(长度前缀 `N:` + 内容 + 分隔符,防拼接歧义);WalkDir 遍历错误显式传播;文件读取错误显式传播;读取失败不伪装成功。snapshotUserData 三分:`os.ErrNotExist`→`"absent"`(合法,pre-bootstrap)、不可读/遍历/读文件错误→显式 error(Rollback 直接失败并带目录名)、真实变化→摘要不等→`UserDataPreserved=false`。
- 测试: 内容变路径不变→摘要变;不可读子树/不可读文件→显式错误;memory 缺失→absent 无错,memory chmod 000→显式错误;两次快照间原地损坏→检出。

## 第四批新增测试(12 个)

update/batch4_test.go: smoke 恢复失败不得报 ROLLED_BACK(RED LINE)/ 健康恢复行为不变+current 指回 old-gen / 锁标记失败 Detail 含 WARN / apply 历史失败 Detail 含 WARN / stage 历史失败 Notes 含 WARN / rollback 历史失败 Detail 含 WARN / self-update 历史失败 Detail 含 WARN / dirHash 内容敏感 / dirHash 不可读子树显式错误 / dirHash 不可读文件显式错误 / snapshot absent vs unreadable 三分 / 快照间原地损坏检出。

RED 证据(修复前实测):12 项全炸——恢复失败报 ROLLED_BACK;四处历史吞错零痕迹;内容改摘要不变;不可读目录记 absent。

---

# 第二阶段第五批:REMAINING C 组 P0 两项(2026-12-18)

## 修复明细

### 1. doctor --fix 越界 sweep 用户数据(审计 03 D1,Critical)

- 文件: `internal/doctor/doctor.go`(tmp-orphans 检查)、`internal/gc/gc.go`(新增导出 `SweepTmp`)
- 缺陷(RED 实证): --fix 对 `r.Sys`+`r.Projects` 下**每一个目录**调 `atomicio.Sweep`,实测删除 `hub/var/backup/rollback-x/.tmp-user-file`(回滚证据)、`hub/dist/bin/.tmp-dist-file`、`hub/var/kb/.tmp-kb`、`projects/p1/repo/.tmp-project-file`(用户项目工作树)——违反同仓 `gc.go:32` 明文「hub/var/tmp 是唯一可删目录」与 AGENTS.md/ADR-0002 删除硬边界;无 dry-run、无清单、无确认。
- 修复: 删除硬边界单一实现——doctor 复用 `gc.SweepTmp(r, fix)`(白名单 `hub/var/tmp` + isLock 保锁 + `.tmp-*`/`.hub-tmp-*` 两前缀),删掉 doctor 自己的两次 WalkDir 与 Sweep 循环;检查项名 `tmp-orphans` 保留(27 PASS + 2 WARN 稳态基线不位移,健康根 found=0 → pass "none" 与旧行为一致)。扫描失败 → warn 显式报错(不再假 pass)。
- 兼容性: doctor 只产 0/1/2 不变;gc --json 形状零变化(sweepTmp 内部实现未动);`atomicio` 从 doctor 导入移除。

### 2. session Import 分片冲突丢对端事件(审计 02 D-S1,Critical)

- 文件: `internal/session/session.go` Import
- 缺陷(RED 实证): 同名分片内容冲突时只记 note "kept both"(虚假陈述——盘上只有本机那份),对端事件**未存到任何地方**,却执行 `sidx[key]=sha` + 事件写入 `seen` → 后续真分片被当 duplicate、Inbox 不再提供,对端事件本机永久不可达且系统认为已摄取。触发条件现实存在(克隆 machine.toml 双机同 id、对端删分片后 Seal 编号复用)。
- 修复: 冲突时来件落消歧名 `<base>.conflict-<sha8>.sealed.jsonl`(atomicio 0444)+ 随带 manifest,索引键与事件记账跟随该副本;本机 sealed 分片零接触(不可变性保持);note 改为 `CONFLICT (same shard name, different content, incoming kept as <key>)`(消灭 "kept both" 假陈述);manifest 副本写失败记 note(不再 `_ =`)。
- 兼容性: 事件格式/导入协议/文件布局兼容(新增的 `.conflict-*` 文件沿用 SealedExt 后缀,doctor 清单/去重扫描天然覆盖);正常导入与幂等路径零变化(测试锁定 copied=1→skipped=1)。

## 第五批新增测试(4 个)

doctor/batch5: --fix 白名单外四路径用户数据完好+白名单内孤儿删除+锁文件保全+检查名保留(RED 实证 D1 删除)/ 扫描模式只 warn 不删。session/batch5: 同名异内容冲突 → 对端事件落 `.conflict-*` 副本可读回+本机分片逐字节不变+note 无假陈述+副本入索引 / 正常导入与幂等重导行为不变。

RED 证据(修复前实测):`--fix deleted user data at .../hub/var/backup/rollback-x/.tmp-user-file`;`conflicting incoming shard was dropped — peer events e2a/e2b are on no disk, yet were marked ingested`。

---

# 第二阶段第六批:REMAINING C 组 P1 批量(2026-12-18)

## 修复明细

### 1. doctor「不存在」与「无法读取」系统性混同(审计 03 D2,任务书 §5)

- 文件: `internal/doctor/doctor.go`、`doctor_p5.go`、`doctor_p6.go`
- 缺陷(RED 实证 4 处): staging 目录 chmod 000 → `staging-integrity: pass "no staging directory yet"`(完整性检查对不可读树给绿);sessions 根 000 → `session-shards: pass`;shared 000 → `second-ssot: pass "no DB/WAL"` 且 `repo-boundary: fail "shared/.git missing (run hub init)"` —— 对**已存在仓库**给出重复初始化的数据风险指令。
- 修复: 新增 `dirProbe` 三分(存在/不存在/不可读);repo-boundary 不可读 → warn「unreadable…do not initialize over an existing repo」(消灭危险指令);second-ssot 遍历错误收集 → warn「probe incomplete」;p5 sessions 根 Stat 与三处 ReadDir 接错记 problems;p6 staging 接错 → warn。检查项名称与条数不变(27 PASS + 2 WARN 稳态基线不位移),rc 0/1/2 语义不变,健康根零新增 fail(全测试锁定)。

### 2. gc 删宣称保护的 lock 文件 + 清扫失败写成成功(审计 03)

- 文件: `internal/gc/gc.go` sweepTmp
- 缺陷(RED 实证): 计数阶段 isLock 文件记 LocksPreserved,删除阶段 `atomicio.Sweep` 按 `.tmp-*` 前缀照删 —— `.tmp-hub.lock` 被删,报告宣称锁受保护;清扫目录 readdir/删除失败被吞,报告照常成功。
- 修复: 删除集与计数集口径统一(`isOrphan && !isLock` 才删,`.hub-tmp-*` 同门);readdir/Info/Remove 失败收集 → `gc: sweep failures: …` 显式错误(Collect 传播,gc rc=1);遍历错误传播(部分扫描不得伪装干净树)。gc --json 形状零位移(103-f5 gate 字段未动,新增仅为错误路径)。

### 3. export「看起来成功」家族(审计 02 E-D1/D2/D3 + 探针 4)

- 文件: `internal/export/export.go`
- 缺陷(RED 实证): `go test` 根本无法执行(PATH 缺失/构建失败)→ 摘要报 `packages_pass=*** packages_fail=0` 干净假象;工件写失败全被 `_ =` 吞(gotest.json 预置为目录 → 校验"通过"而工件不存在;vet/gofmt 工件文件名含斜杠,写入从未成功过);MANIFEST.md 自指行哈希在重跑后必然过期(probe 2: rows==sums);hub/src 缺失 → 4 条目 tarball + rc=0。
- 修复: `writeTestResults` 返回 ranOK —— 调用失败且零可解析结果 → summary 记 `INVOCATION_FAILED rc=N`、gotest.json 写失败标记(零字节与写失败可区分)、`Result.TestsUnavailable=true`(JSON 纯增量 `tests_unavailable`)、README 标 TESTS_UNAVAILABLE;vet/gofmt 工件带 `EXIT n` 头+stderr,文件名全净化;全部工件写传播;Build 末尾断言必需工件存在且非空(skip 模式列 SKIPPED.txt,非 skip 列 gotest.json+summary);MANIFEST 排除自身(与 README 文案「lists every file except itself」一致);buildTarball src 根缺失显式报错。

### 4. session 索引并发保护、manifest 校验、WalkDir 接错(审计 02 D-S2/S3/S4)

- 文件: `internal/session/session.go`
- 缺陷(RED 实证): 8 并发 Import → 分片索引 8 键只剩 1、seen 8 事件只剩 1、4/8 调用 rename 失败(索引是无锁 read-modify-write);manifest 的 sha256 字段全仓零消费者(全零 sha 照常导入 rc=0);Import WalkDir 返回值与回调错误全丢(harness 目录 000 → `rc=0 shards_seen=0 notes=[]` 假成功)。
- 修复: `withIndexLock`(`hub/var/state/session.lock` LOCK_EX)包住 Seal 与 Import 的索引读改写(锁序 shard→session.lock,无环);Import 对带 manifest 的分片重算 sha 与声明比对,不符 → note `skip (manifest sha mismatch)` 且不拷贝不索引不标已摄取(manifest 缺失维持现行为);WalkDir 回调错误逐个记 note `unreadable: <path>`,遍历终止错误传播。事件格式/导入协议/包结构零变化。

## 第六批新增测试(11 个)

doctor/batch6: staging/sessions 不可读不假 pass、shared 不可读无危险指令(逐条目断言)、sweep 根内不可读子目录不假 pass。gc/batch6: `.tmp-*.lock` 存活+普通孤儿照删、不可读目录 → Collect 报错。export/batch6: 重跑 manifest 无自指行(rows==sums-1)、PATH 缺失 → TestsUnavailable+INVOCATION_FAILED、工件目录冲突 → Build 报错、src 缺失 → Build 报错。session/batch6: 8 并发 Import 全键全事件、全零 sha manifest → 跳过不索引、不可读目录 → note 可见。

RED 证据(修复前实测):`staging-integrity pass "no staging directory yet"`(000 目录);`lock-suffixed temp was deleted while the report advertises locks preserved`;`shard with lying manifest was copied`;`shard_index_keys=1 want 8`;`--fix deleted…`系列见第五批。

---

# 第二阶段第七批:C 组收尾 P1(Rollback)+ P2 批量(2026-12-18)

## 修复明细

### 1. update Rollback 四缺陷(审计 01 H-1..H-4,P1)

- 文件: `internal/update/transaction.go`
- 缺陷(RED 实证): H-1 `--to` 参数被完全忽略(实测:传 gen-one 实际切到 history 前代 gen-two);H-2 current 存在但无可回退目标时跳过切换仍 `Success=true`、Detail 谎称「rollback complete: user data preserved, smoke test passed」;H-3 symlink/rename 失败 `return result, nil`——零值字段谎断 UserDataPreserved=false/SmokeTestPassed=false 且不留历史;H-4 smoke 环境硬编码 `HOME=/home/user`(异机激活门失真、测试不可注入)。
- 修复: 目标解析 `--to` 优先(必须为 history 中 ACTIVATED 的代,否则拒绝并把 current 原样保留);默认前代;拒绝面全部显式 Detail + FAILED 历史(目标从未激活/无前代/目标即当前/目标目录缺失);切换失败返回错误(指针未动的事实由 Detail 与历史陈述,rc=1);目标目录先 `releases/<gen>` 后 `staging/<gen>` 兜底(修正审计记载的 staging/releases 漂移);`smokeEnv()` 从运行用户取 HOME。CLI rc 契约不变(Success=false→1 原有映射)。
- 兼容性: `RollbackResult` 字段零变化;历史条目格式零变化(新增 FAILED 拒绝记录是纯增量陈述)。

### 2. atomicio/gc 清扫 mtime 门槛(审计 06 M1)

- `atomicio.SweepMinAge = time.Hour`(包变量,测试置 0 复现即时清扫):`Sweep` 与 `gc.sweepTmp` 删除集同门——年龄不足的 `.tmp-*` 本轮不删(并发 Write 在途的 temp 不再被扫走),下次清扫回收。既有 gc/doctor/atomicio 清扫测试经该 seam 显式表达「即时清扫」意图(断言零削弱)。

### 3. gen 激活与 current 切换(审计 06 M4/M5)

- `gen.AtomicSwitch` 导出为**单一原子切换实现**(唯一随机 temp 名 + rename + 父目录 fsync);`Layout.Activate` 校验 target 存在(指向缺失代=把故障播给每个消费者)后调用之;`update.atomicSwitch` 收编委托(消灭双实现:固定名 `.apply.tmp` 并发相撞、`.rollback.tmp` 残留族)。行为面:原子性/崩溃语义不变,新增 fsync 持久性与 target 校验;gen 测试 fixture 相应补建目标目录。

### 4. uplock.RemoveStale TOCTOU(审计 06 M6)

- 重写:打开锁 fd → `flock LOCK_EX|LOCK_NB`(活锁即拒,文案不变)→ **inode 复验**(`os.SameFile(fd.Stat, Lstat(path))`,探针后被替换的新锁拒绝删除)→ 才 `Remove`。测试 seam `afterProbeHook` 注入竞态,RED 实证旧码把新持有者的锁删掉(双持有窗口)。

### 5. doctor p6 只读承诺兑现(审计 03 D5)

- `backup-availability` 的写探针(`.p6-write-test` 落进回滚证据目录,经 status/hub_doctor 放大、并发相撞、污染 gc backup 统计)改为 `syscall.Access(dir, W_OK)` 纯探测,零落盘副作用;检查项名/条数/文案语义不变。

### 6. mcp 审计失败可见化(审计 05 D-1)

- 审计写失败保留非阻塞设计(不回滚已成功的数据写),同时在工具 Result 文本追加 `WARNING: audit write failed: …`——「Every write call is audited」的承诺不再被静默违背。D-2(schema 层 -32602 拒绝零审计痕迹)按审计处置**文档化保留**:审计流语义=工具调用层,纳入 -32602 会改变流语义;此处记录该决策。

## 第七批新增测试(11 个)

update/batch7: --to 生效/未知 --to 拒绝且 current 不动/无前代显式失败(Detail 指名原因)/目标目录缺失显式失败/symlink 失败返回错误/smokeEnv 取真实 HOME。atomicio/batch7: 门槛内 temp 存活、门槛外删除。gc/batch7: gc 清扫同门槛。gen/batch7: Activate 拒绝缺失 target 且不落 current/AtomicSwitch 单实现行为(切换+无残留)。uplock/batch7: 探针后被替换的 inode 拒绝删除(竞态注入)。doctor/batch7: 只读探针(detail 不再点名探针文件、目录零残留)。mcp/batch7: 审计目录不可写 → 写成功但 Result 带 WARNING。

RED 证据(修复前实测):`--to gen-one ignored, current now points at …/staging/gen-two`;`Detail … rollback incomplete: check user data and smoke test`(真因被隐去);`symlink creation failed … yet the call returned nil`;`smoke test env pins HOME="HOME=/home/user"`;`lock file … deleted out from under its holder`;`the read-only doctor writes ".p6-write-test" into the rollback-evidence dir`;`audit gap is invisible to the client`。

---

# 第八批 — P3 冗余提取、删除候选、文档/测试缺口、已批准 C8/C9(2026-12-18,用户 blanket 授权)

## 1. 删除候选(审计 07,先 grep 零调用者证明)

- 删:`update.WriteJSON`(生产零调用)、`gen.NewStagingID`/`gen.NewStagingDir`(零调用)、`pathsec.SafeJoin`(+其自测,零调用)。
- 判保留:`gen.SweepOrphanLinkTemp`(仅测试调用,但 PHASE-06-HANDOFF 文档化为 doctor 回收路径契约)、`uplock.RemoveStale`(测试+文档契约,第七批刚治理,承担实际职责)。

## 2. 冗余提取(最小方案,审计 07 B1-B8 逐字执行)

- 新增 `internal/hashx` 微包(仅 `Hex`/`File` 两函数,流式):`bundle.fileSHA`、`cas.HashBytes`、`skillpipe`、`kbvec`、`export`、`session`、`conflict` 哈希站点委托(审计 07 B1 的 7→2 收口)。
- 新增 `internal/gitcmd` 微包(审计 07 B6):bundle/project/machine/upcache/integration 五份近同体 `git -C` exec 包装收编;带 env/stdin/长事务特殊需求的直 exec 站点有意保留。
- `root` 新增 `ExistsDir`/`ExistsAny`/`UTCStamp()`:project/doctor/hubinit 三份逐字 existsDir/existsAny 删除改委托;6 处 `"20060102T150405Z"` 时间戳站点统一 `root.UTCStamp()`。
- `project.Archive` 4 段重复清理块收编 `failArchive()` 闭包。
- 现场核实免修:kbvec.runSQL 早已委托 kbindex.RunSQL(无 dbx 包);LoadTable 单实现;tar.gz 保留现状(delta 计算审计判"记录不提取")。
- `manifest.unquote` 委托 `tomlmini.Unquote`(字节级同体去重)。
- CLI:`flagscan`(值/布尔/位置/未知/悬空 flag 单遍扫描)+`parseLimit`+`validateDomain` 收编 4 套手写解析循环;`encodeJSON`/`encodeJSONE` 收编 26 处 JSON 输出块(cmdAudit/cmdExport 用 E 版保 encode 失败 rc=1 契约);`bareFamilyNI`/`subNotImplemented` 收编 24 处族内 NOT_IMPLEMENTED 站点(p6 update/self 与根级族文案逐字受 gate 约束,显式豁免);`humanWriter` 收编 5 处 json 抑制人读行;`trunc` 收编 short;`joinTarget` 收编 p5 两处相对→绝对路径;`runSkillImport` 合并 skills import 与 internal skill-import 双实现(诊断文案逐字保留)。

## 3. C8(已批准):未知 flag 不再静默吞

- `extractFlags` 返回 unknown 列表,调用点输出 `unknown flag "--x"` + usage + rc=1。RED 实证:`--dryrun` 曾让 15 步激活事务真跑;`--jsonx` 曾把 JSON 请求降级为人读输出 rc=0。

## 4. mcp(审计 07/05)

- `reject()` 前缀幂等:内层包(cas 等)已用 REJECT: 措辞时不再叠加 `REJECT: REJECT:`。
- `toolList` 22 工具单函数拆 `toolsCore`/`toolsData`/`toolsOps`,拼接顺序与内容逐字不变(tools/list 字节一致,mcp 59 测试全绿)。

## 5. 文档与帮助(审计 04 D4/D6/D7/D8/C15)

- usage 补全:integration stage/apply/activate/deactivate、write --dry-run、internal 5 项(current-activate 明标 TEST HOOK 绕过审批仅 gate 用;current-deactivate 与产品命令 rc 语义差异幂等 0 vs 报 1)、cas/bundle/conflict 参数注记。
- `internal current-activate`/`current-deactivate` 与 `integrationDeactivate` 三处双向交叉注释(勿删/勿"统一"rc)。
- STATE.md rc=3 清单实测补全(裸 cas/bundle/sync/self/machine/conflict)+ D7 语义注记(根解析先于子命令校验)。

## 6. 测试缺口补强(任务书第 19 项)

- `TestRcBaseline`:39 个 CLI 入口 rc 表钉死(解析器重构前的兼容性回归网);`TestFlagEdgeRc`/`TestFlagscanBasics`/`TestParseLimitForms`。
- `project.TestArchiveDeterministicBytes`:mtime 扰动两遍归档同 sha。
- `integration.TestVerifyFourStates`:SKIP/MISSING/OK/FAIL-commit/MODIFIED/MANIFEST_INVALID 六面(真实 git origin + upcache.CloneAt)。
- `mcp.TestServeStreamRoundTrip`(5 行管道→4 响应、22 工具)+ `mcp.TestConcurrentToolDispatch`(onToolsCall 8 并发,-race 审计 O_APPEND 零丢行)。
- doctor --fix 路径现场核实已由第五批 TestFixSweepStaysInWhitelist 覆盖,不重复补。

## 7. 验证

- `go build ./... && go vet ./... && go test -count=1 ./...` 全绿(30 包);改动 13 包 `-race` 干净。
- 真实根 `hub doctor` = rc=1,27 PASS + 2 WARN + 0 FAIL(基线保持)。
- 真实根 `hub gc --json` 形状断言(103-f5-gate 14 条逐项)全过;`--version`/裸族 NOT_IMPLEMENTED 文案与 rc=3 逐字未动。

RED 证据(修复前实测):`--dryrun` 激活事务真跑;`--jsonx` 降级 rc=0;cas 拒绝文案 `REJECT: REJECT: content mismatch`;Verify 六面零测试;Archive 确定性零测试;并发派发零测试。
