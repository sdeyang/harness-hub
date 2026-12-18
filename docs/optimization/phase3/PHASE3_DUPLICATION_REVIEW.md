# PHASE3_DUPLICATION_REVIEW — 重复实现复查(2026-12-18,PHASE 3A 任务 4)

汇编自深扫片段(24 项发现 D-01..D-33 + 10 组判不合并)。
**父代理复核声明(逐条抽验)**:
- D-01 hashx 收口未落地:实测非测试手写 `sha256.Sum256` 站点 = project:479、mcp/sharedwrite:43,57、mcp/audit:33、memseal:51、kbvec:116,117、kbindex:149、skillpipe:290(hashx 本体与 atomicio:124 基础校验除外)——**成立**。
- D-02/D-03 git exec 漏网 11 处:实测 status:61、doctor:225,242,245、hubinit:202、export:213、update:492,1167,1218,1241、project:68——**成立**(数量与位置逐一对上)。
- D-15 update 两处手写 tmp+rename:update.go:493-497(WriteGenerationLock 固定名 `.generation.lock.json.tmp`)、update.go:573-577(AppendHistory 固定名 `<path>.tmp`)——**成立**,且 AppendHistory 正是 Rollback 审计链依赖文件。
- D-06 OverlayDir(plan.go:59)vs replayAdapter(transaction.go:601)双实现——**成立**,update 已依赖 integration,一行可收。
- D-24 root.SysRoot/SharedRoot/ProjectsRoot 零调用者:`grep -rn '\.SysRoot()|\.SharedRoot()|\.ProjectsRoot()'` 全仓(含测试)= **0 命中,成立**(注意:是这三个访问器,不是 ExistsDir/ExistsAny/UTCStamp——后者调用点 4/3/5,健康)。
- D-25 okText(tools.go:182)、D-26 short(p5.go:672 单调用者)、D-27 dirExists(plan.go:200 单调用者)、D-28 hexSHA(export.go:667 单调用者)——**全部实测成立**。
- D-33 kbindex.sqlQuote(kbindex.go:89)≡kbvec.sqlStr(kbvec.go:66)逐字同体——**成立**(注入面唯一防线分叉,列 D 级)。
- 片段判定「sha8 不并入 trunc」正确性:实测 `sha8("")==""` vs `trunc("",8)=="-"`,语义确异——**同意不合并**。
- 片段未发现过度抽象:hashx/gitcmd/flagscan/encodeJSON/bareFamilyNI/joinTarget/runSkillImport 抽验均有真实多调用者——**同意**。

---

# _frag_dup — PHASE 3A 目标B:重复实现复查(第八批精简质量 + 全仓残余重复)

日期:2026-12-18 · 范围:`hub/src`(Go module `hub`,go1.27.5,35 包)· 性质:**只读审计**,源码零改动。

- 基线(本次实测):`go build ./...` rc=0、`go vet ./...` rc=0、`go test -count=1 ./...` rc=0(全绿,无失败包)。
- 对照物:`PHASE2_FIX_REPORT.md` 第八批 §2(冗余提取)、`PHASE2_REMAINING_ISSUES.md` C16、`audit/07` B1–B8。
- 取证口径:每条发现 = `文件:行号 + 函数名` + `grep` 调用点证据(命令随附,可复跑)。风险等级 **A** 纯内部(包内,零外部行为)/ **B** 内部接口(跨包签名或调用点)/ **C** 兼容面(用户可见文案、rc、gate 断言)/ **D** 安全边界。
- 兄弟片段分工:删除候选的**证明链**由 `_frag_del.md` 负责(本文命中的零调用者项标注「删证见 _frag_del」);包级架构/复杂度由 `_frag_pkgA`/`_frag_pkgB` 负责,重叠处显式交叉引用,不重复计账。

## 1. 第八批精简质量判定(逐项现场核实)

| 第八批收编项 | 现场核实 | 判定 |
| --- | --- | --- |
| `internal/hashx`(仅 Hex/File) | 包体 2 函数,注释明令禁止长成 util 包;`hashx.File` 5 个调用点(bundle/session/conflict/skillpipe/export),`hashx.Hex` 仅 2 个调用点(cas.HashBytes、export.hexSHA),**且两者都是单调用者转发壳** | 收编方向正确,`Hex` 侧收口未落地 → **D-01** |
| `internal/gitcmd`(Run/RunCombined) | 5 份近同体包装已委托(bundle/project/machine/upcache/integration),现场无残留副本 | 达成;但**11 处 `git` 子进程站点漏网** → **D-22** |
| `root.ExistsDir/ExistsAny` | 3 包逐字副本已删,改为 1 行别名;别名调用密度 project 10 / doctor 12 / hubinit 14 | 合理(10+ 调用点,别名有净收益);integration 的 `dirExists` 别名只有 1 个调用者 → **D-27** |
| `root.UTCStamp` | 5 处时间戳站点委托(project/bundle/conflict/transaction×2),无残留 `"20060102T150405Z"` 字面量 | 达成;纳秒变体格式串仍 2 处独立 → **D-02** |
| CLI `flagscan`/`parseLimit`/`validateDomain` | `flagscan` 4 直接调用 + `extractFlags`(p6.go:24)委托后 9 个调用者;全仓无第 2 套「flag 可跟在位置参数后」手写循环 | 达成,质量高 |
| `encodeJSON`/`encodeJSONE` | 33 + 2 调用点,`cmdAudit`/`cmdExport` 用 E 版保 rc=1 契约 | 达成;两函数自身 3 行编码器构造重复 → **D-35**(nit) |
| `bareFamilyNI`/`subNotImplemented` | 31 个调用点(cli 19 / p5 12),p6 update/self 与根级族按第八批记录显式豁免 | 达成 |
| `humanWriter` | 5 处 json 抑制人读行收编 | 达成 |
| `trunc` | 收编后 `p5.go:672 short()` 作为单调用者壳保留(唯一调用 p5.go:530);`cli.go:1204 sha8` 闭包**语义不同**(空串→`""`,trunc 空串→`"-"`),未合并 | `sha8` 不合并 = 正确(禁强行合并);`short` 壳 → **D-26** |
| `joinTarget` | 4 个调用点(cli.go:547/577/657,p5.go:252/629) | 达成 |
| `runSkillImport` | 2 个调用点(skills import / internal skill-import),诊断文案逐字保留 | 达成 |
| `manifest.unquote → tomlmini.Unquote` | 字节级同体去重,2 个调用点 | 达成 |
| `kbvec.runSQL → kbindex.RunSQL` | 委托成立(stdin 形) | 达成;**kbindex 包内 argv 形孪生未收** → **D-32**;**两包 SQL 引号器逐字同体** → **D-33** |
| `atomicio` 收编手写 tmp+rename | 5 处收编 + 3 处注释保留(cas blob `cas.go:142`、p5 cas-get `p5.go:258`、p5 synclayer `p5.go:646`),保留原因(锁文件污染清单 / 流式写)均在代码注释内,可核 | 收编与豁免均属实;**update 包 2 处同类手写站点未收** → **D-15** |
| 删除候选(update.WriteJSON、gen.NewStagingID/NewStagingDir、pathsec.SafeJoin) | 现场已不存在 | 达成;新增零调用者:`mcp.okText`(删证见 `_frag_del.md` D1)、`root.SysRoot/SharedRoot/ProjectsRoot` → **D-24/D-25** |

**净结论**:第八批没有制造新的重复抽象层(未新增任何"只有一个调用者且无语义价值"的新包;hashx/gitcmd 均有 2–5 个真实调用者),`bareFamilyNI`/`trunc`/`sha8` 三处"该合未合"的判断也符合"禁止把不同语义强行合并"。残余集中在**同一收编动作的漏网页**:`hashx.Hex` 的 7 处原始站点、`gitcmd` 的 11 处 exec 站点、`atomicio` 的 2 处 update 站点,以及第八批未覆盖的三类业务规则重复(overlay 路径、禁入目录清单、generation.lock.json 解析)。

## 2. 残余重复清单

### 类 1 · 相同算法重复实现

**D-01 `sha256.Sum256(b)` + `hex.EncodeToString(h[:])` 逐字对 7 处未走 hashx.Hex** — 风险 **A**
- `internal/project/project.go:479-480`(Archive 写 SHA256SUMS)
- `internal/mcp/sharedwrite.go:43-44` 与 `:57-58`(sharedWrite 前/后摘要)
- `internal/mcp/audit.go:33-34`(argsHash)
- `internal/memseal/memseal.go:51-52`(rootDigest)
- `internal/skillpipe/skillpipe.go:290-291`(skillInfo 的 SKILL.md 摘要)
- `internal/kbindex/kbindex.go:149` + `:160`(walkSource fileRow.sha)
- `internal/kbvec/kbvec.go:116-117` + `:119` + `:124`(makeChunkRow 双摘要)
- 证据:`grep -rn "sha256.Sum256\|hex.EncodeToString" --include='*.go' . \| grep -v _test \| grep -v internal/hashx` → **26 命中 / 12 文件**;其中 18 行(9 对)为「bytes→hex」原形,即上列 7 个函数站点;其余 8 行为不可收编形态:**流式累加器** `gc.go:552/554`、`transaction.go:981`、`kbindex.go:522`、`cas.go:298`(`h.Sum(nil)`,hashx.Hex 不适用)、`atomicio.go:124`(`[32]byte` 比较,刻意保留)、非 sha 的 hex 编码 `gen.go:51`(随机字节)与 `kbvec.go:388`(二进制缓冲)。
- 最小方案:6 个包各加一行 `hashx` 导入,把 9 对原形替换为 `hashx.Hex(x)`(净 -9 行);`export.hexSHA`(单调用者壳)一并内联后删除。零行为变化(逐字同体)。
- 不做:不改 hashx 包面(不加 Sum32/流式函数),不合并流式累加器。

**D-02 备份目录纳秒时间戳格式串 2 处独立编码** — 风险 **B**
- `internal/atomicio/atomicio.go:78` `ts := time.Now().UTC().Format("20060102T150405.000000000Z")`(BackupDir 布局)
- `internal/hubinit/hubinit.go:263` 同一格式串字面量(`hub/var/backup/user-config-<ts>` 布局)
- 证据:`grep -rn '"20060102T150405' --include='*.go' . \| grep -v _test` → 恰此 2 处 + `root.go:167`(秒级 UTCStamp)。两处落在**同一棵备份树** `hub/var/backup/` 下,命名约定由两个包各自编码。
- 最小方案:`atomicio` 导出 `const BackupStampLayout = "20060102T150405.000000000Z"`,atomicio 内部与 hubinit 各引用一次。
- 附带 nit:`internal/export/export.go:269` 用字面量 `"2006-01-02T15:04:05Z"` 生成 etc 模板文本(UTC 时刻下与 `time.RFC3339` 输出逐字等价)。属导出工件正文,改与不改都不动行为,优先级最低。

**D-03 目录树摘要双实现:判定不合并(记录)** — 无风险动作
- `internal/gc/gc.go:512 TreeSHA(rootDir, excludes...)`:排序 `relpath\x00sha256(content)\n` 行喂单个 sha256;遍历错误 `return nil` 吞掉;返回文件数;注释声明"求和方法固定,与 gate 基线同纪律"。
- `internal/update/transaction.go:943 dirHash(dir)`:排序后 `path\0len:\0content\0` 喂单个 sha256;遍历/读错误显式传播(第四批 C-4 修复);无 excludes。
- 证据:`grep -rn "^func .*Hash\|TreeSHA(" --include='*.go' .` → TreeSHA 生产零调用(测试 12 处,见 `_frag_del.md` M1),dirHash 调用者 `transaction.go:925 snapshotUserData`。
- 判定:骨架同形(遍历→排序→喂 sha),但**三项语义刻意分叉**:内容框定(文件 sha vs 长度前缀原文)、遍历错误策略(吞 vs 传播)、excludes 支持。合并即"把不同语义强行合并",且两侧摘要值各自被跨运行比较消费(gc 前后对比 / 激活事务前后对比),改框定即破坏既有基线。**保持双实现,在两侧注释互指对方,写清"不得合并的理由"。**

**D-04 "遍历→取相对路径→排序"骨架 4 处:判定不合并(记录)** — 无风险动作
- `internal/export/export.go:671 walkFiles(pkg)`(ToSlash + 排序;调用者 `:517` writeManifest、`:545` writeSums、`:695` countTree)
- `internal/project/project.go:389-405`(Archive 内联,只取 regular 文件)
- `internal/update/transaction.go:947-963`(dirHash 内联,错误传播)
- `internal/gc/gc.go:513-536`(TreeSHA 内联,带 excludes + SkipDir)
- 判定:4 站点策略差异真实(regular-only / excludes / 错误策略 / ToSlash),统一需引入选项结构体,对 4 个调用点是过度抽象;且无自然宿主包(禁新建包)。**不合并**;若未来必须合并,以 `export.walkFiles` 为基准形。

### 类 2 · 相同业务规则重复

**D-06 overlay 目录路径布局双实现(高价值)** — 风险 **B**
- SSOT:`internal/integration/plan.go:59-64 OverlayDir(r, id, commit)` = `hub/var/integrations/overlay/<id>-<commit[:8]>`(调用者 `plan.go:157` 构建 overlay)
- 第二实现:`internal/update/transaction.go:602-606 replayAdapter` 手工重算 `filepath.Join(r.Sys,"var","integrations","overlay", id+"-"+short)`,`short` 由 `commit[:8]` 就地裁剪
- 证据:`grep -rn 'integrations", "overlay"\|OverlayDir' --include='*.go' .` → 生产命中恰此两处(plan_test.go:183 用 OverlayDir)
- 后果:OverlayDir 布局一旦调整(加前缀、改裁剪长度),`replayAdapter` 静默查不到 overlay,adapter-replay 步骤输出"no prebuilt overlay"假阴性,并写进 generation 锁文件的步骤记录。
- 最小方案:`update` 已导入 `integration`(`transaction.go:19`),把 `transaction.go:606` 换成 `integration.OverlayDir(r, id, commit)`,删掉本地 `short` 计算;`transaction.go:45-47 GenerationID` 与 `plan.go:60-62` 的 `commit[:8]` 习语各自保留(语义是"生成 ID 的短前缀",与路径布局无关)。零新依赖、零循环风险。

**D-07 hub/shared 禁入目录清单三处编码** — 风险 **B**
- 写入侧:`internal/hubinit/hubinit.go:24 hubGitignore = "dist/\nvar/\netc/\n*.lock\n"`、`:25 sharedGitignore = "data/\nartifacts/\n*.lock\n"`
- 校验侧 A:`internal/doctor/doctor.go:203 checkGitignore(rep, r.Sys, []string{"dist/","var/","etc/"})`、`:204`(shared 版)
- 校验侧 B:`internal/doctor/doctor.go:230` 硬编码前缀判定 `strings.HasPrefix(line,"etc/")||"var/"||"dist/"`(git-tracking 检查)
- 证据:`grep -rn "gitignore\|\"etc/\"" --include='*.go' . \| grep -v _test` → 三处清单互不引用
- 最小方案:`hubinit` 导出 `HubIgnoredDirs/SharedIgnoredDirs []string`(两个 const 由它 `strings.Join` 生成,保持文件字节不变),doctor 的 `:203-204` 与 `:230` 消费之。doctor 现不依赖 hubinit,hubinit 也不依赖 doctor(`audit/00-deps.md` + 现场 import 核对)→ 新边无环。doctor 检查项名与条数逐字不变(仅数据源换)。

**D-08 generation.lock.json 三个解析器** — 风险 **B**(带 C 护栏)
- `internal/update/update.go:501 ReadGenerationLock`(强类型 `GenerationLock`;调用者 `transaction.go:1064`)
- `internal/doctor/doctor_p6.go:58-67` 匿名结构体,容忍 P2 `components[]` 与 P6 `component{}` 双 schema
- `internal/integration/plan.go:96-104` 匿名结构体,只认 `components[]`(调用者 `stagingGeneration` → `plan.go:140`)
- 证据:`grep -rn 'generation.lock.json' --include='*.go' . \| grep -v _test` → 读侧 3 处(写侧唯一:`update.WriteGenerationLock`)
- 最小方案:在 **`gen`** 包(已存在;`integration`/`doctor`/`update` 三包均已依赖 `gen`,无环)加一个宽容读取器,返回归一化视图 `{Generation, []{ID, Commit}}`;doctor 与 integration 委托之,`update` 保留强类型写/读(它是唯一作者)。**不得**放 `update`:`update → integration` 已存在,integration 反向依赖 update 即成环。
- C 护栏:doctor 检查项名 `staging-integrity`、条数、`problems` 文案逐字不变;`plan.go` 的 `stagingGeneration` 返回值语义不变。

**D-09 锁文件命名约定双编码(记录)** — 风险 A,动作可选
- 生产者:`internal/atomicio/atomicio.go:61` `filepath.Join(dir, "."+base+".lock")`;消费者:`internal/gc/gc.go:137-139 isLock(name)` = `HasPrefix(".") && HasSuffix(".lock")`
- 现状一致且 gc 注释已声明"删除集与 isLock 口径统一"(第六批)。属约定耦合而非算法重复。最小方案(可选):atomicio 导出 `LockName(base string) string`,gc 的 isLock 保持不动(它必须覆盖外部产生的点锁)。低收益,允许不动。

**D-10 gc 清扫前缀含无生产者项(需用户确认)** — 记录,不动
- `internal/gc/gc.go:37 orphanPrefixes = []string{".tmp-", ".hub-tmp-"}`;全仓 grep `hub-tmp` 仅命中 gc/doctor/usage 文案,**无任何代码创建 `.hub-tmp-*`**。
- 判定:可能是为历史遗留工件/外部工具保留的防御性前缀。不属重复;只登记,删除需用户确认(涉及删除集语义)。

**D-11 `REJECT:` 前缀约定跨层 + 文案 2 处逐字重复** — 风险 **A**
- 前缀由三层各自添加:库层字面量(`cas.go:113/131/138/174/261`、`bundle.go:196/206/211/226/229/239`、`skillpipe.go:418`)、MCP 层 `reject()`(tools.go:186,第八批已加幂等守卫)、CLI 层 `REJECT: %v`(cli.go:549/579/659)。
- 现场核实:CLI 三处只包 `domain.CheckWritePath` 的错(该包不产 `REJECT:` 前缀),`cas/bundle/skillpipe` 的错走 `errExit` 出 `ERROR: REJECT: …` 单前缀 → **当前无双前缀路径**。约定分散但无活缺陷。
- 最小方案(仅文案):`cli.go:544` 与 `:570` 的 `REJECT: unknown kind %q (kinds: %s)` 逐字重复,提 CLI 包内 1 个 3 行小辅助;`:649` 变体保持。跨层前缀统一**不做**(涉及 mcp/rc/gate 文案面)。

### 类 3 · 重复错误包装分类

**D-12 `"; WARN: history append failed: %v"` 后缀 4 处手写** — 风险 **A**
- `internal/update/transaction.go:194`(stage,`notes = …`)、`:460`(recordApplyVerdict)、`:910`(Rollback)、`:1146`(SelfUpdate)
- 证据:`grep -rn "history append failed" --include='*.go' . \| grep -v _test` → 恰 4 处(第四批把静默吞改为显式 WARN,但后缀构造未辅助化)
- 最小方案:update 包内 `func historyWarn(err error) string`(返回带前导 `; ` 的固定句),4 处调用;`:194` 无分隔符场景复用同串。文案逐字不变。

**D-13 Rollback 拒绝记录 4 处 ×6 行同形** — 风险 **A**
- `internal/update/transaction.go:819-823`、`:834-838`、`:842-846`、`:861-865`:`result.Detail = fmt.Sprintf("rollback refused: …")` + `_ = AppendHistory(r, HistoryEntry{TimestampUTC: …, Operation:"rollback", Result:"FAILED", Detail: result.Detail})` + `return result, nil`
- 最小方案:update 包内 `func recordRollbackRefusal(r *root.Roots, detail string)`(内部封 `TimestampUTC`/`Operation`/`Result` 三常量),4 处各缩为 2 行;`:870`(switch 失败,需把 `herr` 传回)与 `:904`(成功路径)保持显式,不套壳。

**D-14 CLI `if err != nil { errExit(err); return 1 }` 86 处:判定不抽象(记录)**
- 计数:`grep -rc "errExit(err)" internal/cli/*.go` → cli 43 / p5 35 / p6 8。这是 Go 惯用出口,rc 语义逐点显式,受 `TestRcBaseline` 39 入口钉死。包壳会隐藏 rc 面并触碰兼容契约。**不动。**

### 类 4 · 重复 FS 操作流程

**D-15 `update` 包 2 处手写 tmp+rename 未入 atomicio(第八批漏网,高价值)** — 风险 **B**
- `internal/update/update.go:485-498 WriteGenerationLock`:`MkdirAll` + 固定名 `os.WriteFile(dir/".generation.lock.json.tmp")` + `os.Rename`
- `internal/update/update.go:546-578 AppendHistory`:`MkdirAll` + 固定名 `os.WriteFile(path+".tmp")` + `os.Rename`
- 与已收编 5 处同类,且**不在第八批记录的 3 处豁免清单**(cas blob / p5 cas-get / p5 synclayer)内;两处均无 fsync、无 flock、无写后校验,固定 temp 名在同目录并发写时互相截断。`AppendHistory` 正是 `Rollback` 依赖的历史链(其函数注释自述"静默重置会毁掉 Rollback 赖以找回 current/previous 的审计轨迹")。
- 证据:`grep -rn "CreateTemp\|os.Rename" --include='*.go' . \| grep -v _test` → 12 命中,除 atomicio/gen(AtomicSwitch 单实现)/cas(豁免)/p5×2(豁免)/session.go:198(封存发布语义,见 `_frag_pkgB` P1-1)/mcp stageTemp(临时暂存,`sharedwrite.go:37 defer os.Remove` 清理)外,只剩此 2 处。
- 最小方案:两处保留各自 `MkdirAll`(atomicio 刻意不做隐式 mkdir),改写为 `atomicio.Write(target, append(raw,'\n'), atomicio.Options{Mode: 0o644})`(WriteGenerationLock)/ 默认 0600(AppendHistory)。
- 影响面核查(已做):新 temp 名 `.tmp-<base>-*` 与新增点锁 `.generation.lock.json.lock` 落在 `hub/var/integrations/staging/<gen>/` 与 `hub/var/…`;`gc` 删除白名单只有 `hub/var/tmp`(`gc.SweepTmp` 单一边界),`doctor_p6.go:47` 与 `plan.go:88` 遍历 staging 时 `!e.IsDir()` 直接 continue → 新点文件不被任何检查项消费,也不被清扫。行为差异:写失败模式收紧(flock/校验失败即报错)、temp 名不再固定。

**D-16 "无锁耐久写" 25 行近同体 2 处** — 风险 **B**(CAS 写路径,安全相邻)
- `internal/cas/cas.go:142-185`(blob 放置:O_EXCL temp → write → fsync → close → 读回校验 → rename → chmod 0444 → fsync dir,每步失败清 temp)
- `internal/cli/p5.go:259-289`(cas get 落盘:O_EXCL temp → write → fsync → close → rename → fsync dir,每步失败清 temp;校验已在 `cas.Get` 侧完成)
- 两处注释均声明"刻意不用 atomicio.Write:其点锁会污染 blob 清单 / 用户工件目录"——豁免理由成立,但豁免后是**同一序列的两份拷贝**。
- 最小方案:`atomicio` 增 `WriteNoLock(target string, content []byte, mode os.FileMode) error`(= 现有 Write 去掉 flock 与 backup 段,保留 temp/fsync/rename/dir-fsync/符号链接拒绝/无隐式 mkdir),两站点委托;cas 保留自己的"读回与期望 sha 比对"作为额外门(不塞进 atomicio,避免语义污染)。
- 护栏:必须跑 `cas` 与 `cli` 包既有测试 + 真实 CAS 往返(put/get/verify)后比对 blob 目录树零多余文件。

**D-17 阻塞 flock 样板 3 处(session 内 2 处可收 1)** — 风险 **A**
- `internal/session/session.go:134-142`(Append:开 `.<name>.lock` → LOCK_EX → defer UN)
- `internal/session/session.go:369-382` `withIndexLock`(`session.lock` → LOCK_EX → defer UN → fn())
- `internal/atomicio/atomicio.go:61-70`(写管线内嵌,fd 生命周期贯穿整个写)
- 最小方案:session 包内提 `flockPath(path string) (*os.File, error)`(封装 OpenFile+LOCK_EX,调用方保留 `defer Close/UN`),2 处委托;atomicio 那份**不动**(fd 需活到 rename 之后,形态不同)。`uplock.go:53/138/169` 是 `LOCK_EX|LOCK_NB` 非阻塞探测语义,与三者语义不同,**不得合并**。

**D-18 hubinit 手写备份块 = atomicio 备份段** — 风险 **B**(与 D-02 同处)
- `internal/hubinit/hubinit.go:263-275`:`ts` → `MkdirAll(bdir)` → `ReadFile(up)` → `WriteFile(bpath, 0600)`
- `internal/atomicio/atomicio.go:73-91`:同一 4 步(BackupDir/BackupRel/ts/0600)
- 最小方案:D-02 的 `BackupStampLayout` 导出后,此块继续独立(它写的是"改名前的用户配置副本",目录名 `user-config-<ts>` 与 atomicio 的 `<ts>/<rel>` 布局刻意不同);仅消除格式串重复,**不合并目录布局**(两种布局消费者不同:atomicio 侧由 `ListBackups` 列举,hubinit 侧由 doctor 的 user-config drift 检查消费)。

**D-19 树复制 3 实现:判定不合并(记录)**
- `internal/project/project.go:227 copyTree(src,dst)`(保符号链接、目录权限取源)
- `internal/update/transaction.go:661 copyDirTree(src,dst)`(保符号链接 + 权限,流式 copyFile)
- `internal/export/export.go:719 copyTree(src,dst,excludes)`(无符号链接分支 → 符号链接按内容展开,固定 0755/0644)
- 判定:project 与 update 两份语义相同(2 站点),但**无自然宿主包**(禁新建包;塞进 `pathsec`/`root` 都是语义错位);export 变体的"符号链接展开 + 排除集"是导出工件的刻意语义,**必须**独立。`copyFile` 两份(`export.go:710` 0644 全量读写 / `transaction.go:690` 模式参数 + 流式)同理不合并。

### 类 5 · 重复 JSON/TOML 解析序列化

- **D-08**(见类 2)generation.lock.json 三解析器 = 本类主项。
- **D-20 `manifest.Parse` 与 `tomlmini.Parse` 双 TOML 子集解析器:判定不合并(记录)**
  - `internal/manifest/manifest.go:83 Parse`(数组表 `[[component]]` + 内联数组 + 策略校验)、`internal/tomlmini/tomlmini.go:92 Parse`(单表 `[section]` + 标量)
  - 重叠面仅标量 `key = "value"` 与引号解码;后者第八批已去重(`manifest.go:61 unquote → tomlmini.Unquote`,字节级同体)。
  - 判定:合并需把 tomlmini 扩到数组表 + 内联数组,而 tomlmini 的既有消费者是 root/config/project/hubinit(配置面),为 1 个调用者扩面 = 过度抽象,且会扩大配置解析的回归面。保持双解析器,`manifest.go` 顶部注释已声明子集边界,补一句"与 tomlmini 的分工"即可。
- **D-21 "读文件→反序列化→不存在即空"习语 4 处:判定不合并(记录)**
  - `session.go:342 loadIndex`、`skillpipe.go:616 readAdopt`、`conflict.go:117 loadRecord`、`update.go:581 ReadHistory`(另有 `session.go:268 readEvents` 吞所有读错误)
  - 判定:4 个包各 1 站点,absent/corrupt 策略互不相同(ReadHistory 显式拒绝覆盖损坏历史,readEvents 全吞)。跨包合并需选项化,收益为负。

### 类 6 · 重复 git 子进程(gitcmd 漏网清单)

**D-22 11 处 `git` exec 站点未入 gitcmd** — 风险 **A(8 处)/ B(3 处)**
证据命令:`grep -rn "exec.Command" --include='*.go' . \| grep -v _test`(git 站点 13 命中,gitcmd 自身 2,余 11)。

可直接收编(行为逐字等价,风险 **A**):
1. `internal/status/status.go:61 porcelainCount`(`git -C repo status --porcelain`,`.Output()`,忽略 err)→ `gitcmd.Run(repo,"status","--porcelain")`
2. `internal/doctor/doctor.go:225`(`ls-files`,`.Output()`)→ `gitcmd.Run(repoRoot,"ls-files")`
3. `internal/doctor/doctor.go:242`(`ls-files`,`.Output()`)→ 同上
4. `internal/doctor/doctor.go:245`(`check-ignore -q .hub`,`.Run()`,只看退出码)→ `_, err := gitcmd.Run(repo,"check-ignore","-q",".hub")`
5. `internal/export/export.go:213 gitHead`(`rev-parse HEAD`,`.Output()`)→ `gitcmd.Run(dir,"rev-parse","HEAD")`,err 仍映射 `"UNKNOWN"`(见 D-23)
6. `internal/update/transaction.go:492 preflight`(`rev-parse --git-dir`,`.Run()`)→ `gitcmd.Run(r.Sys,"rev-parse","--git-dir")`
7. `internal/update/transaction.go:1241 gitHead`(`cmd.Dir` 形)→ `gitcmd.Run(dir,"rev-parse","HEAD")`
8. `internal/update/transaction.go:1167 gitTreeHash`(`cmd.Dir` 形)→ `gitcmd.Run(dir,"rev-parse","HEAD^{tree}")`
9. `internal/update/transaction.go:1218` worktree-clean 检查(`cmd.Dir` + `status --porcelain`)→ `gitcmd.Run(dir,"status","--porcelain")`
  (`git -C <dir>` 与 `cmd.Dir=<dir>` 对这 3 处只读命令语义等价,已在方案中显式声明)

收编需接受文案变化(风险 **B**,两处互为孪生):
10. `internal/project/project.go:67-69 gitInitRepo` 与 11. `internal/hubinit/hubinit.go:202-205`(`git -C repo init -b main` + `CombinedOutput` + `fmt.Errorf("git init %s: %v: %s", repo, …)`)→ `gitcmd.RunCombined(repo,"init","-b","main")`;错误文本由"含 repo 路径"变为 gitcmd 形(`git init -b main: …`)。两处先彼此收拢为一次调用,再决定是否换壳。

明确**不属于** gitcmd 面(保持现状):`internal/export/export.go:410/430`(go vet/gofmt/`go test -json` 工件执行器)、`internal/kbindex/kbindex.go:65/78`(sqlite3)、`internal/update/transaction.go:1029`(`hub doctor` 自调用)。

**D-23 `gitHead` 三份实现** — 风险 **A/B**
- `internal/integration/plan.go:70 gitHead(repo) string`(已委托 gitcmd,失败→`""`)
- `internal/export/export.go:212 gitHead(dir) string`(原始 exec,失败→`"UNKNOWN"`)
- `internal/update/transaction.go:1240 gitHead(dir) (string, error)`(cmd.Dir 形,失败→error)
- 判定:哨兵语义三种(空串 / UNKNOWN / error)各自被调用方消费,**不得统一哨兵**;统一实现 = D-22 第 5/7 项(各自包内委托 gitcmd,哨兵原样保留)。

### 类 7 · 重复目录遍历
- 见 **D-04**(排序相对路径骨架)、**D-19**(复制)、**D-03**(摘要)。
- 计数三兄弟(不合并,记录):`machine.go:63 countDirs`(2 调用者)、`transaction.go:1176 countFiles`(1)、`gc.go:142 dirStat`(1);三者统计对象与错误策略不同,3 站点包各自私有,合并需新宿主包 → 违禁。

### 类 8 · 重复参数解析校验
- 现场核实**无残余**:`flagscan` 单实现(4 直接 + `extractFlags` 委托后 9 消费者),`splitFlags`(cli.go:401,2 调用者,服务 `flag.Parse` 的"flag 必须在位置参数前"约束)与 `extractRoot`(1 调用者,`--root` 专用剥离)职责互不重叠,第八批注释已声明理由。
- `p5.go` 约 20 处 `flag.NewFlagSet(name, flag.ContinueOnError)` + `if err := fs.Parse(...); err != nil { return 1 }`:stdlib 惯用形,rc=1 逐点显式且受 `TestRcBaseline` 约束。**不抽象。**

### 类 9 · 纯转发 wrapper(过度抽象)

| # | 位置:函数 | 调用者证据 | 判定 / 最小方案 | 风险 |
| --- | --- | --- | --- | --- |
| D-24 | `internal/root/root.go:114 SysRoot`、`:117 SharedRoot`、`:120 ProjectsRoot` | `grep -rn '\.SysRoot()\|\.SharedRoot()\|\.ProjectsRoot()' --include='*.go' .` → **0 命中(含测试)** | 纯转发访问器,零调用者;字段 `r.Sys/r.Shared/r.Projects` 是全站访问形。删 3 函数(删证按 `_frag_del.md` 口径补做) | A |
| D-25 | `internal/mcp/tools.go:182 okText` | 零调用者 | 删(证明链已在 `_frag_del.md` D1) | A |
| D-26 | `internal/cli/p5.go:672 short(s)` | 唯一调用 `p5.go:530` | 内联为 `trunc(f.BaseSHA, 12)`,删壳 | A |
| D-27 | `internal/integration/plan.go:200 dirExists` | 唯一调用 `plan.go:190` | 内联为 `root.ExistsDir(p)`,删壳(同包 `fileExists` 有真实语义,保留) | A |
| D-28 | `internal/export/export.go:667 hexSHA` | 唯一调用 `export.go:655` | 并入 D-01:直接用 `hashx.Hex`,删壳 | A |
| D-29 | `internal/gitcmd/gitcmd.go:32 RunCombined` | 唯一调用 `upcache/upcache.go:28`(`upcache.git` 壳) | 二级链(壳→壳→exec)。两选一:①`upcache.git` 内联 CombinedOutput 并删 RunCombined;②保留(RunCombined 与 Run 是两种输出契约,给未来站点用)。倾向 ②(删掉会让 gitcmd 只剩单形态,未来 bundle/export 的 init 收编(D-22 第 10/11 项)正是它的消费者) | A |
| D-30 | `internal/root/root.go:131 ProjectRepo`、`:140 ProjectData`、`:149 ProjectVar` | 生产 0,测试 1(`root_test.go:88/92/95`) | 生产未用但构成 root 的对称路径 API(与 `ProjectRoot` 同族,校验项目名)。保留;若 `_frag_del` 目标 D 要删,须连带删 3 条测试断言 | A(保留优先) |
| D-31 | 仅测试调用的观测面:`gc.TreeSHA`、`mcp.Protocol/Client/Serve`、`gen.Ensure` | 生产 0;测试 12 / 7+4+3 / 2 | 全部保留(测试 harness 与 gate 消费);TreeSHA 的迁移建议在 `_frag_del.md` M1 | — |
| 不列 | `project/machine gitOut`(3/4 调用者)、`session.HashFile`(4)、`conflict.hashFile`(3)、`export.fileSHA`(4)、`bundle.fileSHA`(2)、`cas.HashBytes`(5)、`project/doctor/hubinit existsDir+existsAny`(10/12/14)、`manifest.unquote`(2)、`kbvec.runSQL`(11) | 各 2–14 调用者 | 有净收益的短名别名,**不动** | — |
| 不列 | `update/transaction.go:710 atomicSwitch`(1 调用者) | 1 调用者 | 已是委托 `gen.AtomicSwitch`(2 调用者,第七批单实现收编),壳层保留"同目录 temp symlink + rename"的 UPDATE-POLICY §1 step13 注释锚点;允许保留 | — |

### 类 10 · sqlite 样板

**D-32 `kbindex` 包内双 runner(stdin 形与 argv 形逐字同体)** — 风险 **A**
- `internal/kbindex/kbindex.go:63 RunSQL(db, sql, args...)`(stdin 传 SQL,注释自述"单一实现,与 kbvec 共享")
- `internal/kbindex/kbindex.go:76 sqlite3(db, args...)`(argv 传 SQL;同文件 18 处调用者)
- 两份构造完全相同:`full := append([]string{db}, args...)` → `exec.Command("sqlite3", full...)` → 双 buffer → 同一错误格式 `sqlite3 %v: %w: %s`;**唯一差异是 `cmd.Stdin`**。
- 最小方案:`sqlite3(db, args...)` 改为 `return RunSQL(db, "", args...)`(sqlite3 CLI 在 argv 带 SQL 时不读 stdin,空 stdin 无副作用),删掉重复的 12 行;18 个调用者零改动。
- 验收:`go test ./internal/kbindex ./internal/kbvec` + 真实 `hub knowledge index/search` 一轮。

**D-33 SQL 字面量引号器逐字同体两份(安全边界)** — 风险 **D**
- `internal/kbindex/kbindex.go:89 sqlQuote(s)`(kbindex 内 7 处 + `ftsQuery` 1 处)
- `internal/kbvec/kbvec.go:66 sqlStr(s)`(kbvec 内 5 处:DELETE 条件、INSERT 全列、meta upsert、domain 过滤)
- 两份函数体逐字相同:`"'" + strings.ReplaceAll(s, "'", "''") + "'"`。这是 SQL 注入面的唯一防线,分叉即一侧失守。
- 最小方案:`kbindex` 导出 `SQLQuote`,`kbvec.sqlStr` 删除并改为 `kbindex.SQLQuote`(`kbvec` 已依赖 `kbindex`,零新边)。改后两侧引号器物理同源。
- 验收:两包既有测试 + 一条含单引号路径/文本的 index+embed 往返(证明转义行为不变)。

**D-34 `kbvec.Count` 与 `kbindex.Count` 同形(记录,不合并)**
- `kbvec.go:571-584` 与 `kbindex.go:438-450`:`stat db → 缺失返回 0 → SELECT count(*) → Atoi`。差异仅表名与 db 路径。2 站点、跨包、参数化后无净收益 → 不动。

### 附加(nit 级)
**D-35 `encodeJSON` 与 `encodeJSONE` 构造重复** — 风险 **A**:`cli.go:134-140` 三行编码器构造与 `:142-146` 相同;`encodeJSON` 改为 `_, _ =`? 不行(Go 无此形)→ 改为 `func encodeJSON(v any) { _ = encodeJSONE(v) }`。行为逐字不变(历史契约即"忽略写错误")。

## 3. 判定"不动/不合并"清单(防过度抽象)

1. `gc.TreeSHA` ↔ `update.dirHash`(D-03):摘要框定与错误策略刻意分叉,各有跨运行基线消费者。
2. `walkFiles` 类遍历骨架 4 处(D-04)、树复制 3 处(D-19)、计数 3 处(类 7):站点少、策略异、无自然宿主包。
3. `manifest.Parse` ↔ `tomlmini.Parse`(D-20):为 1 个调用者扩配置解析面 = 回归面净增。
4. absent-tolerant JSON reader 4 处(D-21):absent/corrupt 策略互斥。
5. CLI 86 处 `errExit(err); return 1`(D-14)与 p5 约 20 处 `flag.NewFlagSet`(类 8):惯用形 + rc 契约受 `TestRcBaseline` 钉死。
6. `uplock` 的 `LOCK_EX|LOCK_NB` 探测族与阻塞 flock 族(D-17):非阻塞/阻塞语义不得并轨。
7. `sha8` 闭包(cli.go:1204)与 `trunc`:空串返回值不同,第八批未合并 = 正确。
8. `gitHead` 三哨兵(空串 / UNKNOWN / error,D-23):哨兵各自被消费,只统一 exec 不统一哨兵。
9. `kbvec.Count`/`kbindex.Count`(D-34)、`copyFile` 两份(D-19)。
10. 不为消除任何上述重复新建包。

## 4. 保护面(本审计未触碰,后续批次亦不得动)

- 6 项遗留决策(`NEXT_TASK_PROMPT.md` 清单):mcp D-2 schema 层零审计痕迹、kbvec 同维度异模型不可证、`hub gc` 默认真删、CLI 根解析先于子命令校验、export flat 工件名净化规则、AGENTS.md 受保护。本文全部建议均不触及上述六项的行为面。
- 内部测试钩子:`internal current-activate`(TEST HOOK,usage 已标,与 `current-deactivate`/`integrationDeactivate` 三处双向交叉注释)、`gen.SweepOrphanLinkTemp`、`uplock.RemoveStale`、`atomicio.Options{ChunkDelay,KillAfter,FailVerify}`、`atomicio.SweepMinAge`。
- 安全边界:`gc.SweepTmp` 单一删除白名单、`domain.CheckWritePath`/`SharedContentGuard`、`upcache.allowedRepoURL` 传输门(单实现,已核实无第二份)、`mcp/policy.go` 保护名单(单实现)、`pathsec` 三检查、`session` 索引 flock、`RECOVERY_FAILED` 红线、`kbindex.sqlQuote` 转义(本文 D-33 只做同源化,不改转义规则)。
- gate 文案面:`bareFamilyNI`/`subNotImplemented` 豁免族、NOT_IMPLEMENTED 文案、rc=3/4 语义、doctor 检查项名与条数、`tools/list` 22 工具顺序与字节。

## 5. 建议执行顺序(按价值/风险比)

| 波次 | 项 | 风险 | 净收益 |
| --- | --- | --- | --- |
| 1(规则同源,最高价值) | D-06 overlay 路径、D-33 SQL 引号器、D-15 update 两处 tmp+rename | B / D / B | 消除 3 处会静默产生假阴性/审计链破损的双实现 |
| 2(包内同源,零行为) | D-01 hashx.Hex 9 对、D-32 kbindex 双 runner、D-12 historyWarn、D-13 Rollback 拒绝记录、D-17 session flock、D-35 encodeJSON | A | 约 -50 行重复 |
| 3(跨包小面) | D-22 gitcmd 8 处 A 级、D-23 gitHead 两份、D-02+D-18 备份时间戳、D-07 禁入清单、D-08 generation.lock 读取器(落 `gen`) | A/B | git/exec 与清单单一化 |
| 4(壳层清理) | D-24 root 三访问器、D-25 okText、D-26 short、D-27 dirExists、D-28 hexSHA | A | 删 5 个单调用者壳 |
| 5(需用户确认) | D-22 第 10/11 项(git init 文案变)、D-10 `.hub-tmp-` 前缀、D-16 新增 `atomicio.WriteNoLock` | B/C | 文案与 CAS 写路径,须逐条批 |
