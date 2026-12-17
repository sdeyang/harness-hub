# 06 — 文件系统安全基础包审计(Hub 0.9.2-s4)

只读审计。仓库零修改。所有实验在 `scratch/hub-audit/src-copy`(源码副本)内进行。

## 0. 范围 / 方法 / 基线

- 审计包:`internal/{atomicio,pathsec,root,config,domain,tomlmini,synclayer,uplock,upcache,manifest,gen,machine,hubinit}`,加新增调用路径 `skillpipe`(S3/S4)与写入口径 `cli/mcp/update/session/cas/conflict/bundle/project/export` 的落盘点。
- 方法:逐函数读 + 全树 grep(`os.WriteFile|os.Create|os.Rename|os.MkdirAll|.Sync()`)逐条定性 + 在源码副本内写 probe 测试实证(4 个 probe,全部可复现)。
- 基线(副本内实测):`go build ./...` rc=0;`go vet ./...` rc=0;`go test -count=1 ./...` 30 包 ok(唯一 FAIL 是我自加的 `TestProbeAdoptCheckFromPathEscape`,它断言"逃逸被拦住",实测逃逸成立 → 该 FAIL 即证据)。
- 不重复 2026-12-14 过夜审计已验收结论(pathsec/atomicio/bundle/conflict/tomlmini/sqlite 包装层核心健壮)。本报告只写:12-14 之后新增代码(skillpipe S3 三级树 + S4 adopt)、以及核心包在"新增调用路径"下暴露的边角。

## 1. 严重级汇总

| # | 严重级 | 位置 | 一句话 |
|---|--------|------|--------|
| H1 | **High** | skillpipe.go:`filesUnder`/`Import`/`Adopt` | 源树内符号链接被解引用,任意可读文件内容被写入 git 入库 + Syncthing 同步的 shared 域 |
| M1 | Medium | atomicio.go:`Sweep` | 无 mtime 门槛,会删掉并发 Write 正在用的 temp,使该次写硬失败 |
| M2 | Medium | update/transaction.go:`backupState` | 备份写全部 `_ =` 吞错,事务前镜像可静默为空 |
| M3 | Medium | 10 处 tmp+rename + session.Append | 只有 atomicio fsync;其余落盘点崩溃后可留 0 字节/半文件 |
| M4 | Medium | gen.go:`Activate` | 指针切换无目录 fsync(不可崩溃持久),且不校验 target 存在 |
| M5 | Medium | gen.go vs update/transaction.go | `current` 原子切换与 layout 路径各实现两份,生产用后者,绕开前者的 sweep 约定 |
| M6 | Medium | uplock.go:`RemoveStale` | Probe→Remove 之间无 inode 复核,竞态可删掉活锁 → 双持有 |
| M7 | Medium | skillpipe.go:`Import`/`Adopt` | 中途失败留半套技能,碰撞门随后永久 REJECT 该名字,无人工清理不能恢复 |
| M8 | Medium | skillpipe.go:`Import`/`Adopt` | 写入同步 shared 域不过 `SharedContentGuard`,机器绝对路径/用户名入库(违反 AGENTS.md 共享文件规则) |
| M9 | Medium | skillpipe.go:`AdoptCheck` | `rec.FromPath` 零校验,可越出 scope 树与 HUB_ROOT 读任意文件(只读+只出哈希),且硬错中断整份报告 |
| M10 | Medium | upcache.go:`CloneAt` | manifest `repo` 未做 scheme 白名单,`ext::` 型值可在两机执行命令(信任边界=hub 仓提交权) |
| L1–L13 | Low | 见 §6 | 权限位不保留、双解析器语义分叉、目录模式不一致、死代码、无超时等 |

Critical:无(未发现数据丢失/数据损坏路径;H1 是机密性+完整性)。

## 2. pathsec API 面与覆盖(任务点 1)

API 面(111 行,4 个导出函数):

| 函数 | 语义 | 非测试调用者 |
|------|------|--------------|
| `Within(child,parent)` | Rel 前缀判定,相等算内含 | domain.go:124、project.go:331、mcp/policy.go:105,114 |
| `SafeJoin(root,rel)` | 拒绝对路径 + `..` 逃逸 | **零**(只有 pathsec_test.go:28-41)→ F3 删除候选 |
| `ResolveNearest(p)` | 最深已存在祖先 EvalSymlinks + 余段 | 仅包内(fullResolved/CheckDevice) |
| `CheckNoEscape(p,root)` | 解析后仍须在解析过的域根内 | domain.go:138 |
| `CheckDevice(p,root)` | 同设备(保 rename/硬链接语义) | domain.go:141 |

域检查覆盖:全部 4 个写入口都过 `domain.CheckWritePath` —
`cli write`(cli.go:414)、`cli backup restore`(525)、`cli path check`(414 同函数)、`mcp hub_shared_write`(policy.go:110,前置 kind 白名单 + `shared/` 前缀 + 段级 `..`/`.`/空段拒绝 + 受保护指令文件黑名单 + 两次 `Within(shared)`,mcp/policy.go:65-122)、`skillpipe Import`(438)、`skillpipe Adopt`(770)、`skillpipe writeAdopt`(616)。
结论:**新增 S3/S4 路径没有绕过域检查**,`parseScope`(462-476)对 `--into` 三段做了 `""`/`.`/`..`/斜杠拒绝,`Adopt` 对 `name` 逐段做了同样校验(674-678)——我原假设的 `--into ../../..` 逃逸经实测不可达。

绕过域检查的写口(逐条定性,全部为 CLI 本地操作者面,非 MCP 面):
- `cli/p5.go:258-272` `hub cas get --out`:任意用户指定路径,tmp+rename 0444,无 policy、无 fsync。本地 CLI,操作者可信;rename 覆盖 symlink 时替换链本身,不追链 → 无逃逸放大。L9。
- `cli/p5.go:620-640` `hub sync template --out`:同上,但**有 `.stignore` 硬拒**(612-615),符合 ADR-0002。良好。
- `hubinit`/`config`/`project` 的 atomicio 写:路径全部由 Roots + `ValidateName` 构造,无外部输入,无需 policy。

## 3. 符号链接逃逸逐函数(任务点 1 续)

| 位置 | 行为 | 判定 |
|------|------|------|
| atomicio.go:52 | 目标本身是 symlink → 拒写 | 正确(有测试 TestRefuseSymlinkTarget) |
| atomicio.go(整体) | 不检查父目录链、不检查域 | 设计:域检查归 caller(domain.CheckWritePath),分工清晰 |
| domain.CheckWritePath:138 | 写前 CheckNoEscape(解析最深已存在祖先) | 正确;check 与 write 之间的 TOCTOU 在单用户模型下接受(无 per-check 锁,flock 是 per-target) |
| skillpipe.go:169 `SkillDirs` | 顶层条目 EvalSymlinks(文档明说:skills-cli 从 .agents 存储放链) | 有意,接受 |
| **skillpipe.go:180-200 `filesUnder`** | `filepath.Walk` 用 Lstat:symlink 条目 `!fi.IsDir()` 为真 → 被当技能正文列出;Import:442 / Adopt:774 `os.ReadFile` 追链 | **H1** |
| **skillpipe.go:840 `AdoptCheck`** | `filepath.Join(fromDir, FromSlash(rec.FromPath), "SKILL.md")`,`FromPath` 来自磁盘 `.adopt.json`,零校验 | **M9**(实测 6 个 `..` 段可读 HUB_ROOT 之外) |
| project.go:242-247 / update/transaction.go:613-620 | 复制树时 symlink 以 `Readlink`+`Symlink` 原样重建(不追链) | 正确(与 skillpipe 形成对照:同样操作两种做法) |
| gen.go:122-133 `Deactivate` | 非 symlink 拒绝删除 | 正确 |

## 4. 原子写管线(任务点 1:temp+rename+fsync 顺序、临时清理、权限位、flock)

atomicio.Write 顺序(39-141):normalize → 目录必须已存在(无隐式 mkdir)→ 目标 symlink 拒写 → DryRun → `.<base>.lock` flock(0600,LOCK_EX)→ 备份(仅常规文件,`BackupDir/<UTC ts>/<rel>`,0600)→ 同目录 `os.CreateTemp(".tmp-<base>-*")` → 分块写 → `tmp.Sync()` → Close → (FailVerify 钩子)→ 读回 SHA256 校验 → `os.Rename` → 目录 `Sync()`。defer 顺序(LIFO)为 UN 后 Close,正确。

实证结论:
- **M1**:`Sweep`(186-200)按 `.tmp-` 前缀无年龄门槛。probe `TestProbeSweepKillsInFlightTemp`:写 4 块(ChunkDelay 50ms)中途 Sweep 删掉 1 个 temp,该次 Write 以 `verify read: ... no such file` 失败。调用方:`doctor --fix`(doctor.go:204-216,遍历 `hub/` + `projects/` 每个目录)、`gc`(gc.go:219)、`hub internal sweep`(cli.go:1510)。目标文件不被破坏,但真实写被无谓打断;`hub doctor --fix` 与 cron 体检同机并发是常态。
- **L1 权限位**:`os.CreateTemp` 0600,rename 后**不保留原目标模式**。probe `TestProbeModeNotPreserved`:0644 → `-rw-------`。shared 域所有笔记/技能正文经一次 hub 写后变 0600;`project.go:263` 反而保留模式(`os.WriteFile(tp, data, st.Mode().Perm())`)——同一"写文件"语义两处策略相反。
- **M2 备份覆盖行为**:备份是 `BackupDir/<ts>/<rel>` 追加式(每次新 ts),不覆盖旧备份(好);但 `os.WriteFile`(87)无 fsync,崩溃后唯一前镜像可为 0 字节。probe `TestProbeBackupShape` 确认落盘形态(`20261217T164038.858693091Z/a/b.txt` 0600 内容 v1)与 flock 残留 `.b.txt.lock`。
- **L2 flock 残留**:`.<base>.lock` 永久留在目标目录(设计,uplock.go:88-90 注释一致)。shared/.gitignore 有 `*.lock`、skillpipe.runtimeState(82-84)排除 → 已闭环,记录为设计。
- **L3/L4**:库内向 stdout `fmt.Printf`(56)做 DryRun 报告;`Options` 内含 `ChunkDelay/KillAfter/FailVerify` 测试钩子,且经 `hub internal atomic-write`(cli.go:1488-1494)对外可达。

绕过 atomicio 的落盘点全树清点(任务点 2,逐条定性):

| 位置 | 形态 | fsync | 定性 |
|------|------|-------|------|
| cas.go:128-141 `Put` blob | tmp+verify+rename+chmod0444 | 无 | 有校验、可自愈(尺寸不符会重写);缺 fsync → M3 |
| cas.go:165-168 ref json | tmp+rename | 无 | M3 |
| session.go:172-179 `Append` | flock + O_APPEND,**无 fsync** | 无 | 崩溃丢尾部事件 → M3 |
| session.go:213-217 `Seal` | rename open→sealed + chmod0444 | 无 | M3 |
| session.go:243/506 manifest | 直接 WriteFile 0444(新文件) | 无 | 新文件,可接受 |
| session.go:376-379 `saveIndex` | tmp+rename | 无 | 机器本地索引,M3 |
| session.go:489-493 inbox 复制 | tmp+rename+chmod | 无 | M3 |
| conflict.go:190-193 `writeRecord` | tmp+rename | 无 | M3 |
| conflict.go:345-352 `Backup` | 直接 WriteFile 0600(新目录 ts 隔离) | 无 | 可接受 |
| bundle.go:172-175 | tmp+rename | 无 | M3 |
| update.go:474-477 `WriteGenerationLock` | tmp+rename 0644 | 无 | M3 |
| update.go:538-541 `AppendHistory` | 读-改-写 tmp+rename,**无 flock** | 无 | 并发覆盖历史(现由 uplock 串行化,单写模型下 Low) |
| update/transaction.go:489-491 `backupState` | **`_ = os.WriteFile`** | 无 | **M2** |
| update/transaction.go:611-620 `copyFile` | 直接 OpenFile+io.Copy | 无 | 生成 release 树,可接受(非单文件原子替换) |
| project.go:263 复制树 | WriteFile 保留模式 | 无 | 可接受;与 atomicio 模式策略相反 → L1 佐证 |
| project.go:424/493/509 tar+sidecar | 新文件 | 无 | 可接受 |
| cli/p5.go:266-270、626-638 | tmp+rename | 无 | L9/M3 |
| mcp/tools.go:634-644 `stageTemp` | CreateTemp + **f.Sync()** | 有 | 良好 |
| export.go(9 处 WriteFile) | 全在 `hub/dist/deliverables` | 无 | 构建产物,不同步入库,可接受 |
| hubinit.go:272/279/356 | 备份 0600 / `.gitkeep` 0644 | 无 | 新文件,可接受 |
| memseal.go:85-88、skillpipe 4 处、config.WriteTable、project 4 处、cli write/restore | 过 atomicio | 有 | 一致 |

## 5. 并发写入安全(任务点 1 尾)

- 同目标并发:atomicio flock 串行化(测试 TestConcurrentWritersSerialize 覆盖)。
- 跨目标同目录:Sweep 与在飞 temp 冲突 → **M1**。
- `current` 指针:gen 用随机 temp 名(无碰撞),update.atomicSwitch 用固定名 `current.apply.tmp` + 开头 `_ = os.Remove(tmpLink)`(transaction.go:645-646)→ 两个事务并发切换会互相删 temp → **M5**。
- 更新事务:uplock.Acquire(LOCK_EX|LOCK_NB)串行化 stage/apply/rollback(transaction.go:70/313/704),设计正确;**RemoveStale 竞态 → M6**。
- skillpipe 碰撞门与写之间无锁(gate 读→写),两进程同时 adopt 同一技能可都过门;因内容相同路径为幂等,风险限于"内容不同"场景 → 归入 M7。

## 6. 逐包 A 功能+调用者 / C 冗余 / D 缺陷 / E 测试 / F 删除候选

**atomicio**(223 行,7 测试)。A:全域唯一原子写管线;调用者 mcp/sharedwrite、cli(write/restore/internal)、skillpipe(4)、config、hubinit(3)、project(4)、memseal;Sweep 由 gc/doctor/cli 调。C:无(它自己是被复用的 SSOT)。D:M1(无年龄门槛)、L1(模式不保留)、M3 根因(其余包不复用它的 fsync 纪律)、L3、L4。E:7 测试覆盖备份/无隐式 mkdir/拒链/DryRun/校验失败/temp 清扫/并发串行;**未覆盖**:模式保留、Sweep 与在飞写、备份持久性。F:无。

**pathsec**(111 行,4 测试)。A:路径安全 SSOT。C:与 domain.CheckWritePath 的 `..` 检查重叠(后者直接实现,未调 SafeJoin)。D:无新缺陷;TOCTOU 属单用户模型接受项。E:4 测试(每函数一个)。F:**F3 SafeJoin**(18 行,零非测试调用者;其检查是 CheckWritePath 的真子集;internal 包无外部兼容;无数据安全职责;删除不影响任何模块)。

**root**(154 行,4 测试)。A:四级优先级(flag>$HUB_ROOT>config>编译默认)+ validate + 项目名正则 + 域路径助手;调用者 cli(所有命令的 resolve)、hubinit、machine、doctor。C:`UserConfigPath` + 读 `root` 键与 config.LoadTable 语义重叠(root.go:85 用 tomlmini.ReadFile,其余包用 config.LoadTable)。D:validate 只验 `<root>` 与 `<root>/hub`,不验 shared/projects(写时由 domain 兜);`Roots` 不做 EvalSymlinks(域根为链时 pathsec 在写时解析,可接受)。E:4 测试。F:无。

**config**(66 行,4 测试,12-14 新增测试)。A:hub/etc 读写 + machine-id UUIDv4 生成/校验;11 处 `MachineID` 调用者(machine/cas/session/skillpipe/update/cli…)。C:`LoadTable` ≡ `tomlmini.ReadFile`(逐行同义)→ F5 合并候选。D:无。E:4(UUID/校验/读写往返)。F:**F5**(合并,非删除;7 行)。

**domain**(148 行,4 测试)。A:kind→路径模式 SSOT + 三域写策略 + 调 pathsec;调用者 cli、mcp/policy、skillpipe。C:无。D:`matchPattern`(78-96)对 `*` 段拒 `""`/`.`/`..`,配合 Clean 后 rel 不可能含 `..` → 无逃逸;`domainRootFor`(98-113)用 `rs[1]` 作项目名未过 `ValidateName`,但可达段已被 Clean+模式约束(无 `.`/`..`/斜杠),实际不可利用(记录为纵深不足)。E:4(允许/跨域拒/链逃逸/未知 kind)。F:无。

**tomlmini**(186 行,4 测试)。A:扁平 TOML 子集解析/渲染;调用者 root、config、hubinit、project。C:与 manifest 解析器重复(见 manifest)。D:L5(`#` 剥离规则与 manifest 不一致)、L7(section 头被忽略并全局展平 → `~/.config/hub/config.toml` 内 `[section]\nroot=` 可改变解析出的 HUB_ROOT)。E:4。F:无。

**synclayer**(171 行,3 测试)。A:同步边界契约(只读)+ 模板常量;调用者 cli/p5(3)、hubinit、doctor_p5。C:模板常量与入库文件并存(SSOT 明确)。D:L8(注释声明"逐字节一致"但 doctor 只检 `.git/` 存在,doctor_p5.go:85-92);`Describe` 全树 WalkDir 且吞掉所有遍历错误(125-139)。E:3。F:无。

**uplock**(163 行,6 测试)。A:flock 更新锁 + holder 元数据 + Probe/RemoveStale;调用者 transaction(3)、doctor_p6。C:无。D:**M6**(Probe→Remove 无 inode 复核)、`Probe` 以 O_RDWR 打开,只读锁文件时报 Held=true(保守,可接受)。E:6(含拒删活锁)。F:**F4 RemoveStale**(仅测试调用;doctor 只报"可回收"而无命令回收;删除前建议先接线修 M6,不要静默删)。

**upcache**(136 行,3 测试)。A:上游缓存 clone/verify(commit+tree+worktree 干净)。C:`git()` 助手与 machine.gitOut 重复(两份 exec 包装,行为略异)。D:**M10**(repoURL 无 scheme 白名单,`ext::` 可执行命令;`ls-remote` 在进程 CWD 跑,`git(dir,...)` 其余在 dir 跑,不一致)、`CloneAt` 已存在目录时 HEAD 不符直接报错(好,不静默重建)。E:3。F:无。

**manifest**(221 行,7 测试)。A:manifest.lock.toml 解析 + UPDATE-POLICY 校验(必填/占位符/sha40/sha64/日期/状态/去重)。C:**L6 `unquote` 与 tomlmini.unquote 逐字重复**(manifest.go:58-88 vs tomlmini.go:57-88);Parse 与 tomlmini.Parse 结构重复(数组/块是增量)。D:L5(`" #"` 剥离差异)。E:7(充分)。F:无。

**gen**(151 行,4 测试)。A:generation 布局 + `current` 原子指针 + TryActivate 健康门 + Deactivate + 链 temp 清扫;调用者 gc、integration/plan、machine、doctor、cli(内部命令)。C:**M5** 与 update.atomicSwitch / update.StagingRoot-ReleasesRoot-CurrentPath 三份重复。D:**M4**(无目录 fsync;不校验 target 存在 → 悬空指针)、`Ensure` 0700(与 transaction 建 staging 用 0755 不一致,L10)。E:4(原子可见性、健康失败保指针、中断留可扫 temp、Deactivate)。F:**F1 NewStagingID/NewStagingDir(16 行,全模块零引用,连测试都没有)**;**F2 SweepOrphanLinkTemp(仅测试调用)**。

**machine**(162 行,3 测试)。A:机器快照(身份/仓库/代际),只读;调用者 status(复用,未重复实现)、cli。C:git 调用与 upcache 重复(见上)。D:`gitOut` 无超时(L12);`Dirty` 判定复用上一次 `gitOut` 的 err(127-130:`por, err := gitOut(...)`,若 branch/head 命令失败不影响,逻辑正确但可读性差)。E:3。F:无。

**hubinit**(378 行,4 测试)。A:三域布局/两仓/配置/machine-id/XDG 指针/bin 链/shared 骨架 + 用户配置漂移保镜像。C:目录创建模式与 skillpipe/export 不一致(L10)。D:**L11**(`Run` 要求 `r.Sys` 已存在:70,而 `root.validate` 要求 `<root>/hub` 已存在:68 → 全新机器 `hub init` 在 resolve 阶段即失败,init 只能初始化"已铺好壳"的树,用法文本未说明);`ensureUserConfig` 外呼 `diff` 二进制(284,失败即不打印,可接受);`.gitkeep` 0644 直写(356)。E:4。F:无。

**skillpipe**(864 行,25 测试;12-14 之后新增 S3 三级树 + S4 adopt)。A:技能 SSOT 三级树列举/碰撞门/导入/采纳/出处/过期检查;调用者 cli `skills list|import|adopt|verify`。C:`sha256File`(634-641)与 atomicio.fileSHA、cas.HashFile 三处重复;`runtimeState` 与 shared/.gitignore 人工对齐(注释已声明,漂移风险记录在案)。D:**H1**、**M7**、**M8**、**M9**、L10;另 `MachineName` 读 `hostname` 而非 `machine_id`(52-62,项目决定,注释已说明)。E:25(功能面覆盖厚:scope 解析/导入/同域碰撞拒/跨域 report-only/运行时态排除/嵌套分类/.archive/verify 孤儿/adopt 全套/dry-run 零写/负例);**未覆盖**:源树内 symlink(H1)、`.adopt.json` 字段校验(M9)、半套导入恢复(M7)、内容守卫(M8)。F:无(全为活代码)。

## 7. hubinit 与 root 的职责边界(任务点 4)

清晰的一面:`root` 只做解析+校验+路径助手(零写入);`hubinit` 只做创建(目录/仓库/配置/链/骨架),两者无函数级重叠,`hubinit` 依赖 `root.Roots` 作为输入。

三处边界摩擦:
1. **引导缺口**:root 要求 `<root>/hub` 存在才返回 Roots(root.go:68),hubinit 又要求 `r.Sys` 存在(hubinit.go:70)→ `hub init` 无法从零创建 HUB_ROOT,须人工先 `mkdir -p <root>/hub`。属设计(幂等初始化),但未写进 usage/STATE,新机器接入会撞墙。L11。
2. **文件模式所有权分裂**:`hub/etc/{config,machine}.toml` 的 schema 由 hubinit 写(hubinit.go:141-149/165-173),由 root 读其中 `root` 键(root.go:86),由 config 校验 UUID(config.go:56-65)——三个包各持该文件的一部分语义,无单一定义点。
3. **目录创建责任分散**:hubinit(var, var/log, var/tmp, var/backup, var/lock, etc)、gen.Ensure(var/integrations/{staging,releases,state})、uplock.Acquire(var/lock)、kbindex、session、cas、export 各自 MkdirAll,模式 0700/0755 混用(L10)。`var/lock` 由 hubinit 与 uplock 各建一次(重复但幂等)。

## 8. Probe 证据(全部在 src-copy 内,可复现)

```
cd /home/user/.hermes/cache/scratch/hub-audit/src-copy
go test ./internal/skillpipe -run TestProbe -v
go test ./internal/atomicio  -run TestProbe -v
```

1. `TestProbeImportFollowsNestedSymlink` → **EXFIL CONFIRMED**:`alpha/references/leak.txt`(指向外部私钥的 symlink)被 Import 解引用,落地为 `-rw-------` 常规文件,内容 `TOPSECRET-PRIVATE-KEY`。
2. `TestProbeImportNoContentGuard` → 写入的 `shared/agents/.../SKILL.md` 含 `r.Root` 与 `/home/user/` 两个机器标识 token(MCP 路径的 `SharedContentGuard` 在此路径不生效)。
3. `TestProbeAdoptCheckFromPathEscape`(FromPath=`../../../../../../hub/etc/secret.txt`)→ 打开 `…/001/hub/etc/secret.txt/SKILL.md`:越出 scope 树与 HUB_ROOT;返回硬错 `return nil, err` 使整份 adopt-check 报告失败(4 段 `..` 时仅越到 `shared/hub/…` 报 MISSING,6 段越出根 → 段数无上限)。
4. `TestProbeModeNotPreserved` → 0644 目标经一次 `atomicio.Write` 变 0600。
5. `TestProbeSweepKillsInFlightTemp` → 在飞写的 temp 被 Sweep 删除,Write 以 `verify read: … no such file` 失败。
6. `TestProbeBackupShape` → 备份形态 `hub/var/backup/<UTC-ns-ts>/<rel>` 0600;目标目录残留 `.<base>.lock`(设计)。

## 9. 处置建议(不新增功能,按性价比排序)

1. H1:`filesUnder` 对每个条目 `Lstat`,symlink 一律不列为技能正文(顶层 `SkillDirs` 的 EvalSymlinks 保持文档化行为)。约 5 行。
2. M2:`backupState` 的 `write` 闭包返回错误并向上传播,备份失败则事务不启动。约 6 行。
3. M1:`Sweep` 增加 mtime 门槛(如仅删 10 分钟前的 `.tmp-*`)。约 4 行,调用方无需改。
4. M9:`AdoptCheck` 对 `rec.FromScope`/`rec.FromPath` 复用 `Adopt` 已有的段校验;越界条目报 `INVALID` 而非硬错中断。
5. M7:Import/Adopt 记录本次新建的路径,失败时回滚新建文件(已存在文件的覆盖有 atomicio 备份兜底)。
6. M8:`Import`/`Adopt` 写 shared 前调用 `mcp.SharedContentGuard` 等价检查(需把该守卫从 mcp 提到中立包,避免包依赖反转)。
7. M3/M4:把 tmp+rename 点收敛到 atomicio(或给 atomicio 加 `NoBackup` 轻量入口),至少统一加 `f.Sync()` + 目录 `Sync()`;`session.Append` 加 `f.Sync()`。
8. M5:生产切换改用 `gen.Layout.Activate`(随机 temp + 与 sweep 对齐),删除 `update.atomicSwitch`;layout 路径以 `gen.ForSys` 为单一真源。
9. M6:`RemoveStale` 以已打开 fd `fstat` 复核 + 持锁删除。
10. M10:`CloneAt` 显式 `-c protocol.ext.allow=never -c protocol.file.allow=never`,并对 `repo` 做 https-only 白名单。
11. F1 直接删(`gen.NewStagingID/NewStagingDir`,零引用);F3 删 `pathsec.SafeJoin` 及其测试;F4 先接线再谈删;F5 合并 `config.LoadTable` 与 `tomlmini.ReadFile`;L6 提取共用 `unquote`。
12. 测试补齐优先级:atomicio(模式保留 / sweep-在飞写)、skillpipe(源内 symlink、`.adopt.json` 越界)、gen(悬空 target)。cli 2654 行零测试,写入口目前只靠验收 gate 脚本覆盖。
