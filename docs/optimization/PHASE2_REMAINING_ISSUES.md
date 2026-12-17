# PHASE2_REMAINING_ISSUES — 第二阶段未处理问题(截至第一批完成)

风险等级: P0=数据安全 / P1=正确性 / P2=可靠性 / P3=可维护性。明细与依据见 audit/0X-*.md。

## A. 第二批任务书已含(按任务书顺序)

1. ~~P0 skillpipe `filesUnder` 符号链接追链~~ **已修(第二批)**。
2. ~~P0 skillpipe `AdoptCheck` FromPath 零校验~~ **已修(第二批)**。
3. ~~P0 upcache `CloneAt` scheme 白名单~~ **已修(第二批)**。
4. ~~P1 skillpipe Import/Adopt 无回滚 + Adopt provenance~~ **已修(第二批)**;残余:正文全成功+provenance 写失败时技能暂时无记录,重试经 SKIP 刷新自愈(已测,见 FIX_REPORT 第二批 §3)。
5. ~~P1 cas.Put 去重仅比 size 不复验内容~~ **已修(第三批)**。
6. ~~P1 conflict.Scan 忽略 MachineID 错误~~ **已修(第三批)**。
7. ~~P1 kbvec.Search 不读 meta~~ **已修(第三批)**;已知局限:同维度异模型无法仅凭 dims 证明(meta 记录构建模型名,端点身份需 /props 类接口,未扩面)。
8. ~~P2 手写 tmp+rename 收编 atomicio~~ **已修(第三批)**:5 处收编+3 处注释保留并补 fsync(cas blob/p5 cas-get/p5 synclayer,原因=锁文件污染清单或工件目录、流式写)。
9. ~~P2 skillpipe 写 shared 不过 SharedContentGuard~~ **已修(第三批)**:守卫移至 domain,Import/Adopt 正文全过门,MCP 行为零变化。

## B. 第一批范围内主动延后(调用点吞错,函数本体已修)

1. P1 `recordApplyVerdict`(transaction.go:423)、`Rollback`(:783)、stage(:181)、`Deactivate`(:981)对 AppendHistory 的 `_ =` 吞错:历史写失败现在无感知(修复前是"静默清空",现在是"静默不追加")。需决策语义:历史是 Rollback 的功能依赖,建议关键化(至少 report.Detail 记录)。
2. P1 smoke 失败恢复三动作被吞(C-2:transaction.go:392/394/397):恢复失败仍记 ROLLED_BACK、Detail 失真、current 可指向 smoke 失败代。属"恢复失败报告成功"红线,应优先于第二批处理,因任务书第一批未列,记录待批。

## C. 任务书未列的审计发现(建议排期)

1. P0 doctor `--fix` 越界 sweep 用户数据(hub/+projects/ 每目录;违反 gc 白名单)。audit/03 Critical。
2. P0 session `Import` 分片冲突丢对端事件并标已摄取(数据永久不可达)。audit/02 Critical。
3. P1 `dirHash` 只哈希路径不哈希内容 + `snapshotUserData` 吞错("用户数据已保全"假阳性;任务书第一阶段点名,第二批任务书未列)。audit/01 C-4。
4. P1 `Rollback` 忽略 `--to` 参数;静默假成功;symlink 失败 `return result,nil` 假数据受损;硬编码 HOME。audit/01 H-1..H-4。
5. P1 gc 删 lock 文件(宣称保护)、清扫失败写成成功。audit/03。
6. P1 export 三 High(测试子命令吞错、输出吞写、manifest 自指哈希)。audit/02。
7. P1 session 索引无并发保护、manifest 零校验、WalkDir 吞错。audit/02。
8. P1 CLI `extractFlags` 静默丢未知 flag(拼错 --dry-run 进真实执行;修复改 rc,需用户批准)。audit/04 D1。
9. P1 CLI `internal current-activate` 绕过激活审批门(建议:接入 approval 检查 + help 列出)。audit/04 D4。
10. P2 atomicio.Sweep 无 mtime 门槛(并发写 temp 被删)。audit/06 M1。
11. P2 gen.Activate 无目录 fsync 不校验 target;current 切换双实现 temp 名冲突。audit/06 M4/M5。
12. P2 uplock.RemoveStale Probe→Remove 竞态(接线后修复)。audit/06 M6。
13. ~~P2 skillpipe 写 shared 不过 SharedContentGuard~~ **已修(第三批)**(=A9)。
14. P2 doctor p6 read-only 检查内写 var/backup 测试文件。audit/03。
15. P2 mcp 审计写失败仅 stderr;schema 拒绝零审计痕迹。audit/05 D-1/D-2。
16. P3 冗余提取(哈希 7→2、runSQL 收编、sweep 策略统一、porcelain 计数收编、CLI 解析器 7→1、JSON 输出块 28→助手、unquote 去重、LoadTable 合并)。
17. P3 删除候选执行(update.WriteJSON、gen.NewStagingID/NewStagingDir、pathsec.SafeJoin;条件项 gen.SweepOrphanLinkTemp、uplock.RemoveStale)。
18. P3 帮助文本补全(8 子命令+5 参数)、STATE.md rc=3 清单补全、mcp toolList 拆分、双重 REJECT 前缀。
19. P3 测试缺口补强(project.Archive 确定性、integration.Verify 四态、mcp 并发/ServeStdio、doctor --fix 路径)。
