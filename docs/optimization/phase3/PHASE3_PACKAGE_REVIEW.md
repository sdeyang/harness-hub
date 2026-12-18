# PHASE3_PACKAGE_REVIEW — 逐包复杂度与职责审查(2026-12-18,PHASE 3A 任务 3)

汇编自 A 组(cli/mcp/update/doctor/gc)与 B 组(session/export/skillpipe/project/integration/cas/conflict/bundle)两份深扫片段;其余包(root/gen/atomicio/hashx/gitcmd/kbindex/kbvec/domain/pathsec/config/tomlmini/manifest/upcache/uplock/hubinit/status/machine/memseal/synclayer/canary/version/cli 外围)的 11 维摘要见本文件末尾 C 组补录。
**父代理复核声明**:片段中全部 P1 与关键 P2 的 file:line 已由父代理独立 grep/探针复验(见 PHASE3_AUDIT_SUMMARY.md §复核);B 组 P1-1/P1-2/P1-3/P1-4 全部在 scratch 真实复现,其中 P1-4 实测比片段描述更糟(单机场景 verdict=CLEAN)。A 组 P2-A3 死代码守卫、P3-A6 TreeSHA 零调用者、P3-A2 sha8 语义差均已逐行核实。

---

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


---

# PHASE 3A 审计片段 — B 组(session / export / skillpipe / project / integration / cas / conflict / bundle)

- 只读审计。仓库源码零改动;全部实验在 `hub/src` 的完整副本 `/home/user/.hermes/cache/scratch/hub-p3b/probe/src` 内进行(探针测试文件 `internal/<pkg>/probe_b_test.go`,可复跑:`go test ./internal/<pkg>/ -run TestProbe -v`)。
- 基线:`go build ./...` / `go vet ./...` rc=0(副本内含探针)。行号以当前工作树为准。
- 已完成工作不重复:PHASE2_FIX_REPORT 八批(含 session 冲突副本 D-S1、索引 flock D-S2、manifest sha D-S3、WalkDir 接错 D-S4、export「看起来成功」家族 E-D1/D2/D3/D4、cas 去重复验、conflict MachineID 传播、skillpipe 符号链接/FromPath/回滚/SharedContentGuard、atomicio 收编、gc.SweepTmp 单一删除边界、RECOVERY_FAILED 红线)一律视为已处置,本文只写**新机制**与**已报未修的现状定位**。
- 安全机制合规声明:本文**不**建议削弱 `session.lock` flock、`domain.SharedContentGuard`、`gc.SweepTmp` 单一删除边界、`RECOVERY_FAILED` 红线;三条建议(Seal 加锁、Seal 编号门、cas blob 名门)都是**加锁/加门**,方向一致。

## 0. 严重级汇总

| # | 级别 | 包 | 位置:函数 | 一句话 |
|---|---|---|---|---|
| P1-1 | **P1** | session | `session.go:190-203` Seal | 封存编号 = 已封存文件数+1;编号复用后 `os.Rename` 静默覆盖既有 0444 封存分片(内容销毁),随后 manifest 侧车(EACCES)写失败 → Seal 不可重跑,该分片带着**上一代的 manifest** 存在 → 对端永久拒收 |
| P1-2 | **P1** | session | `session.go:139-142`(Append flock)/ `176-203`(Seal 无锁) | Seal 不参与 open 分片的 flock;在途 Append 的 fd 跟随 inode,事件写进**已封存**分片 → manifest sha 与文件不符 → 该机器全部事件对对端永久不可达 |
| P1-3 | **P1** | cas → gc | `cas.go:375` GC + `gc/gc.go:274` collectCAS + `cas.go:83-85` BlobPath | GC 把 cas 目录下任何非 sha 文件名当"未引用 blob",collectCAS 把它喂进 `BlobPath` 的 `sha[:2]` → **`hub gc` panic(slice bounds [:2] with length 1)**;shared/ 是 Syncthing 同步行,对端可投递 |
| P1-4 | **P1** | conflict | `conflict.go:236-251` Scan | 本机**删除**文档在三方判定中完全不可见(本地哈希为空即整侧丢弃)→ 最破坏性的变更既不算 CHANGED 也不算 CONFLICT |
| P2-1 | P2 | session | `session.go:545` Import | 正常导入路径的 manifest 副本仍是 `_ = os.WriteFile`(第五批只修了冲突分支 517-519);分片无 manifest 落盘且报告零痕迹,doctor 只查本机 machine-id 的分片 |
| P2-2 | P2 | session | `session.go:294-297` List | List 吞掉全部 WalkDir 错误 → 不可读子树对 `hub session list` / `hub_session_list` / Inbox 静默消失(err=nil、n=0) |
| P2-3 | P2 | cas | `cas.go:147-151` Put | blob 落盘用固定名 `.tmp-<sha>` + `O_EXCL` 且无锁:同内容并发 Put 23/24 失败(`file exists`);崩溃残留的 `.tmp-<sha>` 让该内容**永久**无法 Put(清扫有 1h 门槛) |
| P2-4 | P2 | cas | `cas.go:99-105` Put | `maxBlobSize` 在 `os.ReadFile` **之后**检查:任意 `--from` 路径先整读进内存再拒绝(实测 1.2 GiB 分配成功,100 GiB 即 OOM) |
| P2-5 | P2 | export | `export.go:213/410/430` gitHead/run/`go test` | 三个外部进程零超时、零 `context`:一个挂住的测试让 `hub export` 永久挂起(全包无 `context` 导入,grep 证据) |
| P2-6 | P2 | integration | `plan.go:148-152` + `115-129` | `stagingDir==""` 时 `compDir==""`,`filepath.Join("","skills")=="skills"` → `skills-count-15` 前置检查**读进程 CWD**(实测 CWD 内 15 个 SKILL.md → 计数 15,可报 ok=true) |
| P2-7 | P2 | conflict | `conflict.go:294-296` Find | 吞掉全部 WalkDir 错误 → 不可读子树报"无 sync-conflict 工件" |
| P2-8 | P2 | project | `project.go:451/475` Archive | 逐文件 `os.ReadFile` + 归档完成后整档 `os.ReadFile` 求 sha:大文件项目内存放大(无流式 hash) |
| P2-9 | P2 | project | `project.go:227-262/344` Adopt | 复制式采纳原样搬运 `.git/`(含 `config` 的 remote URL 与 `hooks/`),不检查、不改写;后续用户在采纳仓提交即执行搬运来的 hook |
| P2-10 | P2 | skillpipe | `skillpipe.go:403-434` vs `741-761`、`439-476` vs `798-823` | 审计 07 C.1/C.2 的孪生块**未提取**(全仓 grep `compareSkillTrees`/`writeSkillFile` 零命中):碰撞门与写循环在 Import/Adopt 各一份,逐行同构 |

无 P0(未发现无条件的数据丢失/越权写入路径;shared 域写口全部由 Roots+ValidateName/parseScope/safeUnder 构造,实测无遍历逃逸)。

---

## 1. internal/session(641 行,测试 9 个函数 / 4 文件)

| 维度 | 结论(证据) |
|---|---|
| 核心职责 | ADR-0002 §6 每机单写者会话分片 + append-only 事件收件箱:本机 open 分片追加、封存(不可变+0444+manifest)、对端分片摄取与按 `event_id` 去重 |
| 公开 API + 调用者 | `Append` ← cli/p5.go:90、mcp/tools.go:528;`Seal` ← cli/p5.go:108;`List` ← cli/p5.go:123、mcp/tools.go:403;`Inbox` ← cli/p5.go:144;`Import` ← cli/p5.go:169;`DuplicateEventIDs` ← doctor/doctor_p5.go:70;`SessionsRoot` ← doctor_p5.go:24;`SealedExt`/`ManifestExt` ← doctor_p5.go:60-61。**零包外调用者**:`HashFile`、`SeenPath`、`ShardIndexPath`(审计 02 C.1 已建议降可见性,未执行) |
| 主要状态 | 交换态:`shared/artifacts/sessions/<harness>/<mid>/{open-<mid>.jsonl, NNNN-<mid>.sealed.jsonl, .sealed.json}`;本机态:`hub/var/state/{session-seen.json, session-shards.json, session.lock}`(不同步) |
| 副作用 | 写 shared 域(Import 拷贝、Seal rename+chmod)、写 hub/var 索引、创建 `.open-*.jsonl.lock` 与 `session.lock` 锁文件;全包唯一删除面 = Import 自己的 atomicio temp(defer 清理) |
| 文件系统边界 | 写 shared **不过** `domain.CheckWritePath`(全包无 `internal/domain` 导入,grep 证实);路径全部由 `SessionsRoot`+源树相对三段构造,`segs` 来自 `filepath.Rel`,实测无 `..`/绝对注入路径可达(目录名不可能是 `.`/`..`) |
| 外部进程 | 无 |
| 并发锁 | 两把:`.open-<mid>.jsonl.lock`(Append,`session.go:134-142`)与 `hub/var/state/session.lock`(`withIndexLock` 369-383,包 Seal/Import 的索引读改写)。无锁环(Append 不取 session.lock,Seal/Import 不取分片锁)——**但正因 Seal 不取分片锁,产生 P1-2** |
| 错误传播 | 索引读改写全传播;Import 的 WalkDir 终止错误传播(第六批);**残留吞点**:`session.go:422` `localMid, _`(D-S10)、`545` manifest 副本(P2-1)、`294-297` List 吞遍历错(P2-2)、`104-107` countLines 读失败返 0(D-S9) |
| 测试难度 | 中。需要两棵根 + `hubinit`(fixture 已有);并发/竞态类缺陷(P1-1/P1-2)用现有 API 即可复现,无需注入 seam;`Seal` 编号复用需要"删除一个已封存分片"的前置动作 |
| 重复实现 | `HashFile`→`hashx.File`(第八批已委托,现为纯别名);`readEvents`/`countLines` 对同一文件两次全量读(List:316+321,Import:474+556)——审计 02 C.2 记录,未修 |
| 复杂度热点 | `Import` **162 行 / 32 分支**(420-581):布局校验 + manifest 校验 + 三态(相同/冲突/新建)+ 索引记账 + 事件去重全在一处闭包内,是 B 组最大函数;`Seal` 91 行(176-266)含编号、rename、chmod、manifest、索引五段 |

**新缺陷**

- **P1-1 Seal 编号复用销毁封存数据**(`session.go:190-203`,调用者 cli/p5.go:108)。探针实测:`Seal#3 err=open .../0002-<mid>.sealed.json: permission denied`;`0002-….sealed.jsonl bytes_before=201 bytes_after=201 same=false`(内容被换);重试 `Seal` → `no open shard`(不可重跑)。机制:`n = 已封存 .jsonl 计数` → `base = n+1` → `os.Rename(open, target)`(rename 覆盖由**目录**写权限决定,0444 挡不住)→ 覆盖旧封存分片;紧接着 `os.WriteFile(..., 0o444)` 对**已存在的 0444 侧车**必然 EACCES → Seal 返错,侧车仍是上一代的 sha → 该分片对任何对端永久 `skip (manifest sha mismatch)`。触发条件现实存在:对端/Syncthing 冲突清理/人工清理任一封存分片。审计 02 D-S8 已命名此风险并给出处置(rename 前 stat 目标),**未实施**;新增事实是"0444 侧车让 Seal 不可重跑 + 陈旧 manifest 永久毒化交换"。修复方向(全部加门,不削弱任何机制):rename 前 `os.Lstat(target)` 存在即换号;侧车写用 `atomicio.Write(..., {Mode:0444})`(唯一 temp + rename,天然覆盖 0444)。
- **P1-2 Append 与 Seal 无共享锁 → 封存分片被追加**(`session.go:139-142` 的 flock 只被 Append 取;`Seal` 176-203 全程不取)。探针实测:`sealed events=3 manifest.events=2`,`manifest.sha=89a46aaa…` vs `file.sha=7e507e8d…`,对端导入 `copied=0 notes=[skip (manifest sha mismatch): …]` → **本机事件对对端永久不可达**。窗口现实:Append 持锁写一条事件期间执行 Seal(fd 已打开,chmod 0444 不影响已打开 fd)。修复:Seal 入口取同一把 `.open-<mid>.jsonl.lock` 的 `LOCK_EX`(锁序 shard→session.lock,与现有注释一致,无新环)。
- **P2-1 / P2-2** 见汇总表;探针证据:`import: copied=1 notes=[]`(manifest 目标预置为目录,写失败无 note)、`List after chmod 000: n=0 err=<nil>` + `Inbox: n=0 err=<nil>`。

**已报未修(定位,不重复展开)**:D-S5 畸形行静默、D-S7 `.tmp-*` 当分片、D-S8(见 P1-1)、D-S9、D-S10、D-S11、D-S12(`resolveSessionsRoot:589` 要求 basename=="sessions")、`seen.json` 损坏 → 每次 Import 硬失败无自愈(未测)、List 双读。
**验证为安全(不报)**:冲突分支(第五批)落 `.conflict-*` 副本 + note 无假陈述;索引 flock 下 8 并发导入全键全事件;manifest sha 门拒绝撒谎 manifest;`atomicio.Write` 拒写符号链接目标(atomicio.go:53-55)。

---

## 2. internal/export(743 行,测试 8 个函数 / 2 文件)

| 维度 | 结论(证据) |
|---|---|
| 核心职责 | F5 交付包构建器:README/MANIFEST/SHA256SUMS/源码 tarball/docs 快照/acceptance-logs/test-results,构建后自校验 |
| 公开 API + 调用者 | `Build`+`Options` ← **唯一**调用者 cli/cli.go:1493;`Result` ← cli.go:1516 `verdictExport`;`TarballName`/`SpotCheck` 零包外调用者(README 生成与测试用) |
| 主要状态 | 无包内状态;输出目录 `hub/dist/deliverables/<date>-<version>`(默认)或 `--out` |
| 副作用 | 建目录、写工件、`os.Create` tarball(**从不删除**:写入既有目录)、**执行 go test / go vet / gofmt** |
| 文件系统边界 | `resolveOut`(195-210):`--out` 必须绝对、不得在 shared 内、不得为 hub 根——**纯词法**(`filepath.Rel`+`..` 前缀,无 `EvalSymlinks`),审计 02 E-D6 记录,未修;硬排除清单在 `Result.Excludes`(97-104)与 `buildTarball` 的显式条目列表中实现 |
| 外部进程 | `git rev-parse HEAD`(213)、`go test ./... -json`(430)、`go vet ./...`/`gofmt -l .`(410 闭包),cwd=`hub/src`,**全部无超时、无 context**(P2-5) |
| 并发锁 | 无(单进程 CLI;并发跑两次 export 会互相覆盖同名 tarball,设计接受) |
| 错误传播 | 第六批后:工件写全传播、必需工件存在且非空断言(148-164)、`ranOK`/`TestsUnavailable` 显式化;残留:`gitHead` 吞 exec 错 → "UNKNOWN"(E-D8,注释接受);`run()` 闭包里 gofmt/vet 失败只落 `EXIT n` 文本,**不影响** `TestsUnavailable`(仅 go test 参与判定) |
| 测试难度 | 高。真实测试执行路径需要完整 Go 工具链 + 整个模块跑一遍(慢);batch6 用 PATH 置空/工件占位目录做负路径。确定性靠 `Options.Now` |
| 重复实现 | `copyFile`/`copyTree`(710-742,`excludes` 参数唯一调用点 202 传 nil = 死分支)、`fileSHA`/`hexSHA` 现为 `hashx` 别名;`countTree`(694-708)为求字节和把整树**再全量哈希一遍** → 一次 Build 对全树 4 次全文读(writeManifest/writeSums/verifySums/countTree,审计 02 C.3) |
| 复杂度热点 | `Build` **111 行**(81-191,顺序编排 + 必需工件断言)、`buildTarball` 87 行、`writeTestResults` 86 行(含 `-json` 解析器 + 失败注入)、`spotCheck` 70 行(3 点抽检) |

**新缺陷**:P2-5(无超时)。其余为已报未修:E-D5(verifySums 不检清单外文件)、E-D6(符号链接 `--out`)、E-D7(旧构建残留混入,设计"永不删除"的既定代价)、E-D9/E-D10/E-D11。
**验证为安全(不报)**:MANIFEST 自指行已排除(526-530);`hub/src` 缺失显式报错(284-288);flat 工件名净化(425-426)使 vet/gofmt 工件可落盘;`gotest.json` 零字节与写失败可区分(470-473)。

---

## 3. internal/skillpipe(948 行,测试 36 个函数 / 3 文件)

| 维度 | 结论(证据) |
|---|---|
| 核心职责 | 技能 SSOT 门:三级树 `shared/agents/<m>/<h>/<a>/skills` + legacy 扁平根;Import(碰撞门先拒后写)/List/Duplicates(跨 scope 只报告)/Verify(含孤儿)/Adopt(跨 scope 复制+provenance)/AdoptCheck(陈旧检测) |
| 公开 API + 调用者 | `Import` ← cli.go:1112;`List` ← cli.go:1117,1161;`SkillInfo` ← cli.go:1167;`Duplicates` ← cli.go:1146;`AdoptCheck` ← cli.go:1211;`Adopt` ← cli.go:1254;`Verify` ← cli.go:1269。**零包外调用者**:`AgentSkillRoots`、`DefaultScope`、`MachineName`、`SkillDirs`、`LegacyScope`、`AdoptResult`、`AdoptCheckLine`、`DupGroup`、`Scope`(后四者是返回类型,前五个是包内步骤) |
| 主要状态 | 无内存状态;磁盘真源 = 三级树 + 每 scope 的 `.adopt.json`(provenance) |
| 副作用 | 写 shared 域(正文 + `.adopt.json`),每次覆盖写向 `hub/var/backup/<ts>/<relPath>` 落备份(atomicio BackupDir/BackupRel,Import 468-471 / writeAdopt 661-664);失败回滚 `os.RemoveAll(dest)`(`writeAborted` 489,**仅删本次新建目录**——注释 480-484 明确,预存在技能永不删) |
| 文件系统边界 | 全 B 组最严:每个正文文件过 `domain.CheckWritePath(KindSkill)`(451、801)+ `domain.SharedContentGuard`(462、810);`parseScope`(496-510)拒空/`.`/`..`/斜杠段;`Adopt` 对 `name` 逐段同样校验(705-709);`safeUnder`(851-868)对不可信 `.adopt.json` 的 `from_path` 拒绝对路径/空段/`.`/`..` 并做 Join-clean 前缀复核;`AdoptCheck` 再做 `EvalSymlinks` 二次包含(913-922);`filesUnder`(187-210)符号链接一律不列 |
| 外部进程 | 无 |
| 并发锁 | 无包级锁;写经 atomicio 的 per-target `.lock` flock。TOCTOU:碰撞门(406 stat / 741 stat)与写(468 / 816)之间无原子性(审计 07 S-2,Low,已接受) |
| 错误传播 | 全传播(第六批后无 `_ =`);`writeAborted` 把回滚失败并入错误文案(489-491);`readAdopt` 对损坏记录显式报错、绝不静默重置(629-631);`AdoptCheck` 对不可信记录出 `INVALID`+`detail` 且报告继续(896-922) |
| 测试难度 | 低-中。36 个测试覆盖碰撞/跨 scope/孤儿/dry-run 零写/符号链接/守卫/回滚重试,纯文件系统 fixture,无需注入 |
| 重复实现 | **P2-10 孪生块**(审计 07 C.1/C.2/C.3,未提取):碰撞门 `Import:403-434` ≡ `Adopt:742-761`(文件集比对+逐文件内容比对+REJECT 文案逐行同构);写循环 `Import:444-475` ≡ `Adopt:798-823`(relPath 拼接+CheckWritePath+Guard+MkdirAll+atomicio.Write+WROTE 打印);adoptRecord 构造 `Adopt:774-778` ≡ `824-828`。`sha256File`(669-672)是 `hashx.File` 别名 |
| 复杂度热点 | `Adopt` **136 行 / 32 分支**(700-835)——B 组第二复杂,四条路径(SKIP-dry / SKIP-refresh / DRY-RUN-new / WROTE)交织;`Import` 95 行 / 25 分支;`AdoptCheck` 73 行;`Verify` 70 行(含 `orphans` 闭包) |

**新缺陷**:无新增 P1(该包在第二批/第三批已被系统性加固,本轮逐函数复核未发现新破坏路径)。P2-10 为冗余债。
**已报未修**:S-1(正文成功而 `.adopt.json` 写失败 → 无 provenance;代码注释 792-793 已记录权衡)、S-2(TOCTOU)、`SkillDirs`/`skillDirs` 大小写同名异义(审计 07 C 命名问题)。
**验证为安全(不报)**:符号链接源树不追链(`filesUnder:193-195`);`from_path` 五类恶意 + 符号链接逃逸全 INVALID;新技能中途写失败零残留(`writeAborted`);含机器身份正文被 `SharedContentGuard` 拒绝。

---

## 4. internal/project(503 行,测试 5 个函数 / 2 文件)

| 维度 | 结论(证据) |
|---|---|
| 核心职责 | 项目生命周期 New/List/Status/Adopt(复制式导入,原始目录不动)+ Archive(确定性 tar.gz + sha256 sidecar,非破坏) |
| 公开 API + 调用者 | `New` ← cli.go:441、mcp/tools.go:571;`List` ← cli.go:447、mcp/tools.go:254;`Status` ← cli.go:465、mcp/tools.go:277;`Adopt` ← cli.go:482;`Archive` ← cli.go:500。`Info`/`ArchiveResult` 为返回类型 |
| 主要状态 | 磁盘:`projects/<name>/{project.toml, repo/, data/, var/{log,tmp,cache}}`;无内存状态 |
| 副作用 | 建目录树、atomicio 写 `.gitignore`/`AGENTS.md`/`project.toml`、`git init`、复制整树、写归档 + `.sha256` + `.archive.json`;删除面 = 归档失败时 `os.Remove(archive)`(431/462/467/471,删自己刚建的失败归档,符合"出错删档"设计) |
| 文件系统边界 | 路径由 `r.ProjectRoot(name)` + `root.ValidateName` 构造(New/Archive 均有,377);`Adopt` 用 `pathsec.Within(sabs, r.Projects)` 拒绝源已在 projects 根内(327);**无 domain policy 调用**(全包无 `internal/domain` 导入)——写的是 projects 域(本机私有),与审计 06 §2 定性一致 |
| 外部进程 | `git init -b main`(68,**裸 exec**)与 `gitOut`→`gitcmd.Run`(156)。同包两种 git 风格(审计 07 B6 的收编未覆盖 `gitInitRepo`) |
| 并发锁 | 无。`New`/`Adopt` 用 `existsAny(pr)` 先拒后建(81-83/324-326),并发双建可交错(单用户 CLI,接受) |
| 错误传播 | 全传播(无 `_ =`);`failArchive` 闭包(427-433)收编了 4 段重复清理(第八批),但**忽略 `os.Remove` 返回值** → 清理失败留半档且无提示 |
| 测试难度 | 中。Archive 确定性已由 `TestArchiveDeterministicBytes`(第八批)锁定;`Adopt` 的 `.git` 复制路径与 `ensureRepoHygiene` 追加路径仍无测试(审计 07 F 第 5 条) |
| 重复实现 | `existsDir`/`existsAny` → `root.ExistsDir/ExistsAny`(第八批,现为别名);`copyTree`(227-262,保留 symlink+mode)与 export.copyTree(719-742,一律 0644)语义有意不同(审计 07 B3 判"保留");tar.gz 骨架与 export 同构(审计 07 B3 判"记录不提取");`sha256.Sum256+hex` 内联(479-480,审计 07 B1 的内联站点) |
| 复杂度热点 | `Archive` **127 行 / 22 分支**(376-502):文件枚举 + tar 头构造 + 4 处清理 + 双 sidecar;`Adopt` 57 行;`ensureRepoHygiene` 37 行(三分支 .gitignore 处理) |

**新缺陷**
- **P2-8 全文入内存**:`Archive:451` 逐文件 `os.ReadFile(abs)`(无流式 `io.Copy`),`475` 归档完成后 `os.ReadFile(archive)` 整档求 sha。复现:`hub project archive <name>` 指向含 4 GiB 数据文件的 `projects/<n>/data/` → 单次分配 4 GiB(两遍)。修复方向:`io.Copy` 到 tar + 写档后流式 `hashx.File(archive)`。
- **P2-9 `.git` 原样搬运**:`Adopt:344` → `copyTree(227-262)` 保留符号链接与权限位,`.git/config`(可含带凭证的 remote URL、`core.hooksPath`)与 `.git/hooks/*`(可执行)一并落入 `projects/<n>/repo/.git/`。数据不出本机(projects 不同步),风险是**后续用户提交执行搬运来的 hook**。复现:源目录放 `.git/hooks/pre-commit`(echo PWNED),`hub project adopt <src> x` 后在采纳仓 `git commit` → 执行。修复方向:采纳时对 `.git/hooks` 去执行位或在输出中显式提示。

**已报未修**:P-1(绝对符号链接不检查逃逸,源目录由用户显式给出)、P-3(现已被第八批测试锁定 → 视为已修)。
**验证为安全(不报)**:`Archive` 的 tar 头 size 取 Stat、payload 取随后 ReadFile,文件在两步之间变化 → `tw.Write` 报 ErrWriteTooLarge → `failArchive` 删档返错(不留无效归档);`List` 对 projects 根缺失返回 `nil, nil`(cli 正常显示 0)。

---

## 5. internal/integration(integration.go 91 + plan.go 324 = 417 行,测试 3 个函数 / 2 文件)

| 维度 | 结论(证据) |
|---|---|
| 核心职责 | manifest 读取/校验(`Load`)、缓存 vs pin 一致性(`Verify`)、激活 dry-run 计划渲染(`Plan`,**零执行**,plan.go:1-4 明文) |
| 公开 API + 调用者 | `List` ← cli.go:688、mcp/tools.go:318;`Verify` ← cli.go:694、mcp/tools.go:334;`Plan` ← cli.go:700;`Load` ← **update/update.go:190**;`ManifestPath` ← update/transaction.go:545,554。零包外调用者:`Precheck`/`Step`/`PlanDocument`(JSON 输出类型)、`OverlayDir`(仅 plan.go:157) |
| 主要状态 | 无内存状态;读 `hub/integrations/manifest.lock.toml`、`hub/var/integrations/staging/*/generation.lock.json`、`hub/var/components/*`、`hub/var/integrations/overlay/*` |
| 副作用 | **只读**:`Verify` 调 `upcache.Verify`(读 git),`Plan` 只渲染 JSON。生产码零 `os.Write*`(grep 证实,写操作仅出现在 `_test.go` fixture) |
| 文件系统边界 | `OverlayDir`(59-65)拼 `id`+`commit[:8]`:`manifest.Validate`(manifest.go:171-173)强制 commit 为 40 hex,`Load` 强制校验 → 路径注入不可达(已核,不报)。`basicMemoryPreconditions:189-190` 读 `$HOME/.basic-memory`(只读存在性检查) |
| 外部进程 | `gitcmd.Run(repo,"rev-parse","HEAD")`(plan.go:71,经 `gitHead`),只读 |
| 并发锁 | 无(只读) |
| 错误传播 | `Verify` 返回 int(rc)而 `List` 返回 error(审计 07 I-2 风格不一致,未修);`stagingGeneration`(80-112)对 ReadDir/ReadFile/Unmarshal 错误 `continue` → 退化为"无 staging"前置失败(保守方向,接受);`Plan` 的编码失败显式 `ENCODE_ERROR`+rc=1(320-321) |
| 测试难度 | 高。`Verify` 四态需真实 git origin + `upcache.CloneAt`(第八批 `TestVerifyFourStates` 已建);`Plan` 需 manifest + staging + overlay repo 全套 |
| 重复实现 | `fileExists`(194-197)与 `dirExists`(200,委托 `root.ExistsDir`)——`fileExists` 是 B7 里"改名同物"的第四份,未收编;`gitHead` 已委托 `gitcmd`(第八批) |
| 复杂度热点 | `Plan` 75 行(250-324,分支 12,线性渲染);`superpowersPreconditions` 30 行 / 8 项检查;`stagingGeneration` 33 行(嵌套三层遍历+JSON 解码) |

**新缺陷**
- **P2-6 前置检查读进程 CWD**:`plan.go:144-152` — `compDir` 在 `stagingDir==""` 时保持 `""`,随后**无条件**调用 `countSkills(compDir)`(152)与 `fileExists(filepath.Join(compDir, ".hermes-plugin", …))`(148-149)。`filepath.Join("", "skills") == "skills"` → 相对 CWD。探针实测:CWD 内放 15 个 `skills/*/SKILL.md` → `countSkills("") == 15`,即无 staging generation 时 `skills-count-15` 可报 `ok=true`。复现:在无 staging 的根下,`cd` 进一个含 15 个 SKILL.md 的目录树根跑 `hub integration plan superpowers`。修复:`compDir==""` 时短路(全部前置判 false + detail "no staging generation"),并在 `countSkills`/`fileExists` 入口拒绝相对路径。
- **P2(附带)**:`basicMemoryPreconditions:180-187` 的 `markdown-ssot-in-shared` 用 `strings.Contains(string(raw), "shared/knowledge")` 判定 SSOT 位置——子串匹配,不解析 JSON、不解析路径。复现:`state/config.json` 写 `{"project":"/tmp/backup/shared/knowledge-copy"}` → 判 ok=true。修复:解析 JSON 取 project 字段,过 `pathsec.Within` 判定。

**已报未修**:I-1(`skills-count-15` 的 15 与 `canary.AllSkills` 两处字面量,未引用)、I-2(返回类型风格)。
**验证为安全(不报)**:`Plan` 全程零写(零激活不变量只报告不改);`OverlayDir` 无注入(commit 40 hex 门);`Verify` 的 SKIP/MISSING/OK/FAIL/MODIFIED/MANIFEST_INVALID 六面已由第八批测试锁定。

---

## 6. internal/cas(387 行,测试 8 个函数 / 2 文件)

| 维度 | 结论(证据) |
|---|---|
| 核心职责 | 内容寻址 blob 存储(sha256 命名、读时复验、缺 blob 报 `SYNC_PENDING`、GC 只报告不删除) |
| 公开 API + 调用者 | `Put` ← cli/p5.go:212、mcp/tools.go:552;`Get` ← cli/p5.go:231、mcp/tools.go:473;`Verify` ← cli/p5.go:300、doctor/doctor_p5.go:86;`Status` ← cli/p5.go:323、mcp/tools.go:444;`GC` ← cli/p5.go:344、**gc/gc.go:266**;`BlobPath` ← gc/gc.go:274;`DataRoot` ← gc/gc.go:262、doctor_p5.go:83;`ErrPending` ← cli/p5.go:233、mcp/tools.go:475。零包外调用者:`HashBytes`(包内 6 处)、`Ref`/`Snapshot`/`GCReport`(返回类型) |
| 主要状态 | 磁盘:`shared/data/cas/<2hex>/<sha>`(0444)、`shared/data/refs/<name>.json`;无内存状态 |
| 副作用 | 写 blob(内联 O_EXCL temp→write→fsync→verify→rename→fsync dir,141-189)、写 ref(atomicio,206)、删除**仅**自己的 `.tmp-<sha>`(154/159/163/169/173/177);`os.Chmod(target,0444)`(180) |
| 文件系统边界 | 名字双门:`nameRe`(45)`^[a-z0-9][a-z0-9._-]{0,127}$`(无 `/`、不以 `.` 起头)、`shaRe`(46)64 hex;`BlobPath` 假设 sha 已校验(见 P1-3);无 domain policy 调用(与 session/bundle/conflict 同类交换写口,审计 06 §2 定性) |
| 外部进程 | 无 |
| 并发锁 | **blob 无锁**(atomicio 被刻意绕开:注释 142-146 说明 `.lock` 文件会被 Verify/GC 的 WalkDir 当 blob 计数)。ref 写有 atomicio per-target flock。→ P2-3 |
| 错误传播 | 全传播,无 `_ =`;损坏 blob 显式 REJECT 且不覆盖(130-139,第三批);`Status`/`GC` 对不可读子树**显式报错**(探针:permission denied 直传,不产截断报告) |
| 测试难度 | 低。纯文件系统;blob 落盘不用 atomicio 是**有意的**,任何"统一收编"建议都会破坏 blob 清单(注释已写明,勿再提) |
| 重复实现 | `HashBytes` = `hashx.Hex` 别名(93)、`Verify` 内联 `sha256.New()+io.Copy`(291-298,与 hashx 同构但需流式,可委托 `hashx.File`) |
| 复杂度热点 | `Put` **114 行 / 28 分支**(98-211):读+尺寸门+hash 门+名字门+去重复验+内联落盘六步 fsync+ref 写,单函数承担全部契约;`Status` 40 行(内含被丢弃返回值的 WalkDir)、`Verify`/`GC` 各 37 行 |

**新缺陷**
- **P1-3 `hub gc` 被一个 1 字符文件名打崩**。链路:`cas.GC`(cas.go:371-382)对 cas 目录下每个非目录、非 `.tmp-` 条目取 `filepath.Base(p)` 作 sha,非 sha 名照样进 `Unreferenced`(探针:`cas.GC: blobs=2 unreferenced=[x]`);`gc.collectCAS`(gc.go:271-277)把它喂给 `cas.BlobPath` → `sha[:2]`(cas.go:84)→ **`PANIC in hub gc (gc.Collect): runtime error: slice bounds out of range [:2] with length 1`**。CLI 入口 cli/cli.go:1453(`hub gc`,含 `--json` 与 `--dry-run` 两条路径都过 collectCAS)。可达性:`shared/data/cas/**` 属 Syncthing 同步行(AGENTS.md「shared 随 Syncthing 同步」),对端投递一个 1 字符文件即让两机 `hub gc` 崩溃;本机任何把文件写进 cas 目录的意外同样触发。真实根当前干净(实测 `find shared/data/cas -type f` = 2 个,全 sha 名)→ 潜伏态。复现:`mkdir -p shared/data/cas/ab && touch shared/data/cas/ab/x && hub gc`。修复(加门,不削弱 GC 零删除):`cas.GC` 只把 `shaRe.MatchString(name)` 的条目计入 `Blobs/Referenced/Unreferenced`,其余进 `corrupt`(与 `Verify:282-285` 同口径);`BlobPath` 入口对 `len(sha)<2`/非 sha 显式报错。
- **P2-3 并发/残留 temp 使 Put 非幂等**:探针 `23/24 failed; … .tmp-<sha>: file exists`;预置 `.tmp-<sha>` 后 `Put` 永久失败(清扫门槛 `atomicio.SweepMinAge=1h`,gc/doctor 才扫)。修复方向:temp 名加随机后缀(`os.CreateTemp(dir, ".tmp-"+sha[:8]+"-*")`,与 atomicio 同法,不产生 `.lock` 文件),或 `O_EXCL` 失败时按 EEXIST 走"读已有 blob 复验"路径。
- **P2-4 尺寸门在读之后**:`cas.go:99` `os.ReadFile` → `103` 才比 `maxBlobSize`。探针:1.2 GiB 稀疏文件 → `size=0 err=blob too large (1258291200 bytes)`,分配已发生。修复:`os.Stat` 先判,再流式 hash + 流式落盘。

**已报未修**:C-2(Status 调 Verify 后再走一遍统计、GC 再调 Verify → 一条命令 2-3 次全量哈希)、C-3(全量入内存,现由 P2-4 精化为"门在读后")。
**验证为安全(不报)**:同尺寸异内容损坏 blob 拒绝假命中且不覆盖(137-139);`Get` 读时复验(260-262);缺 blob → `ErrPending`(rc=4),不伪造不修复;不可读子树 → Status/GC 显式报错(探针证实 LOUD)。

---

## 7. internal/conflict(350 行,测试 6 个函数 / 2 文件)

| 维度 | 结论(证据) |
|---|---|
| 核心职责 | 可变文档三方比较(每机独立 record 文件、base 哈希保留、**拒绝 LWW**);`*.sync-conflict-*` 只检测/备份不删除 |
| 公开 API + 调用者 | `Record` ← cli/p5.go:503、mcp/tools.go:620;`Scan` ← cli/p5.go:520、mcp/tools.go:589;`Find` ← cli/p5.go:545、mcp/tools.go:600;`Backup` ← cli/p5.go:568。`BaseDir`/`Clean`/`Changed`/`Conflicted`/`DocRef`/`MachineRecord`/`Finding`/`ScanReport`/`ConflictFile` 零包外调用者(后八个为类型/常量) |
| 主要状态 | 磁盘:`shared/artifacts/sync-base/<mid>.json`(每机一份,含 `Docs[path]→{sha,base_sha,seen_at}`);无内存状态 |
| 副作用 | 写本机 record(atomicio,177);`Backup` 写 `hub/var/backup/sync-conflicts-<ts>/<rel>`(343);**从不删/改名** sync-conflict 文件(Find 注释 288-289) |
| 文件系统边界 | `resolveDoc`(95-111):绝对化+`filepath.Rel`+`..` 前缀拒(词法,无 `EvalSymlinks` → 根内符号链接指向根外可被记为根内文档,只读哈希,Low);`Scan` 的本地路径由 `filepath.Join(r.Root, rel)` 构造(rel 来自 record 文件,record 由本机写);`Backup` 的 `dst` 由 `Find` 的根内相对路径构造 → 无遍历 |
| 外部进程 | 无 |
| 并发锁 | 无共享锁(设计:每机一个文件,避免中心 read-modify-write);record 写经 atomicio per-target flock |
| 错误传播 | `Scan` 的 MachineID 错误已传播(第三批,205-212);`loadRecord` 损坏记录 → Scan 硬失败(199-202);**残留吞点**:`238-240` 本地哈希失败与"文件不存在"混同(P1-4 的一半)、`294-296` Find 吞遍历错(P2-7)、`303-306` hashFile 失败即跳过该冲突工件 |
| 测试难度 | 低-中。三方判定用两个 record 文件即可构造(探针无需注入);多机 base 选择与 `--rebase` 路径仍无测试(审计 07 F 第 3 条) |
| 重复实现 | `hashFile` = `hashx.File` 别名(92);`writeRecord` 已用 atomicio(第三批);`root.UTCStamp()` 已委托(331,第八批) |
| 复杂度热点 | `Scan` **103 行 / 23 分支**(184-286):record 聚合 → base 选取(最早 SeenAt)→ 本地磁盘真值注入 → changed/distinct 集合 → 三态判定,嵌套三层循环,是"三方语义"唯一实现点 |

**新缺陷**
- **P1-4 本机删除文档在判定中完全不可见**:`Scan:236-240` 只在 `hashFile(localAbs)` 成功时填 `localSHA`,且 `249-251` 要求 `localSHA != ""` 才把本机放进 `current`。探针实测(本机删除文档、对端 record 已改):finding `verdict=CHANGED machines=[peer-mid] localSHA=""` → 本机一侧整体缺席,删除既不计入 `changed` 也不触发 `CONFLICT`。后果:一台机器删掉共享文档(最破坏性的变更),三方报告把它当成"对端单侧更新,让它到达即可"(Action 文案 `single-sided change: let it arrive`),用户据此 rebase → 删除被静默接受。修复方向:本地哈希失败三分(`os.IsNotExist` → 显式 `"ABSENT"` 值参与判定;不可读 → 报告降级并标注;成功 → 现状),`ABSENT` 与对端值不同即计入 distinct → 正常进 CONFLICT。**这是加判定,不是加自动合并**,与"拒绝 LWW"铁律一致。
- **P2-7 Find 吞遍历错误**:探针 `Find with unreadable subtree: n=0 err=<nil>` → 报"无冲突工件"。

**已报未修**:F-2(Backup 整文件入内存,339)。
**验证为安全(不报)**:MachineID 不可读 → Scan 显式失败(不产误判报告,第三批);损坏 record 文件 → 硬失败;`Backup` 保留原件、目录布局按相对路径镜像;base 选取用 RFC3339Nano 字符串序(Nanosecond 去零不破坏字典序,已核)。

---

## 8. internal/bundle(307 行,测试 5 个函数 / 2 文件)

| 维度 | 结论(证据) |
|---|---|
| 核心职责 | Git bundle 交换:创建(不可变 bundle + sidecar)、导入前"结构 + sha + 前置"三重校验、`PENDING→IMPORTED` 状态机、merge 仅 `--ff` |
| 公开 API + 调用者 | `Create` ← cli/p5.go:382;`Verify` ← cli/p5.go:406;`Import` ← cli/p5.go:433;`ReadManifest` ← cli/p5.go:467;`Dir` ← cli/p5.go:451。零包外调用者:`Heads`(仅 Verify:218)、`ResolveRepo`(包内)、`Manifest`/`ImportRecord`(返回类型)、`StatePending`/`StateImported` |
| 主要状态 | 磁盘:`shared/artifacts/git-bundles/<repo>-<head10>-<utc>.bundle`(0444)+ 同名 `.json` sidecar;无内存状态 |
| 副作用 | `git bundle create`(118)、`os.Chmod(bpath,0444)`(124)、atomicio 写 sidecar(156)、`git fetch`(272)、`git merge --ff`(277);**全包零 `os.Remove`**(grep 证实) |
| 文件系统边界 | `ResolveRepo`(80-94)要求 `.git` 目录存在;越界仓库退化为 `filepath.Base(p)` 命名(90-92,审计 07 B7 判"策略异,保留");`bundlePath`(176-185)接受任意绝对路径 → `git bundle list-heads <path>` 读任意文件(本地 CLI,结构校验失败即拒,Low);Manifest 只带相对 repo 名(38-39 注释,shared 域规则) |
| 外部进程 | 6 处 git:`symbolic-ref`/`rev-parse`/`bundle create`/`bundle list-heads`/`bundle verify`/`fetch`/`merge`/`rev-parse`,全部经 `gitcmd.Run`(第八批收编),**argv 传递、无 shell 插值**;merge 注入固定身份 `-c user.name=hub-bundle-import -c user.email=hub@localhost`(277) |
| 并发锁 | 无。同秒同 head 的两次 `Create` 同名:探针实测**第二次成功**(git 自覆),无缺陷;sidecar 写有 atomicio flock |
| 错误传播 | 全传播;`headAfter, _ := git(...)`(283)吞错 → 记空串(Low);`p, _ := bundlePath(...)`(222/256)二次调用忽略 err(审计 07 B-2,首次已校验,接受);`Import` 的 fetch 失败文案显式带 "(nothing merged)"(273),merge 失败带 "resolve manually"(279) |
| 测试难度 | 中-高。需真实 git 仓库 + 两次 commit + upcache 无关;`TestBundleExchangeConvergesHeads` 已固定 git 时间戳(第一批)消除跨秒 flake |
| 重复实现 | `fileSHA`(68-71)= `hashx.File` 别名;`git`(74-76)= `gitcmd.Run` 别名;`keys`(299-306)是 5 行 map 排序 helper(仅此一处用) |
| 复杂度热点 | `Import` 51 行 / 11 分支(247-297,校验→fetch→可选 merge→记账→sidecar 状态迁移);`Create` 45 行;`Heads` 26 行(head 行格式严格校验,205-211) |

**新缺陷**:无新增 P1/P2。两条候选经探针**被证伪**,记录为已验证安全:
1. "Import 的 sidecar 写失败发生在 merge 之后 → 仓库已动而 rc=1"——实测 `Import err=read …/….bundle.json: is a directory` **在 fetch 之前**(`ReadManifest` 于 257 行先读),`head before==after`,文档承诺 "A failed verification means NO change" 成立。
2. "同秒两次 Create 因 0444 相撞"——实测第二次 `err=<nil>`。
**已报未修**:B-1(Verify 在 manifest 缺失时跳过 sha 校验,git 结构检查仍跑;Import 强制要求 manifest,导入路径无缺口)、B-2(二次 `bundlePath` 忽略 err)。
**验证为安全(不报)**:peer 可控的 `m.Branch` 经 `refName+":"+localRef` 拼接,目标 ref 恒在 `refs/hub-bundle/` 下(271),无法写任意 ref;`--ff` 单向合并;bundle 结构非法/无 ref/头行格式异常全部显式 REJECT(205-212);`Import` 前必过 `Verify`(248)。

---

## 9. 跨包横切(B 组内)

1. **交换写口一律不过 domain policy**:session/cas/conflict/bundle 四包均无 `internal/domain` 导入(grep 证实),写 `shared/**` 由 `Roots`+名字正则/布局校验把门;skillpipe 是唯一走 `CheckWritePath`+`SharedContentGuard` 的写口。这是既有分工(审计 06 §2 定性),**不建议统一**——session/cas/conflict/bundle 写的是对端投递的交换数据,内容守卫(防本机身份外泄)语义不适用。
2. **WalkDir 吞错是 B 组的系统性模式**:session.List(294-297)、conflict.Find(294-296)两处"成功即干净";cas.Status/GC 的字节统计 WalkDir 也丢弃返回值(315/371),但探针证明其前置 Verify 会先 LOUD 失败,故无截断报告(记录为已安全)。建议统一口径:遍历错误 → 报告显式"扫描不完整"(与第六批 doctor `dirProbe` 三分、第七批 gc sweep 传播同向)。
3. **别名函数堆积(第八批委托的副产物)**:`session.HashFile`、`export.hexSHA/fileSHA`、`cas.HashBytes`、`conflict.hashFile`、`bundle.fileSHA`、`skillpipe.sha256File`、`project.existsDir/existsAny`、`integration.dirExists/gitHead`、`bundle.git` 共 11 个单行别名,其中 3 个(session.HashFile/SeenPath/ShardIndexPath)包外零调用者。收敛方向:删别名直调 `hashx`/`root`,并把零调用者降为非导出(审计 02 C.1 的未执行项)。
4. **复杂度 Top5(行数/分支)**:`session.Import` 162/32、`skillpipe.Adopt` 136/32、`project.Archive` 127/22、`cas.Put` 114/28、`export.Build` 111/21。前两个是"多路径交织",第三个是"多阶段线性",第四个是"多契约单点"。建议优先级:先做 skillpipe 孪生块提取(纯等价重构、36 个测试护航),session.Import 拆 `importShard()`(三态各一函数),`cas.Put` 拆 `placeBlob()`。
5. **测试难度分层**:易测(skillpipe 36、cas 8、conflict 6:纯文件 fixture)/ 中(session 9:需双根;project 5:需 git)/ 难(export 8:需全模块跑测试;integration 3:需 git origin + upcache + staging 全套)。B 组共 80 个测试函数,竞态类(P1-1/P1-2/P2-3)在加锁修复后都能用现有 fixture 锁定,无需新增注入 seam。

## 10. 探针清单(全部可复跑,副本内)

`/home/user/.hermes/cache/scratch/hub-p3b/probe/src/internal/{session,cas,gc,conflict,bundle,integration}/probe_b_test.go`

| 探针 | 实测结果 | 结论 |
|---|---|---|
| session `SealNumberReuseDestroysSealedShard` | `Seal#3 err=…sealed.json: permission denied`;`sealed2 … same=false`;retry `no open shard` | P1-1 成立 |
| session `AppendRacesSealPoisonsShard` | `sealed events=3 manifest.events=2`;两 sha 不等;peer `copied=0 notes=[skip (manifest sha mismatch)]` | P1-2 成立 |
| session `ImportManifestCopyFailureSilent` | `copied=1 notes=[]`(manifest 目标为目录) | P2-1 成立 |
| session `ListHidesUnreadableSubtree` | `n=0 err=<nil>`;`Inbox n=0 err=<nil>` | P2-2 成立 |
| gc `StrayShortFilenamePanicsGC` | `unreferenced=[x]` → `PANIC … slice bounds out of range [:2] with length 1` | P1-3 成立 |
| cas `ConcurrentPutSameContentFails` | `23/24 failed; … .tmp-<sha>: file exists` | P2-3 成立 |
| cas `StaleTempBlocksPutForever` | `err=… .tmp-<sha>: file exists` | P2-3 成立 |
| cas `StatusByteAccountingSwallowsWalkErrors` | Status/GC 均 `permission denied`(LOUD) | 候选**证伪** |
| cas `BlobSizeGateIsPostRead` | 1.2 GiB 分配后 `blob too large (1258291200)` | P2-4 成立 |
| conflict `LocalDeletionInvisible` | `verdict=CHANGED machines=[peer-mid] localSHA=""` | P1-4 成立 |
| conflict `FindSwallowsUnreadableSubtree` | `n=0 err=<nil>` | P2-7 成立 |
| integration `PlanPreconditionsReadRelativeCWD` | `countSkills("") == 15`(读 CWD) | P2-6 成立 |
| bundle `ImportManifestWriteFailureAfterMerge` | 错误在 fetch 前,head 未动 | 候选**证伪** |
| bundle `SameSecondCreateCollides` | 第二次 `err=<nil>` | 候选**证伪** |


---

# C 组补录:其余包 11 维摘要(父代理直接分析)

| 包 | 核心职责 | 主要副作用/边界 | 复杂度热点 | 重复/冗余 | 测试难度 |
| --- | --- | --- | --- | --- | --- |
| root | 三域解析/校验/ExistsDir/ExistsAny/UTCStamp | 读 config.toml/machine.toml,无写 | ResolveRoot 36 行,分支 8,清晰 | SysRoot/SharedRoot/ProjectsRoot 零调用者(→_frag_dup D-24) | 低(纯函数) |
| gen | generation 布局/AtomicSwitch/Activate/Ensure | 写 hub/var/integrations(current 指针原子切换+fsync) | 最大函数 18 行,极清晰 | 无(phase2 收编后) | 低(状态全在 FS,fixture 易建) |
| atomicio | Write(唯一 temp 名+flock+fsync+verify)/Sweep/SweepMinAge | 全站原子写入口,fan-in=12 | Write 112 行/嵌套 3/分支 28:模式线性,可测 seam 齐备 | 自身 sha 校验用本地 sha256(基础层,不应反向依赖 hashx 之外——可 import hashx,收敛候选 D-01 备注) | 低 |
| hashx | Hex/File 两函数微包 | 无 | 无 | Hex 侧收口未落地(→_frag_dup D-01) | 无测试文件,经调用方覆盖(可接受,函数 3 行) |
| gitcmd | Run/RunCombined 两函数 | git 子进程 | 无 | 11 处 git exec 漏网(→_frag_dup D-02/D-03) | 无自身测试,经调用方覆盖 |
| kbindex | FTS5 索引/RunSQL/sqlQuote | sqlite3 子进程,写 hub/var/kb | Index 158 行/分支 39:构建循环 | 包内 RunSQL 与 sqlite3 两 runner 近同体(D-32);sqlQuote 与 kbvec.sqlStr 逐字双份(D-33,注入防线分叉,风险 D) | 中(依赖 sqlite3 二进制) |
| kbvec | 向量索引/embed 门/meta | sqlite3 + HTTP embed 端点 | Embed 136 行/分支 32:HTTP 循环 | runSQL 已委托(达成);sqlStr 重复(D-33) | 中(需端点 fixture) |
| domain | 域路由/SharedContentGuard/策略 | 无(纯判定) | CheckWritePath 31 行,清晰 | 禁入清单三处编码(D-07) | 低 |
| pathsec | Within/EvalSymlinks/CheckDevice | 只读 FS 判定 | 无 | 无 | 低 |
| config | 配置路径/LoadTable/MachineID | 读 toml,写 machine.toml(经 atomicio) | 无 | 无 | 低 |
| tomlmini | 扁平 TOML 解析/Unquote | 无 | Parse 56 行,单遍 | manifest 包有自己的解析器(语义不同:manifest 是 [[component]] 结构,判不合并) | 低 |
| manifest | manifest.lock.toml 解析/校验 | 读 | Parse 57 行 | 与 tomlmini 分工清晰(结构层 vs 词法层) | 低 |
| upcache | CloneAt/Verify/ComponentDir(transport 白名单) | git 子进程,写 hub/var/cache/upstream | CloneAt 45 行,线性 | git exec 已入 gitcmd;CloneAt 内特殊 exec 保留有注释 | 低(本地 git fixture) |
| uplock | Acquire/Release/RemoveStale(flock+SameFile) | hub/var/lock | 无(44 行最大) | 无 | 低(afterProbeHook seam) |
| hubinit | 根初始化 | 写三域骨架 | Run 128 行/分支 29:目录清单线性展开 | 与 project 的 git init 孪生(D-03) | 低;被 14 包测试当 fixture(维护成本记录在依赖图 §4.4) |
| status | 状态汇总 | 读聚合(doctor/machine/kbindex) | Collect 54 行 | 无(渲染器,调 doctor 非复制) | 低 |
| machine | 机器身份采集 | git exec(status 计数) | Collect 60 行 | git exec 漏网(D-02) | 低 |
| memseal | 记忆封存/verify | 写 shared/memory(经 atomicio) | Verify 40 行 | 本地 sha256(D-01) | 低 |
| synclayer | Syncthing 层描述/校验 | 读 config.xml | Describe 46 行 | 无 | 中(需 xml fixture) |
| canary | 金丝雀评估 | 读 | Evaluate 89 行:规则表线性 | 无 | 低 |
| version | 版本常量 | 无 | 无 | 无 | — |
