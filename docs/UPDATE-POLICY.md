# UPDATE-POLICY — 上游更新、重新整合与回滚(P0 基线)

状态:已决策(accepted,2026-12-12,P0);实现属 P6,命令契约见任务书 §5.2/§11。

## 清单

`hub/integrations/manifest.lock.toml`(P2 起维护):每组件记录 id/repo/source_type/version/完整 commit/archive_sha256(适用时)/license SPDX/role/status/update_channel/adapter/adapter_api/component_type/install_mode/supported_harnesses/bootstrap_contract/compatibility/required_tests。占位值不得进入清单。

## 更新事务(apply 的强制顺序)

1. 取得本机更新锁(`hub/var/lock/`)。
2. 检查 Hub Git 状态、磁盘、当前 generation 健康。
3. 备份 manifest、当前 release、必要配置(`hub/var/backup/`)。
4. 建立隔离 staging(`hub/var/integrations/staging/`)。
5. 获取上游版本,锁定 commit/tag/checksum(不用浮动 main)。
6. 审查 changelog、license、依赖、API、数据格式变化。
7. 重新应用 Hub Adapter/overlay;patch 不能 clean apply → 标 stale,不强覆盖。
8. 重建组件与本机环境(uv/独立 node 组件目录)。
9. 跑上游测试、Adapter contract、跨组件集成、离线、数据迁移 dry-run。
10. 生成 `generation.lock.json`(版本/commit/hash/Adapter/测试结果)。
11. CORE 全过且无阻断才允许激活候选 generation。
12. OPTIONAL 失败 → 保留旧版或禁用,报告 PARTIAL 与混合版本。
13. 同目录临时 symlink + rename 原子切 `hub/var/integrations/current`。
14. 激活后 smoke test;失败立即切回上一 generation。
15. 记录 update history、日志、Git 提交、交付报告。

禁止:对活动版本目录原地 `git pull` 或逐个覆盖散落组件。

## 版本策略

- PATCH:staging 测试通过后可激活。
- MINOR:需上游兼容声明或契约验证,通过后可激活。
- MAJOR:只生成候选,默认不自动激活。
- 触发 `REQUIRES_USER_APPROVAL`:license 变化、仓库/维护者转移、权限扩大、破坏性数据迁移、要求系统包安装。
- Security update 不绕过 staging/test/rollback。
- 离线:check 返回 OFFLINE,不改当前运行版本。

## Superpowers 专项

更新必须同时重建各 Harness 的 plugin bootstrap、skill 注册与 tool mapping;逐 Harness 行为回归(新会话 bootstrap 注入 + `Let's make a react todo list` → brainstorming 先于任何代码写入)通过后才切该 Harness 的 pin;失败 Harness 保留旧 pin(允许混合版本)。更新检查面:RELEASE-NOTES.md、LICENSE、README、各 plugin manifest、hooks/bootstrap 代码、tool mapping、技能增删与正文改动、遥测/依赖变化、Harness 支持变化(如 OpenClaw 是否新增官方渠道)。无法安全并行保留旧插件的 Harness 更新标 `MANUAL_ROLLBACK_REQUIRED`,不自动 apply。回滚恢复原 pin/插件包/生成配置,不删用户 Skills/Knowledge/其他插件;恢复后重做 bootstrap smoke test。

## 回滚与用户数据

代码/组件回滚不覆盖用户 Skills、Knowledge、Memory、Session、Data。数据迁移:先备份、dry-run、校验、有恢复策略;不可回滚的迁移不自动执行。至少保留两个健康 generation;空间不足报告不清理。

## self update

`hub self update` 必须走同一编排并触发全部受管集成检查与重新整合,不允许只更新 Hub 自身。不默认安装定时服务;systemd timer 只生成方案,未经批准不启用。
