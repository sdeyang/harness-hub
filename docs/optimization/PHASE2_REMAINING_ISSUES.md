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

1. ~~P1 AppendHistory 调用点吞错(recordApplyVerdict/stage/Rollback/SelfUpdate)~~ **已修(第四批)**:统一辅助化,`WARN: history append failed` 进 Detail/stage Notes,消灭静默不追加(语义决策见 FIX_REPORT 第四批 §2)。
2. ~~P1 smoke 失败恢复三吞(C-2,"恢复失败报告成功"红线)~~ **已修(第四批)**:恢复失败 → `RECOVERY_FAILED`+显式 Detail;锁标记失败辅助化 WARN;健康路径零变化。

## C. 任务书未列的审计发现(建议排期)

1. ~~P0 doctor --fix 越界 sweep 用户数据~~ **已修(第五批)**:删除硬边界单一实现 gc.SweepTmp,doctor 复用;RED 实证修复前删 backup 证据/项目工作树文件。
2. ~~P0 session Import 分片冲突丢对端事件并标已摄取~~ **已修(第五批)**:来件落 `.conflict-<sha8>` 消歧副本+入索引,本机 sealed 零接触,note 消灭 "kept both" 假陈述。
3. ~~P1 dirHash 只哈希路径 + snapshotUserData 吞错~~ **已修(第四批)**:内容参与摘要(长度前缀防歧义)、遍历/读文件错误显式传播、absent/unreadable/真实变化三分。
3b. ~~P1 doctor 不存在/无法读取系统性混同(审计 03 D2)~~ **已修(第六批)**:dirProbe 三分,不可读 → warn 显式且无危险指令;检查项名与条数不变。
4. ~~P1 Rollback 忽略 --to;静默假成功;symlink 失败 return result,nil;硬编码 HOME~~ **已修(第七批)**:--to 校验生效、拒绝面全显式+FAILED 历史、切换失败返回错误、smokeEnv 取真实 HOME;目标目录 releases→staging 兜底(修漂移)。
5. ~~P1 gc 删 lock 文件(宣称保护)、清扫失败写成成功~~ **已修(第六批)**:删除集与 isLock 口径统一,清扫失败显式报错。
6. ~~P1 export 三 High~~ **已修(第六批)**:INVOCATION_FAILED+TestsUnavailable、工件写全传播+必需清单断言、MANIFEST 排除自身、src 缺失显式失败(含 vet/gofmt 工件文件名净化)。
7. ~~P1 session 索引无并发保护、manifest 零校验、WalkDir 吞错~~ **已修(第六批)**:session.lock LOCK_EX 包 Seal/Import、sha 与 manifest 声明比对不符即跳、遍历错误逐目录记 note。
8. ~~P1 CLI `extractFlags` 静默丢未知 flag(拼错 --dry-run 进真实执行;修复改 rc,需用户批准)~~ **已修(第八批,用户 blanket 授权)**:未知 flag → `unknown flag "--x"` + usage + rc=1;RED 实证打字错的 `--jsonx` 曾把 JSON 请求降级为人读输出 rc=0、`--dryrun` 曾让 15 步激活事务真跑。audit/04 D1。
9. ~~P1 CLI `internal current-activate` 绕过激活审批门~~ **已定性+文档化(第八批,audit 04 D4/C15)**:它是 P2 激活不变量唯一测试原语(gate 依赖,勿删),MCP 无路径可达 gen;usage 明标 TEST HOOK(绕过审批,仅 gate 用)+ current-deactivate 与产品命令 rc 语义差异(幂等 0 vs 报 1)双向交叉注释,禁止"统一"。
10. ~~P2 atomicio.Sweep 无 mtime 门槛~~ **已修(第七批)**:SweepMinAge=1h 包变量,Sweep 与 gc.sweepTmp 同门。
11. ~~P2 gen.Activate 无目录 fsync 不校验 target;current 切换双实现~~ **已修(第七批)**:AtomicSwitch 单一实现(随机 temp+fsync),Activate 校验 target,update 侧收编委托。
12. ~~P2 uplock.RemoveStale Probe→Remove 竞态~~ **已修(第七批)**:flock on fd + inode 复验(SameFile)后才删,竞态注入测试锁定。
13. ~~P2 skillpipe 写 shared 不过 SharedContentGuard~~ **已修(第三批)**(=A9)。
14. ~~P2 doctor p6 read-only 检查内写 var/backup 测试文件~~ **已修(第七批)**:syscall.Access(W_OK) 纯探测,零落盘。
15. ~~P2 mcp 审计写失败仅 stderr~~ **已修(第七批)**:Result 追加 WARNING(schema 拒绝零痕迹=D-2,按审计处置文档化保留:审计流语义=工具调用层)。
16. ~~P3 冗余提取~~ **已修(第八批)**:哈希→`internal/hashx` 微包(仅 Hex/File,严守最小方案);kbvec.runSQL 早已委托 kbindex.RunSQL(现场核实);sweep 策略=第七批 SweepMinAge;五份 `git -C` exec 包装收编 `internal/gitcmd`(特殊 exec 站点有意保留);CLI 手写解析循环 4 套收编 `flagscan`+`parseLimit`+`validateDomain`;JSON 输出 26 块收编 `encodeJSON`/`encodeJSONE`(cmdAudit/cmdExport 保 rc=1 契约);unquote 去重(manifest 委托 tomlmini.Unquote);LoadTable 现场核实单实现无重复。豁免记录:`bareFamilyNI`/`subNotImplemented` 不覆盖 p6 update/self 与根级族(文案逐字受 gate 约束)。
17. ~~P3 删除候选执行~~ **已修(第八批)**:grep 零调用者证明后删 update.WriteJSON、gen.NewStagingID/NewStagingDir、pathsec.SafeJoin(+其自测);gen.SweepOrphanLinkTemp、uplock.RemoveStale **判保留**(PHASE-06-HANDOFF 文档化为 doctor 回收路径/测试钩子,承担实际职责)。
18. ~~P3 帮助文本补全(8 子命令+5 参数)、STATE.md rc=3 清单补全、mcp toolList 拆分、双重 REJECT 前缀~~ **已修(第八批)**:usage 补 integration stage/apply/activate/deactivate、write --dry-run、internal 5 项(含 TEST HOOK 标注)、cas/bundle/conflict 参数注记;STATE.md rc=3 实测补全(cas/bundle/sync/self/machine/conflict)+ D7 语义注记;toolList 22 工具拆 toolsCore/toolsData/toolsOps(顺序与内容逐字不变,tools/list 字节一致);`reject()` 幂等前缀(消灭 REJECT: REJECT:)。
19. ~~P3 测试缺口补强~~ **已修(第八批)**:project.Archive 字节级确定性(mtime 扰动两遍同 sha)、integration.Verify 六面(SKIP/MISSING/OK/FAIL-commit/MODIFIED/MANIFEST_INVALID)、mcp 流式往返(5 行管道 4 响应+22 工具)+`onTools/call` 8 并发派发(-race 下审计 O_APPEND 零丢行)、doctor --fix 路径已由第五批 TestFixSweepStaysInWhitelist 覆盖(现场核实);另加 CLI rc 基线测试(39 入口钉死)与 flag 边界测试。
