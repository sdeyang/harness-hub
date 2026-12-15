# ADAPTERS — Harness 适配矩阵(P0 基线)

核查时间:2026-12-12,证据 `EV/`(=`hub/var/log/acceptance/phase00/`)。
状态语义:VERIFIED=本机行为实测通过;UNVERIFIED=未做行为 canary;NOT_INSTALLED=本机无该 Harness;UNSUPPORTED=上游无该 Harness 官方集成且 canary 未通过;PARTIAL=部分能力。
P0 原则:**除 CLI/manifest 静态事实外,一切行为均 UNVERIFIED**。canary 属 P2/P4。

## 总表

| Harness | 本机状态 | 版本(EV/01) | 插件管理器 | Superpowers 上游支持 | P0 结论 |
|---|---|---|---|---|---|
| Hermes | INSTALLED | v1.0.2(2026.12.11,upstream 2944df72,/opt/hermes-agent) | `hermes plugins install/search/validate/update/check-updates/list/enable/...`;install 支持 `--ref <40位SHA>`、`--enable/--no-enable`、`--no-deps/--yes-deps`【事实,EV/02】 | 官方:`.hermes-plugin/plugin.yaml`+`__init__.py`;README:`hermes plugins install obra/superpowers --enable` | 候选 VERIFIED-STATIC;行为 UNVERIFIED |
| OpenClaw | INSTALLED | 2026.9.9(bcfc888) | `openclaw plugins install`(path/archive/npm spec/git repo/clawhub/marketplace)、`hooks`、`skills` 子命令【事实,EV/04】 | 上游 README **未列 OpenClaw**(全 README grep 无 OpenClaw 安装节) | Superpowers:UNSUPPORTED(除非 P4 canary 证明 session-start 注入);AGENTS.md+MCP 候选 UNVERIFIED |
| Claude Code | NOT_INSTALLED | —(`~/.claude` 不存在) | — | 官方市场 `/plugin install superpowers@claude-plugins-official` + superpowers-marketplace【事实,上游 README】 | NOT_INSTALLED;不安装系统包 |
| Codex CLI | NOT_INSTALLED | 二进制不在 PATH;`~/.codex` 存在(历史残留:config.toml、plugins/、auth.json)【事实,EV/03b】 | — | 官方 openai Codex plugin marketplace;`.codex-plugin/plugin.json`(skills:./skills/,hooks:{})【事实,EV/upstream/superpowers.codex-plugin.json】 | NOT_INSTALLED;残留配置目录只读不动 |
| Gemini CLI | NOT_INSTALLED | —(`~/.gemini` 不存在) | — | `gemini extensions install https://github.com/obra/superpowers`;`gemini-extension.json`(contextFileName: GEMINI.md)【事实】 | NOT_INSTALLED |
| OpenCode | NOT_INSTALLED | —(`~/.config/opencode` 不存在) | — | `.opencode/plugins/superpowers.js`+`.opencode/INSTALL.md`;V1 用 `plugin` 键,V2(≥2.0.4)用 `plugins` 键;pin 形式 `...git#v7.1.0`;V2 只支持 ≥v6.4.1【事实,EV/upstream/superpowers.opencode-INSTALL.md】 | NOT_INSTALLED |

## Hermes Superpowers 契约(上游 v7.1.0 源码审查,非行为验证)

来源:`EV/upstream/superpowers.hermes-plugin.yaml`、`superpowers.hermes-plugin.init.py`(127 行)、`superpowers.hermes-tools.md`。

- manifest:`name: superpowers`, `version: 7.1.0`, `provides_hooks: [pre_llm_call]`。
- bootstrap:`pre_llm_call` 在 `is_first_turn and platform != "subagent"` 时返回 `{"context": bootstrap}`;bootstrap = `<EXTREMELY_IMPORTANT>` 包裹的 `using-superpowers/SKILL.md` 正文 + `references/hermes-tools.md` 工具映射 + skills 目录路径。上游注释明确:on_session_start 返回值被忽略、ctx.inject_message 在该 hook 被拒(上游作者 2026-07-23 实测)。
- 技能注册:遍历 `skills/*/SKILL.md` 调 `ctx.register_skill(name, Path, description=frontmatter.description)`;调用形式 `skill_view("superpowers:<name>")`;找不到时回退 `read_file` 直读 SKILL.md。
- skills 树定位:git-clone 安装时 `.hermes-plugin/` 与 `skills/` 同级(`../skills`);找不到则抛错(拒绝静默跳过)。
- **已知限制(上游 README 原文)**:Hermes 无 post-compaction hook;超长会话 compact 掉首轮后 bootstrap 丢失,需新开会话。回归测试须覆盖;不得承诺 compact 后自动恢复。
- 上游 Hermes 安装命令不带 `--ref`;Hub 策略:用本机已验证的 `--ref <完整40位SHA>` 精确 pin(安装属 P4,需按 §6.1.5 备份+diff+审批)。

## Superpowers 上游验收基线(适用每个 Harness,P4 执行)

来源:`EV/upstream/superpowers.porting.md`(53KB)。不变量:每个新会话自动注入 bootstrap(无需手工粘贴);技能可发现可加载;tool mapping 只映射该 Harness 真实工具。行为验收句:`Let's make a react todo list` → `brainstorming` 必须在任何代码写入前自动触发(porting.md L146)。第 1–5 项(bootstrap 注入、技能列举加载、验收句、五个核心技能正文可读、tool mapping 真实)全过才叫完整集成。

## 遥测与环境变量

上游 README「Visual companion telemetry」:brainstorming 可选 visual companion 默认从 Prime Radiant 站点加载 logo(含版本号),不含项目/提示词内容;`SUPERPOWERS_DISABLE_TELEMETRY=任意真值` 禁用;亦尊重 `DISABLE_TELEMETRY`、`CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC`。Hub 在可控启动环境默认设置禁用变量;不能控制环境变量的 Harness 必须报告限制。该设置不代表禁用 Harness 自身遥测。

## 投影与 symlink

`.agents/skills`、`.claude/skills` 等投影由每台机器 `hub link` 本机建立,不依赖 Syncthing 传播链接。symlink 写穿风险 canary 属 P4;未实测一律 UNVERIFIED,必要时降级 managed copy。
