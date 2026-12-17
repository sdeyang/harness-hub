# 04 — internal/cli 包审计(只读,阶段③/④输入)

- 审计对象:`/home/user/harness-hub/hub/src/internal/cli/{cli.go,p5.go,p6.go,mcp.go}` = 1597+659+353+45 = **2654 行**
- 基线:`go build -o <scratch>/hub .` 成功,`hub version` = `0.9.2-s4`
- 行为取证:在 `scratch/hub-audit/probe/root` 用 `hub --root <scratch>/root init` 建了独立沙箱根,跑了 **~90 条真实命令**取 rc/输出(仓库零写入;所有 rc 标注「实测」者为该沙箱实测值)
- 铁律遵守:未修改仓库任何文件;所有删除候选均给证明,证明不足者只判「保留 + 优化实现」

## 0. 量化基线

| 指标 | 数值 |
|---|---|
| 文件数 / 行数 | 4 / 2654 |
| 测试文件数 | **0**(git ls-files 该目录仅 4 个 .go;全仓 30 包 test ok,main/cli/version 三包无测试) |
| 函数数 | 47(cli 27 / p5 8 / p6 11 / mcp 1) |
| 函数行数分布 | ≤10 行:6 · 11–30:15 · 31–60:11 · 61–100:7 · 101–150:7 · **>150:1**(cmdSkills 203) |
| 均值 / 中位数 / 最大 | 52.5 / 37 / 203 |
| switch 分发点 | **30**(cli 20 / p5 6 / p6 3 / mcp 1) |
| case 标签总数 | 127(其中命令名 case 90:顶层 29 + 子命令 61;手写参数解析 case 29;域/模式校验 3;状态字符串 4) |
| 可调用入口 | **72**(29 顶层标签 + 61 子命令;顶层叶子命令 11 个) |
| `flag.NewFlagSet` | 45 |
| `errExit(...)` + `return 1` 三连 | 53 处 |
| 内联 `json.NewEncoder(os.Stdout)` 块 | 28(cli 19 / p6 8 / p5 1);`encodeJSON()` 助手仅 p5 用,16 处调用 |
| `if jsonOut` 分支 | 49 |
| `NOT_IMPLEMENTED` 输出点 | 38(裸族 12 + 子命令 default 15 + 其他) |
| 退出码站点 | `return 0` 100 · `return 1` 231 · `return 3` 30 · `exitPending(4)` 1(p5.go:247) |

命令族结构 = **顶层单 switch(Run,cli.go:152-216)+ 每命令族一个 `cmdXxx` 内嵌 switch**;无命令族表/注册表,无命令名→处理函数映射表。新增一个族要改 3 处:`Run` switch、`usage()` 文本、族函数。

---

# A. 命令清单(兼容性验收基线)

图例:`rc` 列为代码约定,**[实测]** = 沙箱真实执行确认。

## A.1 顶层(Run,cli.go:146-217)

| 命令 | 参数 | 处理函数 | 退出码 |
|---|---|---|---|
| `help` / `-h` / `--help` | 无 | usage(os.Stdout) | 0 [实测] |
| `version` | 无 | 内联 Println | 0 [实测] |
| `init` | `--dry-run` | cmdInit:228 | 0/1 [实测 0] |
| `doctor` | `--fix` `--json` | cmdDoctor:245 → doctor.Run | 0/1/2 [实测 1(WARN 稳态)] |
| `project` | 见 A.2 | cmdProject:287 | — |
| `path` | 见 A.2 | cmdPath:388 | — |
| `write` | `--kind` `--path` `--from` `--dry-run` | cmdWrite:427 | 0/1 [实测 0] |
| `backup` | 见 A.2 | cmdBackup:478 | — |
| `integration` | 见 A.2 | cmdIntegration:546 | 裸命令 3 [实测] |
| `knowledge` | 见 A.2 | cmdKnowledge:617 | 裸命令 3 [实测] |
| `reindex` | `--json` `--domain` | cmdReindex:746 | 0/1 [实测 0] |
| `search` | `<query>` `--json` `--limit` `--domain` `--mode` | cmdSearch:815 | 0/1 [实测 0] |
| `memory` | 见 A.2 | cmdMemory:929 | 裸命令 3 [实测] |
| `skills` | 见 A.2 | cmdSkills:1019 | 裸命令 1 [实测] |
| `canary` | `--self-test` \| `--transcript` `--json` | cmdCanary:1224 | 0/1 [实测 0] |
| `internal` | 见 A.2 | cmdInternal:1463 | 裸命令 1 [实测] |
| `machine` | 见 A.2 | cmdMachine:33(p5) | 裸命令 3 [实测] |
| `status` | `--json` | cmdStatus:1284 | 0/1 [实测 0] |
| `audit` | `--json` `--tool` `--limit` | cmdAudit:1313 | 0/1 [实测 0(缺日志)] |
| `gc` | `--json` `--dry-run` | cmdGC:1382 | 0/1 [实测 0] |
| `export` | `--json` `--out` `--skip-tests` | cmdExport:1407 | 0/1(未实跑,重) |
| `session` | 见 A.2 | cmdSession:65(p5) | 裸命令 3 [实测] |
| `cas` | 见 A.2 | cmdCAS:201(p5) | 裸命令 3 [实测] |
| `bundle` | 见 A.2 | cmdBundle:346(p5) | 裸命令 3 [实测] |
| `conflict` | 见 A.2 | cmdConflict:468(p5) | 裸命令 3 [实测] |
| `sync` | 见 A.2 | cmdSync:572(p5) | 裸命令 3 [实测] |
| `update` | 见 A.2 | cmdUpdate:44(p6) | 裸命令 3 [实测] |
| `self` | 见 A.2 | cmdSelf:72(p6) | 裸命令 3 [实测] |
| `mcp` | 见 A.2 | cmdMCP:16(mcp.go) | 裸命令 3 [实测] |
| 其他任意名 | — | default | **3** NOT_IMPLEMENTED [实测 frobnicate=3,`--version`=3] |

全局参数:`--root PATH` / `--root=PATH`(extractRoot:40,**必须前置于命令名**;`--root` 后无值时该 token 被当命令名 → rc=3 [实测];`hub --root version` 会把 `version` 当 root 值 → usage rc=1 [实测])

## A.2 子命令(61 个)

**project**(cmdProject:287;裸命令 rc=1 usage [实测],非 3)
| 子命令 | 参数 | 退出码 |
|---|---|---|
| `new <name>` | 位置参数恰好 1 | 0/1 [实测 0] |
| `list` | 无 | 0/1 [实测 0] |
| `status <name>` | 位置参数恰好 1 | 0/1 [实测 1 项目不存在] |
| `adopt <path>` | `--name` `--dry-run`(splitFlags 前置,两种顺序皆可) | 0/1 [实测 1 权限] |
| `archive <name>` | `--json` | 0/1 [实测 0] |
| 未知 | — | 3 [实测] |

**path**(cmdPath:388;裸命令 rc=1 [实测])
| `resolve` | 无 | 0 [实测] |
| `check` | `--kind` `--path` | 0/1(REJECT)[实测 0 / 1] |
| 未知 | — | 3 |

**backup**(cmdBackup:478;裸命令 rc=1 [实测])
| `list` | 无 | 0/1 [实测 0] |
| `restore` | `--from` `--to KIND:PATH` | 0/1 [实测 0] |
| 未知 | — | 3 |

**integration**(cmdIntegration:546;裸命令 rc=3 [实测])
| `list` | 无 | 0/1 [实测 1 缺 manifest] |
| `verify` | 无 | 透传 integration.Verify 的 rc(0/1)[实测 1] |
| `plan <id>` | 位置参数 | 透传 integration.Plan rc [实测 1] |
| `stage <id>` | 委托 updateStage(p6) | 0/1 |
| `apply <id>` | `--json` `--dry-run`,委托 updateApply | 0/1 |
| `activate <id>` | **同 `apply` 完全同一函数**(cli.go:577-581) | 0/1 |
| `deactivate` | `--json`;无 current → 1 [实测 1] | 0/1 |
| 未知 | — | 3 |

**knowledge**(cmdKnowledge:617;裸命令 rc=3 [实测])
| `index` | `--rebuild` `--json` | 0/1 [实测 0] |
| `search <query>` | `--json` `--limit N` `--domain knowledge\|docs\|all`(手写解析) | 0/1 [实测 0] |
| `embed` | `--json` `--limit N` `--rebuild` | 0/1 [实测 0(:8912 在线)] |
| 未知 | — | 3 |

**memory**(cmdMemory:929;裸命令 rc=3 [实测])
| `list` | `--json` | 0/1 [实测 0] |
| `seal` | `--verify` `--json`(verify 有 drift → 1) | 0/1 [实测 seal 0 / verify 无记录 1] |
| 未知 | — | 3 |

**skills**(cmdSkills:1019;裸命令 rc=1 usage [实测],非 3)
| `list` | `--json` `--scope M/H/A` `--duplicates` | 0/1 [实测 0] |
| `import` | `--from`(必填) `--into` `--dry-run` `--json` | 0/1 [实测 1 缺 --from] |
| `adopt` | `--from M/H/A/NAME` `--into`(必填) `--check` `--dry-run` `--json` | 0/1 [实测 --check 0] |
| `verify` | `--json`(有问题 → 1) | 0/1 [实测 0] |
| 未知 | — | 3 |

**internal**(cmdInternal:1463;裸命令 rc=1 usage [实测])
| `atomic-write` | `--target` `--size`(>0 必填) `--chunk-delay` `--kill-after` `--fail-verify` `--backup-dir` | 0/1 [实测 0;--fail-verify → 1] |
| `sweep` | `--dir`(必填) | 0/1 [实测 0,swept 1] |
| `current-activate` | `--target`(必填) `--health-fail` | 0/1 [实测 1] |
| `current-show` | 无 | 0(current ABSENT 也 rc=0)[实测 0] |
| `current-deactivate` | 无(absent 时幂等 rc=0)[实测 0] | 0/1 |
| `skill-import` | `--from`(必填) `--into` `--dry-run`(= `skills import` 无 --json 版) | 0/1 |
| 未知 | — | 3 [实测] |

**machine**(cmdMachine:33;裸命令 rc=3 [实测])
| `status` | `--json` | 0/1 [实测 0] |
| 未知 | — | 3 |

**session**(cmdSession:65;裸命令 rc=3 [实测])
| `append` | `--harness`(必填) `--kind` `--payload JSON\|-` | 0/1 [实测 0] |
| `seal` | `--harness`(必填) | 0/1 [实测 0] |
| `list` | `--harness` `--json` | 0/1 [实测 0] |
| `inbox` | `--json` | 0/1 [实测 0] |
| `import` | `--from`(必填) `--json` | 0/1 [实测 1 缺 --from] |
| 未知 | — | 3 |

**cas**(cmdCAS:201;裸命令 rc=3 [实测])
| `put` | `--from`(必填) `--name` `--expect-sha` `--json` | 0/1 [实测 0] |
| `get` | `--name` \| `--sha` `--out` | **0/1/4**(blob 未达 → 4 SYNC_PENDING)[实测 1 无 ref] |
| `verify` | `--json`(corrupt>0 → 1) | 0/1 [实测 0] |
| `status` | `--json` | 0/1 [实测 0] |
| `gc` | `--json`(report-only) | 0/1 [实测 0] |
| 未知 | — | 3 |

**bundle**(cmdBundle:346;裸命令 rc=3 [实测])
| `create` | `--repo`(必填) `--json` | 0/1 [实测 1 缺 --repo] |
| `verify` | `--bundle`(必填) `--repo` `--json` | 0/1 |
| `import` | `--bundle` `--repo`(必填) `--merge` `--json` | 0/1 |
| `list` | `--json` | 0/1 [实测 0] |
| 未知 | — | 3 |

**conflict**(cmdConflict:468;裸命令 rc=3 [实测])
| `record` | `--path`(必填) `--rebase` `--json` | 0/1 [实测 0] |
| `scan` | `--json`(conflicts>0 → **1**) | 0/1 [实测 0] |
| `find` | `--json`(发现文件 → **1**) | 0/1 [实测 0] |
| `backup` | `--json` | 0/1 [实测 0] |
| 未知 | — | 3 |

**sync**(cmdSync:572;裸命令 rc=3 [实测])
| `boundaries` | `--json` | 0/1 [实测 0] |
| `template` | `--out`(`.stignore*` → REJECT 1)[实测 1] | 0/1 [实测 0] |
| 未知 | — | 3 |

**update**(cmdUpdate:44;裸命令 rc=3 [实测])
| `check` | `--json` `--offline` | 0/1 [实测 1 缺 manifest] |
| `plan <id>` | `--json` `--offline` | 0/1 [实测 1 缺 id] |
| `stage <id>` | `--json` | 0/1 |
| `apply <id>` | `--json` `--dry-run` | 0/1 |
| `status` | `--json` | 0/1 [实测 0] |
| `history` | `--json` | 0/1 [实测 0] |
| `rollback` | `--to GEN` `--json`(失败 → 1) | 0/1 [实测 1] |
| 未知 | — | 3 |

**self**(cmdSelf:72;裸命令 rc=3 [实测])
| `update` | `--json` `--offline` | 0/1 [实测 1 缺 manifest] |
| 未知 | — | 3 |

**mcp**(cmdMCP:16;裸命令 rc=3 [实测])
| `serve` | `--audit PATH` `--no-audit` | 透传 mcp.ServeStdio |

## A.3 函数清单(47,按行数降序)

cli.go(27):cmdSkills 203 · cmdInternal 135 · cmdKnowledge 124 · cmdSearch 113 · cmdProject 93 · usage 86 · cmdMemory 84 · Run 72 · cmdBackup 67 · cmdAudit 64 · cmdCanary 56 · cmdReindex 52 · cmdWrite 50 · cmdExport 48 · cmdIntegration 43 · cmdPath 38 · splitFlags 24 · integrationDeactivate 24 · cmdStatus 24 · cmdGC 22 · extractRoot 17 · cmdInit 16 · cmdDoctor 13 · resolve 8 · joinTarget 6 · verdictExport 6 · errExit 1
p5.go(8):cmdCAS 144 · cmdSession 135 · cmdBundle 121 · cmdConflict 103 · cmdSync 78 · cmdMachine 31 · short 9 · encodeJSON 5
p6.go(11):updatePlan 41 · updateApply 38 · updateStage 37 · updateStatus 36 · updateCheck 30 · cmdUpdate 27 · updateHistory 26 · updateRollback 26 · selfUpdate 25 · extractFlags 23 · cmdSelf 15
mcp.go(1):cmdMCP 30

---

# C. 冗余清单(带位置 + 兼容性影响)

> 全部建议均标注兼容性影响。**兼容性影响=无** 者可直接做;标注 rc/文案变化者需用户批准(铁律:不改命令名/参数语义/退出码 0/1/2/3/4)。

| # | 冗余模式 | 位置(逐对) | 次数 | 统一方案 | 兼容性影响 |
|---|---|---|---|---|---|
| C1 | 手写「flags 可跟在位置参数后」解析循环 | cli.go:657-684(knowledge search)· cli.go:821-853(search)· cli.go:1317-1345(audit)· cli.go:1411-1426(export)· p6.go:20-42(extractFlags)· cli.go:262-285(splitFlags)· cli.go:40-56(extractRoot) | **7 套**手写解析器 | 抽一个 `flagscan` 小工具:`known(map[string]bool 值/布尔)` → (vals, pos, unknown→error);保留各命令现有报错文案与 rc | **无**(若保持错误文案/rc 逐字一致);若顺手让未知参数统一报错 → 影响 rc(见 D2/D3),需批准 |
| C2 | `--limit` 的 Atoi + 双分支(`--limit N` / `--limit=N`)+ 两条 `invalid --limit %q` 文案 | cli.go:661-675 · cli.go:825-839 · cli.go:1326-1340 | 3 份逐字复制(`invalid --limit` 共 6 行) | 由 C1 的解析器统一产出 | 无(文案不变) |
| C3 | `--domain` 校验三元组(switch 白名单 + `invalid --domain %q (want knowledge\|docs\|all)`) | cli.go:690-695 · cli.go:753-758 · cli.go:859-864 | 3 | 抽 `validateDomain(s) error` | 无 |
| C4 | 内联 JSON 输出块 `enc := json.NewEncoder(os.Stdout); enc.SetIndent("","  "); enc.Encode(v)` | cli.go 19 处(370,608,641,702,728,789,917,952,977,1001,1044,1070,1107,1144,1183,1200,1271,1357,1437)+ p6.go 8 处(100,135,177,215,250,287,314,341) | **28**(p5 已全部用 `encodeJSON`,16 处调用) | 提升 p5.go:27 的 `encodeJSON` 到包级并全量替换 | **有**:cli.go:1359(cmdAudit)与 cli.go:1439(cmdExport)检查 `Encode` 错误并 `return 1`,encodeJSON 忽略错误 → 必须保留带错误检查的变体(`encodeJSONE(v) error`),否则 stdout 关闭时 rc 由 1 变 0 |
| C5 | `w := io.Writer(os.Stdout); if *jsonOut { w = io.Discard }`(JSON 时抑制人读输出) | cli.go:360-363(archive)· 1093-1096(skills import)· 1173-1176(skills adopt)· 1241-1244(canary self-test)· 1265-1268(canary transcript) | 5 | 抽 `humanWriter(w io.Writer, jsonOut bool) io.Writer` | 无 |
| C6 | 裸命令族 `NOT_IMPLEMENTED: hub X (subcommands implemented so far: …)` + rc=3 | cli.go:549,620,932 · p5.go:35,67,203,348,470,574 · p6.go:46,74 · mcp.go:18 | 12 | 抽 `bareFamilyNotImplemented(family string, done []string) int` | 无(逐字保留文案) |
| C7 | 族内 default `NOT_IMPLEMENTED: <family> %s` + rc=3 | cli.go:376,422,541,585,737,1009,1218,1594 · p5.go:60,196,341,463,567,646 · mcp.go:42(p6 用变体文案 67,83) | 15(+p6 变体 2) | 抽 `subNotImplemented(family, sub string) int` | 无;p6 的两处文案与其余不同(带 `(unknown subcommand)`),统一前须确认 gate 不断言该文案 |
| C8 | `if err != nil { errExit(err); return 1 }` 三连 | 全包 53 处(cli 25 / p5 20 / p6 8) | 53 | **不建议**为减行而消解:每处语义(哪个 err、哪个 rc)必须显式;可保留 | 无(不动) |
| C9 | 手写 tmp+rename 原子写(绕过 atomicio) | p5.go:261-274(cas get --out)· p5.go:621-642(sync template --out) | 2 | 复用 `atomicio.Write`(已有 flock/fsync/校验/备份) | **有**:atomicio 会写备份、权限取 0600 系;现 cas get 产 0444 只读文件、sync template 产 0644。改后文件权限/备份目录内容变化(外部可见)→ 需批准 |
| C10 | 相对路径→绝对路径(与 `joinTarget` 同语义) | p5.go:258-260 · p5.go:618-620(joinTarget 定义 cli.go:381-386) | 2 | 调 `joinTarget(r, p)` | 无(逐字同语义) |
| C11 | 哈希截短助手 | p5.go:651-659 `short()`(12 字符,空→"-")· cli.go:1122-1127 `sha8` 闭包(8 字符) | 2(阈值不同) | 合并为 `trunc(s, n)` | 无(各自阈值不变) |
| C12 | 双 JSON 输出约定:内联 encoder vs 包级 writer(`status.Write` / `gc.Write` / `machine.Write` / `synclayer.WriteJSON`) | cli.go:1299,1398 · p5.go:54,594 | 4 处用包级 writer,其余 45 处内联 | 属设计选择(包自带渲染),**不建议统一**;建议在 cli 包注释写明两种约定 | 无 |
| C13 | `integration activate` 与 `integration apply` 完全同函数 | cli.go:574-581(两 case 同一 `updateApply` 调用) | 1 | 合并为 `case "apply", "activate":` 并保留注释 | 无(行为已完全相同) |
| C14 | `internal skill-import` 与 `skills import` 重复 | cli.go:1572-1592 vs cli.go:1080-1111 | 1 | 让 internal 版委托同一实现(见 F5) | 无(保持无 --json 的旧输出) |
| C15 | `internal current-*` 与 `integration deactivate` / `update status` 语义重叠 | cli.go:1548-1571 vs cli.go:592-615 vs p6.go:238-273 | 1 族 | 保留 internal(测试钩子),在注释标注「gate 用,勿删」 | 无 |

**统一参数验证可行性结论**:可行,且是低风险高收益(消 7 套手写解析器 → 1 套)。前提是逐字保留现有错误文案与 rc;`extractFlags`(p6)的「未知 flag 静默忽略」语义**不能**被统一实现继承(见 D2),迁移 p6 时必须显式改为报错,而这会改变外部行为 → 单独标 REQUIRES_USER_APPROVAL。

---

# D. 缺陷

| ID | 级别 | 位置 | 问题(含实证) | 建议处置 |
|---|---|---|---|---|
| D1 | **High** | `extractFlags` p6.go:35-36;消费方 `updateApply` p6.go:199-236、`updateStage`、`updateRollback`、`updateCheck`、`selfUpdate`、`integrationDeactivate` | 未知 flag 走 `case strings.HasPrefix(a,"-"):` 注释「ignore」,**静默丢弃**。实证:`hub update status --jsonx` → rc=0 打印人读输出(JSON 请求被无声忽略);`hub update apply superpowers --dryrun` → 进入 EXECUTE 路径(报 manifest 缺失,证明 `DryRun=false`)。即 **拼错的 `--dry-run` 会让 15 步激活事务按真实执行对待**,且该族正是唯一带用户数据风险的写路径(update/transaction.go:309 applyExecute) | 修复:未知 `-` 前缀参数 → 打印 `unknown flag %q` + usage,rc=1。**兼容性影响:有** — 现在 rc=0/EXECUTE 的拼错调用变 rc=1;需用户批准(属安全侧收紧,命令名/参数语义/退出码集合均不变,只把误用从静默变报错)。同一修复顺带解决 `--json` 拼错静默降级 |
| D2 | **Medium** | `cmdSearch` cli.go:821-853;`cmdKnowledge` search cli.go:657-684 | 末尾悬挂的取值型 flag 被当查询词。实证:`hub search --limit` → rc=0,以字面量 `--limit` 为查询词返回向量命中(用户看不到任何用法错误);`hub search --domain --json` → `--domain` 吞掉 `--json`,查询词为空 → 报 usage rc=1(错误信息与实际原因不符) | 修复:取值型 flag 缺值 → `--limit requires a value` rc=1(与 `cmdAudit` cli.go:1341-1343 已有的「unexpected argument → rc=1」一致)。**兼容性影响:有**(该边界从 rc=0 搜索变 rc=1);需批准 |
| D3 | **Medium** | `cmdCAS` get p5.go:257-276 | `--out` 走手写 tmp+rename,**无备份、无策略校验**(不经 `domain.CheckWritePath`),且可覆盖已存在文件。实证:对已存在目标 `cas get --out` 直接覆盖,`hub/var/backup` 未新增任何条目,产物权限 **0444**(只读,后续写入会 EACCES)。对比 `hub write`(cli.go:464)与 `hub backup restore`(cli.go:531)都带备份与策略校验 | 修复:复用 `atomicio.Write`(带 BackupDir/BackupRel),权限与 `write` 对齐;策略校验是否施加需产品判断(允许写 root 外是既有行为)。**兼容性影响:有**(产物权限 0444→0600 系、多出备份文件、新增 REJECT 路径);需批准。若只加备份不改权限,影响面最小 |
| D4 | **High(安全边界,建议保留命令)** | `cmdInternal` current-activate cli.go:1517-1547 | 该入口直接 `gen.TryActivate(target, health)`,health 仅校验「目录存在」+ 可选注入,**完全不查 approval marker**;而 `update.Apply` 必须有 `scope="activate"` 的审批标记才执行(transaction.go:253-278,实证:无标记 → dry-run blocked `REQUIRES_USER_APPROVAL`)。即 `hub internal current-activate --target <releases/gen>` 是**绕过激活审批的完整激活原语**,且在 `--help` 中完全未列出(STATE.md:124 已列为已实现)。MCP 侧无暴露(22 个 `hub_*` 工具无一触 gen),故风险面限于本机 shell | 保留(它是 P2 激活不变量的唯一测试钩子,见 F3),但:①在 `--help` 与命令注释中显式标注「测试钩子,绕过审批,勿用于生产」;②建议加环境门(如 `HUB_ALLOW_TEST_HOOKS=1` 才接受 `--health-fail`/激活)。**兼容性影响:有**(加门会改变 gate 脚本调用条件);REQUIRES_USER_APPROVAL |
| D5 | **Low(可维护性)** | `cmdKnowledge` search cli.go:654、`cmdSearch` cli.go:818、`cmdReindex` cli.go:749 | 局部变量 `domain` 遮蔽同名导入包 `hub/internal/domain`(cli.go:21 导入)。当前可编译(遮蔽处之后不再用该包),但任何后续在遮蔽作用域内加 `domain.Kinds()` 的改动都会编译失败/误读 | 精简:改名 `dom`/`domainF`。兼容性影响:**无** |
| D6 | **Low** | `usage()` cli.go:58-143 vs 代码 | 帮助文本缺 8 个子命令 + 5 个参数(逐条见下表) | 补文档。兼容性影响:**无**(纯文本;若有 gate 逐字比对 help.txt 需同步该基线,`hub/var/tmp/phase05/gate-live/help.txt` 是历史快照,勿动) |
| D7 | **Low** | 族命令根解析顺序:cmdProject:292、cmdPath:393、cmdBackup:483、cmdSkills:1024、cmdMachine:38、cmdSession:70、cmdCAS:206、cmdBundle:351、cmdConflict:473、cmdSync:577 | `resolve()` 在子命令校验**之前**;根不可用时,未知子命令报 `ERROR: hub root …` rc=1 而非 `NOT_IMPLEMENTED` rc=3(实证:根缺失时 `project bogus` → rc=1 根错误;根正常时 → rc=3)。P1 gate(91-p1-gate.sh:166)的裸命令清单不含这些族,故不违背断言,但「未知命令恒为 3」的直觉在族内不成立 | 保留(根解析优先是设计:所有族都需根)。建议在文档写明「族内未知子命令:根有效→3,根无效→1」。兼容性影响:**无**(不改行为,只补文档) |
| D8 | **Low** | `cmdInternal` current-deactivate cli.go:1560-1571 vs `integrationDeactivate` cli.go:592-615 | 同一动作两套实现,rc 语义不同:current 缺失时 internal 版 rc=0(幂等,`gen.Deactivate` 对不存在返回 nil),`integration deactivate` 版 rc=1。实证两者均确认 | 保留两者(一个测试钩子一个产品命令),注释互指,避免后续「统一」误伤。兼容性影响:**无** |
| D9 | **Low** | `cmdCAS` get p5.go:252-255 | 未给 `--out` 时把 blob 写 stdout,校验信息写 stderr(`OK sha256=…`),`os.Stdout.Write` 的返回错误被丢弃 | 保留(管道友好);建议检查写错误。兼容性影响:**无**(仅在 EPIPE 场景 rc 变化,需批准) |
| D10 | **Low** | `cmdSkills` list cli.go:1060-1068 | `--scope` 过滤在 `skillpipe.List` 之后做 O(n) 线性过滤,且 `filtered := []skillpipe.SkillInfo{}` 预分配缺失 | 精简(非必须)。兼容性影响:**无** |

## D6 明细:帮助文本 vs 实际参数定义(逐条 grep 验证)

帮助文本(`usage()` cli.go:64-136)记录 63 行命令;代码可调用入口 72 个。差异 8 个子命令 + 5 个参数,均经源码逐条比对(45 个 FlagSet 的参数集由脚本抽取,与 usage 文本逐行对照):

**帮助中完全缺失的子命令(8)**
1. `integration stage` — cli.go:571(STATE.md:124 已声明实现)
2. `integration apply` — cli.go:574
3. `integration activate` — cli.go:577
4. `integration deactivate` — cli.go:582
5. `internal current-activate` — cli.go:1517
6. `internal current-show` — cli.go:1548
7. `internal current-deactivate` — cli.go:1560
8. `internal skill-import` — cli.go:1572

**帮助中缺失的参数(5)**
9. `write --dry-run` — 定义 cli.go:432;帮助 cli.go:73 未列。实证 `write … --dry-run` → rc=0 输出 `DRY-RUN would write …`
10. `cas put --json` — 定义 p5.go:216;帮助 cli.go:110-111 未列。实证 rc=0 输出 JSON
11. `bundle import --json` — 定义 p5.go:410;帮助 cli.go:118 未列
12. `conflict record --rebase` — 定义 p5.go:481;帮助 cli.go:120 未列。实证 rc=0 写基线
13. `internal atomic-write --backup-dir` — 定义 cli.go:1476;帮助 cli.go:135 未列。实证 rc=0

**帮助/文案有、代码无**:0 处(反向核对 45 个 FlagSet + 手写解析器,无幽灵参数)。

**帮助中 rc 声明与代码一致性**:全部核对通过 —
`doctor (exit 0=pass 1=warn 2=block)` ↔ doctor.go:338-353 ✓;`status rc 0=健康含 doctor rc=1 稳态,1=不健康/根失败` ↔ cli.go:1303-1306 ✓;`gc rc 0=report ok,1=根/IO` ↔ cli.go:1393-1402 ✓;`knowledge embed endpoint down → rc=1` ↔ cli.go:723-726 ✓;`cas get 缺 blob → 4` ↔ p5.go:245-248 ✓;`conflict scan exit 1 on CONFLICT` ↔ p5.go:522-524 ✓;`conflict find` 帮助未声明 rc=1 但代码 p5.go:545-547 返回 1(**帮助缺一句**,并入 D6 第 14 条)。

**STATE.md 侧缺口(文档一致性,非代码缺陷)**:STATE.md:124 的「未实现(rc=3)」清单只列 裸 `mcp`/`--version`/`update`/`session`/`knowledge`/`integration`/`memory`;实测裸 `cas`/`bundle`/`sync`/`self`/`machine`/`conflict` 同样 rc=3,清单不全。

---

# E. 测试缺口(量化)

1. **包级覆盖 0%**:`internal/cli` 无任何 `_test.go`(4 文件 2654 行),是全仓最大的无测试包;全仓 `go test ./...` 30 包 ok,cli/main/version 三包缺席。
2. **未受测的入口面积**:72 个可调用入口、30 个 switch 分发点、127 个 case 标签、45 个 FlagSet、4 类退出码(0/1/2/3/4)的 361 个 return 站点(0×100 / 1×231 / 3×30 / 4×1)全部无 Go 级断言。
3. **唯一回归网是 shell gate,且不在 Git 内**:`git ls-files hub/var` = 0 → `hub/var/log/acceptance/**` 的 gate 脚本(91-p1-gate.sh、92-p2-gate.sh、17-superpowers-staging.sh 等)**全部未入库**。即:当前对 CLI 外部行为的验收基线只存在于本机运行态目录,换机/清目录即失去回归保护。
4. **零覆盖的高风险路径(按风险排序)**
   - `internal current-activate`:激活不变量(health 失败必须「current 不变」)只有 `gen` 包单测(gen_test.go:85),CLI 层无。
   - `update apply/rollback`:15 步事务、审批门、`--dry-run` 语义在 CLI 层无断言;D1 的静默忽略 flag 缺陷正落在此,长期无测试所以未被发现。
   - `cas get` 的 rc=4 SYNC_PENDING 分支(p5.go:245-248):全仓唯一 exit-4 出口,无 Go 测试。
   - `write`/`backup restore` 的策略拒绝(`REJECT`)+ 备份联动:无 Go 测试。
   - 7 套手写参数解析器的边界(D2)全部无测试。
5. **建议的最小测试集(阶段⑥落点,按性价比)**
   - `cli_test.go`:`Run(args)` 表驱动断言「命令名 → rc」全 72 入口(纯 rc 断言即可,不测文案),把 A 节清单固化为兼容性基线。
   - 参数解析单测:`splitFlags`/`extractFlags`/`extractRoot` 边界(悬挂 flag、`--x=y`、未知 flag)——直接锁 D1/D2 修复后的语义。
   - `cas get` rc=4 与 `--out` 行为(含权限/备份)快照测试。
   - 把 gate 脚本纳入 git(移入 `hub/integrations/` 或 `hub/acceptance/`),使验收基线可迁移——**属仓库结构调整,REQUIRES_USER_APPROVAL**。

---

# F. 删除候选(带证明;证明不足者判保留)

| # | 候选 | 行数 | 证明过程 | 结论 |
|---|---|---|---|---|
| F1 | `internal atomic-write`(cli.go:1469-1499)+ `atomicio.Options{KillAfter,FailVerify,ChunkDelay}`(atomicio.go:24-26,116,156-164) | 31 + 钩子 | 调用者全树 grep:Go 侧**零调用者**(仅 atomicio_test.go:87,126 用 FailVerify/ChunkDelay,**KillAfter 无任何 Go 调用者**);外部调用者只有 `hub/var/log/acceptance/phase01/91-p1-gate.sh:126,134`(未入库)与历史验收日志;`docs/USAGE.md:97` 明文记录;STATE.md:124 声明已实现。它是**唯一能触发「写到一半 SIGKILL」崩溃一致性验证**的入口(`hub gc`/`write` 都不暴露 KillAfter) | **保留,禁止删除**。属测试故障注入工具(证据:参数名自述 `--kill-after N … (test hook)`、`--fail-verify … (test hook)`,atomicio.go:24-26 注释「test hook」)。处置:补进 `--help`(D6)+ 建议加环境门(D4 同批)。删除会摧毁 P1 崩溃一致性验收 |
| F2 | `internal sweep`(cli.go:1500-1516) | 17 | 全树 grep:`atomicio.Sweep` 的生产调用者是 `gc.go:219` 与 `doctor.go:212`(已入库,功能覆盖 hub/var/tmp 孤儿清理);CLI 入口零 Go 调用者、零 MCP 工具暴露(22 个 `hub_*` 无 sweep)、无 systemd/cron、tracked 树内无脚本调用;仅 `91-p1-gate.sh:131,150`(未入库)+ USAGE.md:98 + STATE.md:124 | **弱删除候选 → 判保留**。功能与 `hub gc` 重叠,证明「无生产调用者」成立,但「无外部兼容依赖」不成立:USAGE.md(入库文档)+ STATE.md 声明 + P1 gate 断言 rc=0 三处依赖。删除需同步改文档并重跑 P1 gate → 收益 17 行,风险跨验收链,不划算。处置:保留,注释标注「= atomicio.Sweep 的 gate 入口,生产走 hub gc」 |
| F3 | `internal current-show` / `current-deactivate`(cli.go:1548-1571) | 24 | 语义重叠对象:`update status`(p6.go:238)报 current,`integration deactivate`(cli.go:592)执行移除且带 `--json`。调用者:`phase02/17-superpowers-staging.sh:85-92`、`92-p2-gate.sh:85`(均未入库);tracked 树内零调用者;MCP 无暴露;STATE.md:124 声明 | **保留**。是 P2「激活结束必须无 current」不变量的直接探针,且与 `integration deactivate` 的 rc 语义有意不同(D8:幂等 0 vs 缺失 1),合并会破坏 gate 断言 |
| F4 | `internal current-activate`(cli.go:1517-1547) | 31 | 同 F3 调用者集合;`gen.TryActivate` 另有 gen_test.go:85 覆盖 | **保留**(gate 唯一入口),但必须配 D4 的审批旁路告警/环境门 |
| F5 | `internal skill-import`(cli.go:1572-1592) | 21 | 与 `skills import`(cli.go:1080)同调 `skillpipe.Import`,仅少 `--json`;调用者 `92-p2-gate.sh:65,67`(未入库);tracked 树内零调用者;MCP 无暴露 | **弱删除候选 → 判保留 + 去重(C14)**:让 internal 版委托 `skills import` 的实现,消 15 行重复,行为逐字不变。直接删除会破 P2 gate 断言 |
| F6 | `verdictExport`(cli.go:1456-1461) | 6 | 单点调用(cli.go:1452);无外部依赖 | **保留**(可读性),不列为删除项 |
| F7 | `encodeJSON`(p5.go:27-31) | 5 | 16 处调用,全在 p5 | **保留并提升为包级**(C4),不是删除 |
| F8 | 「internal 隐藏命令」总体审查结论 | — | 见下 | — |

## F8. 专项结论:`internal atomic-write` / `internal sweep` 是不是隐藏 CLI?

**是内部测试工具,不是隐藏业务命令。** 逐条证据:

1. **不存在 `WriteFaultProbe` 符号**(全树 grep 无此标识符)。等价物是 `atomicio.Options` 的三个字段,源码注释自述 `// test hook:`(atomicio.go:24-26),实现点:`FailVerify` → atomicio.go:116 强制校验失败;`KillAfter` → atomicio.go:156-158 写完 N 字节后 `syscall.Kill(SIGKILL)` 自杀;`ChunkDelay` → atomicio.go:163-164 分片间 sleep。
2. **CLI 入口只有 6 个 internal 子命令**(cli.go:1469-1592),其中 `atomic-write`/`sweep` 是纯薄封装:不新增任何业务逻辑,分别直调 `atomicio.Write` / `atomicio.Sweep`,参数名自述 test hook。
3. **调用者全树普查**:Go 生产代码零调用者;MCP 22 个工具零暴露;tracked 仓库内零脚本调用;唯一调用者是**未入库**的 `hub/var/log/acceptance/phase01/91-p1-gate.sh`(atomic-write 的 kill-after 崩溃注入 + fail-verify rc=1 + sweep rc=0)与 `phase02/92-p2-gate.sh`(skill-import 冲突门 + current-activate 健康注入),以及 `phase02/17-superpowers-staging.sh`(current-* 演练)。
4. **`sweep` 有生产等价物**:`gc.go:219`、`doctor.go:212` 已在生产路径调用 `atomicio.Sweep`,CLI 版仅用于 gate 直接验证 sweep 原语。
5. **`KillAfter` 只经 CLI 可达**(atomicio_test.go 未用),即该测试钩子**是 P1 崩溃一致性验收的唯一载体**——删命令 = 删验收能力。
6. **风险与建议**:`--kill-after`/`--fail-verify`/`--health-fail` 与「绕过审批激活」存在于交付二进制中,任何本机用户可调用;`--help` 只列 2/6 个 internal 子命令(STATE.md:124 列全 6 个)。建议(需批准):`--help` 补齐 6 个并标「test hooks / 勿用于生产」;用环境变量门控注入类参数与 `current-activate`。

---

## 优先级汇总

- **Critical:0**(本包无直接数据销毁缺陷;D3 的无备份覆盖是唯一带数据损失面的项,定 High/Medium 之间,列 High 侧)
- **High:2** — D1(update 族静默忽略未知 flag,`--dryrun` 拼错即真执行 15 步激活事务)、D4(`internal current-activate` 绕过激活审批标记)
- **Medium:2** — D2(悬挂 flag 变查询词,静默返回结果)、D3(`cas get --out` 覆盖无备份 + 0444 权限)
- **Low:6** — D5 变量遮蔽 `domain` 包、D6 帮助缺 8 子命令/5 参数、D7 族内未知子命令 rc 依赖根有效性、D8 current-deactivate 双实现 rc 不一致、D9 stdout 写错误丢弃、D10 `--scope` 过滤
- **精简主线:C1+C2+C3(7 套参数解析器 → 1 套)、C4(28 处内联 JSON 块 → 包级助手,保留错误检查变体)、C6+C7(27 处 NOT_IMPLEMENTED 文案 → 2 助手)、C9/C10(2 处手写 tmp+rename → atomicio)**;全部标注兼容性影响,其中 C9 与 D1/D2/D3 的修复需用户批准。
