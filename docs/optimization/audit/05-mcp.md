# 05 — internal/mcp 包审计(只读)

- 范围: `hub/src/internal/mcp/` 14 文件 3243 行 = 5 实现(mcp.go 412 / tools.go 646 / policy.go 170 / sharedwrite.go 63 / audit.go 170)+ 9 测试(58 个 Test 函数;harness_test.go 为 fixture,0 测试)。任务书说 8 个测试文件,实测 9 个。
- 基线复验: `go test -count=1 ./internal/mcp/` ok(1.07s),`go vet` rc=0。
- 结论速览: **无 Critical、无 High 安全绕过**。写入链(SharedTarget→domain.CheckWritePath→pathsec→atomicio+读回校验)完整性好,审计链完整(所有写 shared 的工具均 Audited)。主要问题集中在可维护性(Medium)与若干 Low 缺陷/不对称。

---

## A. 工具清单(22 个,冻结 v1 面:15 read + 7 write 区块)

统一调用链: `Serve/ServeStdio`(mcp.go:121/157)→ `handleLine`(mcp.go:254)→ `dispatch`(mcp.go:280)→ `onToolsCall`(mcp.go:358)→ `validateArgs`(tools.go:87)→ `Tool.Handler` →(Audited 时)`writeAudit`(audit.go:49)。
Schema 单一来源: 每个工具的 `Params []Param`(tools.go:37)同时派生 `Schema()`(tools.go:61)与 `validateArgs`(tools.go:87)——**不存在 schema 重复定义**,这是本包最好的设计决策。

### 读面(15)

| # | 工具 | inputSchema 摘要 | 实现(tools.go) | 底层调用链 | Audited |
|---|------|------------------|------|------------|---------|
| 1 | hub_knowledge_search | query:str(req), limit:int, domain:str enum{knowledge,docs,all} | :207-229 | kbindex.Search → sqlite3 CLI(ftsQuery/sqlQuote 转义,kbindex.go:73-80) | ✅(args 只存 sha256) |
| 2 | hub_knowledge_index | rebuild:bool | :231-243 | kbindex.Index(写 hub/var 派生索引,机器本地) | ❌ |
| 3 | hub_project_list | 无参 | :245-262 | project.List → 手工 map 重排字段 | ❌ |
| 4 | hub_project_status | name:str(req) | :264-282 | capture(project.Status→buffer) | ❌ |
| 5 | hub_path_check | kind:str(req), path:str(req) | :284-306 | domain.ParseKind + domain.CheckWritePath(只读干跑) | ❌ |
| 6 | hub_integration_list | 无参 | :308-323 | capture(integration.List) | ❌ |
| 7 | hub_integration_verify | 无参 | :325-335 | capture(integration.Verify),文本前缀 `rc=%d` | ❌ |
| 8 | hub_doctor | 无参 | :337-352 | capture(doctor.Run json)→Unmarshal→mustJSON{rc,doctor};rc≥2 才 isError(与 AGENTS.md「rc=1 设计内稳态」一致) | ❌ |
| 9 | hub_update_status | 无参 | :354-363 | update.Status | ❌ |
| 10 | hub_update_history | limit:int | :365-381 | update.ReadHistory + 尾部截断 | ❌ |
| 11 | hub_session_list | harness:str | :383-395 | session.List | ❌ |
| 12 | hub_memory_list | 无参 | :397-406 | kbindex.ListMemory | ❌ |
| 13 | hub_machine_status | 无参 | :408-425 | machine.Collect→machine.Write(JSON)→Unmarshal→okJSON(**双重转换,见 C-5**) | ❌ |
| 14 | hub_cas_status | 无参 | :427-436 | cas.Status | ❌ |
| 15 | hub_cas_get | sha:str, name:str(二选一,handler 校验) | :438-471 | cas.Get(shaRe/nameRe 校验;ErrPending→SYNC_PENDING) | ✅(sha/size) |

### 写面区块(7;其中 5 个真写、conflict_scan/find 只读——见 D-8)

| # | 工具 | inputSchema 摘要 | 实现 | 底层调用链 | Audited |
|---|------|------------------|------|------------|---------|
| 16 | hub_shared_write | kind:str(req) **enum=SharedKindList() 7 项**, path:str(req), content:str(req) | :475-488 → sharedwrite.go:25 | SharedTarget(policy.go:65:kind 白名单→路径形状→shared/ 前缀→受保护 basename→pathsec.Within→domain.CheckWritePath→二次 Within)→ SharedContentGuard → stageTemp → atomicio.Write(flock+备份)→ 读回 hash 校验 | ✅ |
| 17 | hub_session_append | harness:str(req), kind:str, text:str(req) | :490-515 | toolNameRe 校验 harness → session.Append(flock 串行,写 shared/artifacts/sessions/) | ✅ |
| 18 | hub_cas_put | content:str(req), name:str, expect_sha:str | :517-539 | stageTemp → cas.Put(nameRe/shaRe 校验,写 shared/data) | ✅ |
| 19 | hub_project_new | name:str(req) | :541-562 | project.New(名称正则、不覆盖) | ✅ |
| 20 | hub_conflict_scan | 无参(Params:nil) | :564-574 | conflict.Scan(只读) | ❌ |
| 21 | hub_conflict_find | 无参 | :576-585 | conflict.Find(只读) | ❌ |
| 22 | hub_conflict_record | path:str(req), rebase:bool | :587-607 | handler 字符串前缀检查 `shared/` → conflict.Record(**写 shared/artifacts/sync-base/**,writeRecord tmp+rename,不走 SharedTarget/atomicio) | ✅ |

**写 shared 域的工具 = #16/#17/#18/#22,全部 Audited=true;审计无遗漏。** #19 写 projects/(非 shared),也 Audited。#2 写 hub/var(机器本地派生),不审计合理。

---

## C. 冗余

- **C-1(Medium,可维护性)toolList() 单函数 410 行、22 个内联闭包**(tools.go:202-609)。每个 handler 5-25 行,全部匿名塞进一个函数:无法单独单测 handler、tools.go(646 行)是包内最大文件、读面/写面仅靠注释分隔。处置:拆为具名函数(如 `toolSharedWrite() Tool`)或拆 tools_read.go/tools_write.go——纯搬家,零行为变化。**保留全部功能。**
- **C-2(Low)Serve 与 ServeStdio 双循环重复**(mcp.go:121-149 vs 157-207):oversize→parse-error 响应、handleLine、Flush 逻辑各写一遍(~40 行)。ServeStdio 的 goroutine+signal 设计是必要差异(stdin 读不可被信号唤醒,注释已说明),循环体可抽 `handleInbound(bw, in)`。
- **C-3(Low)okJSON(tools.go:174)与 mustJSON(tools.go:618)近重复**:okJSON = `Result{Text:string(mustJSON(v))}`。可合并为 mustJSON 派生 okJSON。
- **C-4(Low)splitLines/splitNonEmpty(audit.go:147-169)手写按 \n 切分**,等价于 `strings.Split` + 过滤;仅 ReadAudit 使用。精简候选(非删除)。
- **C-5(Low)hub_cas_get 死计算**(tools.go:462):`res := okJSON(map{sha256,size})` 之后 if/else 两分支**都**覆盖 `res.Text`——首次 MarshalIndent 永远被丢弃。删除该赋值即可(保留 res 构造)。
- **C-6(Low)hub_machine_status 双重 JSON 往返**(tools.go:408-425):struct→machine.Write(JSON bytes)→Unmarshal→okJSON 再 MarshalIndent。若 machine.Write 的 JSON 模式即目标格式,直接透传 bytes;中间 Unmarshal 无信息增益。
- **C-7(Low)sharedWrite 的 temp 往返**(sharedwrite.go:33-41):content 字符串→stageTemp 写临时文件→os.ReadFile 读回→atomicio.Write([]byte)。注释声称复用 `hub write --from FILE` 序列,实际 atomicio.Write 直接收 []byte,读回只验证了「自己刚写的 temp」——真正的安全校验是写后读回(hash)。**temp 往返对 sharedWrite 无校验价值**(cas_put 不同:cas.Put 签名要求文件路径,stageTemp 正当)。可去掉 temp+读回,直接 `[]byte(content)`;行为(结果 JSON、审计、备份、校验)不变。属实现精简,不删安全件。
- **C-8 参数校验重复对(逐对,均为双层防御,非失控重复)**:
  1. `hub_shared_write.kind`:validateArgs enum(schema)→ SharedTarget 再 ParseKind+isSharedKind(policy.go:70)。enum 值单源(sharedKinds slice,SharedKindList 排序导出),两层强制是刻意的(SharedTarget 被导出给直接调用者,reject_test.go:182 直测)。**保留**。
  2. `hub_cas_get` sha/name 必填:handler(tools.go:447)+ cas.Get 默认分支(cas.go:212)。cas.Get 与 CLI 共享,双层合理。**保留**。
  3. `hub_knowledge_search.domain`:schema enum(tools.go:213)+ kbindex.Search 白名单 switch(kbindex.go:391)。enum 字面量在 tools.go 与 kbindex 常量两处维护(轻微双源)。**保留**,可让 enum 引用 kbindex 常量。
  4. `hub_session_append.harness`:MCP 层 toolNameRe(tools.go:500);session.Append 与 CLI(p5.go:100)**均不校验**(见 D-6)。
  5. `hub_conflict_record.path` shared/ 前缀:仅 MCP handler(tools.go:596);conflict.resolveDoc 只查 HUB_ROOT(conflict.go:114)。单点强制(见 D-4)。
  6. `hub_path_check.kind`:handler ParseKind(tools.go:291),与 SharedTarget 同逻辑——两工具共享底层 CheckWritePath,无独立冗余。
- **C-9 审计逻辑(audit.go)无重复**:writeAudit 单点;各 handler 只填 `res.Audit` 元数据 map,字段随工具而异,属数据非逻辑。argsHash 兜底分支(tools 不可达,JSON 参数必可 marshal)是防御性死代码,保留无害。

---

## D. 缺陷(含安全完整性评估)

**安全绕过路径审查结论:未发现 Critical/High 级绕过。** 要点:
- 写入门(policy.go:65 SharedTarget):kind 白名单(7 项,project-data 刻意排除)→ 形状检查(绝对路径/Windows 盘符/反斜杠/空段/./..)→ `shared/` 前缀(大小写敏感,`Shared/` 拒绝=fail-closed)→ 受保护 basename(TrimSpace+ToLower,APFS 大小写折叠覆盖)→ pathsec.Within → domain.CheckWritePath(EvalSymlinks 解链 + CheckNoEscape + CheckDevice,pathsec.go:65-78)→ **二次** Within 复核。reject_test.go 25 行矩阵逐条验证且断言「拒绝不留文件」。符号链接逃逸(出根、入 hub 域)均被解链检查拦截。**链完整。**
- 审计完整性:5 个真写工具 + hub_cas_get/hub_knowledge_search 全 Audited;拒绝也审计 rc=1(audit_test.go:86);内容/查询只存 args_sha256(audit_test.go:104, read_audit_test.go:57)。
- kbindex SQL:query 经 ftsQuery(双引号加倍→SQL 单引号加倍)注入 FTS5 MATCH 字符串,limit 为 int,domain 白名单——无 SQL 注入面。
- cas:nameRe/shaRe 先于路径使用(cas.go:178);blob 写后 hash 校验;pending 不伪造(write_test.go:164)。
- 并发:服务器单循环顺序处理,无共享态竞争;session 分片 flock;审计 O_APPEND 单行追加,多进程安全。

按严重级的发现:

- **D-1(Medium,可靠性)审计写入失败静默**:onToolsCall(mcp.go:381-385)在 writeAudit 失败时仅打 stderr,写操作照常成功返回。磁盘满/审计路径不可写时产生**无声审计缺口**,与 initialize instructions 宣称的「Every write call is audited」不符。处置:保留非阻塞设计(审计失败不应回滚已成功的数据写),至少在 Result 文本中追加 `WARNING: audit write failed` 使客户端可见。
- **D-2(Medium,可观测性不对称)schema 层拒绝零审计痕迹**:kind enum 拒绝(如 `kind:"system-src"` 尝试)在 validateArgs 返回 -32602,发生在审计之前(mcp.go:376-379)→ 无审计行;而路径级拒绝(hub/docs、AGENTS.md)走 handler → 有 rc=1 行。同为「越权尝试」,可见性不一致。处置:保留现状可接受(审计=工具调用层),文档化即可;不建议把 -32602 纳入审计(会改变审计流语义)。
- **D-3(Low)双重前缀文本缺陷**:cas 包错误自带 `REJECT: `(cas.go:113/139/224),MCP 再包一层 → hub_cas_put 输出 `REJECT: REJECT: hash mismatch...`(tools.go:533),hub_cas_get blob 不匹配输出 `ERROR: REJECT: blob...`(tools.go:460)。测试用 Contains 检查未察觉(write_test.go:155)。处置:去掉 cas 包内前缀或 MCP 侧 `%v` 时剥前缀(择一,行为面=文本)。
- **D-4(Low)hub_conflict_record 的 shared/ 门是纯字符串检查**(tools.go:596):`filepath.Clean` 后前缀比对,不解符号链接;conflict.resolveDoc(conflict.go:107-122)只查 HUB_ROOT 且 os.Stat/hashFile 跟随符号链接。若 `shared/knowledge/link -> /etc/passwd`,Record 会哈希 shared 外的文件并把 hash 记入 shared/artifacts/sync-base/<mid>.json(hash-oracle,无内容外泄、无越界写)。处置(可选):handler 检查后对 abs 做 pathsec.EvalSymlinks+Within(Shared);属加深防御,不改变合法行为。
- **D-5(Low)Protected basename 黑名单的 Unicode 折叠盲区**:isProtectedBasename 用 strings.ToLower;APFS 大小写折叠会把长 s(U+017F)映射为 s、Kelvin K(U+212A)映射为 k,Go ToLower 不做此折叠 → `ageſts.md` 类文件名在大小写不敏感文件系统上可绕过黑名单(本机 ext4 无此问题;core gate 在 primary 停用,黑名单是 MCP 唯一防线,policy.go:28-32 注释自述)。处置:保留+文档化残余风险;不建议为此引入复杂折叠表。
- **D-6(Low,跨包观察)CLI 侧 session append 不校验 harness**:`hub session append --harness ../../x` 直接进 session.Append 的 filepath.Join(cli/p5.go:100,session.go:143),可把分片写到 sessions 根之外。CLI 属本机用户自信任边界,且 MCP 层已有 toolNameRe(tools.go:500)——MCP 面无暴露;记入 CLI 审计范围。
- **D-7(Low)SharedContentGuard 大小写敏感子串匹配**(policy.go:152):`/HOME/user/` 变体可绕过身份泄漏检查。该 guard 的威胁模型是防 agent 手滑(非对抗性),接受;文档化即可。
- **D-8(Low,文档)写面区块计数失真**:toolList 注释与 toolslist_test 注释把 conflict_scan/conflict_find 归入「write (7)」,两者实为只读、未审计(与 audit 的 read/write 行区分口径冲突)。冻结面不可改名,建议注释澄清「write block = 5 audited writes + 2 read-only detectors」。
- **D-9(Low)hub_update_history limit≤0 语义**:显式 `limit:0` 返回全部条目(tools.go:376 `limit > 0` 短路),与「max entries」直觉相悖;limit 负数同样返回全部。行为面极小,文档化或 clamp 到 1(算行为微调,默认保留)。
- **D-10(Low)hub_cas_get sha+name 同传**:cas.Get 按 name 优先(cas.go:203),sha 被忽略,无提示。行为合理,未测试(见 E)。

**无 panic 面**:生产路径所有类型断言均带 ok 检查(argStr/argBool/argInt/asInt);无 recover 需求。

---

## E. 测试覆盖(9 文件,58 Test)

| 文件 | 覆盖路径 |
|------|----------|
| frame_test.go(12) | 单行成帧、批量突发顺序、空行跳过、parse error(id=null)、截断 JSON、拒 LSP Content-Length、oversize 拒绝+会话存活、未知方法(-32601)、非法请求(jsonrpc/method)、通知零响应、EOF rc=0、initialize 前 tools/* 拒绝(-32600)ping 放行 |
| initialize_test.go(8) | 4 个协议版本协商(含 2025-11-25/06-18 P9 面)、不支持版本 -32602(消息列 supported)、缺 protocolVersion、params 非对象、initialize 幂等(最新 clientInfo 胜出)、clientInfo→审计透传 |
| dispatch_test.go(9) | 未知工具 -32602、缺必填(11 例,消息点名参数)、未知参数(含 target=/etc/passwd 注入企图)、类型错(含 1.5 非整数)、kind enum 协议层拦截、tools/call 缺 name、**15 个读工具全量 smoke**、读调用零审计、ping 常通 |
| toolslist_test.go(5) | 22 工具名精确快照(冻结面)、MCP 命名规则+描述非空、schema 完整性(additionalProperties=false、required⊆properties、类型合法、描述非空)、快照确定性、hub_shared_write 必填三元组+7 kind enum 不含非 shared kind |
| reject_test.go(4) | **25 行硬拒绝矩阵**(hub 域/src/projects 路径、绝对/根内绝对/Win 盘符、3 种 .. 遍历、2 种符号链接逃逸、6 种受保护 basename 大小写、裸 shared、大写 Shared、./空段/反斜杠、kind-pattern 跨域、空 path)且逐条断言不留文件;10 种非 shared kind 协议层拒绝+SharedTarget 直测;内容守卫 4 泄漏+2 合法;basename 匹配器单测 |
| write_test.go(9) | shared_write 快乐路径(sha/bytes/相对 path/无 temp 残留)、覆盖写备份旧版、无隐式 mkdir、7 kind 全通、cas put/get 往返+expect_sha 拒绝(拒后 blobs=1)+cas_get 无参拒绝、pending 不伪造(全树扫描)、session append 分片/seq/非法 harness 拒绝、project new+不覆盖+非法名、conflict record/scan/find+越 shared 拒绝 |
| audit_test.go(5) | 5 写工具各一条记录(字段全查:ts/client/proto/tool/args_sha256 64hex/result 元数据/rc/root)、拒绝审计 rc=1、日志不含内容明文、路径 hub/var/log/mcp-audit.jsonl+0600、--no-audit 零文件 |
| read_audit_test.go(6) | search 审计恰一行且元数据(count/domain)与返回一致、查询不落明文、读写行按 tool 区分、cas_get 审计 sha/size 不落 blob 内容、拒绝读 rc=1、SummarizeAudit(计数/过滤/limit 取最新/缺文件空摘要) |
| harness_test.go(0) | fixture:隔离根(HOME/HUB_ROOT 重定向)、会话驱动、mustAccept/mustReject(断言拒绝必带 REJECT:/SYNC_PENDING/ERROR: 前缀) |

**未覆盖路径**:
1. **并发**:零测试(单循环设计无进程内竞争;多进程共写审计文件、session 分片 flock 竞争在 MCP 层未测;session 包自身有 flock 测试)。
2. **ServeStdio 全路径**:信号退出(SIGTERM/SIGINT→flush rc=0)、goroutine 读通道、其 oversize 分支——只测了 Serve。
3. **审计写失败降级**(D-1 场景):审计目录不可写时写成功+stderr 告警,未测。
4. hub_path_check 的拒绝矩阵(仅 happy path;其拒绝由 shared_write 矩阵间接背书)。
5. conflict_record 符号链接跟随(D-4)。
6. 受保护 basename 的 Unicode 折叠(D-5)、参数值为 null 的类型拒绝(推断可拦,未测)。
7. hub_cas_get sha+name 同传优先级(D-10)、hub_update_history limit 边界(D-9)。
8. writeResponse marshal 失败(不可达)。

---

## F. 删除候选

**22 个工具全部保留,无删除候选。** 统一证明链:每个工具名都在 toolslist_test.go:11 的冻结 v1 快照中(删名=破坏测试契约);AGENTS.md/STATE 记载 Superpowers/Hermes/OpenClaw 已按此面接线(tools/list 是客户端发现入口);无「零调用者」可证。逐项要点:
- hub_path_check 与 hub_shared_write 的 policy 检查重叠,但它是**无副作用干跑**工具(schema 无 content),对 agent 预检有独立价值;删之破坏冻结面 → 保留。
- hub_conflict_scan/find 虽在「write」区块(D-8),是 hub_conflict_record 的配套检测器 → 保留。
- hub_knowledge_index 是 search 的前置依赖 → 保留。
- 协议版本 Proto20251125/20250618:P9 接线实证需求(mcp.go:46-49 注释)→ 保留。

包内实现级精简(非删除,见 C):C-5 死赋值、C-3 okJSON/mustJSON 合并、C-4 splitLines→strings.Split、C-2 循环体抽取、C-1 toolList 拆分、C-7 sharedWrite 去 temp 往返(仅当确认无「与 CLI 写序逐字节一致」的验收依赖时;STATE 的 96/97 gate 依赖写序,建议**保留现状**,只加注释)。

---

## 汇总

- Critical: **0**;High: **0**(写入门/审计/域检查三条安全链经 25+ 行矩阵与读链验证,无绕过)。
- Medium: D-1 审计失败静默、D-2 schema 拒绝零审计痕迹、C-1 toolList 410 行单函数。
- Low: D-3 双重 REJECT 前缀、D-4 conflict_record 字符串门+符号链接 hash-oracle、D-5 Unicode 折叠盲区、D-6(CLI)harness 未校验、D-7 guard 大小写、D-8 区块注释计数、D-9 limit 语义、C-2/3/4/5/6/7 冗余、E 并发/ServeStdio 零覆盖。
- 全部 22 工具保留;schema 单源(Param→Schema+validateArgs)是防漂移核心,禁止在工具外新增平行校验表。
