# SHARED-DATA-SCOPE — 非 skills 数据留 `shared/` 的口径收口(S6)

日期:2026-12-14。依据:用户 2026-12-14 skills 作用域链决定(「skills 以外的数据留在
`shared/` 共享目录」,见 STATE「S1–S6 路线图」节)+ ADR-0002(git 历史与机器本地运行态
不作为普通文件跨机travel)。本文是 `shared/` 域数据口径的唯一事实源;计数均为 2026-12-14
笔记本侧现场实测。

## 1. 总表:`shared/` 顶层九个条目

| 条目 | 用途 | 磁盘文件 | git 跟踪 | Syncthing 同步 | 写入口径(kind) |
|---|---|---|---|---|---|
| `shared/agents/` | 三级技能树 SSOT(S1–S5) | 1443 | 1296 | 是 | `skill` |
| `shared/knowledge/` | 知识层 SSOT(kbindex 索引域) | 13(7 跟踪 + 6 `.lock`) | 7 | 是 | `global-knowledge` |
| `shared/memory/` | 全局记忆 SSOT(`hub memory seal` 只读封存) | 5(3 跟踪 + 2 `.lock`) | 3 | 是 | `global-memory` |
| `shared/rules/` | 共享规则(预留,仅 `.gitkeep`) | 1 | 1 | 是 | `rule` |
| `shared/prompts/` | 共享提示词(预留,仅 `.gitkeep`) | 1 | 1 | 是 | `prompt` |
| `shared/skills/` | 遗留技能根(skillpipe `scope=legacy`,2 个技能) | 5(3 跟踪) | 3 | 是 | `skill` |
| `shared/data/` | CAS 内容寻址存储(2 blob + 2 refs) | 4 | **0**(gitignore) | 是(刻意) | `cas` |
| `shared/artifacts/` | 交换数据:session 分片 / sync-base / git bundle / P10 演练件 | 16 | **0**(gitignore) | 是(刻意) | `artifact` |
| `shared/README.md` | 域说明 | 1 | 1 | 是 | —(文档) |

kind 映射的权威来源 = `hub/src/internal/domain/domain.go` 的 `kindPatterns`:shared 域
共 7 个写 kind(`global-memory`/`global-knowledge`/`skill`/`rule`/`prompt`/`cas`/`artifact`),
与上表一一对应;MCP 面 `hub_shared_write` 放行同一 kind 集合(`project-data` 硬拒)。
**没有第八种 shared 写入口径** —— 域模型本身就是口径清单。

## 2. 三类口径:哪些留、哪些排除、为什么

### A 类:静态共享内容 —— 留 `shared/`,git 跟踪 + Syncthing 同步

`shared/agents/`(技能树正文)、`shared/knowledge/`、`shared/memory/`、`shared/rules/`、
`shared/prompts/`、`shared/skills/`(遗留)、`shared/README.md`。

理由:跨机有意义、变更低频、需要 git 历史与跨机一致。技能树正文含 `.archive/`(已归档
技能,静态数据,照常入库)。`.lock` 文件(atomicio  flock 锁)由 `shared/.gitignore` 的
`*.lock` 排除,不入库。

### B 类:交换数据 —— 留 `shared/`,**不**入 git、**走** Syncthing

`shared/data/`(CAS blob,经 kind `cas` 写入)与 `shared/artifacts/`(session 分片、
sync-base 记录、git bundle、演练交换件)。

理由(ADR-0002 + `shared/README.md` 原文):交换数据刻意不版本化 —— gitignore 排除
(`shared/.gitignore` 的 `data/` 与 `artifacts/` 两行),但处于 Syncthing 同步范围内,
跨机可见性靠文件同步而非 git。CAS blob 经 `shared/data/` 同步交换(P10 已证交换时点);
session 分片 append-only,跨机可见是设计使然。

### C 类:每 agent 运行时状态 —— 留磁盘、**双端排除**(git 已排,Syncthing 侧有缺口)

`shared/agents/` 下各 scope skills 根的 `.usage.json`(0600 台账)、`.curator_ledger.jsonl`(纯追加,
实测 245KB)、`.curator_state`(含本机绝对路径)、`.bundled_manifest`(按 Hermes 版本
绑定)、`.locks/`、`.hub/`、`__pycache__/`、`*.pyc`。

理由:机器/版本绑定且持续写入,入库必然跨机冲突;跨机同步同样有害(追加型台账双端
并发写 = Syncthing 冲突件制造机)。git 侧已由 `shared/.gitignore` 的 9 条作用域规则
排除(S2 起);**Syncthing 侧现仅 `*.lock`/`.*.lock`/`__pycache__/`/`.hub/` 挡住部分**,
`.usage.json`/`.curator_ledger.jsonl`/`.curator_state`/`.bundled_manifest`/`.locks/`
自 S5(主机树入同步范围)起仍跨机同步 —— 增补清单与影响分析见
`hub/var/log/acceptance/s6/stignore-dryrun.md`(硬边界,`REQUIRES_USER_APPROVAL`,
本阶段只出 dry-run 未实际改 `.stignore`)。

## 3. 排除规则现状(两侧对照)

- git 侧:`shared/.gitignore` = `data/`、`artifacts/`、`*.lock` + agents 运行时态 7 条
  (`agents/**/.usage.json`、`.usage.json.lock`、`.curator_ledger.jsonl`、`.curator_state`、
  `.bundled_manifest`、`.locks/`、`.hub/`)+ 字节码 2 条(`agents/**/__pycache__/`、
  `agents/**/*.pyc`)。纯度判据:`git -C shared add -A -n` 中非 `.adopt.json` 条目 = 0。
- Syncthing 侧:HUB_ROOT `.stignore`(53 行,sha256 `71170e3b0e36866766a5ca4fd687f43b06e016ba8df51aa10f555a7d173ae0ad`,
  与 `hub/integrations/hub-syncignore.template` 逐字节一致,两端一致)挡 `.git/`、`.hub/`、
  `hub/var/`、`hub/dist/`、`hub/etc/`、`*.db*`、索引/缓存/临时/日志/锁、`projects/*/repo/`;
  **未挡** C 类中除锁/`__pycache__`/`.hub` 外的 5 项 → 即 dry-run 增补对象。
- `.adopt.json`(S4 出处记录,**每 scope skills 根一个**)是 A 类静态文件:刻意不入
  `shared/.gitignore`(须跨机可见),格式与语义见 skill `harness-hub` 的
  `references/skill-scope-layout.md`。

## 4. 结论(口径收口声明)

1. **留 `shared/` 的**:A 类静态内容(git+同步)、B 类交换数据(仅同步)、C 类运行时
   状态(仅磁盘,双端排除为目标态)。九条目之外不在 `shared/` 域新增数据类别;新增
   类别必须先在 `domain.go` `kindPatterns` 注册写入口径,否则 CLI/MCP 两面都写不进。
2. **已排除的**:git 侧 11 条规则全部生效(纯度 0);Syncthing 侧 5 项缺口只出 dry-run
   待用户批准(硬边界)。
3. **内容卫生不变量**:共享文件禁机器绝对路径/用户名/主机名(STATE 已知陷阱;MCP 面
   由 `SharedContentGuard` 强制,CLI `hub write` 无此检查)。树内既有含 `/home/user`
   文件的核实统计 = 只读统计、未改内容,结论见 STATE 运维记录 2026-12-14 S6 条。
4. 本文档与 `hub/docs/STATE.md`、`hub/integrations/hub-syncignore.template` 共同构成
   同步边界事实源;改任何一侧须同步改本文。