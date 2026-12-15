# hub MCP server 设计(2026-12-13)

## 意图与为什么

入口决策第二阶段(第一阶段 AGENTS.md 已完成):把 hub 中枢能力以 MCP server 暴露给任意 MCP 客户端(Hermes、OpenClaw、Claude 等)。核心诉求(用户 2026-12-13 明确):**多台机器上的 agent 要共同管理 `/shared`**——知识/记忆 SSOT 的读写不能锁死在各机 shell 里;MCP 是跨 harness 的协同面。模型在客户端 Agent 侧由用户配置,hub 侧零模型依赖(常设原则)。

## 目标

- `hub mcp serve`:stdio MCP server,做进现有 Go 二进制,零外部依赖。
- 多机协同语义完整可用:每台机器跑本地 `hub mcp serve`,agent 写本机 `shared/`,Syncthing 异步传播;P5 的 session 日志、CAS、conflict 工具经 MCP 暴露,构成跨机协作协议(写前查、写后记、冲突可查可备份)。
- 读面:knowledge_search/index、project_list/status、path_check、integration_list/verify、doctor、update_status/history、session_list、memory_list、machine_status、cas_status。
- 写面(仅共享域):shared_write(kind ∈ shared 域七种,路径强制 `shared/` 前缀,复用 hub write 全部策略+原子写)、session_append、cas_put、project_new、conflict_scan/find/record。
- 审计:每次写类调用追加 `hub/var/log/mcp-audit.jsonl`(机器本地;含 tool、参数摘要、结果 sha、时间)。
- 接线:Hermes `hermes mcp add hub`(单 `--env`、`tools.include`)、OpenClaw `openclaw mcp add hub`(`toolFilter.include`),配方照抄 basic-memory 已验证路径。

## 非目标

- **hub 域写入**(system-config/system-src/system-var、激活/回滚/审批标记)不进 MCP,留在 CLI(高危面收敛)。
- 不做网络 server(无 TCP/HTTP transport;stdio=本机信任边界,远端 agent 经各自机器本地进程)。
- 不做 MCP 鉴权(stdio 子进程边界即权限边界;文件权限 0700/0755 语义不变)。
- 不跑模型、不联网(除 update_check 类只读在线检查,v1 不暴露 update_check)。
- 不实现 resources/prompts 原语(v1 只 tools)。

## 反目标(做成了也算失败)

- 任何 agent 经 MCP 写到 `shared/` 之外(含 hub/、projects/ 根、绝对路径、`..` 穿越)。
- 经 MCP 写受保护指令文件basename(agents.md/claude.md/soul.md/.cursorrules,APFS casefold 匹配)——即使 hub 闸门在 primary 已关,MCP server 内建 basename 黑名单硬拒(纵深防御)。
- 空壳成功:未实现工具必须 isError,协议错误必须 JSON-RPC error。

## 约束

- Go 零外部依赖(与 hub CLI 同);JSON-RPC 2.0 行分隔(stdio transport:每消息一行 `\n`,无 Content-Length 帧)。
- 协议子集:`initialize`(protocolVersion 协商;P8 支持 `2025-03-26`/`2024-11-05`,**P9 增补 `2025-11-25`/`2025-06-18`**,因真实 Harness SDK 请求这两个版本且被拒即断连)、`notifications/initialized`、`tools/list`、`tools/call`、`ping`;未知方法 → `-32601`。
- 复用现有实现:atomicio(原子写)、hub write 策略(域前缀/kind 白名单/共享文件禁机器绝对路径与用户名检查)、session/CAS/conflict 逻辑;MCP 层只做协议+参数校验+审计,不复制业务规则。
- 测试用临时树(fixture HUB_ROOT,经测试注入),禁碰真实根(激活后根有副作用,见 STATE 已知陷阱)。
- 退出码语义不变;`hub mcp serve` 常驻直到 stdin EOF,SIGTERM 干净退出。

## 方案对比(已拍板)

- A. 只读查询面:被否——用户要求多机协同写 `/shared`。
- **B'. 共享域读写面(选定)**:读全量 + 写限共享域(含 session/CAS/conflict 协同工具);hub 域与激活保持 CLI。安全面可控,协同闭环成立。
- C. 全命令族 1:1 代理:面过大,否决。

## 设计细节(留给实现的自主决定,已标注)

- 工具命名 `hub_<domain>_<action>`(MCP 名规则 [A-Za-z0-9_-]);参数 JSON Schema 全声明。
- shared_write 参数 `{kind, path, content}`:content 内联,服务端落临时文件后走 hub write 同一代码路径;返回 {sha256, bytes, path}。
- session_append `{project, kind, text}` → 本机 session 分片追加;seal 留 CLI(v1)。
- cas_put `{content}` → {sha} ;cas_get `{sha}` 已列读面。
- 并发:hub write 的 `.lock` flock 已覆盖本机多进程;跨机冲突交给 Syncthing + conflict 工具(设计内,不引入分布式锁)。
- 审计行含 client 名(initialize clientInfo)+ 工具 + 参数哈希 + 结果。
- doctor 输出直接透传 `--json`。

## 验收(实现阶段落地)

- go vet/test 全绿;新增 `mcp` 包单测:帧解析、initialize 协商、tools/list 快照、tools/call 分发、越权路径拒绝矩阵(shared 外/穿越/黑名单 basename/非共享 kind)。
- 集成脚本:子进程起 `hub mcp serve`,python 行协议客户端跑全工具面(临时树 fixture),写后断言文件+审计行。
- 双机演练(真实):primary + 主机各接 MCP,双端 shared_write 同一文件 → Syncthing 收敛/冲突可见。
- Hermes+OpenClaw 接线冒烟(`hermes mcp test hub`、openclaw probe)。

## P9 落地状态(2026-12-13,验收 = `99-p9-gate.sh`)

| 验收项 | 状态 | 证据 |
|---|---|---|
| 单测/集成(vet、gofmt、`go test ./...`、fixture 集成) | ✅ 全绿(99 gate 复跑) | `phase09/99-p9-gate.sh` → `RESULT pass=N fail=0`;`gate-live/gotest-final.txt` |
| initialize 协商支持真实 SDK 版本 | ✅ P9 增补 `2025-11-25`/`2025-06-18`(P8 拒之即断连) | 单测 `TestInitializeNegotiatesModernRevisions` + `gate-live/proto-live.txt`(4 版本回显 + `1999-01-01` 仍 `-32602`) |
| Hermes 接线 | ✅ 已注册,`hermes mcp test hub` → Connected + 22 工具;16 工具 include 白名单 | `gate-live/hermes-test.txt`、`hermes-mcp-now.json`;回滚 `hermes mcp remove hub` + `~/.hermes/backups/config/` |
| OpenClaw 接线 | ✅ `openclaw mcp list` 含 hub,条目 `toolFilter.include` 16 项 | `gate-live/openclaw-list.txt`、`openclaw-config.txt`;回滚恢复 `~/.openclaw/openclaw.json.bak` |
| 主机侧注册(经 A2A,由主机 agent 自执行自备份) | ✅ 主机自报:构建 0.7.1-p9、软链、`hermes mcp test hub` 22 工具 | `_p9-a2a/REPLY-1.md` |
| 双端 `hub_shared_write` 同一文件 + Syncthing 收敛 | ✅ 共同 base `ef253285…`(两侧记录一致) | `phase09/30-drill-convergence.txt` §2 |
| 并发写 → 冲突可见 | ✅ 准点并发(epoch 1797156257),11 秒后 `*.sync-conflict-*` 生成,两侧 `hub_conflict_find` count=1、`hub_conflict_scan` verdict=CHANGED | `30-drill-convergence.txt` §3/§4、`gate-live/drill-c-conflict.txt`、对端 `REPLY-2.md` |
| 冲突件处置不删数据 | ✅ `mv` → `hub/var/backup/p9-conflict-20261213/`,定稿 + `conflict record --rebase` | `30-drill-convergence.txt` §6 |
| 双向 session 记录跨机可见 | ✅ 两台分片同现于 `hub_session_list` | `30-drill-convergence.txt` §5 |
| 96/97 零写入检查改造 | ✅ 新增 fixture 根变体(旧 gate 本体逐字节未动),fixture96 15/0、fixture97 6/0,真实根零写入 | `phase09/96-p6-gate-fixture.sh`、`97-p7-gate-fixture.sh`、`gate-live/fixture9{6,7}.txt` |
| 审计(写类调用、不存内容、0600) | ✅ 真实根 `mcp-audit.jsonl` ≥2 条 `hub_shared_write` rc=0 | `gate-live` + 99 gate 审计契约检查 |

P9 遗留(交 P10,非缺陷):
- `hub_session_list` 空结果返回 `"shards": null` 而非 `[]`(Go `var out []T` 老坑,MCP 读面未收敛);消费方需 `d.get("shards") or []`。
- 跨机 CAS 交换无可用的同步路径:`shared/data/`、`shared/artifacts/`(CAS 用)在 `.stignore` 模板里是注释掉的 opt-in,启用属 Syncthing 改动 = 硬边界,须用户批准(P10 若要 CAS 跨机交换,先出 dry-run)。
- 主机侧 Syncthing 的 folder ignores 为 None(仅笔记本侧有 `.stignore`):笔记本侧的 ignore 模式已双向挡住 `hub/var`、`hub/dist`、`.git` 的收发,故当前无泄漏;主机侧是否补 `.stignore` 属用户决定(硬边界)。主机上 Syncthing v2 配置真身在 `~/.local/state/syncthing/config.xml`(不是 `~/.config/syncthing`)——对端在后者找不到 apikey。
