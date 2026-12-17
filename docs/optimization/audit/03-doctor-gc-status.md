# Hub 0.9.2-s4 审计 — 03: internal/doctor, internal/gc, internal/status

只读审计。源码根 `/home/user/harness-hub/hub/src`。仓库零修改。
行为证据来自把 `hub/src` 复制到
`/home/user/.hermes/cache/scratch/hub-audit/srcprobe` 后追加的探针测试
(`internal/doctor/probe_test.go`、`internal/gc/probe_test.go`,均 PASS,日志见下),
真实根未运行 doctor/gc(避免 p6 写 `.p6-write-test`)。

严重级:Critical 数据安全 / High 正确性 / Medium 可靠性 / Low 可维护性。

---

## 0. 全局约束(所有建议必须保持)

| 约束 | 出处 | 内容 |
|---|---|---|
| 退出码 | `doctor.go:337-352`、`cli.go cmdDoctor/cmdStatus/cmdGC` | doctor 只产 0/1/2(fail→2,warn→1);3(NOT_IMPLEMENTED)/4(SYNC_PENDING)属 CLI 命令族,doctor 不得产 3/4。status rc=0 healthy / 1 不健康;gc rc=0/1 |
| 稳态基线 | AGENTS.md、`99-p9-gate.sh:223`、`100-p10-gate.sh:39`、`98-p8-gate.sh:177` | 真实根 `hub doctor` rc=1 = **27 PASS + 2 WARN**(设计内)。检查项名称/条数变化 = 基线移位,需用户批准并同步 STATE/gate 文案 |
| 不得新增 fail | 同上 | 真实根当前 0 fail;任何新检查若为 fail 会把 rc 1→2,破坏 gate |
| gc --json 形状 | `103-f5-gate.sh:60-80` | 断言 `tmp.patterns==[".tmp-",".hub-tmp-"]`、`dirs_scanned>0`、`files_scanned>0`、`locks_preserved>=1`、`cas.referenced+unreferenced==blobs`、`"report-only" in cas.policy`、`staging.total>=1`、`staging.releases>=1`、`staging.current=="ABSENT" or "releases/" in current`、`releases.keep==2`、`backup.entries>=1`、`len(protected_never_deleted)>=5`、`len(recommended_actions)==5`、`deleted_files==tmp.swept` |
| 删除硬边界 | `gc.go:1-11` 包文档、AGENTS.md、ADR-0002 §6 | 唯一可删目录 = `hub/var/tmp` 内 `.tmp-*`/`.hub-tmp-*`;shared/、hub/var/backup/、releases、staging、CAS blob、lock 文件永不删 |

---

## 1. DOCTOR

### A. 功能清单

导出:`Check`(类型)、`Run(r *root.Roots, fix, jsonOut bool, out io.Writer) int`。
调用者:`cli.go:256`(cmdDoctor)、`status.go:111`、`mcp/tools.go:340`(`hub_doctor` 工具,fix=false)。
非导出:`existsDir`/`existsAny`/`report.add`/`readinessCheck`/`checkGitignore`/`p5Checks`/`p6Checks`。

检查项(发射顺序,name → 语义):

1. `root` — 根与来源,info
2. `hub-domain` / `shared-domain` / `projects-domain` — 三域存在,fail=block
3. `shared-perm` — 0700;`--fix` 执行 `os.Chmod`
4. `root-not-git` — HUB_ROOT/.git 与 projects/.git 禁存在,fail=block
5. `repo-boundary` — hub/.git、shared/.git 存在,fail=block
6. `project-repo` — 每个 projects/<n> 有 repo/.git,warn
7. `machine-id` — UUID + hub/etc/*.toml 内唯一,fail=block
8. `xdg-config` / `hub-config` — root 指针与活动根一致,warn
9. `dist-binary` — hub/dist/bin/hub;`bin-symlink` — `~/.local/bin/hub`,`--fix` 建软链(写 HUB_ROOT 之外)
10. `gitignore-hub` / `gitignore-shared` — 必需条目
11. `tmp-orphans` — `.tmp-*` 计数;`--fix` 调 `atomicio.Sweep`
12. `git-tracking` — hub/shared 不得跟踪 etc/var/dist;项目 repo 不得跟踪 project.toml;须 ignore .hub
13. `knowledge-index` — shared/knowledge md 数 vs FTS5 行数
14. `basic-memory-env` — manifest admitted 时隔离环境存在
15. `second-ssot` — shared/ 内无 .db/.db-wal/.db-shm;无 `~/.basic-memory`
16. `superpowers-readiness` — staging 生成完整性(plugin.yaml/__init__.py/hermes-tools.md/15 skills)+ current 必须缺席
17. p5:`session-shards`、`cas-blobs`、`sync-boundary`
18. p6:`update-lock`、`staging-integrity`、`generation-consistency`、`backup-availability`

### D. 缺陷

**D1 (Critical) `--fix` 的删除对象没有白名单,越界删除用户数据。**
`doctor.go:184-220`:`scanDirs = {r.Sys, r.Projects}`,计数走一遍 WalkDir,`--fix` 再走一遍并对**每一个目录**调 `atomicio.Sweep(p)`(`atomicio.go:186-200` 删该目录下所有 `.tmp-*`)。
探针 `TestProbeFixSweepScope`:在 `hub/var/backup/rollback-x/.tmp-user-file`、`hub/dist/bin/.tmp-dist-file`、`hub/var/kb/.tmp-kb`、`projects/p1/repo/.tmp-project-file` 各放一个文件 → 四个全部被删,检查项记为 `pass "swept 4"`。
依据:同仓 `gc.go:32` 明文 `TmpRel` 是"hub gc 唯一可删目录",doctor 违反同一硬边界;作用域覆盖**项目工作树**(用户源码)与**回滚证据目录**;无 dry-run、无逐文件清单、无确认。
处置:修复 — doctor 的 tmp 检查改为复用 gc 的 sweep 策略(单一白名单 `hub/var/tmp` + isOrphan/isLock),删掉 doctor 自己的两次 WalkDir 与 Sweep 循环。

**D2 (High) "不存在" 与 "无法读取" 被系统性混为一谈,产生假 pass 与危险建议。**
根因:`existsDir`/`existsAny`(`doctor.go:31-32`)吞掉所有 err;4 处 WalkDir 用 `if err != nil { return nil }`;`harnesses, _ := os.ReadDir(base)` 等 3 处丢弃 err(`doctor_p5.go:29/35/46`)。
探针证据:
- `TestProbeP6UnreadableStaging`:staging 目录存在且内含不可解析的 `generation.lock.json`(可读时正确 warn),chmod 000 后 → `staging-integrity: pass "no staging directory yet"`。
- `TestProbeP5UnreadableSessionsRoot`:sessions 根 chmod 000 → `session-shards: pass "…sealed shards have manifests; no duplicate event_id"`(完整性检查在不可读时给绿)。
- `TestProbeTmpOrphanUnreadable`:不可读目录内 `.tmp-hidden` → `tmp-orphans: pass "none"`。
- `TestProbeSharedStatFailure`:shared chmod 000 → `second-ssot: pass "no DB/WAL in shared/"`;`repo-boundary: fail "…/shared/.git missing (run hub init)"` —— `.git` 实际存在,只是不可读;给出的补救指令 "run hub init" 指向对已有仓库重复初始化,是数据风险指令。
处置:修复 — 区分 `os.IsNotExist` 与其他 err;不可读时发 `warn "unreadable: <err>"`(warn 不改 rc 语义,符合 §0)。

**D3 (Medium) 6 个检查项在探测失败时静默消失,报告里"没有这一行"与"不适用"不可区分。**
`shared-perm`(`os.Stat` err 时整段跳过,`doctor.go:57`)、`xdg-config`(`root.UserConfigPath()` err,`:133`)、`bin-symlink`(`os.UserHomeDir()` err,`:161`)、`project-repo`(`os.ReadDir(r.Projects)` err,`:89`)、`git-tracking` 项目段(`:235`)、`basic-memory-env`(manifest `os.Stat` err → 整个检查不存在,`:272`)。
处置:修复 — 探测失败时发 warn 行,携带 err。

**D4 (Medium) 修复失败无反馈,且把失败写成成功。**
`doctor.go:212` `c, _ := atomicio.Sweep(p)` 丢弃 err;`:217` 无条件记 `pass "swept %d"`。`atomicio.Sweep` 内部 `os.Remove` 失败也静默。
gc 侧同型探针 `TestProbeSweepFailureNotReported` 实证后果:只读子目录里的 `.tmp-cant-delete` 存活,报告 `swept=0 swept_bytes=5`、`deleted_bytes=5`,建议行 `tmp: swept 0 orphan file(s), 5 byte(s) reclaimed`,`Collect` 返回 err=nil。
处置:修复 — 失败计数进 detail(`swept N, failed M: <errs>`),M>0 时保持 warn。

**D5 (Medium) 自称只读的 doctor 写 `hub/var/backup`,并被 status 与 MCP 放大。**
`doctor_p6.go:113-118` 写 `.p6-write-test` 再删;包文档 `doctor_p6.go:2` 写 "All read-only"。探针 `TestProbeReadOnlyMutatesBackup` 的 warn detail 直接点名该文件(`open …/hub/var/backup/.p6-write-test: permission denied`),证明写动作存在。
链路:`status.Collect → doctor.Run`(`status.go:111`,status 包文档 `:4` 声明 "never mutates anything")、`mcp/tools.go:340 hub_doctor`。崩溃残留会被 `gc.collectBackup` 计入 `backup.entries`/`bytes`(+1 项 +4 字节),污染回滚证据统计;并发 doctor 在同一路径上竞争。
处置:修复 — 用父目录 + `unix.Access(F_OK|W_OK)` 判可写,或把探针文件写进 `hub/var/tmp`(gc 自己的清扫区,自清理)。

**D6 (Low) 死代码守卫。** `doctor.go:95` `!existsDir(filepath.Join(…,"project.toml"))`:`project.toml` 是文件,`existsDir` 恒 false → 该条件恒真,`&&` 右侧 `!existsDir(projects/<n>)` 在 `e.IsDir()` 后恒假 → 整个跳过分支永不生效(原意"跳过非项目目录"未实现)。

**D7 (Low) 同一次运行内重复读同一文件/符号链。** `l.ReadCurrent()` 两次(`doctor.go:378`、`:454`);`manifest.ReadFile(manifest.lock.toml)` 两次(`:271`、`:382`);`config.MachineID(r.Sys)` 两次(`:107`、`doctor_p5.go:28`)。

**D8 (Low) `.git` 探测只认目录。** `doctor.go:98`、`machine.go:113` 用 `IsDir()`;git worktree/子模块的 `.git` 文件 → 假 warn "has no repo/.git"。

### C. 冗余(doctor 内)

- **C1 staging 目录被扫两遍并逐文件解析两遍**:`doctor.go:396-449`(readinessCheck:`os.ReadDir(l.Staging)` + 每个 `generation.lock.json` 的 `os.ReadFile` + JSON 解析)↔ `doctor_p6.go:39-83`(staging-integrity:同一 `os.ReadDir` + 同一批 `generation.lock.json` + 同一批解析)。
- **C2 projects 树 4 次遍历**:`os.ReadDir(r.Projects)` 两次(`:89`、`:235`)+ 完整 `WalkDir(r.Projects)` 两次(`:194` 计数、`:215` 修复)。
- **C3 shared 树嵌套两遍**:`WalkDir(shared/knowledge)`(`:253`)⊂ `WalkDir(r.Shared)`(`:303`)。md 计数可并入 shared 那一次遍历。
- **C4 hub/var/tmp 被 doctor 与 gc 各扫一遍,两套删除策略**(见 D1)。
- **C5 sessions 树两遍**:`doctor_p5.go:29/35/46` 三层 ReadDir,随后 `session.DuplicateEventIDs`(`session.go:557`)对同一棵树 WalkDir。
- **C6 CAS 树**:`doctor_p5.go:74 cas.Verify`(全量哈希遍历);`hub gc` 走 `cas.GC` → 内部 `Verify`(`cas.go:329`)+ 再一次全量 `WalkDir(casRoot)`(`:334`)。

### E. 测试覆盖

`doctor_test.go` 112 行 / 4 个测试:healthy rc=0、perm 漂移 rc=1 + `--fix` 后 rc=0、缺 machine.toml rc=2、文本 `RESULT exit=0`。
未覆盖:`readinessCheck`、p5 三项全部、p6 四项全部、`knowledge-index`、`second-ssot`、`git-tracking`、`gitignore-*`、`project-repo`、machine-id 重复、`bin-symlink --fix`、**`tmp-orphans --fix`(即 D1 的 Critical 路径)**、JSON payload 形状、以及全部权限/不可读路径(本审计探针 3/4/5/6 即缺失用例)。

### F. 删除候选

doctor 包内无可删项:所有检查项都在 §0 的 gate/稳态基线断言范围内(检查项名与条数受 27 PASS + 2 WARN 基线约束)。跨包候选见 GC 节 F2(`gen.SweepOrphanLinkTemp`)。

---

## 2. GC

### A. 功能清单

导出:`TmpRel`、`Entry`、`TmpReport`、`CASReport`、`StagingReport`、`ReleasesReport`、`BackupReport`、`Report`、`Collect(r, sweep bool) (*Report, error)`、`Write(w, rep, jsonOut) error`、`TreeSHA(rootDir, excludes...) (string, int, error)`。
调用者:`cli.go:1393 Collect` / `cli.go:1398 Write`(仅 cmdGC)。`TreeSHA` 生产调用者 = 0(全仓 grep 只命中 `internal/gc/gc_test.go` 5 处 + `hub/var/tmp`、`hub/dist` 下的冻结副本)。
非导出:`isOrphan`、`isLock`、`dirStat`、`sweepTmp`、`collectCAS`、`genEntries`、`collectStaging`、`collectReleases`、`collectBackup`、`recommend`、`verdict`。

### D. 缺陷

**D1 (High) 声明保护 lock 文件,实际把它删掉。**
`gc.go:171` policy 明文 "locks and directories are preserved";计数阶段 `isLock(name)` 命中即 `LocksPreserved++` 并跳过(`:186-189`);清扫阶段却 (a) 无条件 `atomicio.Sweep(d)`(删所有 `.tmp-*`,含 `.tmp-*.lock`)、(b) `.hub-tmp-*` 循环(`:226-239`)不查 `isLock`。
探针 `TestProbeLockNamedOrphanDeleted`:放 `.tmp-update.lock` + `.hub-tmp-state.lock` → dry-run `locks_preserved=2`;实扫 `locks_preserved=2 swept=2`,两文件均被删。报告宣称的保护与行为相反。
处置:修复 — 清扫阶段用与计数阶段同一谓词 `isOrphan(name) && !isLock(name)` 做显式删除循环,不再盲调 `atomicio.Sweep`(顺带消掉 D2 的字节虚报与 C2 的第三次遍历)。

**D2 (High) 清扫失败静默 + 字节虚报"已回收"。**
`gc.go:207-224`:`tmpBytes` 在调用 Sweep **之前**按目录内全部 `.tmp-*` 求和,随后 `rep.SweptBytes += tmpBytes` 无条件累加;`atomicio.Sweep` 吞掉每个 `os.Remove` 的 err。
探针 `TestProbeSweepFailureNotReported`:文件存活 → `swept=0 swept_bytes=5`、`Report.Deleted=0 DeletedBytes=5`、建议行 "swept 0 orphan file(s), 5 byte(s) reclaimed"、`err=nil`。`103-f5-gate.sh` 断言 `deleted_files == tmp.swept`(成立),但 `deleted_bytes` 与事实不符。
处置:修复 — 只对真正删除的文件计字节(`.hub-tmp-*` 分支已经是对的写法);`Orphans>0 && Swept<Orphans` 时在 `recommended_actions` 里显式报失败数。

**D3 (Medium) 不可读的 hub/var/tmp 报成"无孤儿"。**
`gc.go:177-180` 根节点 err 走 `return nil`;`gc.go:173` 只对 `os.IsNotExist` 早返回。结果:不可读 → 全零报告、无 err、recommend 说 "nothing to sweep"。与 doctor D2 同一模式。
处置:修复 — 根 err 非 ENOENT 时返回 error(让 CLI rc=1)或在 policy 外附 warn 字段。

**D4 (Medium) 默认即写。**
`cli.go cmdGC`:`gc.Collect(r, !*dryRun)` — `hub gc` 不带 flag 就真删,`hub doctor`/`hub init` 默认只读。属 F5 既定设计(STATE/gate 认可),MCP 未暴露 gc(好);记录为一致性风险,不建议改默认(会破坏 `103-f5-gate.sh` 的 `dry_run is False` 断言)。

**D5 (Low) `Entry.Children` 恒为 1。** `gc.go:289` 对所有目录写死 `it.Children = 1`(探针 JSON:`"children":1`)。字段在 `hub gc --json` 发布面内,gate 未断言。处置:计算真实子项数,或删除字段 — 后者是发布 JSON 形状变更,标 **REQUIRES_USER_APPROVAL**。

**D6 (Low) 字段名/标签不一致。** `BackupReport.Items` 的 json tag 是 `oldest_items`(`gc.go:106`);语义正确,仅命名。

**D7 (Low) 恒真的越界防御。** `gc.go:404-407` 对 `filepath.Rel(r.Sys, filepath.Join(r.Sys, TmpRel))` 判 `..` 前缀,该式恒为 `var/tmp`,永不逃逸。保留作纵深防御,无害。

**D8 (Low) 一次 sweep 遍历 hub/var/tmp 三遍**:WalkDir(计数 + 收集目录)→ 每目录 `os.ReadDir`(算字节)→ `atomicio.Sweep`(再 `ReadDir`)。

### C. 冗余(gc 内 + 跨包,函数对)

- **C1 releases 目录在一次 `hub gc` 内被枚举两遍**:`gc.go:313 collectStaging → genEntries(l.Releases, now)` ↔ `gc.go:352 collectReleases → genEntries(l.Releases, now)`;每次对每个子目录调 `dirStat` 全量递归 → releases 全树走两遍。探针 `TestProbeReleasesScannedTwice`:`staging.releases == releases.total`。
- **C2 跨包(与 doctor)**:`doctor.go:187-199` 的 tmp-orphans WalkDir(覆盖 hub/ 全域)↔ `gc.go:167 sweepTmp`(仅 `hub/var/tmp`)。同一文件类、两套策略、两遍扫描。最小方案:把 `sweepTmp` 导出为 `gc.SweepTmp(r, doSweep)`,doctor 调用它,删掉 doctor 的两次 WalkDir 与内联 Sweep 循环(同时修掉 doctor D1 这个 Critical)。
- **C3 跨包 "列 generation 目录" 三份实现**:`machine.go:70 countDirs` ↔ `doctor_p6.go:39-49` ↔ `gc.go:268 genEntries`。最小方案:在已拥有该布局的 `gen` 包加 `Layout.Generations(dir string) ([]string, error)`(一次 ReadDir、只取目录、排序),三处调用。
- **C4 跨包 CAS 树**:`cas.Verify`(doctor p5 调)全量哈希遍历;`cas.GC`(gc 调)内部 `Verify` + 再一次 `WalkDir(casRoot)`(`cas.go:329/334`)。最小方案:让 `Verify` 返回 blob 路径清单,`GC` 复用,省掉第二次遍历。

### E. 测试覆盖

`gc_test.go` 254 行 / 4 个测试:sweep 只删孤儿(lock/普通文件/目录/非孤儿前缀存活,两种前缀都删)、dry-run 全树 TreeSHA 不变、实扫时 CAS/staging/releases/backup 树哈希不变、TreeSHA 稳定且对内容敏感。
未覆盖:清扫失败/权限路径(D2)、lock 后缀孤儿名(D1)、字节统计准确性、`Collect` 错误传播、`Write` 文本与 JSON 渲染、`recommend()` 文案、不可读 tmp 根(D3)。

### F. 删除候选(证明链)

**F1 `gc.TreeSHA`(`gc.go:493-540`,48 行)→ 不删,降级为测试私有。**
- 无调用者:全仓 grep `TreeSHA` → 生产码 0 处,只有 `internal/gc/gc_test.go`(5 处);其余命中是 `hub/var/tmp/**`、`hub/dist/deliverables/**` 下的历史副本与 gotest.json 日志,非依赖。
- 无外部兼容依赖:`internal/` 包,不在 CLI/MCP 面;F5 gate 的零删除证明用 shell `find … | sha256sum`(`103-f5-gate.sh:46-56` 的 `treehash`),不用 TreeSHA;唯一文档提及是 `hub/docs/handoffs/FUNC-05-HANDOFF.md`(散文,非运行时依赖)。
- 安全职责:**有** — 它是 dry-run 零删除与 sweep 不越界证明的实现(`TestReportOnlyDeletesNothing`、`TestSweepNeverTouchesCASStagingBackup`)。
- 处置:移入 `gc_test.go` 改为非导出 helper。生产面 −48 行,证明链完整保留。禁止直接删除。

**F2 `gen.SweepOrphanLinkTemp`(`gen.go:136-150`,15 行)→ 删除候选(低风险)。**
- 无调用者:grep `SweepOrphanLinkTemp` → 仅 `gen.go:137` 定义 + `gen_test.go:127`。
- 无兼容依赖:不在 CLI/MCP 分发面,`hub/docs` 与 gate 脚本无引用。
- 无独占安全职责:其作用(清 `Activate` 中断留下的 `.tmp-current-*` 软链,`gen.go:84-95`)已被 `hub doctor --fix` 覆盖 —— 探针 `TestProbeFixSweepScope` 证明 doctor 的 sweep 触达 hub/ 下任意目录并按 `.tmp-*` 前缀删除。
- 前置条件:删除前补一条 doctor 测试,断言 `hub/var/integrations/.tmp-current-*` 在 `--fix` 后被清掉,把该保证转移到 doctor 的覆盖面。
- 备注:若 D1 修复把 doctor 的 sweep 收窄到 `hub/var/tmp`,则 `.tmp-current-*`(位于 `hub/var/integrations`)将无人清扫 —— 此时 **F2 不得删除**,而应由收窄后的 sweep 显式增加 `hub/var/integrations` 的 `.tmp-current-*` 一条规则。两个发现耦合,必须一起决策。

**F3 `Entry.Children`** — 见 D5,发布 JSON 形状,删除需用户批准。

---

## 3. STATUS

### A. 功能清单

导出:`RepoState`、`IndexState`、`Summary`、`Collect(r) (*Summary, error)`、`Write(w, s, jsonOut) error`。
调用者:`cli.go:1294 Collect` / `cli.go:1299 Write`(仅 cmdStatus)。非导出:`porcelainCount`。
数据源:`machine.Collect`(身份/repo/generation)、`kbindex.{DBPath,Count,CountByDomain}`、`doctor.Run(--json)`、`version.Version`。

### D. 缺陷

**D1 (Medium) 同一 git 事实两种表示,其一带损。** `porcelainCount` 在 git 失败时返回 `-1`(`status.go:63-65`),`-1` 原样渲染进文本/JSON(`porcelain=-1`),无原因;`machine.Repo.Dirty` 对同一命令只给 bool。`status_test.go:73` 只断言 `>=0`,失败路径无测试。
处置:与 C-S1 合并修复(复用 machine 的 porcelain 数,失败原因在 machine 侧统一)。

**D2 (Medium) 声明只读的 status 会写盘。** `status.go:4` "never mutates anything" ↔ `status.go:111 doctor.Run` → `doctor_p6.go:113` 写 `hub/var/backup/.p6-write-test`(doctor D5 已实证)。
处置:随 doctor D5 修复自动消除。

**D3 (Low) 退出码复用。** doctor rc=2 → `Healthy=false` → `cmdStatus` 返回 1,与"root 解析失败/machine 身份失败"同码。`cli.go` 注释已声明该契约,可接受。

**D4 (Low) doctor JSON 解析失败静默。** `status.go:118` `if err := json.Unmarshal(...)` 失败时 warns/fails 保持 0,`Healthy` 仅由 `DoctorExit` 决定 → 报告不完整无提示。处置:失败时置一个显式字段。

### C. 与 doctor/gc 的重复采集(逐条 + 最小方案)

- **S1 `status.porcelainCount`(`status.go:60-73`)↔ `machine.Collect` 的 `gitOut(repo,"status","--porcelain")`(`machine.go:126`)**:同一条 git 命令、同一 repo 列表、同一个进程内(两者都在 `status.Collect` 里跑)。
  最小方案:`machine.Repo` 加 `Porcelain int`,由 `machine.go:126` 那次调用直接填;`status.go:91-96` 读它;删 `porcelainCount`。净 −15 行、每 repo 少 1 次 git 进程。
- **S2 `status.go:101 kbindex.Count(r)` ↔ `doctor.go:259 kbindex.Count(r)`**:一次 `hub status` 两次开库 + 两遍 count(`status.go:111` 调 doctor)。开销小(单条 SQL)。处置:保留现状,Low,不动。
- **S3 generation/staging/releases 三处枚举**:`machine.go:140-141 countDirs(Staging/Releases)` + `l.ReadCurrent()` ↔ `doctor_p6.go:39 ReadDir(Staging)` + `:88 Readlink(current)` ↔ `gc.genEntries(staging/releases)`。
  最小方案:同 C3,`gen.Layout.Generations(dir)` 一个函数,三处调用点各自复用(不新增包、不加接口层)。
- **S4 项目 repo 列表两处枚举**:`machine.go:104-113`(`ReadDir(projects)` + `stat(repo/.git)`)↔ `doctor.go:89-104` project-repo(同一枚举、同一 `.git` 判定)。status 复用 machine 的列表(此处 status 无重复),重复在 doctor↔machine。
  最小方案:doctor 的 `project-repo`/`git-tracking` 项目段消费 `machine.Collect` 已产出的 repo 列表(同进程内 status 路径可共享;doctor 独立运行时自行调用一次)。
- **S5 全量成本叠加**:`hub status` = machine(git×3/repo + ls-files)+ porcelain(git×1/repo)+ 完整 doctor(hub/ 与 projects/ 的完整 WalkDir、shared/ 全量遍历、CAS 全量哈希、staging 解析两遍)。status 对"检查项"确实零重复实现(包文档成立),重复在**扫描层**。
  按收益排序的最小改动集:①S1 去重;②doctor C3 合并 shared 遍历;③doctor C1 staging 单次解析;④doctor C2/D1 → 复用 `gc.SweepTmp`(一次改动同时修掉 Critical)。
  全部改动只减少 I/O 与进程数,不改检查项名称、条数、状态与退出码(§0)。

### E. 测试覆盖

`status_test.go` 135 行 / 3 个测试:字段齐全(带索引 fixture,含 `Porcelain>=0`、`Generation.Current=="ABSENT"`、`Index.Domains["knowledge"]>=1`、`Healthy` 与 `DoctorExit` 自洽)、索引缺席不算错误、JSON 往返 + 文本关键行。
未覆盖:`porcelain=-1`(git 失败)、doctor rc=2 → `Healthy=false`、`machine.Collect` 失败 → `Collect` 返回 error、不健康摘要的 JSON 渲染。

---

## 4. 探针运行记录(证据)

`cd /home/user/.hermes/cache/scratch/hub-audit/srcprobe && go test ./internal/doctor/ ./internal/gc/ -run TestProbe -v` 全 PASS。关键日志:

```
TestProbeFixSweepScope:
  AFTER FIX exists=false  …/hub/var/backup/rollback-x/.tmp-user-file
  AFTER FIX exists=false  …/hub/dist/bin/.tmp-dist-file
  AFTER FIX exists=false  …/hub/var/kb/.tmp-kb
  AFTER FIX exists=false  …/projects/p1/repo/.tmp-project-file
  tmp-orphans check: status=pass detail="swept 4"

TestProbeP6UnreadableStaging:
  staging-integrity (broken lock):   warn "1 generation(s), problems: [gen-1: unparsable generation.lock.json]"
  staging-integrity (unreadable dir): pass  "no staging directory yet"

TestProbeP5UnreadableSessionsRoot:
  session-shards (unreadable root): pass "one shard dir per machine-id; sealed shards have manifests; no duplicate event_id"

TestProbeTmpOrphanUnreadable:
  tmp-orphans (hidden unreadable): pass "none"

TestProbeSharedStatFailure (shared chmod 000): exit=2
  shared-domain -> pass ; shared-perm -> warn "mode 0 != 0700 (hub doctor --fix)"
  repo-boundary -> fail "…/shared/.git missing (run hub init)"
  second-ssot  -> pass "no DB/WAL in shared/, no ~/.basic-memory state"

TestProbeReadOnlyMutatesBackup:
  backup-availability (read-only dir): warn "backup dir not writable: open …/hub/var/backup/.p6-write-test: permission denied"

TestProbeSweepFailureNotReported:
  tmp report: orphans=1 orphan_bytes=5 swept=0 swept_bytes=5 locks=0
  survived after sweep=true ; Deleted=0 DeletedBytes=5
  recommended: "tmp: swept 0 orphan file(s), 5 byte(s) reclaimed"

TestProbeLockNamedOrphanDeleted:
  DRY:   locks_preserved=2 (.tmp-update.lock 与 .hub-tmp-state.lock 均在)
  SWEEP: locks_preserved=2 swept=2 | .tmp-update.lock exists=false | .hub-tmp-state.lock exists=false

TestProbeReleasesScannedTwice:
  staging.releases=1 releases.total=1 (同一目录两次 genEntries)
```

## 5. 一句话处置汇总

- 必修(Critical):doctor `--fix` 越界删除 → 复用 gc 白名单 sweep。
- 必修(High):"不可读=不存在" 造成的假 pass 与 "run hub init" 误导;gc lock 文件被删;gc 清扫失败静默 + 字节虚报。
- 应修(Medium):6 个检查项静默消失;doctor p6 在"只读"路径写 `hub/var/backup`;gc 不可读 tmp 根报零。
- 去重(不新增包/接口):`gc.SweepTmp` 导出给 doctor;`gen.Layout.Generations`;`machine.Repo.Porcelain` 取代 `status.porcelainCount`;doctor 内 staging/shared/projects 三处重复遍历合并;`cas.GC` 复用 `Verify` 的路径清单。
- 删除候选:`gen.SweepOrphanLinkTemp`(删,前置补 doctor 测试);`gc.TreeSHA`(不删,移入 gc_test.go);`Entry.Children`(改实现,删字段需批准)。
- 全程约束:检查项名称/条数与 0/1/2 语义不变,3/4 仍属 CLI;gc --json 字段满足 `103-f5-gate.sh` 全部断言。
