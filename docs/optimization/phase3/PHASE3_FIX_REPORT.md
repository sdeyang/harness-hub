# PHASE3_FIX_REPORT — 第三阶段修复记录(2026-12-18)

## P1 专项(用户「批」授权,提交 8a54c91)

四项全部「探针转 RED → 最小修复 → GREEN」,四包 -race 干净:

1. **session.Seal 编号销毁数据**(P1-1):编号从「已封存数+1」改为「最高编号+1」,目标存在即拒(锁内判定)。
   RED:TestSealNumberingSurvivesGap(删 0001 后再 Seal,原实现覆盖销毁 0002 内容)。
2. **Append×Seal 竞态**(P1-2):Seal 纳入 Append 的 open-shard flock(同一 `.open-<mid>.jsonl.lock`)。
   RED:TestSealRespectsAppendLock(持锁时 Seal 原实现直接完成)。
3. **cas 垃圾名致 hub gc panic**(P1-3):cas.GC 非 64-hex 名进新增 `malformed` 诊断字段,不再流入 BlobPath;gc.collectCAS 加 ValidSHA 防御纵深。
   RED:TestGCRejectsMalformedBlobName + 端到端探针(touch shared/data/cas/ab/x && hub gc → 原 rc=2 panic,现 rc=0)。
4. **conflict 本机删除隐形**(P1-4):删除以 `absent` 哨兵参与三方判定,verdict=CHANGED,文案「local copy deleted: restore it, or accept the deletion with conflict record --rebase」。
   RED:TestScanLocalDeletionVisible(原实现 verdict=CLEAN)。

外部契约核查:gc --json 的 cas 键集不变(malformed 为 cas.GCReport 新键,空时 omitempty,真实根 16 断言全过);conflict --json 形状不变(verdict 枚举值不变,values 数组可含 "absent" 值);Seal 正常路径编号序列不变(无空洞时最高+1==计数+1)。

## 3B A 类七项(提交 b3de95f)

| 提案 | 内容 | 行为锁 |
| --- | --- | --- |
| R-01 | hashx.Hex 收口 9 站点 + export.hexSHA 壳内联 | 逐字同体;全量回归 |
| R-02 | gitcmd 收编 6 站点(status/doctor×3/export/transaction) | cmd.Dir 形态 3 站点按设计保留;调用方测试+全量 |
| R-03 | update generation.lock/history 入 atomicio(唯一 temp+fsync) | batch9 字节序/模式/追加锁 |
| R-04 | replayAdapter → integration.OverlayDir | 现值相同,消除漂移;transaction 测试 |
| R-07 | 删 root 三访问器/okText/short/dirExists(零调用者 grep 证明) | 编译即证明 |
| R-09 | trunc 注释修正(sha8 有意孪生) | 文档 |
| R-23 | kbvec.sqlStr → kbindex.SQLQuote(注入防线单一实现) | batch9 注入转义 5 例字节锁 |

过程记录:R-01 首轮 import 批处理误把 read_file 行号前缀写回 8 个文件 → `git checkout` 回滚,全程改用 patch 工具重做,构建恢复后 24 项补丁全过。

## 3C 复杂度治理(提交 69f2f04 / 5bc91ef / c268e6d,用户「你自己判断继续」授权)

- **R-05**:doctor.Run 320 行拆为 coreChecks/configChecks/hygieneChecks/knowledgeChecks(doctor_checks.go),Run 变调度器;域三连从 Go map 随机序钉为固定序(外部中性,注释说明);batch9 快照钉死 26 检查 name+status+顺序。
- **R-08**:cmdCAS/cmdSession/cmdBundle/cmdSkills 22 个 case 体提取为 run<Family><Sub>;default 传完整 args(首轮 args[0] 索引移位被 TestRcBaseline 当场抓获并修复)。
- **P2-1**:session.Import 正常路径 manifest 写失败进 rep.Notes(RED:TestImportManifestWriteFailureNoted)。
- **P2-A3**:doctor 杂散目录死守卫修正 existsDir→existsAny(RED:TestStrayProjectsDirIgnored,audit 03 D6 就此闭环)。

## 3D 删除候选执行(提交 2c14c20)

删 mcp.codeInternalError、rpcError.Data、update.TargetCommit/ArchiveSHA256/Signature(全 omitempty 从未赋值,线上文件零出现,JSON 兼容零影响);gc.TreeSHA 移入 gc_test.go。okText/short/dirExists/SysRoot 族/hexSHA 已在 3B 删。判保留 7 项(SweepOrphanLinkTemp/RemoveStale/ClientInfo.Title/Entry.Children/skillpipe 遗留根/协议版本列表/hasWindowsDrive)维持不动。

## 3E P2 可靠性批(提交 cc5639e,用户「进行下一步」授权)

七项 RED→GREEN:export 三 exec 超时(30s/15m/45m);cas Put 尺寸门前置(stat)+temp 唯一名(os.CreateTemp,batch10 并发 8 路+崩溃残留测试);integration compDir 空不再读进程 CWD(batch10 诱饵 CWD 测试);conflict Find 吞错转 partial-scan 上报;project Archive 流式(io.Copy + hashx.File);skillpipe 孪生块提取 compareSkillTrees/writeSkillTree(36 测试零改动)。
**挂起待授权**:P2-9 project Adopt 搬运 .git(remote URL/hooks 入共享树)——既有测试钉住 .git 复制,修复=外部行为变更(adopt 后 repo 无 git、doctor project-repo WARN),按任务书「改变外部行为须单独列出」等拍板。

## 3F 语义决策批(提交 a401f05 / 9cf3f0e / 0bb90df / bc66c27,用户「完成所有阶段,不等我回消息」blanket 授权)

- **P2-9 adopt 排除 .git**(a401f05):remote URL/凭证 include/可执行 hooks 属机器本地状态,projects/ 经 Syncthing 同步=泄露;copyTree/scanTree 跳过 .git,TestAdopt 契约更新为「不复制」,batch11 泄漏探针(私有 URL 全树搜索零命中),dry-run 文案与 usage 标注。外部行为变更已获授权。
- **R-11 MCP limit 统一**(9cf3f0e):argLimit 单点语义(负→默认、超 500 钳位、列表工具 0=全量);session_list/memory_list 新增 additive limit(默认全量,旧客户端零变化);工具名/数量不变。
- **R-12 generation.lock 解析器归一 gen**(0bb90df):gen/lock.go 唯一类型+IO,容忍 P2 components[] 与 P6 component{} 双 schema;update 保留别名与委托(导出面零变化、写入字节由 batch9 钉住);doctor p6 与 plan 内联解析删除;generation-consistency 由 stat 升级为真解析。batch11 双 schema+字节兼容测试。
- **R-13 doctor --fix 与 update 锁互斥**(bc66c27):活跃事务持锁时 --fix 变异整轮跳过 + fix-lock-coordination warn;RED 实证竞态,控制组验证 release 后恢复。

至此 3A 审计发现的全部问题(P0 22 项→二阶段清零、P1 4 项、P2 12 项、P3 精简、删除候选、C/D 语义决策)全部闭环,无遗留挂起。

## P3 残项收口批(提交 43e368d / d926260 / c2720d1 / e3cd2d0,用户「都做」)

- CLI:cmdReindex 第三份 domain 校验删除复用 validateDomain(输出逐字不变);四套 flag 解析策略分工写入注释并禁止新增第五套;rcbaseline 增补 reindex --domain bogus 用例。
- update:atomicSwitch 委托壳删除(3 调用点直调 gen.AtomicSwitch);historyAppendWarn 单点渲染 4 处 WARN 后缀;rejectRollback 收敛 4 段 6 行拒绝记录(文案与 history 字节不变)。
- kbindex:RunSQL/sqlite3 孪生 exec 收敛 runSQLCore(唯一差异 stdin 用 *string 表达)。
- D-07:hubinit 导出 HubIgnoredDirs/SharedIgnoredDirs 为禁入清单单一事实源,.gitignore 文件字节由列表生成(TestGitignoreBytes 钉死),doctor 两处校验消费之(isIgnoredPrefix),检查项名称与条数逐字不变。

至此 3A 审计的 P3 清单全部闭环(其余项已在 3B/3C/3D/3F 完成)。

## 未动(边界)

> **2026-12-21 更正**:本节原为 3B 版残留,曾把 3C/3D/3E/3F **已修**项(export 超时、cas Put 并发/尺寸门、integration CWD、project 内存/.git、skillpipe 孪生块、session Import 吞错、R-11/R-12/R-13、3C 拆分、3D 删除候选)列为「保留」,与本文件上方各节自相矛盾。按代码 grep 复核,上述项全部在位:export 三 exec 带 `context.WithTimeout`(`export.go:216` 30s / `:415` 15m / `:437` 45m)、cas Put 尺寸门前置(`cas.go:107` `os.Stat`)+ 唯一 temp(`cas.go:162` `os.CreateTemp`)、project Archive 流式(`project.go:467` `io.Copy` + `:489` `hashx.File`)、doctor 杂散目录守卫已 `existsAny`(`doctor_checks.go:55`)。

真正未动的只有 **6 项「遗留决策」**(记录不修,理由见 `optimization/NEXT_TASK_PROMPT.md` 遗留清单与 `PHASE3_REMAINING_ISSUES.md` §E):

1. mcp schema 层 `-32602` 拒绝零审计痕迹(审计流语义=工具调用层,改之变流语义)。
2. kbvec 同维度异模型仅凭 dims 不可证(meta 记模型名,端点身份需 `/props` 类接口,未扩面)。
3. `hub gc` 默认真删(F5 既定设计,gate 断言 `dry_run is False`,不宜改默认)。
4. CLI 根解析先于子命令校验(根不可解析 → rc=1 而非 rc=3,D7 设计内,STATE.md 已注记)。
5. export flat 工件名净化规则(`/`→`_`)与 gate 断言耦合,改名需同步 gate。
6. AGENTS.md 受保护,优化全程未触碰。
