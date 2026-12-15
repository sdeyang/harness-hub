# INTEGRATION MATRIX — 六组件当前状态(P7 最终交付)

数据源:`hub/integrations/manifest.lock.toml`(pin/lock 层 SSOT)。核验日期:2026-12-13(`verified_at`)。
`hub integration verify` 实测:`components=6 failures=0`(3 admitted 缓存比对 OK;3 deferred/experimental 按设计不缓存 ⇒ SKIP)。
**激活状态:全部未激活**——`hub/var/integrations/current` = ABSENT(零激活不变量);真实激活 = `REQUIRES_USER_APPROVAL`(A12)。

## 状态总表

| id | repo | version | commit(pin) | license | status | adapter | 激活 |
|---|---|---|---|---|---|---|---|
| superpowers | obra/superpowers | v7.1.0 | `522986dabe61efd8bee711a6ffe30df679cf6195` | MIT | admitted | harness_plugin | ❌ 未激活(A1–A3 待批) |
| skills-cli | vercel-labs/skills | 1.10.1 | `71e158fd4abf3aa2f1c9d51d06e83d74a1cfa862` | MIT | admitted | skills_pipeline | ❌ 未接入任何 Harness |
| basic-memory | basicmachines-co/basic-memory | v1.1.0 | `51036fbadc850dc1686dcb9c22df76885d153201` | **AGPL-3.0-or-later** | admitted | mcp_stdio_process | ❌ 未激活(A4/A5 待批;进程隔离,绝不链接进 hub 二进制) |
| skills-manager | xingkongliang/skills-manager | v1.44.0 | `172ba80bf2fba235be32a5ee508c7e2556a1da8c` | MIT | deferred | not-admitted | ❌ 暂缓(须指向 shared/skills 且不造第二真源) |
| agent-orchestrator | OrchestratorInc/agent-orchestrator | v0.16.0 | `cee88fa5a95f1637b71ad83e9dee5b3f229948d5` | Apache-2.0 | deferred | not-admitted | ❌ 不装(P4+ 需要时先验 Linux 发布与 Harness 兼容) |
| cognee | topoteretes/cognee | v1.6.12 | `ceca6179974e606842d07c1c8f3d09a676303f78` | Apache-2.0 | experimental | not-admitted | ❌ 默认不装(仅当 basic-memory+FTS5 实测不足) |

## 系统组件(非 pin,用本机既有服务)

| 组件 | 版本 | license | 角色 |
|---|---|---|---|
| syncthing | 本机 v2.2.0 运行中 | MPL-2.0(上游) | SYSTEM:Hub 不接管配置/升级;`.stignore` 属用户文件,Hub 拒绝写 |
| git | 本机 2.56.1 | GPL-2.0 | SYSTEM |
| Go(hub 构建) | go1.27.5 | BSD-3-Clause | 构建工具链;hub 二进制零外部 Go 依赖 |

## 版本固定承诺

- 六个组件的 version + commit 全部 pin 在 `manifest.lock.toml`;`archive_sha256` 对无归档 asset 的源标 `not_applicable`(以 commit+tree 校验)。
- `update check` 在线比对 release tag(不用浮动 main);2026-12-13 基线六组件全 `CURRENT`(无漂移)。
- 任何 pin 变更或重新激活前必须重新实时核验上游(版本与 Stars 每日漂移)。
- copyleft license(basic-memory AGPL)⇒ `update plan` 自动标 `requires_user_approval=True`。

## 与 STATE.md 的差异更正

STATE.md(P6 版)曾把 agent-orchestrator 与 cognee 的 license 记为 MIT;**以 manifest.lock.toml 为准 = Apache-2.0**(INTEGRATIONS.md P0 评估亦为 Apache-2.0)。本矩阵采用 manifest 值。
