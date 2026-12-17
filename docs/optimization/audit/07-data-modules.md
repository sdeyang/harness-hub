# 07 — 数据类模块审计 + 全树横切扫描（只读）

基线: 全部结论来自实读源码 + rg 全树调用扫描（163 个导出函数逐一验证），无推测。
源码根: `hub/src`。行号以当前工作树为准。

---

## A. 每包功能清单（导出 API + 生产调用者）

### internal/cas (cas.go, 349 行)
内容寻址 blob 存储（sha256 命名、读时复验、缺 blob 报 SYNC_PENDING、GC 只报告不删除）。
| 导出 | 生产调用者 |
|---|---|
| Put/Get/Verify/Status/GC | cli/cli.go（hub cas 命令族）、mcp/tools.go（hub_cas_put/get/status）|
| BlobPath/DataRoot | cli/p5.go、mcp |
| HashBytes | 仅包内（6 处）|
| ErrPending | cli、mcp（判定 rc=4）|
| Ref/Snapshot/GCReport | 签名类型 |

### internal/bundle (bundle.go, 325 行)
Git bundle 交换（PENDING→IMPORTED 状态机、导入前结构+sha+前置三重校验、merge 仅 --ff）。
Create/Import/Verify/ReadManifest/Dir ← cli/cli.go；Heads/ResolveRepo 仅包内；Manifest/ImportRecord 签名类型。

### internal/conflict (conflict.go, 358 行)
可变文档三方比较（每机独立 record 文件、base 哈希保留、拒绝 LWW、*.sync-conflict-* 只检测/备份不删除）。
Record/Scan/Find/Backup ← cli/cli.go；BaseDir/hashFile/resolveDoc 包内。

### internal/project (project.go, 514 行)
项目生命周期 New/List/Status/Adopt（复制式导入、原始目录不动）+ Archive（确定性 tar.gz + sha256 sidecar，非破坏）。
全部 ← cli/cli.go；scanTree/copyTree/ensureRepoHygiene 包内。

### internal/kbindex (kbindex.go, 514 行)
FTS5 派生索引（shared/knowledge→domain knowledge、hub/docs→domain docs；sqlite3 CLI 系统工具；增量 mtime+size+sha 判定；legacy 库自动重建）。
Index/Search/Count/CountByDomain/ClearDomain/DBPath/KBDir ← cli（knowledge/reindex）+ mcp(tools) + doctor(Count) + memseal(DBPath 间接) + kbvec(DBPath/KBDir/Hit/DomainAll)；ListMemory ← memseal；Sources 包内。

### internal/kbvec (kbvec.go, 596 行)
F6 语义层（分块→本地 llama-server embedding→独立 knowledge-vec.db；增量 sha 跳过、全扫才清 stale；FTS/vector 合并门面 Merge）。
Embed/Search/Merge/DefaultEndpoint/Options/Hit/Result ← cli/cli.go；Chunk/VecDBPath/Dim 包内；**Count/Meta 零生产调用者**（见 H2）。

### internal/skillpipe (skillpipe.go, 864 行)
技能管线 SSOT 门：三级树 shared/agents/<m>/<h>/<a>/skills + legacy 扁平根；Import（碰撞门先拒后写）、List、Duplicates（跨 scope 只报告）、Verify（含孤儿目录）、Adopt/AdoptCheck（S4 跨 scope 复制+provenance+staleness）。
Import/List/Verify/Duplicates/Adopt/AdoptCheck/SkillInfo ← cli/cli.go:1038-1588；AgentSkillRoots/DefaultScope/MachineName/SkillDirs/LegacyScope 仅包内。

### internal/canary (canary.go, 288 行)
Superpowers C1–C5 断言引擎（纯函数、无 IO）+ 自检 fixture。
Evaluate/Report/SelfTest/ParseTranscript ← cli/cli.go；其余（常量、FailedIDs、SelfTestFixtures、类型）包内/签名。

### internal/memseal (memseal.go, 136 行)
shared/memory 封印（经 kbindex.ListMemory 哈希→hub/var/memory-seal.json，shared 只读，Verify 报 drift）。
Seal/Verify/SealPath ← cli/cli.go。

### internal/integration (integration.go 91 + plan.go 323)
manifest 读取/校验、缓存 vs pin 一致性（Verify）、激活 dry-run 计划渲染（零执行）。
List/Verify/ManifestPath/Load/Plan ← cli；OverlayDir/stagingGeneration/countSkills/fileExists/dirExists 包内。

---

## B. 跨包重复（逐对，最小提取方案）

### B1. sha256 计算 — 最严重的一组
文件哈希（流式 sha256+size），4 份近逐字重复：
- `bundle.go:fileSHA(69)` vs `conflict.go:hashFile(92)` vs `session.go:HashFile(102)` — 完全同构（Open→io.Copy→hex）；`export.go:fileSHA(599)` 第 4 份（ReadFile 全量版，返回 sha+size）。
字节哈希 helper：
- `cas.go:HashBytes(90)` vs `export.go:hexSHA(594)` — 逐字重复；`skillpipe.go:sha256File(634)` 第 3 份（文件版）。
- 内联 `sha256.Sum256+hex` 站点：kbindex.go:133/496、project.go:491、memseal.go:51、kbvec.go:125-126、mcp/audit.go:33、mcp/sharedwrite.go:42/56、update/transaction.go:829。

**最小方案**：新建 2 函数微包 `internal/hashx { Hex([]byte) string; File(path) (sha string, size int64, err error) }`（~20 行），替换 bundle.fileSHA、conflict.hashFile、session.HashFile、export.fileSHA/hexSHA、cas.HashBytes、skillpipe.sha256File 共 6 个 helper；内联站点保留（语义各异，不值得动）。禁止膨胀成 util 包。

### B2. walk+hash
- `kbindex.go:walkSource(107)` vs `kbindex.go:ListMemory(477)` — 同包同构（walk→过滤→ReadFile→sha→rel/size/mtime 行）。**最小方案**：包内抽 `walkHash(base string, accept func(name) bool) []fileRow`，两处共用。
- `gc.go:TreeSHA(497)` vs `memseal.go:rootDigest(45)` — 求和算法不同且各自有文档化契约（TreeSHA: `rel\0sha`；memseal: `path:sha:size`），**不是重复，保留**。

### B3. 确定性 tar.gz
- `project.go:Archive(424-485)`（ModTime 置零、FormatGNU、排序 rels、出错删档）vs `export.go(302-338)+writeTarFile(340)`（ModTime=now、固定 0644）。骨架同构（create→gzip→tar→sorted loop→close+cleanup），策略有意不同（一个要求字节级确定性）。
**最小方案**：低优先。若提取，`internal/targz.Writer{Deterministic bool}` 仅收编这两处；两文件 4 个调用点，收益有限，**可保留现状**（不为重构而重构）。project.Archive 里 4 段重复的 `tw.Close/gz.Close/f.Close/os.Remove` 清理块（435-468）应抽 `closeAll()` defer，纯可读性。

### B4. sqlite 打开样板
- `kbindex.go:sqlite3(60)`（SQL 走 argv）vs `kbvec.go:runSQL(62)`（SQL 走 stdin）— 除 stdin 一行外逐字重复。
- `-separator |` 行解析循环 3 份：kbindex.go:237-245、kbvec.go:169-179（indexedFiles）、kbvec.go:586-594（Meta）。
- `-json` 解析块 3 份：kbindex.go:406-418（Search）、kbindex.go:446-460（CountByDomain）、kbvec.go:456-473（Search）。
- `SELECT count(*)`+Atoi 4 份：kbindex.go:427-435、kbindex.go:373-377、kbvec.go:564-572、kbvec.go:243-247。
**最小方案**：kbvec 已 import kbindex——把 kbvec.runSQL 的 stdin 形态作为 `kbindex.RunSQL(db, sql, args...)` 导出，kbindex.sqlite3 改为薄封装；解析循环留在各包（结构体各异）。不建 dbx 包。

### B5. JSON sidecar 原子写样板（MarshalIndent → `.tmp-<name>` → rename）
手写 6 处（atomicio.Write 已存在且更完备：随机 tmp + fsync + 可选备份 + Sweep）：
- `cas.go:157-171`（ref 写入）、`bundle.go:writeManifest(163-176)`、`conflict.go:writeRecord(181-194)`、`session.go:saveIndex(366-380)`、`session.go:488-500`（shard 复制）、`cli/p5.go:265-274` 与 `cli/p5.go:625+`。
问题：固定 tmp 名并发互踩；无 fsync（掉电后 rename 成功内容可丢）；`.tmp-` 前缀过滤逻辑又在 cas×3、doctor.go:194、gc.go:213 重复实现 Sweep 语义。
**最小方案**：把 cas ref、bundle.writeManifest、conflict.writeRecord、session.saveIndex 换 `atomicio.Write(path, data, atomicio.Options{})`。严重级 Medium（可靠性）。

### B6. git exec 包装（5 份）
`bundle.go:git(82)`、`project.go:gitOut(154)`、`machine.go:60`、`upcache.go:26`、`integration/plan.go:gitHead(68)`；doctor.go:224/241/244、status.go:61、export.go:191、hubinit.go:201、update/transaction.go:461/1006/1057/1080 直接 exec。
**最小方案**：`internal/gitcmd.Run(repo string, args ...string) (string, error)`（含 stderr 并入错误），收编前 5 个 wrapper；直调点不动。Low-Medium。

### B7. 微 helper 重复
- existsDir/existsAny：`project.go:33-34`、`doctor.go:31-32`、`hubinit.go:47-48` 三份逐字；`plan.go:fileExists/dirExists(192-199)` 第四份（改名同物）。Low。
- `"20060102T150405Z"` UTC 时间戳目录名 6 处：bundle.go:130、project.go:421、conflict.go:339、update/transaction.go:48/484、gen.go:52。抽 `root.UTCStamp()` 一行。Low。
- 路径解析 abs+HUB_ROOT-rel：`bundle.go:ResolveRepo(95)` vs `conflict.go:resolveDoc(107)` — 骨架同、策略异（目录 vs 文件、越界行为不同），**保留**。

### B8. delta 计算（want-map vs cur-map → added/changed/deleted/stale）
`kbindex.go:Index(227-264)`（键 mtime:size）vs `kbvec.go:Embed(236-278)`（键 sha）。同形不同义，泛型化收益为负，**记录不提取**。

---

## C. skillpipe 重点（S3/S4 复杂度）

**结论：S3/S4 没有发现成块的过度设计**——AgentSkillRoots 三级枚举是 S3 树形的直接映射；Duplicates 跨 scope 只报告（正确，多设备常态）；runtimeState 谓词逐行对齐 shared/.gitignore（有注释、有测试）；.adopt.json + AdoptCheck 已接 CLI（cli.go:1129/1177），非死功能；25 个测试覆盖碰撞/跨scope/孤儿/dry-run 零写/空根非 nil。

真实重复（同一包内，两对孪生块）：
1. **碰撞门**：`Import(393-424)` vs `Adopt(709-753)` — 文件集比较 + 逐文件内容比较 + REJECT 文案，逐行同构。抽 `compareSkillTrees(srcDir, dstDir string) (conflictReason string, err error)`，两处调用。
2. **写循环**：`Import(429-457)` vs `Adopt(767-788)` — relPath 拼接、CheckWritePath、MkdirAll、atomicio.Write+backup、WROTE 打印，逐行同构。抽 `writeSkillFile(r, sc Scope, name, rel, srcDir, w)`。
3. adoptRecord 构造块 `Adopt(743-747)` vs `(789-793)` — 抽 3 行 helper。
完成以上 Adopt 从 ~130 行降到 ~60 行，Import 从 ~85 降到 ~55。

命名问题（Low）：`SkillDirs`（导出，顶层+symlink 解析，staging 用）vs `skillDirs`（私有，递归+runtimeState 过滤）——一字大小写差、语义完全不同，建议改名 `StagingSkillDirs`。

---

## D. kbindex / kbvec 专项

- **schema 管理**：`schemaSQL(kbindex:164)` 与 `vecSchemaSQL(kbvec:55)` 分属两个 DB，**无重复**。kbindex 有 legacy 检测重建（hasDomainSchema:183，设计好）；kbvec 写 meta{dims,model,version}（kbvec.go:305-313）但 **Search 从不读 meta**——换 embedding 模型后旧向量与新查询向量混算余弦，结果静默劣化（见 D-kbvec-1）。
- **Atoi 忽略错误（确认无害）**：kbindex.go:340/352/377、kbvec.go:247/443 — 解析的全是自己 `SELECT count(*)`/GROUP BY 的 sqlite 输出，非用户数据；失败值 0 只影响统计显示。**确认无害，保留**。
- **stale 检测重复**：kbindex.Index（mtime:size 键）与 kbvec.Embed（sha 键，且仅全扫才清 stale——--limit 时正确保护范围外行，测试 TestEmbedLimitDoesNotDeleteOutsideScope 已锁）——同形不同键，见 B8，保留。
- kbvec.Search 无 ANN，全表 O(n·1024) 内存扫描——KB 规模（百级文档）无碍，记录不处理。
- kbvec.Search 的 domain 过滤未做白名单校验（kbindex.Search:391-395 有）——sqlStr 已防注入，未知 domain 返回空集，Low。

---

## E. 缺陷清单（按包，附依据+严重级）

> 本轮在 10 个数据模块内**未发现 Critical**。Critical/High 集中在横切扫描发现的 update 模块（H3），一并列出。

### cas
- **C-1 (Medium, 可靠性)** `Put:124` 去重仅 `st.Size()==size` 即 `existed=true`，不复验内容 → 同名（=同 sha 名）损坏 blob 会被静默接受写入路径。缓解：Get:223/Verify 读时复验、损坏可被 Status 报出，不会静默供给内容。建议：stat 命中时复算哈希（blob 已在本机，成本一次读）。
- **C-2 (Low)** `Status` 调 `Verify` 全量哈希后再走一遍统计（278-286），`GC` 再调 `Verify`（329）——`hub cas gc` 路径 2-3 次全量哈希遍历；派生统计可接受。
- **C-3 (Low)** Put 全程 `os.ReadFile` 全量入内存，maxBlobSize=1GiB（103）。
- 处置：**保留**，仅 C-1 建议修。

### bundle
- **B-1 (Low)** `Verify:242` manifest 缺失时跳过 sha 校验（git 结构检查仍跑）；`Import:276` 强制要求 manifest 成功，导入路径无缺口。保留。
- **B-2 (Low)** `Verify:241`/`Import:275` 第二次 `bundlePath` 调用忽略 err（首次已校验），可接受。
- 处置：保留。

### conflict
- **F-1 (Medium, 正确性)** `Scan:221` `mid, _ := config.MachineID(r.Sys)` 忽略错误 → MachineID 不可读时本机磁盘真值不进 `current`（258 行 `mid != ""` 守卫），三方判定退化为仅对端记录，CONFLICT 可能漏报。建议：返回错误或在 Finding.Action 标注降级。
- **F-2 (Low)** `Backup:348` 整文件入内存。
- 处置：保留，修 F-1。

### project
- **P-1 (Low)** `copyTree:242-247` 符号链接原样复制，绝对链接不检查逃逸——源目录由用户显式给出，风险低。
- **P-2 (Low)** Archive 4 段重复清理块（435-468），见 B3。
- **P-3 (Low)** Archive 跨次运行字节级确定性（ModTime 置零）无测试锁定（test 只验 sidecar 一致），见 F。
- 处置：保留。

### kbindex
- **K-1 (Low)** Index 的 DELETE 与 CSV import 分两次 sqlite3 进程，非事务；崩溃留下部分索引——派生数据可整库重建（dropDB 路径），设计内。
- **K-2 (Low)** 文件读两次：walkSource:129 读一次算 sha，toImport:296 再读一次入 body。KB 规模无碍。
- 处置：保留。

### kbvec
- **V-1 (Medium, 正确性)** meta{dims,model} 写而不读：`Search:435-459` 不校验 meta，模型/维度变更后新旧向量混算，语义检索静默劣化。建议：Search 读 `kb_vec_meta` 的 dims/model，与 DefaultEndpoint 期望不符时返回警告字段。
- **V-2 (Low)** Embed 批间无事务，崩溃留部分向量——sha 跳过机制保证幂等续跑（测试 TestEmbedIncrementalSkips 已锁），可接受。
- **V-3 (Low)** Search domain 未白名单校验（见 D）。
- 处置：保留，修 V-1。

### skillpipe
- **S-1 (Medium-Low)** `Adopt` 先写正文（767-788）后写 `.adopt.json`（789-796）：正文全部成功但 writeAdopt 失败 → 已采纳技能无 provenance 记录，AdoptCheck 对其失明（代码已用"先读 recs 再写"降低概率，761-766 注释明确）。权衡记录在案；若要修：写记录失败时在输出提示手工补录。
- **S-2 (Low)** 碰撞门 stat→compare→write 非原子（TOCTOU），并发双 Import 同 scope 可交错——CLI 单用户场景，可接受。
- 处置：保留；C 节的三处提取为主要改进。

### canary
- 无缺陷。纯断言引擎 + 自检（正/负 fixture 各锁 C1/C4），常量即契约。保留。

### memseal
- 无缺陷。shared 只读、缺记录报错不报 drift、drift 非 nil 契约有注释有测试。保留。

### integration
- **I-1 (Low)** `plan.go:151` 技能数 15 硬编码，与 `canary.go:39 AllSkills=15` 同一契约两处字面量。建议引用 canary.AllSkills。
- **I-2 (Low)** `Verify` 返回 int、`List` 返回 error，风格不一致。
- 处置：保留。

---

## F. 测试覆盖与关键未测路径

覆盖统计（test 函数数）：cas 5、bundle 4、conflict 4、project 4、kbindex 7、kbvec 10、skillpipe 25、canary 7、memseal 5、integration 2。

关键安全路径**已测**：CAS 拒绝哈希不符/缺 blob=SYNC_PENDING 不修复/Verify 检腐/GC 永不删；bundle 损坏拒收/manifest sha 不符拒收/merge=true 收敛；conflict 三方冲突双留/单侧变更/scan 缺文件优雅（Backup 在 Find 测试 152 行被顺带执行）；kbindex 注入安全/legacy 库重建/双域过滤；kbvec fake endpoint 全套（增量/重建/stale/limit 保护/端点故障/维度校验）；skillpipe 碰撞/跨scope/孤儿/dry-run 零写/空根非 nil。

关键未测（按价值排序）：
1. **project.Archive 跨运行确定性**（同树两次 Archive 应同 sha）——确定性契约无测试锁定。
2. **integration.Verify()**（缓存 vs pin 的 OK/MISSING/FAIL/MODIFIED 四态）与 basicMemoryPreconditions——0 测试。
3. conflict.Scan 三机以上 base 选择 + `--rebase` 路径。
4. cas.Put 幂等（existed=true）、maxBlobSize 拒绝。
5. project.ensureRepoHygiene 追加 .gitignore 路径、copyTree symlink 路径。
6. kbindex CSV 含引号/换行正文的 .import 往返（fixture 若不含此形态）。

---

## G. 删除候选（证明链：无调用者 + 无兼容依赖 + 无安全职责）

1. **gen.NewStagingID (gen.go:49) + gen.NewStagingDir (gen.go:56)** — 全树 rg `NewStagingID`/`NewStagingDir` 仅命中定义行（生产 0、测试 0）；staging 目录实际由 update/transaction 自建。非接口实现、非 CLI 入口、无外部兼容依赖（hub 是二进制无外部 Go 消费者）。→ **删除候选**（约 -20 行）。
2. **update.WriteJSON (transaction.go:1090)** — 全树 `WriteJSON` 调用者是 `synclayer.WriteJSON`（cli/p5.go:594），同名异函数；本函数生产/测试均 0 调用。→ **删除候选**。
3. **kbvec.Count(559) / kbvec.Meta(576)** — 仅 kbvec_test.go 内调用（4/1 处），无 CLI/doctor 接线（doctor 只接 kbindex.Count）。无安全职责（纯读统计）。→ **删除候选**（或降为非导出保留测试）。
4. **pathsec.SafeJoin (pathsec.go:23)** — 仅测试调用；生产写路径全部经 domain.CheckWritePath。有安全语义但实际不在任何写路径上（未接线=无职责）。→ **删除候选**（若未来接 CheckWritePath 可复活）。
5. **uplock.RemoveStale (uplock.go:150)** — 仅测试调用；doctor 报 stale lock「reclaimable」靠 flock 语义（transaction 重新 Acquire 即夺锁），无人调用 RemoveStale。删它不影响锁协议。→ **删除候选**（Low；亦可接线 doctor --fix，属新功能，超出本轮）。

**明确不删**：canary（自检引擎有 CLI 入口 + 契约价值）、CAS/bundle/conflict/session（全部已接线，安全职责明确）、gc.TreeSHA（测试专用但承载 gc「零删除证明」文档化契约，是测试基础设施）、skillpipe 全部导出（包内/CLI 均有调用）。

---

## H. 全树机械扫描

### H1. `_ = ` 忽略错误清单（非测试，22 处，逐条定性）

| 位置 | 内容 | 定性 |
|---|---|---|
| update/update.go:527 | `_ = json.Unmarshal(raw, &entries)` 于 AppendHistory | **应处理 (High)**：历史文件一旦损坏，Unmarshal 失败→entries=nil→写回仅含新条目，**整本更新历史被静默清空**（审计轨迹数据丢失）。应：损坏时改名备份（.corrupt）再开新档，或拒绝 append。 |
| update/transaction.go:489 | backupState 内 `_ = os.WriteFile` | **应处理 (High)**：回滚安全网备份写失败被吞，事务带着残缺备份继续；备份完整性是恢复路径的前提。应：任一写失败即中止事务。 |
| update/transaction.go:392/394 | 回滚路径 `_ = atomicSwitch / os.Remove` | **应处理 (Medium)**：回滚失败完全静默，状态未知；至少打印。 |
| update/transaction.go:397 | `_ = WriteGenerationLock` | 应处理 (Medium)：release 锁文件写失败静默。 |
| update/transaction.go:181/423/783/981 | `_ = AppendHistory(...)` ×4 | 可忽略（best-effort 审计记录；主操作结果不受影响）。 |
| update/transaction.go:646 | `_ = os.Remove(tmpLink)` 清崩溃残留 | 可忽略。 |
| update/transaction.go:818 | `_ = filepath.WalkDir` (dirHash) | 可忽略（walk 回调内已容错；哈希不完整时表现为"已变更"，保守方向正确）。 |
| update/update.go:244/247/269 | `Atoi(FieldsFunc(...)[0])` | **应处理 (High，横切)**：GitHub tag（远端可控输入）含无数字段（如 `nightly`）时 `FieldsFunc(...)[0]` **越界 panic**，hub update-check 崩溃。Atoi 本身可忽略，索引 [0] 不可。加 `if len(f)>0` 守卫。 |
| gen/gen.go:51/70 | `_, _ = rand.Read` (crypto/rand) | 可忽略（crypto/rand 契约上不失败）。 |
| export/export.go:380/386/417 | `_ = os.WriteFile`（导出工件） | **应处理 (Medium)**：导出报告宣称 section 已生成，文件写失败被吞——报告与磁盘状态不符。 |
| kbindex/kbvec 5 处 Atoi（340/352/377、247/443） | 解析自家 sqlite count 输出 | 可忽略（见 D，已确认无害）。 |
| hubinit/hubinit.go:252 | `curRoot, _ = t.Get("root")` | 可忽略（Get 的 bool 语义，缺省即空串，后续判空）。 |
| session/session.go:506 | `_ = os.WriteFile(manifest sidecar)` | 可忽略（shard 本体是权威，manifest 是携带副本；建议注释一句即可）。 |

统计：22 处中 **5 处应处理**（update×4 组 + export×1），17 处可忽略。

### H2. 未使用导出函数（全树 163 个导出函数扫描，排除接口实现/CLI 入口/测试使用）

零生产调用 + 零包内调用（7 个）：
- `gen.NewStagingID` — 全树无调用（含测试）→ G-1
- `update.WriteJSON` — 全树无调用（含测试）→ G-2
- `kbvec.Count` — 仅包内测试 → G-3
- `kbvec.Meta` — 仅包内测试 → G-3
- `pathsec.SafeJoin` — 仅包内测试 → G-4
- `uplock.RemoveStale` — 仅包内测试 → G-5
- `gc.TreeSHA` — 仅包内测试，**保留**（gc 零删除证明的测试基础设施，文档化契约）

方法级补充（扫描器只覆盖 `func Name`，方法手工核验）：`gen.Layout.NewStagingDir` 同样全树零调用（→ G-1）；审计包内导出方法（`Scope.String` 等）均有调用。

### H3. 其他横切观察（非本 10 包，移交对应审计线）
- update.CompareSemver panic 风险（见 H1 行 244）。
- AppendHistory 损坏清空（见 H1 行 527）。

---

## 汇总

- **Critical: 0**（10 个数据模块内无数据安全缺陷；CAS/conflict/bundle 的"不修复、不删除、不 LWW"铁律全部实装且有测试锁）。
- **High: 3**（均在横切扫描，update/export 模块）：AppendHistory 损坏即清空历史；backupState 吞写失败；CompareSemver 远端 tag 越界 panic。
- **Medium: 5**：cas.Put stat-size 去重不复验内容；conflict.Scan 忽略 MachineID 错误致判定退化；kbvec Search 不校验 meta（模型漂移静默劣化）；skillpipe Adopt 记录写失败留下无 provenance 的已采纳技能；atomicio 手写 tmp+rename 6 处（无 fsync）。
- 重复 Top3：sha256 helper 6 份（hashx 微包）、sqlite 运行器+解析循环（kbindex.RunSQL 收编）、skillpipe Import/Adopt 孪生块（包内提取）。
- 删除候选 5 组（证明链齐）：gen.NewStagingID+NewStagingDir、update.WriteJSON、kbvec.Count/Meta、pathsec.SafeJoin、uplock.RemoveStale；canary/CAS/bundle/conflict/session/gc.TreeSHA 明确保留。
- 测试缺口 Top2：project.Archive 跨运行确定性、integration.Verify 四态。
