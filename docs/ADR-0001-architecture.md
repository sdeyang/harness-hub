# ADR-0001 — 总体架构与集成模型

状态:已决策(accepted,2026-12-12,P0)。来源:V6 任务书 + P0 实测(证据 `EV/` = `hub/var/log/acceptance/phase00/`)。

## 背景

需要在一台主机器(primary)与未来 peer 上,让 Hermes、OpenClaw 等多个 Harness 共享同一套 Skills/Knowledge/Memory/Data/Integrations,且每个上游组件可锁版本、可更新、可重新整合、可验收、可回滚。

## 决策

1. **固定路径契约**:主机器 HUB_ROOT=/home/user/harness-hub(编译默认常量);Root Resolver 优先级 `--root` > `$HUB_ROOT` > `~/.config/hub/config.toml` > 默认。peer 机器无本机配置必须报错。XDG 只放本机指针(config.toml、`~/.local/bin/hub` symlink),不放任何真源。
2. **三域两仓库+项目独立仓库**:hub/=repo#1,shared/=repo#2,每个 projects/<n>/repo/=独立 repo;HUB_ROOT 与 projects 根禁止 git init。P0 不初始化任何仓库(阶段表优先于通用提交规则)。
3. **实现语言 Go**:单二进制 `hub`,dist 布局 `hub/dist/releases/<ver>-<commit>-<os>-<arch>/hub`。本机 go 1.27.5【事实,EV/01】。Python 组件仅 uv 隔离。
4. **集成四层模型**:Upstream(只读 clone 于 `hub/var/cache/upstream/<id>/<commit>/`)→ Pin/Lock(`hub/integrations/manifest.lock.toml`:repo/version/commit/archive_sha256/license/核验日期/update_channel/adapter/required_tests 等)→ Adapter/Overlay(`hub/src/integrations/<id>/`,永不改上游)→ Generation(`hub/var/integrations/{staging,releases,state}/` + `current` 同目录临时 symlink+rename 原子激活,保留 ≥2 个健康 generation)。
5. **Superpowers = 完整 harness_plugin 组件**(用户明确要求):上游 v7.1.0@522986dabe61efd8bee711a6ffe30df679cf6195 作为起始审查基线【事实:tag v7.1.0 指向该 commit 且等于 main HEAD,release published 2026-12-12T00:03:32Z,EV/upstream/superpowers.tags.json、obra_superpowers.release-latest.json】。三部分缺一不可:skills/ 内容、每 Harness bootstrap/hooks(会话首轮自动注入 `using-superpowers`)、每 Harness tool mapping。禁止:扁平复制 skills 到 shared、改写上游 SKILL.md、只写 AGENTS.md 一句话冒充 bootstrap。
6. **激活安全**:启用只经各 Harness 官方插件管理器(Hermes 实测有 `--ref` 精确 SHA 锁定,EV/02);安装前备份+展示 diff;只允许增改 Superpowers 自身条目;不能限定范围或需扩权则标 `REQUIRES_USER_APPROVAL` 只出方案不执行。
7. **Skills 真源**:Hub 自有技能在 `shared/skills/`(Agent Skills 开放规范);vercel-labs/skills v1.10.1 作为导入/lockfile/恢复引擎候选(node>=22.20.0,本机 v26.15.0 满足【事实】;lockfile v2 带 computedHash 与 git commit【事实,EV/upstream/vercel-skills.README.md】);其与 Superpowers 同名技能不得互相覆盖,Superpowers 走 Harness 原生 plugin namespace(实测 Hermes 侧为 `superpowers:<name>`,EV/upstream/superpowers.hermes-tools.md)。
8. **未实现命令**:返回 NOT_IMPLEMENTED 非零退出码,禁止空壳成功。

## 后果

- 正面:路径可预测;上游可复现;generation 指针使更新原子可回滚;Superpowers 集成可验收(行为测试而非文件存在)。
- 代价:多一层 Adapter 维护;generation 目录占空间(521G 可用【事实】);每 Harness 需单独 canary。
- 待决策:peer 机器 HUB_ROOT 实际路径;是否给 hub/shared 配 Git remote(用户自有服务/LAN bare repo)。
