# PHASE 3A · A 组架构与复杂度审计片段(frag_pkgA)

> 范围:`internal/cli`、`internal/mcp`、`internal/update`、`internal/doctor`、`internal/gc`(源码根 `hub/src`,Go module `hub`,go1.27.5)。
> 口径:非测试代码行 = cli 2741 / mcp 1463 / update 1876 / doctor 737 / gc 556(与任务书行数口径一致)。
> 方法:逐包通读实现 + grep 调用点取证;每条发现给 `文件:行号 + 函数名 + 调用者证据`。Phase-2 八批已修项**不重复报告**(对照 `PHASE2_FIX_REPORT.md`、`PHASE2_REMAINING_ISSUES.md`、`audit/01/03/04/05`)。
> 严重度:P0 数据安全 / P1 正确性 / P2 可靠性 / P3 可维护性。

## 0. 受保护契约(本审计不列为删除/拆分对象)

- **CLI 测试钩子**:`internal atomic-write`/`sweep`/`current-show`/`current-activate`/`current-deactivate`/`skill-import`(cli.go:1523-1658 `cmdInternal`)。`current-activate` 是 P2 激活不变量唯一测试原语,usage 已标 TEST HOOK(cli.go:267),与产品命令 rc 语义差异(幂等 0 vs 报 1)双向交叉注释,禁止"统一"。
- **CLI 39 入口 rc 基线**:`internal/cli/rcbaseline_test.go` `TestRcBaseline` 钉死 39 条 rc,是兼容契约(实测 39 条,见 rcbaseline_test.go:24-64)。
- **MCP 工具数量/顺序**:22 工具(15 读 + 7 写),`toolslist_test.go:70` 断言 `len==22`;顺序 = `toolsCore`(7)+`toolsData`(7)+`toolsOps`(8),`toolList` 拼接顺序冻结(tools.go:202-205)。
- **6 项遗留决策**(NEXT_TASK_PROMPT.md:10-17):mcp -32602 零审计、kbvec dims、gc 默认真删、根解析先于子命令、export flat 名、AGENTS.md — 记录不修,本审计不重提。

---

## 1. internal/cli(2741 行,4 文件)

**核心职责**:命令行参数解析 + 命令分发 + 输出呈现(39 命令)。是最外层"薄壳",但已长成 5 包中最大、命令数最多的一层。

**公开 API**:仅 `Run(args []string) int`(cli.go:285)。其余全 unexported。`main.go` 是唯一外部调用者(grep `cli.Run(` → main.go:11)。

**主要状态**:进程内无状态;所有状态落盘(由下游包读写)。

**副作用**:写文件经 `domain.CheckWritePath` 策略门(write/backup restore,cli.go:547/577/657);两条**绕过策略门**的导出路径:`cas get --out`(p5.go:252-255,`joinTarget` 解析,0444,无 CheckWritePath)、`sync template --out`(p5.go:629-641,仅 `.stignore` 黑名单守卫)。`internal atomic-write`/`sweep`(cli.go:1529-1570)写/清任意路径(测试钩子,受保护)。

**文件系统边界**:策略门内 = shared/hub 各 kind;策略门外 = `--out` 用户指定路径(导出语义)。

**外部进程**:无(grep `os/exec` 不含 internal/cli)。

**并发锁**:无。

**错误传播**:`cmdXxx` 返回 int;错误 → `fmt.Fprintf(os.Stderr)` + rc。JSON 编码双轨:`encodeJSON`(cli.go:134,**40 调用点**,吞 marshal 错误,audit 04 C10 已接受)vs `encodeJSONE`(cli.go:142,2 调用点:cmdAudit:1419/cmdExport:1499,传播 + rc=1)。

**测试难度**:**最难**。`Run()` 返回 int,绝大多数 `cmdXxx` 直接打印 `os.Stdout/os.Stderr`(无注入 writer);`usage()` 写 os.Stderr。仅 2 个测试文件(rcbaseline 39 入口 + flagedge 解析边界)。`cmdCAS/cmdSkills/cmdSession/cmdBundle/cmdConflict/cmdMemory/cmdKnowledge/cmdSearch` 无直接单测,仅经 rc 表覆盖。需 `hubinit` fixture 根。

**重复实现(本包最大复杂度源)**:
- **4 套解析策略**:`flagscan`(cli.go:51,5 调用点:cli.go:784/928/1381/1469 + p6.go:24)、`splitFlags`(cli.go:401,2 调用点:471/489,喂 `flag.Parse`)、`extractRoot`(cli.go:160,1 调用点:286)、`extractFlags`(p6.go:18,委托 flagscan,**9 调用点**:p6.go 8 命令 + cli.go:724)。批 8 已把 7 循环收编到 flagscan/extractFlags,但 splitFlags(喂 stdlib flag.Parse)+ extractRoot(专责 `--root`)仍独立。
- **dangling-flag 处理 4 处内联**:cli.go:789/933/1386/1475(`%s requires a value`),p6 已收进 extractFlags(p6.go:34),4 个非 p6 命令仍手写循环。
- **pos/unknownDash 检查 2 处逐字重复**:cmdAudit(cli.go:1400-1407)与 cmdExport(cli.go:1481-1488)同模式。
- **2 个 domain 校验器**:`validateDomain`(cli.go:100,2 调用点:808/955,拒绝 `""`)vs cmdReindex 内联 switch(cli.go:865-867,**接受 `""`=all**)。语义分叉(见 P3-A3)。
- **sha8 局部闭包未并入 trunc**:cli.go:1204 `sha8 := func(s string){if len(s)>8…}` 在 cmdSkills 内;cli.go:148 注释声称 audit 04 C11 已"合并 short()/sha8()",实际 sha8 仍是独立闭包,且 `sha8("")==""` 而 `trunc("",8)=="-"`(cli.go:150-158),行为分叉(见 P3-A2)。

**复杂度热点(函数行跨)**:

| 函数 | 位置 | 行 | 热点性质 + 调用者证据 |
|---|---|---|---|
| cmdCAS | p5.go:190-360 | 170 | 5 子命令(put/get/verify/status/gc)各内联 flag.NewFlagSet + 输出;仅 Run 分发(cli.go:337) |
| cmdSkills | cli.go:1127-1293 | 166 | list/adopt/import + 审计行扫描(1240-1291)+ sha8 闭包(1204);Run:341 |
| cmdInternal | cli.go:1523-1658 | 135 | 5 测试钩子分发 + 激活事务直调;Run:355 |
| cmdSession | p5.go:56-188 | 132 | append/seal/list/inbox/import 5 子命令;Run:333 |
| cmdBundle | p5.go:362-480 | 118 | create/verify/import/list,`--component` 重复 flag 特判(462-466);Run:345 |
| usage | cli.go:178-282 | 104 | 39 命令帮助文本硬编码;Run:310/347 + rejectUnknownFlags(p6.go:41) |
| cmdKnowledge | cli.go:749-851 | 102 | index/search/embed(NI)+ 域解析 + 重建;Run:325 |
| cmdConflict | p5.go:482-582 | 100 | record/scan/find/backup;Run:349 |
| cmdSearch | cli.go:924-1019 | 95 | 跨域 FTS + 分桶 + 人读/JSON 双输出;Run:327 |

---

## 2. internal/mcp(1463 行,5 文件)

**核心职责**:JSON-RPC 2.0 stdio 服务器 + 22 工具面 + shared 域策略 + 审计流。

**公开 API**:`ServeStdio(r, auditPath) int`(mcp.go:157,CLI 入口 cli/mcp.go:40)、`(s *Server) Serve(in, out) int`(mcp.go:121,测试缝)、`New(r, auditPath) *Server`(mcp.go:103)、`SummarizeAudit(path, tool, limit)`(audit.go:119,CLI audit 入口 cli.go:1416)、`SharedTarget`(policy.go:64)、`SharedKindList`(policy.go:136,tools.go:458 取 enum)。

**主要状态**:`Server{Roots, tools, w, logw, protocol, clientInfo}`(mcp.go:90),进程内;`tools` 在 `New` 冻结。

**副作用**:写仅 shared 域(SharedTarget 门);`hub/var/tmp/mcp` 临时(stageTemp,tools.go:650);写 `shared/artifacts/{sessions,sync-base}`(session/conflict 包)、`shared/data` CAS(cas 包)、`hub/var/backup` 备份、`hub/var/log/mcp-audit.jsonl` 审计(仅 tools/call,audit.go:49)。**不写 hub/**(除 var 运行态)。

**文件系统边界**:shared 域单一边界(policy.go:64-121:kind 白名单 + 前缀 + 段级 `..`/绝对/反斜杠/Windows 盘符 + 受保护基名);sharedWrite 经 `domain.CheckWritePath`(tools.go:305)+ `SharedTarget`(policy.go:109);session/conflict 写由各自包内守卫(session.lock / conflict 路径校验),非 tools.go 层。

**外部进程**:无直接 exec;经 `capture`(tools.go:195)捕获 doctor/integration 包输出(这些包内部 exec git)。

**并发锁**:`ServeStdio` 单 goroutine 读 + `chan(inbound, 64)` 缓冲(mcp.go:166);`dispatch` 串行,`Server` 字段 `New` 后只读 → 无共享可变态竞态;审计 `O_APPEND`(audit.go:74,小写内核原子);session 写经 `session.lock` LOCK_EX(session 包)。批 8 已测 8 并发派发零丢行。

**错误传播**:三层 JSON-RPC 错误码 — parse→-32700(常量 mcp.go:57,用于 257)、method→-32601(mcp.go:59,用于 302)、schema→-32602(mcp.go:60,onToolsCall:358);工具执行失败 → `isError` Result(协议 result,非 JSON-RPC error,tools.go:190)。审计写失败追加 WARNING(批 7)。

**测试难度**:**最易**。`New(w,logw)`/`Serve(w)` 注入 writer;9 测试文件;harness 隔离根;并发派发已测。

**重复实现**:`mustJSON`(tools.go:639)与 `okJSON`(tools.go:174)是 2 个 JSON 编码器(mustJSON 供 doctor 二次解析/cas 内容拼接,marshal 失败回 `{}`);5 个 Result 构造器(okJSON/okText/reject/failResult/capture,设计内,低重复)。

**复杂度热点**:

| 函数 | 位置 | 行 | 热点性质 + 调用者证据 |
|---|---|---|---|
| toolsOps | tools.go:457-630 | 173 | 8 写工具字面量(低圈复杂度,长列表);toolList:204 |
| toolsCore | tools.go:210-343 | 133 | 7 读工具字面量;toolList:204 |
| SharedTarget | policy.go:64-121 | 57 | 安全策略核心(段级遍历 + 多拒绝面);sharedwrite.go:27 + reject_test:183 |
| validateArgs | tools.go:87-136 | 49 | schema required+enum 校验(与工具内层校验构成 2 层);onToolsCall:380 |
| ServeStdio | mcp.go:157-207 | 50 | 读循环 + shutdown 竞态(F11 Low 未修,见开放项) |

---

## 3. internal/update(1876 行,transaction.go + update.go)

**核心职责**:集成更新事务(check/plan/stage/apply/rollback/self-update),15 步 apply 管线 + staging 事务。

**公开 API**:`Check/Plan/Stage/Apply/Status/Rollback/SelfUpdate`(被 p6.go:103/139/182/221/257/323/351 调用)、`ReadHistory`(p6.go:295 + mcp/tools.go:385)、`AppendHistory`、`HasApproval`、`CompareSemver/BumpType/NormalizeVersion/TransactionSteps/GenerationID/Write·ReadGenerationLock/ListGenerations` + 路径助手(StateRoot 等)+ 类型(Report/Impact/PlanDoc/…)。

**主要状态**:进程内无;盘上态 = `current` symlink、`state.json`、`history.jsonl`、`lock`、`staging/`、`releases/`、`approvals/`。

**副作用**:写 `hub/var/integrations/{staging,releases,state,approvals,current,overlay,lock}` + `hub/var/backup` 备份;clone 进 `staging/<gen>/src`;`current` 切换经 `gen.AtomicSwitch`(transaction.go:714)。

**文件系统边界**:仅 hub/ 域(integrations + backup);clone 源经 `upcache`(scheme 白名单,批 2 修)。

**外部进程**:git(`rev-parse`/`status --porcelain`/tree-hash,经 upcache + gitcmd)+ `hub doctor`(smoke,runSmokeTest transaction.go:1026,`SmokeFn` 可注入)。

**并发锁**:`uplock` flock 3 处 — Stage(16s,transaction.go:72)、applyExecute(60s,321)、Rollback(30s,764)。

**错误传播**:`stageUnlocked` 返回 (Result, error) + Notes 承载非致命告警;`applyExecute` 每失败点返回 error;恢复失败返回 `RecoveryError`(批 4 消灭"恢复失败报告成功")。

**测试难度**:**中-难**。需 git fixture(upcache)、flock、15 步管线;`SmokeFn`/`InjectTests` 缝解耦;batch1/4/7 覆盖。

**重复实现**:`atomicSwitch`(transaction.go:710)是 `gen.AtomicSwitch` 的**纯委托包装**(5 行,3 内部调用点 386/405/867 + 1 测试 update_test.go:393),包装体无附加逻辑(见 P3-A5)。

**复杂度热点**:

| 函数 | 位置 | 行 | 热点性质 + 调用者证据 |
|---|---|---|---|
| Rollback | transaction.go:762-914 | 152 | 4 步 + 3 恢复路径 + 3 切换分支(current/overlay/lock);p6.go:323 |
| applyExecute | transaction.go:317-443 | 126 | 15 步管线(设计内连贯);Apply:292 |
| stageUnlocked | transaction.go:105-209 | 104 | clone→lock→verify→overlay→tests→smoke→manifest;Stage:77 |
| Plan | update.go:349-418 | 69 | 版本比较 + 影响面 + 检查清单;p6.go:139 |

---

## 4. internal/doctor(737 行,3 文件)

**核心职责**:健康检查(约 29 项)+ `--fix` 修复。

**公开 API**:`Run(r, fix, jsonOut, w io.Writer) int`(doctor.go:60)。调用者:cli.go:395(cmdDoctor)、status.go:109、mcp/tools.go:354(capture)。

**主要状态**:`Report{Checks, Summary}` 在 Run 内构建;无持久态。

**副作用**:`--fix` 写三处 — chmod shared 强制 0700(doctor.go:78)、`~/.local/bin/hub` symlink(**HUB_ROOT 外**,190)、`gc.SweepTmp`(211)。

**文件系统边界**:读 3 域 + hub/etc + `~/.local/bin` + XDG config;`--fix` 写 shared(权限)+ 用户 HOME(symlink)+ hub/var/tmp(sweep,经 gc.SweepTmp 白名单边界,批 5 收口越界)。

**外部进程**:git 3 处 — `ls-files`(225 根仓 / 242 项目仓)、`check-ignore -q .hub`(245)。

**并发锁**:**无**。`--fix` 的 chmod/symlink/sweep 不持 uplock(见 P2-A2)。

**错误传播**:Run 返回 int;检查置 Status(pass/warn/fail);`--fix` 失败置 fixErrors→warn。无 error 返回(仅 int)。

**测试难度**:**中**。`Run(…, io.Writer)` 注入 writer;batch5/6/7 覆盖 --fix 路径(TestFixSweepStaysInWhitelist 等)。

**重复实现**:`existsDir`/`existsAny`(doctor.go:33-34)是 `root.ExistsDir/ExistsAny` 的薄委托(批 8 B7 去重,设计内)。

**复杂度热点**:

| 函数 | 位置 | 行 | 热点性质 + 调用者证据 |
|---|---|---|---|
| **Run** | doctor.go:60-379 | **319** | 全仓头号复杂度:约 29 检查内联一个函数;3 调用者(cli:395/status:109/mcp:354)。批 5 把 D3"拆分无收益"定性为设计内;phase-3 重新评估见 P2-A1 |
| p6Checks | doctor_p6.go:18-126 | 108 | P6 检查簇(只读 probe,批 7 改 syscall.Access 零落盘) |
| readinessCheck | doctor.go:386-474 | 88 | 激活态检查(gen.ForSys:387) |
| p5Checks | doctor_p5.go:21-107 | 86 | P5 检查簇(machine/session) |

**发现 P2-A1(复杂度,carryover 性质)**:`doctor.Run` 319 行是全仓最大函数。批 5 决策"不拆"(FIX_REPORT 批 5:检查项序列,拆分无收益)。phase-3 视角:319 行 + 3 调用者 + 29 检查的**认知负载**与**测试粒度**(单项检查无法独立测,只能整 Run)是真实成本。建议(非强制):仅当引入"检查注册表"(每检查一函数 + 切片)能同时降低 Run 行跨并打开单测粒度时再做;rc=1(27 PASS+2 WARN)基线为不变量,迁移须逐条对齐,禁止改检查项名/条数。

**发现 P2-A2(并发边界,新)**:`--fix` 修改(78 chmod / 190 symlink / 211 sweep)全程**无锁**,而 `update apply` 持 uplock 60s。实测二者写路径不重叠(update 写 integrations,doctor --fix 写 shared 权限/HOME/tmp),故非 P1;记录为"doctor --fix 与 update 事务无互斥"的边界事实,若未来 doctor 扩面写 integrations/state 需引入锁。

**发现 P2-A3(死代码,carryover audit 03 D6,未修)**:doctor.go:118 `if !existsDir(…/project.toml) && !existsDir(…/<name>)` — 因 `e.IsDir()` 在 114 行已为真,`existsDir(projects/<name>)` 必真 → `!true` 短路 → 整个条件恒假 → 119 行 `continue` 永不触发。原意"跳过非项目目录"失效:projects/ 下任何杂散目录(非 .DS_Store/node_modules)都进 121 行检查,缺 `.git` 即发 WARN。Phase-2 批 5 修 D1/D2/D4/D5/D7/D8,**未含 D6**(对照 PHASE2_REMAINING_ISSUES.md 全清单无 D6)。修法:第二个谓词应判 `repo` 子目录(117 行)存在性,或删守卫(行为不变,纯消死代码)。

---

## 5. internal/gc(556 行,gc.go)

**核心职责**:磁盘占用报告(report-only)+ tmp 清扫(唯一删除路径)。

**公开 API**:`Collect(r, sweep)`(gc.go:415,cli.go:1451)、`Write(w, rep, jsonOut)`(gc.go:474,cli.go:1456)、`SweepTmp(r, doSweep)`(gc.go:169,**doctor.go:211 复用**,批 5 单一实现)、`TreeSHA(rootDir, excludes…)`(gc.go:512,**生产零调用者**,grep 仅 gc_test.go 15 处 — 见 P3-A6)。

**主要状态**:`Report` 在 Collect 内构建;无持久态。

**副作用**:`sweep` 删 `hub/var/tmp` 孤儿(1h mtime 门槛,atomicio.SweepMinAge,批 7)。其余全只读统计。

**文件系统边界**:读 hub/var/tmp + shared/data + staging + releases + backup;**只删 hub/var/tmp**(tmpDir = r.Sys/TmpRel,gc.go:417 硬边界)。

**外部进程**:无。

**并发锁**:无;清扫靠 SweepMinAge(1h)避开在写临时文件。

**错误传播**:Collect fail-fast(sweep 失败返回 error,425);子收集器 append Notes;Write 收 io.Writer。

**测试难度**:**易-中**。Collect/Write 纯;TreeSHA 确定性;batch6/7 覆盖 sweep 口径(isLock/isOrphan 计数=删除集)。

**重复实现**:无显著重复(isOrphan/isLock 单实现,计数与删除共用,批 6 统一口径)。

**复杂度热点**:

| 函数 | 位置 | 行 | 热点性质 + 调用者证据 |
|---|---|---|---|
| sweepTmp | gc.go:180-257 | 77 | 计数+删除双遍(口径须逐字一致,批 6 锁死);Collect:425 / SweepTmp:174 |
| TreeSHA | gc.go:512-555 | 43 | 内容哈希树;生产 0 调用者(仅测试) |
| collectStaging | gc.go:316-356 | 40 | staging 代龄 + current 比对(gen.ForSys:317);Collect:434 |

**发现 P3-A6(死 API,新)**:`gc.TreeSHA`(gc.go:512)grep 全树仅 gc_test.go 引用(15 处),**生产零调用者**。批 8 删除候选执行(REMAINING_ISSUES C17)删了 update.WriteJSON/gen.NewStagingID/pathsec.SafeJoin,但 TreeSHA 因有自测而保留。建议:确认无 phase-3 计划用途后,连同其自测一并评估删除(测试自测=循环论证);若无删除授权,标注"测试专用 API"。

---

## 6. 跨包矩阵

**重复实现(跨包)**:
- JSON 输出三轨:CLI `encodeJSON`(40 调用点,吞错)/ `encodeJSONE`(2 调用点,传播)+ 包 writer(status.Write/gc.Write/machine.Write/synclayer.WriteJSON)。MCP `okJSON`/`mustJSON` 独立。
- doctor `--fix` sweep 与 gc sweep 已**单一实现**(gc.SweepTmp,批 5),是全组去重正面样板。
- 解析层 flagscan/extractFlags 已收编(批 8),splitFlags/extractRoot 仍独立(CLI 节)。

**测试难度排序(难→易)**:cli(打印写死 + 仅 rc 表)> update(git fixture + flock)> doctor(可注入 writer)> gc(纯函数)> mcp(全注入 + 9 测试文件)。

**并发锁分布**:仅 update(uplock flock ×3)+ mcp(chan + O_APPEND + session.lock)。cli/doctor/gc 无锁;doctor --fix 无锁(P2-A2)。

**外部进程**:update(git + hub smoke)> doctor(git ×3)> cli/mcp/gc(零直接 exec)。

---

## 7. 新发现分级(本审计新增,非 Phase-2 已修)

> **结论:未发现新 P0;未发现新 P1**(Phase-2 八批已关闭 A 组全部 P0/P1,见 PHASE2_REMAINING_ISSUES.md)。以下为 P2/P3 架构/复杂度/死代码项。

| 编号 | 级别 | 位置 + 函数 | 发现 | 复现/取证 |
|---|---|---|---|---|
| P2-A1 | P2 | doctor.go:60-379 `Run` | 全仓最大函数 319 行,29 检查内联,单测粒度为零 | 函数行跨分析;3 调用者 cli:395/status:109/mcp:354 |
| P2-A2 | P2 | doctor.go:78/190/211 `Run --fix` | --fix 修改无锁,与 update apply(uplock 60s)无互斥;实测写路径不重叠故非 P1 | grep uplock 不含 doctor;doctor --fix 写 shared 权限/HOME/tmp |
| P2-A3 | P2 | doctor.go:118 `Run` | 死代码守卫(audit 03 D6 未修):`&&` 恒假,continue 永不触发,杂散目录误 WARN | `e.IsDir()`@114 真 → existsDir(<name>) 真 → !真短路;root.ExistsDir=root.Stat&&IsDir |
| P3-A1 | P3 | cli.go:51/401/160 + p6.go:18 | 4 套解析策略并存(flagscan/splitFlags/extractRoot/extractFlags)+ 4 处内联 dangling + 2 处逐字 pos 检查 | grep 调用点:flagscan 5、splitFlags 2、extractRoot 1、extractFlags 9;dangling 789/933/1386/1475 |
| P3-A2 | P3 | cli.go:1204 `cmdSkills` sha8 闭包 | 注释(cli.go:148)称已并入 trunc,实为独立闭包且 `sha8("")==""`≠`trunc("",8)=="-"` | grep sha8 仅 1204/1232;trunc 仅 short(p5:672)调用 |
| P3-A3 | P3 | cli.go:865-867 `cmdReindex` | 第二 domain 校验器,接受 `""`=all(枚举 knowledge\|docs\|all);validateDomain(cli.go:100)拒绝 `""` → 语义分叉 | grep validateDomain 调用点仅 808/955,不含 reindex;两处枚举均 knowledge\|docs\|all |
| P3-A4 | P3 | mcp tools.go:226 / 389 / 403 | limit 语义三样:knowledge_search 透传 `argInt(默认20)` 无上限给 kbindex.Search;update_history 自截前 20;session_list 无 limit 参数 | tools.go:226 `argInt(a,"limit",20)` 直传、389-390 自截、403 无 limit |
| P3-A5 | P3 | update transaction.go:710 `atomicSwitch` | 纯委托包装(5 行,无附加逻辑),3 内部调用 + 1 测试 | 调用点 386/405/867 + update_test:393;体内仅 gen.AtomicSwitch |
| P3-A6 | P3 | gc.go:512 `TreeSHA` | 生产零调用者死 API(仅自测),自测=循环论证 | grep TreeSHA 全树仅 gc_test.go |

## 8. 已知开放项(carryover,非重复报告)

- **doctor.go:118 D6 死代码守卫**:见 P2-A3(Phase-2 未列入修复清单,确属开放)。
- **mcp ServeStdio shutdown 竞态**(audit 05 F11,Low):关闭时最多丢 1 行(mcp.go:161-178);Phase-2 未修,影响面=进程退出瞬间,保留。
- 6 项遗留决策(NEXT_TASK_PROMPT.md:10-17):按设计记录不修,本审计不重提。

## 9. 一句话结论

A 组五包经 Phase-2 八批后,**P0/P1 已清零**;复杂度集中在三处:CLI 的"解析多策略 + 39 命令平铺分发"(P3-A1)、doctor 的 `Run` 319 行(P2-A1)、update 的 `Rollback/applyExecute` 长事务(设计内)。唯一可操作的正确性 carryover 是 doctor.go:118 死代码守卫(P2-A3)。其余为 P3 级冗余/死 API,删除前须过受保护契约(rc 39 基线、22 工具顺序、6 遗留决策)。
