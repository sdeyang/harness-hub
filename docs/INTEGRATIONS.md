# INTEGRATIONS — 上游候选评估与准入(P0)

核查时间:2026-12-12 22:30–22:45 +08:00,全部经 GitHub API/raw 实时取数;原始 JSON/文件存 `EV/upstream/`(EV=`hub/var/log/acceptance/phase00/`)。Stars 仅作知名度信号,不作准入依据。版本每日漂移:任何 pin 前必须重新核验。

## 准入总表(2026-12-12 实测)

| id | repo | 实测最新 release | HEAD commit | license | 活跃度(pushed_at) | 准入 |
|---|---|---|---|---|---|---|
| superpowers | obra/superpowers | v7.1.0(2026-12-12T00:03:32Z) | 522986dabe61efd8bee711a6ffe30df679cf6195(=tag v7.1.0) | MIT | 2026-12-12 | **CORE**(用户明确要求;harness_plugin) |
| skills-cli | vercel-labs/skills | v1.10.1(2026-12-04) | d6a9216cb6f70efaec9906aa923dd4a3d4b1f5a3 | MIT | 2026-12-11 | **CORE 候选→接受**(待 P2 验证目标路径) |
| basic-memory | basicmachines-co/basic-memory | v1.1.0(2026-12-06) | 342a8a0ad5d7eb1e6b96cc6381453574ada4c771 | **AGPL-3.0-or-later** | 2026-12-12 | **CORE 候选→条件接受**(P3 数据路径实测,失败则 FTS5 降级) |
| skills-manager | xingkongliang/skills-manager | v1.44.0(2026-11-12) | c907d45c125e26739428e9597a896f6b8cff8ad5 | MIT | 2026-12-08 | **OPTIONAL→暂缓**(默认不装;仅当可指向 shared/skills 且不造第二真源才复议) |
| agent-orchestrator | OrchestratorInc/agent-orchestrator | v0.16.0(2026-12-12) | b5e52c58613c9198e6339b6f7324610fae51f3b8 | Apache-2.0 | 2026-12-12 | **OPTIONAL**(不装;P4+ 需要时先验 Linux 发布与 Harness 兼容) |
| cognee | topoteretes/cognee | v1.6.12(2026-12-04) | 21d8e0fc61713c499afe37b37310a8527a9de000 | Apache-2.0 | 2026-12-10 | **EXPERIMENTAL**(默认不装;仅当 basic-memory+FTS5 实测不足) |
| syncthing | syncthing/syncthing | 本机 v2.2.0 运行中 | — | MPL-2.0(上游) | — | **SYSTEM**(用本机既有服务,Hub 不接管配置/升级) |
| git | — | 本机 2.56.1 | — | GPL-2.0 | — | **SYSTEM** |

## superpowers(详细)

起始 pin【已决策】:`v7.1.0` → `522986dabe61efd8bee711a6ffe30df679cf6195`(annotated tag 实测指向该 commit;与 main HEAD 一致;release 无二进制 assets,故 `archive_sha256` 不适用,以 commit+tree 校验,tree 完整未截断:EV/upstream/superpowers.tree-pinned.json)。license=MIT(LICENSE 文件实测首行 "MIT License")。component_type=harness_plugin;role=agent-development-methodology;update_channel=stable。

上游结构事实(tree@pinned):
- `skills/` 共 **15 个技能**:brainstorming、diagnosing-superpowers、dispatching-parallel-agents、executing-plans、finishing-a-development-branch、receiving-code-review、requesting-code-review、subagent-driven-development、systematic-debugging、test-driven-development、using-git-worktrees、using-superpowers、verification-before-completion、writing-plans、writing-skills。
- 插件 manifest:`.claude-plugin/`(plugin.json+marketplace.json,v7.1.0)、`.codex-plugin/plugin.json`(skills=./skills/, hooks={}, interface)、`gemini-extension.json`(contextFileName=GEMINI.md)、`.hermes-plugin/`(plugin.yaml: provides_hooks=[pre_llm_call];__init__.py 见 ADAPTERS)、`.opencode/plugins/superpowers.js`+`.opencode/INSTALL.md`;另有 `.cursor-plugin/.devin-plugin/.kimi-plugin/.muse-plugin/.antigravity-plugin/.pi/.agents`。
- `hooks/hooks.json`:Claude SessionStart matcher=`startup|clear|compact` → `hooks/run-hook.cmd session-start`;`hooks/session-start` 脚本存在;`tests/hooks/` 有上游自测。
- 文档:`docs/porting-to-a-new-harness.md`(不变量+验收程序)、`docs/releasing.md`、`RELEASE-NOTES.md`、`AGENTS.md`。
- 安装渠道(README 实测):Claude 官方市场/superpowers-marketplace;Codex 官方 openai/plugins 市场;Gemini `gemini extensions install`;OpenCode 见 INSTALL.md(V1 `plugin`/V2 `plugins`,V2≥2.0.4,pin `#v7.1.0`,V2 只载 ≥v6.4.1,Bun 缓存可能滞留旧版需清缓存);Hermes `hermes plugins install obra/superpowers --enable`+重启会话+无 post-compaction hook 警告。**无 OpenClaw 渠道**。
- 遥测:visual companion logo 拉取(含版本号);`SUPERPOWERS_DISABLE_TELEMETRY` 禁用;尊重 `DISABLE_TELEMETRY`/`CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC`。
- 网络行为:安装/更新需 Git 网络;技能读取离线可用(P4 smoke 验证)。
- 脚本执行:上游含 hooks 脚本与 scripts/;Hub 默认不执行任何脚本,P2 静态审查+哈希登记。
- Stars 336,714(仅信号)。

更新/回滚路径【已决策】:manifest 锁 tag+commit;`hub update check` 查 release/tag 不用浮动 main;apply 在 staging 重建各 Harness 插件包+contract tests;逐 Harness canary 通过才切 pin;失败保留旧 pin(混合版本);无法安全并行保留旧插件的 Harness 标 `MANUAL_ROLLBACK_REQUIRED`。

## skills-cli(vercel-labs/skills)

v1.10.1,MIT,engines node>=22.20.0(本机 v26.15.0 满足)。能力实测(README@HEAD):`add/find/install(从 lock 恢复)/sync/list/use/check/update/remove/init`;`skills-lock.json` v2 记录 `computedHash`(sha256 规范见 README)与 git 来源 `commit`;默认安装到 `.agents/skills/<name>`;有 Programmatic API(`import { installSkills } from 'skills'`)。
准入理由:lockfile+hash+commit 记录符合 Hub 可复现要求;node 满足;不装全局 npm(用独立组件目录 + pinned CLI)。风险:默认目标路径 `.agents/skills` 与 Hub SSOT `shared/skills/` 的关系——【待 P2 验证】能否显式指定目标;不可行则 Hub 只做 import→staging→投影,SSOT 恒为 shared/skills。生产运行不用浮动 `npx`。

## basic-memory

v1.1.0,AGPL-3.0-or-later(作为独立进程/MCP server 使用,不链接进 Go 二进制;许可报告须载明)。requires-python>=3.12(本机 uv 可建独立 3.14 环境)。依赖重:sqlalchemy/aiosqlite/fastapi/fastmcp==4.2.7/fastembed/alembic 等(pyproject 实测)。
准入条件(P3 实测,任一失败即禁用并降级 Markdown+SQLite FTS5):Markdown 真源可指向 Hub 指定路径;DB/WAL/SHM/索引可留 hub/var;MCP STDIO 可用;离线可查已有内容;不在 HOME 造第二真源;可导出普通 Markdown。

## 其余候选

- skills-manager:桌面 UI,若引入必须指向 shared/skills 且不与 Hub Git 同步冲突,否则 REJECTED。P0 暂缓不装。
- agent-orchestrator:OPTIONAL;实时核验显示 v0.16.0 活跃;不假设 Hermes/OpenClaw 兼容。
- cognee:EXPERIMENTAL,默认不装,不触碰生产数据。

## 通用安全规则(全阶段有效)

不执行 curl|sh、来源不明安装脚本、未审计 postinstall;pin commit/tag+checksum;临时 HOME、无凭证环境跑测试;第三方源码不提交进 Hub Git;不导入 Harness 密钥。
