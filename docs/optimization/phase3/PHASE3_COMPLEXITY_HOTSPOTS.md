# PHASE3_COMPLEXITY_HOTSPOTS — 复杂度热点排序(2026-12-18,PHASE 3A 任务 5)

测量口径:本次实测,函数行跨(声明行→闭合行,人工剔除单行函数虚增)+ 嵌套深度 + 分支计数(if/for/case/switch),脚本见执行记录。行数不是排名依据,「嵌套×分支×可测性」综合定级。

## 量化表(非测试,Top 20)

| 函数 | loc | 嵌套 | 分支 | 定级与理由 |
| --- | --- | --- | --- | --- |
| doctor.Run(doctor.go:60) | 320 | 6 | 77 | **P2**:全仓最大,29 检查内联,单测粒度为零;检查间无共享状态,拆分安全度高(→提案 R-05) |
| session.Import(session.go:420) | 162 | 7 | 32 | **P1 关联**:嵌套最深,冲突分支与正常路径缠绕;P2-1(正常路径 manifest `_ =`)正是缠绕处漏修的直接后果(→REMAINING) |
| session.Seal(session.go:176) | ~55 | 3 | 8 | **P1-1/P1-2 本体**:编号复用销毁数据 + 无锁竞态(→REMAINING,修复属 D 级需授权) |
| mcp.toolsOps(tools.go:457) | 174 | 7* | 17 | **P3**:嵌套来自 handler 闭包,注册表形态,线性可读,判不拆(tools/list 字节序契约) |
| cli.cmdCAS(p5.go:190) | 171 | 4 | 36 | **P3**:子命令 switch 平铺,每 case 独立,rc 基线锁死;拆=按 case 提取 helper,收益中风险低(→R-08) |
| cli.cmdSkills(cli.go:1127) | 167 | 5 | 43 | **P3**:同上;孪生块已在 phase2 收编(runSkillImport) |
| kbindex.Index(kbindex.go:216) | 158 | 4 | 39 | **P3**:构建循环线性,SQL 拼接集中;sqlQuote 分叉是风险点(→D-33) |
| update.Rollback(transaction.go:762) | 153 | 4 | 32 | **设计内**:15 步事务,phase2 刚治理(拒绝面全显式);拆分会破坏事务线性可读性,判不拆 |
| skillpipe.Adopt(skillpipe.go:700) | 136 | 4 | 32 | **P2-10**:与 Import 的孪生块未提取(→D-11) |
| kbvec.Embed(kbvec.go:178) | 136 | 4 | 32 | **P3**:HTTP 循环+落库,线性 |
| cli.cmdInternal(cli.go:1523) | 136 | 4 | 28 | **P3**:测试钩子 switch,受保护,判不动 |
| cli.cmdSession(p5.go:56) | 133 | 5 | 31 | **P3**:同 cmdCAS 形态 |
| hubinit.Run(hubinit.go:68) | 128 | 5 | 29 | **P3**:目录清单线性;与 project git init 孪生(→D-03) |
| update.applyExecute(transaction.go:317) | 127 | 4 | 21 | **设计内**:15 步主链,步骤注释编号齐备,判不拆 |
| project.Archive(project.go:376) | 127 | 3 | 22 | **P2-8**:全文入内存(→REMAINING P2 组) |
| cas.Put(cas.go:99) | ~114 | 4 | 28 | **P2-3/P2-4**:固定 temp 名并发失败 + 尺寸门在读后(→REMAINING) |
| atomicio.Write(atomicio.go:40) | 112 | 3 | 28 | **健康**:线性模式,fan-in=12 的核心原语,seam 齐备,判不动 |
| export.Build(export.go:81) | 111 | 3 | 21 | **P2-5**:三个 exec 零超时(→REMAINING) |
| doctor.p6Checks(doctor_p6.go:18) | 109 | 5 | 21 | **P3**:检查表形态,与 Run 合并考虑(R-05) |
| conflict.Scan(conflict.go:184) | 103 | 4 | 23 | **P1-4 本体**:本机删除判定缺失(→REMAINING) |

\*toolsOps 嵌套 7 为闭包计数,非控制流嵌套。

## 分级汇总

- **P0:0 项**(两组深扫+探针均未发现无条件数据丢失/越权写入路径;shared 写口经 Roots/ValidateName/parseScope/safeUnder 构造,实测无遍历逃逸)。
- **P1:4 项**(全部来自 B 组,父代理探针复现,详见 PHASE3_REMAINING_ISSUES.md §P1;修复属 D 类,3A 不修)。
- **P2:12 项**(doctor.Run 粒度、doctor --fix 无锁、doctor.go:118 死守卫、session 两处吞错、cas Put 两项、export 超时、integration CWD 读取、conflict Find 吞错、project 内存放大、project .git 搬运、skillpipe 孪生块)。
- **P3:约 15 项**(CLI 解析多策略并存、cmdCAS/cmdSkills 平铺、sha8 注释漂移、cmdReindex 第二校验器、MCP limit 三样、update.atomicSwitch 纯委托壳、gc.TreeSHA 死 API、5 个单调用者壳、history-WARN 后缀 4 处等)。

## 判不拆清单(防「为拆而拆」)

update.Rollback / applyExecute(15 步事务线性)、mcp.toolsCore/Data/Ops(注册表字节序契约)、cli.cmdInternal(受保护钩子 switch)、atomicio.Write(核心原语)、gen 全部(18 行封顶)、doctor.Run 的**检查语义**(拆的是文件组织,不改判定顺序与文案)。
