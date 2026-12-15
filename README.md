# harness-hub

**[English](#english) · [中文](#中文)**

---

<a id="english"></a>
English
=======

A multi-harness skills / knowledge / memory hub. A single Go binary (`hub`) manages a three-domain root and lets multiple harnesses — Hermes, OpenClaw, Claude Code, Codex CLI, Gemini CLI, OpenCode — share one set of Skills, Knowledge, Memory, Data (CAS), Projects and managed upstream Integrations. Every upstream component is version-locked, updatable, re-integrable, verifiable and rollable-back.

Design principles: local-first, offline-capable, eventually consistent, auditable, recoverable.

## Core features

- **Three-domain root** — `hub/` (system domain: source, lockfiles, managed manifests), `shared/` (shared domain: cross-machine knowledge / memory / skills), `projects/<name>/repo/` (one independent repo per project)
- **Upstream component management** — pin / lock / adapter / generation; atomic activation (temp symlink + rename switch) and rollback
- **CLI** — `hub doctor` / `init` / `status` / `audit`, `skills list|import|verify|adopt`, `knowledge index|embed|search` (FTS5 + vector hybrid), `memory seal`, `project archive`, `cas` / `bundle`, `update`, `integration stage|apply|activate|deactivate` (approval-gated), `canary`
- **MCP server** — `hub mcp serve` exposes shared read/write, search and status tools to harnesses, with a built-in blacklist for protected instruction files
- **Multi-machine sync** — Syncthing (file layer) + git meeting point (version layer), with reconciliation and self-healing audit scripts
- **Exit-code contract** — `0` ok / `1` error / `2` doctor blocking / `3` NOT_IMPLEMENTED / `4` SYNC_PENDING; unimplemented commands must return 3, silent no-op success is forbidden

## Build

```sh
cd src
go build -o dist/bin/hub .
go vet ./... && go test ./...
```

Requires Go ≥ 1.27. Runtime dependencies: `sqlite3` (knowledge index / vector store); Syncthing and Git are optional, used by the sync layer.

## Repository layout

```
src/            Go source (module hub): internal/{cli,root,domain,manifest,gen,
                update,integration,mcp,kbindex,kbvec,skillpipe,cas,bundle,
                conflict,pathsec,atomicio,tomlmini,doctor,session,memseal,
                canary,...}
docs/           Design & acceptance documents (DESIGN, ADRs, USAGE,
                INTEGRATIONS, LICENSE-REPORT, ...)
integrations/   Deployment templates: post-commit auto-push hook, Syncthing
                ignore template, basic-memory MCP wiring drafts, backup gc
                script, lockfiles
LICENSE         PolyForm Noncommercial 1.0.0
```

## Configuration

- Ground truth: `hub/etc/config.toml` + `hub/etc/machine.toml` (machine-bound; never committed, never synced)
- Root resolution priority: CLI `--root` > `$HUB_ROOT` > `~/.config/hub/config.toml` > compiled default
- `hub/var/` (activation pointer, approval markers, acceptance evidence, backups) is runtime state and is not committed

## Contributors

- **零曦 (sdeyang)** — project owner; product direction, requirements and decisions
- **Hermes Agent** — architecture implementation, code, documentation and operations automation

## License

PolyForm Noncommercial License 1.0.0 (source-available, non-commercial purposes only; full text in `LICENSE`, rationale in `docs/LICENSE-REPORT.md`). Commercial use requires separate permission from the copyright holder.

---

<a id="中文"></a>
中文
====

多 Harness 技能/知识/记忆中枢。单个 Go 二进制（`hub`）管理三域根目录，让 Hermes、OpenClaw、Claude Code、Codex CLI、Gemini CLI、OpenCode 等多个 harness 共享同一套 Skills / Knowledge / Memory / Data（CAS）/ Projects 与受管上游 Integrations；每个上游组件可锁版本、可更新、可重新整合、可验收、可回滚。

设计原则：本地优先、离线可用、最终一致、可审计、可恢复。

## 核心能力

- **三域根** —— `hub/`（系统域：源码、锁清单、受管清单）、`shared/`（共享域：跨机知识/记忆/技能）、`projects/<name>/repo/`（各项目独立 repo）
- **上游组件管理** —— pin / lock / adapter / generation；原子激活（同目录临时 symlink + rename 切换）与回滚
- **CLI** —— `hub doctor` / `init` / `status` / `audit`，`skills list|import|verify|adopt`，`knowledge index|embed|search`（FTS5 + 向量混合检索），`memory seal`，`project archive`，`cas` / `bundle`，`update`，`integration stage|apply|activate|deactivate`（审批门控），`canary`
- **MCP server** —— `hub mcp serve` 向 harness 暴露共享读写、检索与状态工具，内建受保护指令文件黑名单
- **多机同步** —— Syncthing（文件层）+ git 汇合点（版本层），配套对账与自愈体检脚本
- **退出码契约** —— `0` ok / `1` error / `2` doctor blocking / `3` NOT_IMPLEMENTED / `4` SYNC_PENDING；未实现命令必须 rc=3，禁止空壳成功

## 构建

```sh
cd src
go build -o dist/bin/hub .
go vet ./... && go test ./...
```

要求 Go ≥ 1.27。运行时依赖 `sqlite3`（知识索引/向量库）；Syncthing 与 Git 为同步层可选依赖。

## 目录结构

```
src/            Go 源码（module hub）：internal/{cli,root,domain,manifest,gen,
                update,integration,mcp,kbindex,kbvec,skillpipe,cas,bundle,
                conflict,pathsec,atomicio,tomlmini,doctor,session,memseal,
                canary,...}
docs/           设计与验收文档（DESIGN、ADR、USAGE、INTEGRATIONS、
                LICENSE-REPORT 等）
integrations/   部署模板：post-commit 自动推送 hook、Syncthing ignore 模板、
                basic-memory MCP 接线草稿、备份 gc 脚本、锁清单
LICENSE         PolyForm Noncommercial 1.0.0
```

## 配置

- 真身：`hub/etc/config.toml` + `hub/etc/machine.toml`（机器绑定，不入 Git、不同步）
- Root 解析优先级：CLI `--root` > `$HUB_ROOT` > `~/.config/hub/config.toml` > 编译默认
- `hub/var/`（激活指针、审批标记、验收证据、备份）为运行态，不入 Git

## 贡献者

- **零曦 (sdeyang)** —— 项目所有人；产品方向、需求与决策
- **Hermes Agent** —— 架构实现、代码、文档与运维自动化

## 许可

PolyForm Noncommercial License 1.0.0（source-available，仅非商用；全文见 `LICENSE`，决策依据见 `docs/LICENSE-REPORT.md`）。商用须由版权人另行授权。
