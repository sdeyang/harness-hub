# PHASE3_REFACTOR_PROPOSALS — 精简方案(2026-12-18,PHASE 3A 任务 7)

每项含:问题/当前实现/文件函数/调用关系/精简理由/最小改动/行为影响/测试要求/回滚/风险/文件数。
分类:A=纯内部零外部行为;B=内部接口调整(调用者有限);C=可能触及 CLI/MCP/数据兼容;D=触及安全/事务/恢复/并发边界。
**C/D 不纳入普通精简批次,须单独授权。** 全部为方案,3A 未执行任何一项。

## A 类(3B 优先候选,按价值排序)

### R-01 hashx.Hex 收口落地(=D-01)
- 问题:phase2 建了 hashx 但 Hex 侧未收口,9 个非测试站点手写 `sha256.Sum256`+`hex.EncodeToString`。
- 实现/位置:project.go:479、mcp/sharedwrite.go:43,57、mcp/audit.go:33、memseal.go:51、kbvec.go:116,117、kbindex.go:149、skillpipe.go:290(逐字同体)。
- 调用关系:各站点仅本包内联使用;hashx 为叶子包(fan-out=0),加 import 无环。
- 理由:注入/摘要修改点分散;审计 07 B1 的收口意图未落地。
- 最小改动:各站点替换为 `hashx.Hex(x)`(净 -9 行);export.hexSHA 壳(D-28)一并内联删除。atomicio:124 属基础层自校验,替换为 hashx.Hex 亦可(atomicio→hashx 边新增,无环),3B 现场定。
- 行为影响:零(逐字同体)。测试要求:全量回归 + 受影响包 -race。回滚:单提交 revert。风险:A。文件数:8。

### R-02 gitcmd 漏网 11 站点收编(=D-02)
- 位置:status.go:61、doctor.go:225,242,245、export.go:213、update.go:492,1167,1218,1241、(project.go:68 与 hubinit.go:202 的 git init 孪生属 B 类,见 R-06)。
- 理由:9 处为 `git -C <repo> <args>` 捕获输出形态,与 gitcmd.Run 逐字同构;错误文案需现场逐字比对后收。
- 最小改动:逐站点比对 gitcmd.Run 语义(TrimSpace/stderr 折错)后替换;文案不一致的站点保留。
- 行为影响:预期零;错误文案差异是主要雷区,逐站点 RED 特征测试先行。测试:各调用方现有测试 + doctor/status 输出快照。回滚:逐站点提交。风险:A(文案站点降 B)。文件数:6。

### R-03 update 两处 tmp+rename 入 atomicio(=D-15)
- 位置:update.go:493-497(WriteGenerationLock)、update.go:573-577(AppendHistory)。
- 理由:固定 temp 名并发相撞、无 fsync;AppendHistory 是 Rollback 审计链依赖(phase2 批 1 刚治理过其内容语义)。
- 调用关系:两函数被 apply/stage/rollback/selfupdate 多点调用;update 已 import atomicio。
- 前置证明(片段已核):新增 atomicio temp 不被 doctor_p6/plan 的 staging 遍历消费;gc 白名单仅 hub/var/tmp,不波及 hub/var/integrations。
- 最小改动:两处改 `atomicio.Write`(保留 0644/0600 模式)。行为影响:temp 名从固定变随机(不可见面);崩溃残留回收由 Sweep 1h 门槛接管。测试:history/lock 现有测试 + 并发 Put 特征测试。回滚:单提交。风险:A(偏 D 边缘,因在事务链上——3B 中按 D 级流程走:先特征测试锁历史文件字节序)。文件数:1。

### R-04 OverlayDir 单一实现(=D-06)
- 位置:integration/plan.go:59(权威)vs update/transaction.go:601 replayAdapter 手工重算同一路径。
- 理由:布局漂移→adapter-replay 静默假阴性;update 已 import integration,一行改调用。
- 行为影响:零(当前两式同值,消除未来漂移)。测试:transaction step7 现有测试。回滚:单提交。风险:A。文件数:1。

### R-05 doctor.Run 按检查域分文件(=P2-A1)
- 问题:320 行/77 分支/29 检查内联,单测粒度为零。
- 最小改动:检查项按域拆到 doctor_p*.go 风格的注册表(每项 5-15 行函数),Run 仅顺序调度;检查名、顺序、文案、rc 语义逐字保持(27 PASS+2 WARN 基线是硬约束)。
- 行为影响:零(输出序不变)。测试:先写「检查名+级别序列」快照特征测试,再拆。回滚:多提交可逐段 revert。风险:A(量大,拆 3-4 提交)。文件数:4-6。

### R-06 project/hubinit git init 孪生收编(=D-03)
- project.go:68 与 hubinit.go:202 的 init 序列近同,但错误文案不同(用户可见)。收编会统一文案 → **B 类**,需逐字确认哪些文案被 gate/文档钉住。文件数:2。

### R-07 壳层清理(=D-24/25/26/27/28)
- 删 root.SysRoot/SharedRoot/ProjectsRoot(0 调用)、mcp.okText(0 调用)、p5.short 内联、integration.dirExists 内联、export.hexSHA 内联(并入 R-01)。全部 A 类,逐文件独立提交,各带零引用证明。文件数:5。

### R-08 CLI 平铺 switch 的 case 提取(=P3-A1 部分)
- cmdCAS/cmdSession/cmdBundle/cmdSkills 按 case 提取 `run<Sub>(r, fs)` 函数,分发器只留路由;flagscan 已统一解析层,4 套策略并存的残余(splitFlags/extractRoot/extractFlags 分工)文档化即可,不强行合并(语义确异)。行为影响:零。风险:A。文件数:2。

### R-09 注释漂移修正(=P3-A2)
- cli.go:148 注释称 sha8 已并入 trunc,实为独立闭包(语义确异,不合并是对的);修正注释文本。文件数:1。

## B 类(需证明必要性)

- R-10 `cmdReindex` 第二 domain 校验器(cli.go:865)并入 validateDomain:枚举相同但 `""`=all 语义分叉,统一需定义 `""` 处理 → 影响 CLI 接受面,3B 前单批评审。
- R-11 MCP 三工具 limit 语义统一(tools.go:226/389/403):透传/自截/无参三样 → 属 MCP 行为面,列 **C 类**(见下)。
- R-12 generation.lock.json 三解析器(D-08):宿主选 gen(update→integration 边已存在,不可反向 import);涉及锁文件语义,列 **D 类**。

## C 类(触及兼容面,须授权)

- R-11(上):MCP limit 语义=工具行为契约,变更需 MCP 客户端侧确认。
- R-13 doctor --fix 与 update 的锁互斥(P2-A2):给 doctor --fix 加 uplock 协调会改变并发行为(新阻塞面),需授权。

## D 类(安全/事务/恢复/并发边界,须授权,对应 P1 组)

- **R-20 session.Seal 编号与锁(P1-1/P1-2)**:编号改 max(现有)+1 且拒绝覆盖(目标存在即败),Seal 纳入 open 分片 flock 协议;涉及封存不可逆语义,修复方案 3B 单独立项,先写销毁/竞态 RED 探针为回归基线(父代理探针可直接复用)。
- **R-21 cas BlobPath 输入门(P1-3)**:BlobPath 对 len(sha)<2 或非 hex 返回错误;cas.GC 的 Unreferenced 收集加 sha 形状过滤(非法名报显式诊断,不 panic);gc 消费侧同步。shared 同步行可投递恶意/垃圾名,属安全边界。
- **R-22 conflict.Scan 本机删除可见性(P1-4)**:localSHA=="" 时以哨兵值参与三方判定(删除=一种值),verdict 至少 CHANGED;Action 文案更新。改变 verdict 语义=冲突治理协议行为,需授权(影响 --json 消费方)。
- **R-23 SQL 引号器统一(D-33)**:kbvec.sqlStr → kbindex.sqlQuote(导出为 kbindex.SQLQuote);注入面唯一防线分叉,合并零行为变化,但在注入防线上,按 D 流程走(先注入特征测试)。
