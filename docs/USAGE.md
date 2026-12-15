# USAGE — hub CLI 全命令参考

版本:`0.7.1-p9`(P8 新增 `hub mcp serve`:stdio MCP server;P9 补协议协商 `2025-11-25`/`2025-06-18` 并完成真实接线)。
二进制:`~/.local/bin/hub` → `hub/dist/bin/hub`。零外部 Go 依赖(`go.mod` 无 require)。

## 全局约定

```text
usage: hub [--root PATH] <command> [args]
```

- `--root PATH`:覆盖 HUB_ROOT(默认从环境/配置解析;多机模拟与 fixture 测试用)。
- 三域:`hub/`(系统域,repo#1)、`shared/`(共享域,repo#2,0700)、`projects/`(每项目独立 repo)。
- 退出码契约:`0` ok · `1` error(usage/security/IO/conflict) · `2` doctor blocking · `3` NOT_IMPLEMENTED · `4` SYNC_PENDING(引用有效但 blob 未到达)。
- 裸命令族(`sync update skill knowledge memory session cas mcp integration bundle link self` 单独成词)按 P1 不变量返回 `rc=3 NOT_IMPLEMENTED`;只有带子命令时才执行。

## 写入种类(write kinds)与域归属

| 域 | kinds |
|---|---|
| shared(共享,可同步) | `global-knowledge` `global-memory` `artifact` `project-data` `prompt` `rule` `skill` `cas` |
| hub(系统,不同步) | `system-config` `system-doc` `system-integration` `system-src` `system-var` |

跨域写入被 `path check` / `write` 拒绝(`rc=1`,REJECT: cross-domain)。越出 HUB_ROOT 的路径(相对穿越或绝对路径)同样拒绝。

## 命令清单

### 初始化与健康

- `hub init [--dry-run]` — 创建/校验三域(需 `hub/`、`shared/`、`projects/` 目录预存在;`shared` 置 0700)。
- `hub doctor [--fix] [--json]` — 29 项健康检查。`rc=0` 全 pass,`rc=1` warn,`rc=2` blocking。P6 起含 `update-lock`/`staging-integrity`/`generation-consistency`/`backup-availability` 四项。

### 项目

- `hub project new <name>` — 创建受管项目。
- `hub project list` — 列出项目。
- `hub project status <name>` — 项目详情。
- `hub project adopt <path> [--name n] [--dry-run]` — 导入仓库(非破坏性拷贝)。

### 路径与写入(策略校验 + 原子写 + 备份)

- `hub path resolve` — 显示解析后的根与来源。
- `hub path check --kind K --path P` — 校验写入目标(跨域/越界拒绝,`rc=1`)。
- `hub write --kind K --path P --from FILE|-` — 策略校验的原子写(同目录临时文件+chmod+rename+目录 fsync;失败清理;保留 `.<base>.lock`;启用备份)。
- `hub backup list` — 列出备份。
- `hub backup restore --from B --to KIND:PATH` — 经策略恢复备份。

### 集成(pin/lock 层)

- `hub integration list` — 从 `manifest.lock.toml` 列出 pin 组件。
- `hub integration verify` — 缓存 vs pin 一致性(commit/tree/worktree);离线比对;`failures=0` 为通过。
- `hub integration plan <id>` — dry-run 激活计划(JSON;不执行任何动作)。

### 知识 / 记忆(派生索引,SSOT 在 shared/)

- `hub knowledge index [--rebuild] [--json]` — 在 shared/knowledge 上重建 FTS5 索引(派生)。
- `hub knowledge search <query> [--json]` — 离线短语搜索(路径 + 片段)。
- `hub memory list [--json]` — 列出 shared/memory 条目(含 sha256)。

### 多设备 / Session / CAS / bundle / 冲突(P5)

- `hub machine status [--json]` — machine-id、三域、repo heads、generation。
- `hub session append --harness H [--kind K] [--payload JSON|-]` — 向本机开放分片追加一个事件。
- `hub session seal --harness H` — 封存(置只读)开放分片。
- `hub session list [--harness H] [--json]` — 按设备列出分片。
- `hub session inbox [--json]` — 对端已封存、尚未摄入的分片。
- `hub session import --from DIR [--json]` — 摄入对端分片;按 event_id 去重(幂等)。
- `hub cas put --from FILE [--name N] [--expect-sha S]` — 内容寻址存储(hash 不符即拒绝)。
- `hub cas get --name N | --sha S [--out FILE]` — blob 缺失 ⇒ `SYNC_PENDING`(`rc=4`),绝不修复。
- `hub cas verify [--json]` — 重算每个 blob hash。
- `hub cas status [--json]` — blobs/bytes/refs + pending refs。
- `hub cas gc [--json]` — 报告未引用 blob;绝不删除(report-only)。
- `hub bundle create --repo R [--json]` — git bundle → shared/artifacts/git-bundles。
- `hub bundle verify --bundle B [--repo R] [--json]` — 结构 + 前置检查。
- `hub bundle import --bundle B --repo R [--merge]` — fetch(可快进合并);PENDING → IMPORTED。
- `hub bundle list [--json]` — 带 PENDING/IMPORTED 状态的 bundle。
- `hub conflict record --path P [--json]` — 记录本机某可变文档的 hash。
- `hub conflict scan [--json]` — 三方 base-hash 比对;CONFLICT 时 `rc=1`(绝不 last-write-wins)。
- `hub conflict find [--json]` — 列出 `*.sync-conflict-*` 文件(仅检测,`rc=1` 当存在)。
- `hub conflict backup [--json]` — 拷贝到 hub/var/backup;原件保留(绝不删除)。
- `hub sync boundaries [--json]` — 哪些可/绝不可经文件同步传输。
- `hub sync template [--out FILE]` — 建议的 `.hub-syncignore`(绝不写 `.stignore`)。

### 更新 / 回滚(P6)

- `hub update check [--json] [--offline]` — pin vs 上游最新 release 比对;只读;离线 ⇒ 全 `OFFLINE` 零状态变化。
- `hub update plan <id> [--json] [--offline]` — 候选 generation 计划 + 审批标记;零副作用。MAJOR ⇒ candidate-only;copyleft license ⇒ REQUIRES_USER_APPROVAL。
- `hub update stage <id> [--json]` — 构建隔离 staging generation(`hub/var/integrations/staging/<gen>/`);锁定 commit/tree/checksum;跑离线测试;写 `generation.lock.json`。**绝不触碰 `releases/`**。
- `hub update apply <id> [--json] [--dry-run]` — 15 步更新事务。**无审批标记时只渲染 dry-run(零写入,不 append history)**;完整执行需用户放置审批标记 `hub/var/integrations/approvals/<id>.json`(= A12,未实现于本交付)。
- `hub update status [--json]` — current/generations/releases/history 摘要。
- `hub update history [--json]` — 更新事务历史(append-only)。
- `hub update rollback [--to GEN] [--json]` — 恢复上一 generation;**绝不删除**用户 Skills/Knowledge/Memory/Session/Data(前后清单 diff=0);恢复后重做 bootstrap smoke。
- `hub self update [--json] [--offline]` — check+stage 全部受管集成(不激活);不安装定时服务(systemd timer 只生成方案)。

### 内部(测试用)

- `hub internal atomic-write --target T --size N [--chunk-delay ms] [--kill-after N] [--fail-verify]` — 原子写故障注入。
- `hub internal sweep --dir D` — 清理孤儿临时件。

### MCP server(P8 新增)

- `hub mcp serve [--audit PATH] [--no-audit]` — stdio MCP server。**行分隔 JSON-RPC 2.0**:每消息一行 `\n`,**无** Content-Length 帧(那是 LSP 帧)。常驻直到 stdin EOF(`rc=0`);SIGTERM/SIGINT 干净退出(`rc=0`)。裸 `hub mcp`(无子命令)按 P1 不变量仍为 `rc=3 NOT_IMPLEMENTED`。

协议子集:`initialize`(protocolVersion 协商,支持 `2025-11-25`、`2025-06-18`、`2025-03-26`、`2024-11-05`,记录 clientInfo;后两个是 P8 原有,**P9 新增前两个**——Hermes 的 MCP SDK 请求 `2025-11-25`、OpenClaw 请求 `2025-06-18`,P8 对二者回 `-32602` 并直接断连,真实接线必死;明显伪造的版本如 `1999-01-01` 仍按 P8 契约 `−32602` 拒绝)、`notifications/initialized`(无响应)、`tools/list`、`tools/call`、`ping`。未知方法 → `-32601`;解析错误 → `-32700`;无效参数(未知工具名、缺必填、类型/枚举不符、未知参数名)→ `-32602`;策略拒绝 → 工具结果 `isError=true` 且带原因(绝无空壳成功)。

工具面 22 个(命名 `hub_<domain>_<action>`;参数 JSON Schema 全声明,`additionalProperties:false`):

| 面 | 工具 |
|---|---|
| 读(15) | `hub_knowledge_search` `hub_knowledge_index` `hub_project_list` `hub_project_status` `hub_path_check` `hub_integration_list` `hub_integration_verify` `hub_doctor` `hub_update_status` `hub_update_history` `hub_session_list` `hub_memory_list` `hub_machine_status` `hub_cas_status` `hub_cas_get` |
| 写(7) | `hub_shared_write` `hub_session_append` `hub_cas_put` `hub_project_new` `hub_conflict_scan` `hub_conflict_find` `hub_conflict_record` |

v1 不暴露:`session seal`、激活/回滚/审批标记、hub 域写入、`update check`(联网检查)、`resources`/`prompts` 原语。

`hub_shared_write {kind, path, content}`:`kind` 限共享域七种(`artifact cas global-knowledge global-memory prompt rule skill`);`path` 强制 `shared/` 前缀且为 HUB_ROOT 相对路径;`content` 内联 → 服务端落临时文件 → 走 `hub write` **同一代码路径**(kind 白名单、域归属、越界/symlink 逃逸/设备边界、flock+备份+原子写),写后读回校验哈希。返回 `{sha256, bytes, path}`,path 恒为 HUB_ROOT 相对路径(绝不返回绝对路径)。

硬拒矩阵(逐条有测试,绝无空壳成功):写到 `shared/` 之外(`hub/`、`projects/` 根);绝对路径(POSIX 与 Windows 盘符);`..` 穿越;`.`/空段;反斜杠路径;symlink 逃逸(越出共享域或越出 HUB_ROOT);受保护 basename(`agents.md`/`claude.md`/`soul.md`/`.cursorrules`,大小写不敏感,含 APFS casefold)——即使 hub 侧核心闸门在本机已关,MCP server 内建黑名单硬拒(纵深防御);非共享域 kind(含 `project-data`,其目标是 `projects/*/data`,在共享域之外);目标目录不存在(无隐式 mkdir);共享内容含本机身份(本机 HUB_ROOT/home 绝对路径、`/home/<用户>/`、主机名)。

审计:每次**写类**调用(`hub_shared_write`、`hub_session_append`、`hub_cas_put`、`hub_project_new`、`hub_conflict_record`)追加 `hub/var/log/mcp-audit.jsonl`(0600,机器本地,`hub/var/` 已 gitignore),字段:`ts`、`client`(initialize 的 name/version)、`proto`、`tool`、`args_sha256`(参数哈希,**不存内容**)、`result`(路径/哈希/ID 等元数据)、`rc`(成功 0/拒绝 1)、`root`。读调用不写审计。`--no-audit` 可关闭(不建议)。

并发:本机多进程由 `hub write` 的 `.lock` flock 覆盖;跨机冲突交给 Syncthing + `hub_conflict_*` 工具(设计内,不引入分布式锁)。

接线配方(**P9 已验证**,2026-12-13 用户批准 `hub/var/integrations/approvals/p9-wiring.json`,scope=wiring、components 含 hub-mcp;撤销=删该文件)。下列命令在本机与主机两侧**真实执行过**,冒烟结果见 `hub/var/log/acceptance/phase09/`(99 gate 复跑会重新取证):

```bash
# Hermes —— 全部 env 必须进单个 --env(多个 --env argparse 只保留最后一个);
# 探测到工具后的 [Y/n] 交互用 printf 'Y\n' 管道喂(无 TTY 时否则 Cancelled)
printf 'Y\n' | hermes mcp add hub \
  --command "$HOME/.local/bin/hub" --args mcp serve \
  --env "HUB_ROOT=$HOME/harness-hub"
hermes mcp test hub                        # 已验证:✓ Connected、✓ Tools discovered: 22
hermes config set mcp_servers.hub.tools.include '["hub_knowledge_search","hub_knowledge_index","hub_memory_list","hub_session_list","hub_project_list","hub_project_status","hub_cas_get","hub_cas_status","hub_conflict_find","hub_conflict_scan","hub_doctor","hub_machine_status","hub_shared_write","hub_session_append","hub_cas_put","hub_conflict_record"]'

# OpenClaw —— 落盘条目字段:command/args/env/toolFilter.include(条目过滤字段是
# toolFilter.include,不是 tools.include;bm_reindex 之类非 MCP 工具名写了也永不匹配)
openclaw mcp add hub --command "$HOME/.local/bin/hub" --args mcp serve --env "HUB_ROOT=$HOME/harness-hub"
openclaw mcp list                          # 已验证:列表含 hub
```

回滚(两侧同形,均已写入 HANDOFF):`hermes mcp remove hub` + 恢复改前备份
`~/.hermes/backups/config/`(改前必备份);OpenClaw 恢复 `~/.openclaw/openclaw.json.bak`。
主机侧注册由主机 agent 自行执行并自留备份(其回复见 `_p9-a2a/REPLY-1.md`)。

接线踩到的两个坑(已修,记录以免复踩):
1. **协议协商**:P8 只支持 `2025-03-26`/`2024-11-05`,Hermes SDK 请求 `2025-11-25`、OpenClaw 请求 `2025-06-18`,
   服务端回 `-32602` 后客户端直接断连,`hermes mcp add` 表现为 `Failed to connect: unsupported protocolVersion`。
   P9 起四个版本全部可协商(单测 `TestInitializeNegotiatesModernRevisions` + gate 实时探针)。
2. **返回 sha 与落盘 sha 的时序**:`hub_shared_write` 返回的 `sha256` 是**传入正文**的哈希。
   `global-knowledge`/`global-memory` 落盘先写正文(写入瞬间 `sha256sum` == 返回值),
   hub 随后(实测 ≤11 秒)补 frontmatter(permalink/title/type),此后落盘 sha 必变;
   冲突件的 permalink 还会自动去重加 `-1` 后缀。跨机核对收敛必须**落盘 sha 对落盘 sha**,
   且比较要在 hub 补完 frontmatter 之后做(拿返回值比会假阴性)。

## 未实现(NOT_IMPLEMENTED,`rc=3`)

P8 仍保持未实现(属未来阶段/审批项):`status`、`audit`、`gc`(顶层)、`export`、`reindex`、`integration activate|deactivate|stage|apply`、`knowledge embed`、`memory seal`、`canary`、`project archive`,以及全部裸命令族(含 `hub mcp` —— 子命令 `serve` 已实现,裸族按 P1 不变量仍 `rc=3`,与 `hub update`/`hub session` 同先例)。

MCP 面 v1 不暴露:`session seal`、激活/回滚/审批标记、hub 域写入、`update check`、`resources`/`prompts`。

## 激活后稳态(P8 更新)

A12(2026-12-13,用户批准)已完成真实激活:`hub/var/integrations/current` → `releases/superpowers-20261213T033234Z-522986da`。P1–P7 各 gate 的「current ABSENT / doctor 必须 rc=0」类断言自此过时。

- `hub doctor` 稳态 `rc=1` = 27 PASS + 2 WARN(readiness「current 存在」+ update-lock「stale lock reclaimable」),均设计内,非故障。
- 审批标记 `hub/var/integrations/approvals/superpowers.json` 保留 = 该组件常设激活授权;撤销 = 删除该文件。
- **⚠ 严禁对真实根重跑 `96-p6-gate.sh` / `97-p7-gate.sh`**:两 gate 的「apply dry-run 零写入」检查在真实根跑不带 `--dry-run` 的 `update apply superpowers --json`,标记常在时重跑 = 触发真实激活(2026-12-13 实测触发过第二代)。
