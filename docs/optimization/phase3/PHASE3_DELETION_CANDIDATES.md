# PHASE3_DELETION_CANDIDATES — 删除候选证明链(2026-12-18,PHASE 3A 任务 6)

汇编自深扫片段(7 候选 + 判保留清单 + 阴性结论)。
**父代理复核声明**:
- 6 个「删除」候选(okText、codeInternalError、rpcError.Data、PlanDocument.TargetCommit、LockComponent.ArchiveSHA256、ApprovalMarker.Signature):父代理独立 `grep --word-regexp` 全仓复扫,每项**仅定义行 1 处命中,零引用**——全部成立。
- gc.TreeSHA:实测生产零调用、gc_test.go 14 处引用(测试本体是删除证明)——**成立**,片段推荐(移入测试文件,禁直接删)合理。
- 判保留项(SweepOrphanLinkTemp/RemoveStale/skillpipe 遗留根/协议版本列表/hasWindowsDrive/ClientInfo.Title/Entry.Children)与 phase2 终裁、PHASE-06-HANDOFF 契约、gate 断言逐条一致——**同意**。
- 阴性结论(零未引用测试辅助、零重复常量、零不可达分支)与父代理抽查一致。
- 注意:本阶段为只读审计,以上全部**未执行删除**;执行属 PHASE 3D,须逐项重新证明。

---

# _frag_del — PHASE 3A 删除候选证明(目标 D)

日期:2026-12-18 · 范围:`hub/src`(Go module `hub`,go1.27.5)全仓 · 性质:只读审计,仓库零改动;所有"删除影响"证明在 scratch 副本(`/home/user/.hermes/cache/scratch/delproof`,src 全量拷贝)上执行。

## 0. 方法与扫描面

- 声明抽取:全部非测试 `.go` 的 func/type(569 项)、const、struct 字段、单 return 包装体、测试文件私有辅助。
- 引用扫描:对每个候选用**函数名与类型名两种词边界模式**独立扫描;语料 = `hub/src/**`(含 `_test`)+ `hub/docs/**` + `hub/integrations/**` + `hub/var/log/acceptance/**`(gate 脚本与证据,含 var/tmp gate-live fixture)+ `src/scripts/` + 工作区根 + `shared/`(md/json/toml)。
- 字符串调度检查:mcp `toolIndex` 以工具 Name 字符串→Handler 闭包映射(无函数名字符串反射);CLI 子命令 switch 字符串逐个核对;全仓无 `reflect`、无 `runtime.GOOS` 分支。
- 字段扫描三轮:`.Field` 访问 → `json:"key"` 序列化面 → `Field:` 字面量构造/`.Field =` 赋值 → gate 证据 JSON 键命中。
- 基线:`go build/vet/test -count=1 ./...` 全绿(30 包)为删除前后对照基准。

## 1. 删除候选(证明链完整,推荐删除)

### D1 `okText` — internal/mcp/tools.go:182(3 行)
- 定义:`func okText(format string, a ...any) Result`(P8 引入,commit 58b2e1e)。
- 全仓引用扫描:`\bokText\b` 于 src/docs/integrations/acceptance/scripts/shared → **仅定义行 1 处,零引用**。
- 测试引用:0。文档引用:0。脚本/gate 引用:0(工具输出文本由 `okJSON`/`reject`/`failResult` 产生,三者调用密集)。
- 字符串调度:mcp 工具经 `toolIndex[Name]→Handler` 派发,不引用函数名;Go 无反射调用包私有函数路径。
- 外部兼容依赖:无(包私有)。隐含安全职责:无(纯格式化器,无副作用)。
- 删除影响:scratch 实证删后 `go build/vet` 过、30 包 `go test -count=1` 全绿;`fmt` 仍被同文件其他函数使用,无导入连锁。
- **推荐:删除。**

### D2 `codeInternalError` — internal/mcp/mcp.go:61(1 行)
- 定义:JSON-RPC 错误码常量 `-32603`,与 codeParseError/codeInvalidRequest/codeMethodNotFound/codeInvalidParams 同组。
- 全仓引用扫描:`\bcodeInternalError\b` → 仅定义;`32603` 全仓 → 仅定义行(shared/ 命中为 lut-studio 技能备份文档,与本仓无关)。同组其余 4 码均有生产+测试引用(frame_test/initialize_test/dispatch_test/95-p8-integration.py)。
- gate 断言:95-p8-integration.py 断言 -32700/-32601/-32602;无任何 gate 断言 -32603。
- 外部兼容依赖:JSON-RPC 规范保留 -32603 语义,服务端从未发出;删常量不改任何线上行为。
- 隐含安全职责:无。
- 删除影响:scratch 实证删后全绿;mcp wire 形状零变化(`rpcError` 构造点全部使用其余 4 码)。
- **推荐:删除。**

### D3 `rpcError.Data` — internal/mcp/mcp.go:84(1 行)
- 定义:`Data any \`json:"data,omitempty"\``。
- 引用扫描:`Data:` 字面量构造与 `.Data =` 赋值于全部非测试 Go → **0 处**;测试 → 0 处。
- 序列化面:`omitempty` + 从未赋值 ⇒ 任何响应 JSON 中从未出现 `data` 键;gate 证据(05-mcp.txt、95-p8-integration.py)断言 `error.code`,无 `data` 键断言。
- 外部兼容依赖:JSON-RPC 规范 `data` 为可选成员,省略合法。
- 隐含安全职责:无。
- 删除影响:scratch 实证删后全绿;错误响应字节形状不变。
- **推荐:删除。**

### D4 `PlanDocument.TargetCommit` — internal/update/update.go:72(1 行)
- 定义:`TargetCommit string \`json:"target_commit,omitempty"\``。
- 引用扫描:`TargetCommit` 全仓 Go → 仅定义;`target_commit` 键于 gate 脚本/fixture 证据/UPDATE-POLICY.md/prose → 0 命中(gate fixture 的 plan JSON 无此键)。
- 序列化面:`omitempty` + 从未赋值 ⇒ 从未上线;同结构体其余字段(如 AdapterAPI 于 update.go:370 由 manifest 填充)在用。
- 外部兼容依赖:无。隐含安全职责:无。
- 删除影响:scratch 实证删后全绿;plan JSON 形状不变。
- **推荐:删除。**

### D5 `LockComponent.ArchiveSHA256` — internal/update/update.go:94(1 行)
- 定义:`ArchiveSHA256 string \`json:"archive_sha256,omitempty"\``(generation.lock.json 报告结构)。
- 引用扫描:Go 内 `ArchiveSHA256` → 仅定义;`archive_sha256` 键的**活引用**在 manifest 包 TOML 校验(manifest.go:177,含 sentinel 规则与测试)与 gate fixture 写入 manifest.lock.toml(96/97-p6/p7-gate-fixture.sh、12-manifest-gen.py)——这些是 **TOML manifest 键**,与被删的 **JSON 报告字段**是两条独立路径,互不影响。
- 序列化面:`omitempty` + 从未赋值 ⇒ generation.lock.json 证据(fixture-root 内)无此键。
- 外部兼容依赖:无(锁文件读取方 `ReadGenerationLock` 反序列化时缺键取零值,现状即零值)。
- 隐含安全职责:无(校验职责在 manifest 包,不在此字段)。
- 删除影响:scratch 实证删后全绿;generation.lock.json 形状不变;TOML 校验零触碰。
- **推荐:删除。**

### D6 `ApprovalMarker.Signature` — internal/update/update.go:609(1 行)
- 定义:`Signature string \`json:"signature,omitempty"\``。
- 引用扫描:Go 内 `Signature` → 仅定义;gate 96-p6-gate-fixture.sh:87 写的 marker JSON 键 = component_id/approved_utc/**approver**/scope,无 signature;`signature` 其余命中为 upstream commits-head.json 的 git 签名探测,与本结构无关。
- 序列化面:`omitempty` + 从未赋值 ⇒ 从未上线。
- 外部兼容依赖:无。隐含安全职责:审批不变量由 `HasApproval`(读 component_id/approved_utc/approver/scope)与 96 gate 断言承担;Signature 零参与。
- 删除影响:scratch 实证删后全绿;审批门零触碰。
- **推荐:删除。**

## 2. 合并候选(推荐移动,非删除)

### M1 `gc.TreeSHA` — internal/gc/gc.go:512(约 44 行,导出)
- 引用扫描:生产码零调用(nontest 命中仅注释+定义);测试引用 14 处(全在 `internal/gc/gc_test.go`,零删除证明核心:TestZeroDeletion 系列 + TestTreeSHAIsStableAndSensitive);docs 引用 15 处(audit/03、PHASE2 报告等,叙述性);gate 脚本 0;跨包测试 0(module `hub` 为二进制,无外部消费者)。
- 前置裁决:phase-1 审计 03-doctor-gc-status.md:266 已判"不删,移入 gc_test.go"。
- 隐含安全职责:是测试断言的"零删除证明"本体,函数体必须保留,只是宿主从生产码移到测试文件。
- 实证:scratch 副本执行"gc.go 删除 + gc_test.go 追加 + 清理 sha256/hex 导入 + gofmt",`go build/vet` 过,`go test ./internal/gc/` 全绿(叠加于 D1–D6 删除之上)。
- **推荐:合并(移入 gc_test.go,去导出)。删除将摧毁 14 处零删除证明,禁止直接删。**

## 3. 评估后判保留(含缺证据项)

| 候选 | 位置 | 判保留理由 |
|---|---|---|
| `ClientInfo.Title` | mcp/mcp.go:68 | MCP initialize 规范 wire 字段(反序列化侧接收、`Tag()` 刻意只用 name/version);删除仅省 1 行、损 wire 形状自文档性。缺"客户端从不发 title"的证据,保守保留。观察项。 |
| `Entry.Children` | gc/gc.go:47 | 生产赋值(gc.go:304 目录标记)+ 序列化,出现在 gate-live gc.json/gc-dry.json 证据;`hub gc --json` 输出形状契约,phase-1 已判"删字段需批准"。 |
| `gen.SweepOrphanLinkTemp` | gen/gen.go:134 | 仅测试调用,但 PHASE2_FIX_REPORT:269 终裁**判保留**(PHASE-06-HANDOFF 文档化 doctor 回收路径契约);任务保护条款+前批裁决双重绑定,不再列删。 |
| `uplock.RemoveStale` | uplock/uplock.go:159 | 同上:测试+PHASE-06-HANDOFF:45/183 文档契约(Probe/RemoveStale 回收 stale flock 锁),批 7 刚治理,判保留。 |
| skillpipe 遗留 `shared/skills` 根 | skillpipe.go:50-51,324-332 | 兼容根真实存在(fixture:alpha-skill/hello-skill),106/107/108 gate 断言 legacy scope treehash 与零写入 —— gate 绑定,不可删。 |
| kbindex 旧库自动重建 | kbindex.go:214 注释路径 | F3 文档化行为,export README 文案绑定("legacy index auto-rebuild"),gate 文案断言受保护。 |
| MCP 协议版本列表(2024-11-05/2025-03-26) | mcp.go:39-48 | 协商面可达(P9 注释:SDK/OpenClaw 分别请求 2025-11-25/2025-06-18;-32602 拒绝面受 95-p8-integration.py 断言),非死分支。 |
| `hasWindowsDrive` | mcp/policy.go:123 | 防御性输入校验:恶意/畸形 MCP 参数可携带盘符,分支由输入触发,非永不触发;路径安全职责,保留。 |
| 全部单 return 包装(36 个) | 见扫描记录 | 均为单一事实源路径助手(CurrentPath/StagingRoot/…被多点使用)或 phase-2 有意收编点(gitcmd 的 git/gitOut、update.atomicSwitch→gen.AtomicSwitch=批 7 M5 收编、kbvec.runSQL→kbindex.RunSQL=批 8 现场核实、toolList=批 8 拆分),文档化职责明确,零删除价值。 |
| 测试私有辅助 | 各 `_test.go` | 扫描:全部测试辅助在同包测试内有 ≥1 引用,**不存在零引用测试辅助**。 |
| 重复常量 | 全仓 | 扫描(同值同名跨包 / 同值异名):**0 处重复**(Kind* 单点于 domain,sessionsRel/casRel 等各自单包)。 |
| 不可达分支/`if false` | 全仓 | 扫描:0 处;无 GOOS 守卫、无 return 后死代码、无 reflect/字符串调度函数。**⚠ 本行 3A 扫描漏计一处**:doctor.go:118 的 `&&` 恒假(杂散目录误 WARN),由 3C 的 P2-A3 实证并修复(`c268e6d`,RED=`TestStrayProjectsDirIgnored`,见 PACKAGE_REVIEW:169)。教训:「恒假谓词」不等于字面 `if false`,须按谓词求值扫描。 |

## 4. 保护面声明(未列删项)

- 测试钩子 `internal atomic-write / sweep / current-show / current-activate / current-deactivate / skill-import`(cli.go:263-274,1529+):gate 依赖 + usage 已标 TEST HOOK,未列删。
- 6 项遗留决策清单(NEXT_TASK_PROMPT.md)全部未触碰。
- gate 文案/JSON 形状绑定代码(TMP patterns、audit 流、rc 基线 39 入口、tools/list 22 工具序、gc 14 条形状断言等)全部未列删。

## 5. 汇总

| 项 | 位置 | 行数 | 推荐 |
|---|---|---|---|
| D1 okText | mcp/tools.go:182 | 3 | 删除 |
| D2 codeInternalError | mcp/mcp.go:61 | 1 | 删除 |
| D3 rpcError.Data | mcp/mcp.go:84 | 1 | 删除 |
| D4 PlanDocument.TargetCommit | update/update.go:72 | 1 | 删除 |
| D5 LockComponent.ArchiveSHA256 | update/update.go:94 | 1 | 删除 |
| D6 ApprovalMarker.Signature | update/update.go:609 | 1 | 删除 |
| M1 gc.TreeSHA | gc/gc.go:512 | ~44 | 合并(移 gc_test.go) |

预期净效果:生产码 -8 行死代码 + gc.go -44 行(移测试);wire/磁盘 JSON 形状零变化;gate 零触碰。

**执行前基线证明(scratch 副本,叠加 D1–D6):** `go build ./...` ✅ `go vet ./...` ✅ `go test -count=1 ./...` 30 包全绿 ✅;M1 移动叠加后 `go test ./internal/gc/` ✅。真实根未做任何修改。
