# DESIGN — harness-hub 架构基线(P0)

核查时间:2026-12-12 22:28–22:40 +08:00。证据:`hub/var/log/acceptance/phase00/`(下文简称 `EV/`)。
标注约定:【事实】=本机实测或上游官方原文;【推断】=基于事实的推理;【已决策】=本基线采纳;【提议】=待 P1+ 实现验证;【待决策】=需用户或后续阶段定夺。

## 1. 系统目标

本地优先、离线可用、最终一致、可审计、可恢复的多机多 Harness 工作空间。共享逻辑资产:Skills、Knowledge、Memory、Data(CAS)、Projects、Integrations(受管上游组件)、Devices。
不承诺:离线并发修改同一可变文件的自动无冲突合并。

## 2. 本机环境事实【事实,EV/00,01,06】

- 主机 primary,Arch Linux,内核 7.3.7-arch1-1,x86_64。
- `/home/user` 位于 `/`(ext4,rw,noatime);HOME 与 HUB_ROOT 同一设备,无跨设备 rename/hardlink 问题。
- 文件系统语义实测通过:symlink、目录 symlink、hardlink、同目录 rename、flock、大小写敏感、UTF-8 文件名、可执行位(EV/06)。无 noexec。
- 工具链:git 2.56.1、go 1.27.5、rustc/cargo 1.100.1、uv 0.13.14、python 3.14.10、node v26.15.0、npm 12.2.3、syncthing v2.2.0、sqlite3 3.55.0、zstd 1.6.0、flock(EV/01)。
- HUB_ROOT `/home/user/harness-hub` 已存在且为空目录,无迁移事项。
- XDG 指针均不存在:`~/.config/hub`、`~/.local/bin/hub` 缺失(P1 创建时不会覆盖任何现有对象)。

## 3. Harness 与同步现状【事实,EV/01,02,03b,04,05】

| Harness | 状态 | 版本 | 备注 |
|---|---|---|---|
| Hermes | INSTALLED | v1.0.2 (2026.12.11, upstream 2944df72) | `hermes plugins install` 支持 `--ref <40位 commit SHA>`(本机 --help 实测,EV/02) |
| OpenClaw | INSTALLED | 2026.9.9 (bcfc888) | `openclaw plugins install` 支持 path/archive/npm/git/clawhub/marketplace(EV/04);另有 `plugin-skills/` symlink 机制 |
| Claude Code | NOT_INSTALLED | — | `~/.claude` 不存在 |
| Codex CLI | NOT_INSTALLED | — | 二进制不在 PATH;但 `~/.codex` 配置目录存在(历史残留,含 plugins/、auth.json) |
| Gemini CLI | NOT_INSTALLED | — | `~/.gemini` 不存在 |
| OpenCode | NOT_INSTALLED | — | `~/.config/opencode` 不存在 |

Syncthing v2.2.0 运行中(`serve --no-browser`),配置真身 `~/.local/state/syncthing/config.xml`;现有若干 folder 与 peer 设备;无任何 harness-hub 相关 folder(EV/05,设备 ID 已截断)。Hub 不接管 Syncthing 配置。

## 4. 三域与 Git 边界【已决策】

- `hub/`(系统域,Git #1):Hub 源码/测试/文档/配置模板/受管清单/运行态。第三方上游完整 clone 只放 `hub/var/cache/upstream/`,不进 Hub Git。
- `shared/`(共享域,Git #2,0700):跨项目 Skills/Rules/Knowledge/Prompts/全局 Memory 结论/共享 CAS/封存 Session/不可变交换包。
- `projects/<name>/`:project.toml(repo 外)+ repo/(独立 Git,Harness cwd)+ data/ + var/。
- HUB_ROOT 与 projects 根禁止 git init。不同步任何 `.git/`。

## 5. Root Resolver【已决策】

优先级:CLI `--root` > `$HUB_ROOT` > `~/.config/hub/config.toml` > 编译默认 `/home/user/harness-hub`。其他机器无本机 root 配置必须报错,不得回退主机器路径。所有写路径:规范化 → 校验 `..`/symlink escape/跨域/设备边界 → flock → 备份 → 同目录临时文件 → 校验 → fsync → rename → fsync 父目录。禁止模块内散落绝对路径。

## 6. 多设备一致性模型【已决策,详见 ADR-0002】

平等 peer;Git 管版本化内容(remote 或不可变 bundle);Syncthing 只管白名单内非 Git 数据(CAS Blob、封存 session/inbox/git-bundles、选定 project.toml/项目 data);SQLite/索引/cache/log/lock/tmp/`.hub/`/`hub/var/`/`hub/etc/` 绝不同步。machine-id 为 UUID,存 `hub/etc/machine.toml`,不同步不入 Git。

## 7. 集成四层模型【已决策,详见 INTEGRATIONS.md】

Upstream(只读)→ Pin/Lock(commit+checksum+license+核验日期)→ Adapter/Overlay(Hub 自有,不污染上游)→ Integration Generation(staging 重组+测试,`current` 原子指针激活)。Superpowers 按完整 `harness_plugin` 组件管理,禁止扁平复制 skills 冒充集成。

## 8. SSOT 表【已决策】

| 资产 | 唯一真源 |
|---|---|
| Hub 自有 Skills 原文 | `shared/skills/` |
| Knowledge 原文 | `shared/knowledge/` |
| 全局 Memory 结论 | `shared/memory/` |
| 项目私有 Memory/数据 | `projects/<name>/` |
| Session 原始事件 | `shared/artifacts/sessions/<harness>/<machine-id>/` 封存分片 |
| 项目源码 | 各项目 repo Git |
| 跨项目 CAS | `shared/data/`(仅显式授权复用) |
| Superpowers 上游树 | `hub/var/cache/upstream/superpowers/<commit>/` + generation 组件(派生,可重建) |
| 第三方 DB/索引/cache | `hub/var/`(派生数据) |

## 9. CLI 最低契约【已决策,见任务书 §11】

未实现子命令必须返回 `NOT_IMPLEMENTED` 非零退出码。`doctor --json`:0=通过,1=警告/部分,2=阻断。

## 10. 实现语言【已决策】

Go 单二进制(`hub`),本机 go 1.27.5 可用【事实】。理由:交叉编译、静态二进制便于 dist/releases 与 peer 分发、标准库覆盖 flock/rename 语义(本机 ext4 已实测通过)。Python 组件(basic-memory 候选)只能经 uv 独立环境,禁止系统 `/usr/bin/python` 装依赖。

## 11. 主要风险与边界

- Hermes 无 post-compaction hook:Superpowers bootstrap 在超长会话 compact 后可能丢失(上游 README 明示),只能新会话恢复——记录于 ADAPTERS,不承诺自动恢复。
- OpenClaw 无上游官方 Superpowers 安装路径:未经 session-start canary 不得声称支持。
- Syncthing 现有 folder 不含 harness-hub:多设备同步启用属用户决策(待决策)。
- 无 remote 的 Git 历史交换只能 bundle,状态标 PENDING。
- CAS GC 无法确认全部 peer 引用时只报告不删除。
