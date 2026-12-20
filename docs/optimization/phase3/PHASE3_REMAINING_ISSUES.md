# PHASE3_REMAINING_ISSUES — 第三阶段未处理问题(截至 3B 完成)

等级:P0=数据安全 / P1=正确性 / P2=可靠性 / P3=可维护性。
**2026-12-18 更新:P1 组四项已修复(提交 8a54c91,RED→GREEN 见 FIX_REPORT);3B A 类七项已完成(提交 b3de95f)。以下保留 3A 原始记录。**

## A. 新发现 P1(4 项,已修复 ✅ 8a54c91,父代理逐条探针复现,修复属 D 类须授权)

1. **session.Seal 编号复用销毁封存数据**(session.go:190-203):编号=已封存文件数+1;存在编号空洞时(如分片被清理)`os.Rename` 静默覆盖既有 0444 分片,内容销毁(父探针:victim 分片 ev1 丢失,内容=新事件);随后 manifest 侧车 0444 EACCES → Seal rc=1 不可重跑,分片带上一代 manifest → 对端永久拒收(sha 不符)。
2. **Append×Seal 无共享锁**(Append flock 在 139-142,Seal 176-203 不参与):在途 Append 的 fd 跟随 inode,事件写进已封存分片 → manifest sha 与文件不符 → 该机器事件对对端永久不可达。(代码读证:Seal 全程无 flock;Append 只 flock open 分片)
3. **`hub gc` panic(cas 目录垃圾名)**(cas.go:83-85 BlobPath `sha[:2]` 无输入门 + cas.go:375 GC 收集任意文件名 + gc.go:274 消费):`touch shared/data/cas/ab/x && hub gc` → `panic: slice bounds out of range [:2] with length 1`(父探针实测 rc=2 panic)。shared 是 Syncthing 同步行,垃圾名可由对端投递。
4. **conflict.Scan 本机删除不可见**(conflict.go:236-251):本地哈希为空即整侧丢弃;父探针:record 后删除文件 → scan 报 **verdict=CLEAN, action=none**(单机场景,比片段的 CHANGED 更糟),删除完全隐形,同步将静默传播删除。

## B. 新发现 P2(**13 项**,明细与位置见 PHASE3_PACKAGE_REVIEW.md §0 表 + 热点表)—— 12 项闭环,残 1 项

> **2026-12-21 复核更正**:本节原写「12 项」而正文列举 **13** 项;原写「其余为判保留项」亦不准。逐项对代码复核后的真实分布:
> - **3E `cc5639e` 修 7 项**:cas Put 固定 temp、cas 尺寸门在读后、export 三 exec 零超时、integration compDir 读进程 CWD、conflict Find 吞 WalkDir、project Archive 全文入内存、skillpipe 孪生块提取。
> - **3F 修 2 项**:P2-9 Adopt 搬运 `.git`(`a401f05`)、doctor --fix 与 update 锁互斥 = R-13(`bc66c27`)。
> - **3C 修 2 项**:session.Import 正常路径 manifest `_ =` = P2-1(`69f2f04` 段,`TestImportManifestWriteFailureNoted`)、doctor.go:118 恒假守卫 = P2-A3(`c268e6d`,`TestStrayProjectsDirIgnored`)。
> - **3C 顺带**:`doctor.Run` 320 行拆为四域检查(`69f2f04`),行数问题闭环;**测试粒度未跟进**——四个检查函数至今零直接测试,全部 doctor 测试仍驱动整个 `Run`。
> - **残 1 项(现仍在)**:`session.List` 吞遍历错与分片哈希失败——`session.go` 的 `WalkDir` 回调对 `err != nil` 直接 `return nil`,`HashFile` 失败亦 `return nil`,损坏/不可读分片从列表里**静默消失**。修之需让 `List` 返回错误,会改 `hub session list` 的 rc 与输出(外部行为变更),按外部行为口径等用户拍板。

session Import 正常路径 manifest `_ =`(545)/ List 吞遍历错(294);cas Put 固定 temp 并发失败+永久阻塞(147-151)/ 尺寸门在读后(99-105,实测 1.2 GiB 分配);export 三 exec 零超时零 context(213/410/430);integration compDir=="" 读进程 CWD(plan.go:148-152,实测计数 15);conflict Find 吞 WalkDir 错(294-296);project Archive 全文入内存(451/475)/ Adopt 原样搬运 .git 含 hooks(227-262/344);skillpipe Import/Adopt 孪生块未提取(403-434 vs 741-761、439-476 vs 798-823);doctor.Run 320 行零测试粒度(60);doctor --fix 与 update 无锁互斥(78/190/211,实测写路径不重叠);doctor.go:118 死代码守卫(audit 03 D6 carryover,`&&` 恒假,杂散目录误 WARN)。

## C. P3 清单(约 15 项;R-01/02/03/04/07/09/23 已在 3B 完成 ✅ b3de95f;残项已在 3C/3D/3F + P3 收口批 43e368d/d926260/c2720d1/e3cd2d0 全部闭环 ✅)

CLI 解析多策略并存(4 套,分工文档化即可)、cmdCAS/cmdSkills 平铺、sha8 注释漂移(cli.go:148)、cmdReindex 第二 domain 校验器(865)、MCP limit 三样(226/389/403)、update.atomicSwitch 纯委托壳(710)、gc.TreeSHA 死 API(512)、5 个单调用者壳(root 三访问器/okText/short/dirExists/hexSHA)、history-WARN 后缀 4 处、Rollback 拒绝记录 4×6 行、hashx Hex 未收口 9 站、gitcmd 漏网 11 站、update tmp+rename 2 站、OverlayDir 双实现、generation.lock 三解析器、禁入清单三处编码、kbindex 双 runner、sqlQuote/sqlStr 分叉(风险 D)。

## D. 删除候选(7 项,✅ 3D 已执行 2c14c20;判保留 7 项维持)

okText、codeInternalError、rpcError.Data、PlanDocument.TargetCommit、LockComponent.ArchiveSHA256、ApprovalMarker.Signature → 删;gc.TreeSHA → 移入 gc_test.go。判保留:ClientInfo.Title、Entry.Children、SweepOrphanLinkTemp、RemoveStale、skillpipe 遗留根、协议版本列表、hasWindowsDrive。

## E. 遗留决策 6 项(NEXT_TASK_PROMPT phase2 版,本阶段复核后维持,不动)

mcp -32602 零审计痕迹 / kbvec 同维度异模型 / gc 默认真删 / 根解析先于子命令 rc=1 / export flat 名净化 / AGENTS.md 受保护。本阶段复核未发现新增安全问题。

## F. 流程偏差记录(如实)

3A 任务书要求「不自动提交」,但 hub 仓 post-commit hook + hub-sync-audit cron(用户基础设施,执行 AGENTS.md 同步铁律)把 3A 交付片段自动 commit+push 了(`fd5e876`/`8e67a50`/`9e636e3`)。内容全部为 docs/optimization/phase3/ 新增文档,零源码改动;未回滚(回滚=改写历史,更违规)。后续阶段提交纪律以本记录为准向用户报告。
