# DEPENDENCY INVENTORY — 依赖清单(P7 最终交付)

核验日期:2026-12-13。构建主机:primary(Arch Linux,x86_64,内核 7.3.7)。

## 1. hub 二进制(Go)

- **模块**:`hub`(`hub/src/go.mod`),`go 1.27`。
- **外部依赖:零**。`go.mod` 无 `require` 行;`go version -m` 仅显示标准库 + `mod hub (devel)`。hub 完全由 Go 标准库构建(`net/http`、`crypto/sha256`、`encoding/json`、`os/exec`、`syscall/flock` 等)。
- **构建**:`go build`,`CGO_ENABLED=1`,`GOARCH=amd64`,`GOOS=linux`,工具链 go1.27.5-X:nodwarf5。
- **源码规模**:`hub/src` 共 11,977 行 Go(32 个非测试 `.go` 文件,26 个包;22 个包含测试)。
- **运行时调用**(经 `os/exec`,非链接):`git`(2.56.1)。

## 2. 构建 / 测试 / 交付工具链

| 工具 | 版本 | 用途 | 许可 |
|---|---|---|---|
| Go | go1.27.5-X:nodwarf5 | 构建 hub、`go test`/`vet`/`gofmt` | BSD-3-Clause |
| git | 2.56.1 | 版本控制、bundle、fixture 上游 | GPL-2.0 |
| Python | 3.14.10 | 验收脚本 JSON 解析、fixture 构造 | PSF-2.0 |
| zstd | 1.6.0 | 交付包压缩(`.tar.zst`) | BSD-3-Clause |
| bash / coreutils / findutils | 系统 | 验收 gate 脚本 | GPL |
| flock(util-linux) | 系统 | 更新锁互斥 | GPL-2.0+/LGPL |
| sqlite3 CLI | 3.55.0 | 知识层 FTS5 派生索引(`hub knowledge index/search` 经 `os/exec` 调用) | BSD-3-Clause |

## 3. 受管集成组件依赖(隔离安装,不入 hub 二进制)

### basic-memory v1.1.0(uv-python,隔离环境)
- 运行环境:Python ≥3.12(本机 uv 可建 3.14 环境);组件目录 `hub/var/components/basic-memory-1.1.0/`。
- 重依赖(上游 pyproject@pin 实测,均隔离在 uv 环境内,不触碰系统 python):`sqlalchemy`、`aiosqlite`、`fastapi`、`fastmcp==4.2.6/4.2.7`、`fastembed`、`alembic` 等。
- 启动环境(P4 约定):`BASIC_MEMORY_CONFIG_DIR` 置于 hub/var、`auto_update=false`、`DISABLE_TELEMETRY=1`、`FASTMCP_SHOW_SERVER_BANNER=0`(否则 banner 查 PyPI 卡死 MCP stdio)。
- semantic 模式需下载 embedding 模型(BAAI/bge-small-en-v1.5,67.4 MB)= 审批项 A7,**未下载**;text 模式为离线路径。
- 许可:AGPL-3.0-or-later(进程隔离,见 LICENSE-REPORT §4.1)。

### skills-cli 1.10.1(npm,隔离组件目录)
- 运行环境:node ≥22.20.0(本机 v26.15.0 满足);组件目录 `hub/var/components/skills-cli-1.10.1/`(含 `node_modules`、`package.json`、`package-lock.json`)。
- 安装:`npm --ignore-scripts`(不执行 postinstall),独立组件目录,**不装全局 npm**。
- 许可:MIT。

### 未装组件(deferred / experimental)
- skills-manager v1.44.0(desktop_app,MIT)、agent-orchestrator v0.16.0(orchestrator_service,Apache-2.0)、cognee v1.6.12(knowledge_backend,Apache-2.0):均未安装,无运行时依赖落地。

## 4. 系统服务(本机既有,Hub 不接管)

- syncthing v2.2.0(MPL-2.0):文件同步;配置真身 `~/.local/state/syncthing/config.xml`;Hub 只读探测,绝不改设备/folder/`.stignore`/versioning。
- 知识层派生索引:SQLite FTS5,**经系统 `sqlite3` CLI(3.55.0)以 `os/exec` 调用**(与 git 同一系统工具策略),hub 不链接任何 sqlite Go 库 ⇒ 保持零外部 Go 依赖。索引 DB 在 `hub/var/kb/knowledge-fts5.db`(派生数据,可重建,gitignored)。

## 5. 依赖固定与漂移

- 六组件 version+commit 全部 pin 于 `manifest.lock.toml`;`verified_at`=2026-12-13。
- 上游版本/Stars 每日漂移:任何 pin 前必须重新实时核验(GitHub API + raw)。
- 系统包(python/node/git 版本)由 Arch pacman 管理;2026-12-13T00:35:45 外部 pacman 移除 rdma-core 曾致 P3/P4 site-packages 断言漂移(A11,用户决策),非 hub 依赖。
