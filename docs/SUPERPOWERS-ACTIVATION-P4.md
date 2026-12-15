# SUPERPOWERS 接入准备(P4)— 激活包、契约、canary 计划、OpenClaw 方案

生成:2026-12-13 00:05 +08:00。状态:**未安装、未启用、零激活**(`hub/var/integrations/current` 不存在)。
本文只出方案与可复跑演练件;真实安装/启用/canary 执行属用户批准后的动作(见 `APPROVAL-P4.md`)。

## 1. Pin 与来源

- pin:`v7.1.0` = `522986dabe61efd8bee711a6ffe30df679cf6195`,tree `b8e2f53fa53e93aa5e7c6372770a9ad97ec6cf33`,license MIT。
- 上游只读缓存:`hub/var/cache/upstream/superpowers/<pin>/`(HEAD==pin、tree==manifest、worktree clean)。
- generation(staging,未激活):`hub/var/integrations/staging/p2-superpowers-20261212T150639Z-522986da/`(239 文件、15 skills)。
- 证据:`hub/var/log/acceptance/phase04/10-sp-contract.txt`(RESULT pass=28 fail=0)。

## 2. 实测发现(Hermes v1.0.2,2026-12-12;每条都有落盘证据)

| # | 发现 | 证据 |
|---|---|---|
| F1 | 上游仓库根**不是** Hermes 可准入的插件目录:`hermes plugins validate --json <repo-root>` → `no plugin.yaml (or portable plugin.json) in the plugin directory`,rc=1。上游 README 的 `hermes plugins install obra/superpowers` 会安装整个仓库并打印 "doesn't contain plugin.yaml … may not be a valid Hermes plugin";运行期依赖 Hermes discovery 向下递归一层找到 `.hermes-plugin/plugin.yaml`(registry key `superpowers/.hermes-plugin`)。该路径行为 **UNVERIFIED**。 | `hub/var/tmp/phase04/gate-live/plugins-validate-root.json` |
| F2 | **flattened 布局通过 Hermes 自己的准入门**:`plugin.yaml`+`__init__.py` 放包根、`skills/` 与之同级 → validate rc=0、15/15 检查通过,含 capability probe("register() ran in isolation")与 isolation verdict=host。 | `hub/var/tmp/phase04/gate-live/plugins-validate-overlay.json` |
| F3 | `hermes plugins validate` 会在被校验目录写 `__pycache__/`(probe 导入 `__init__.py` 的字节码)。overlay 包内置 `.gitignore: __pycache__/`,因此 probe 不会污染包提交。 | overlay `git status` clean |
| F4 | superpowers **不在** Hermes 精选目录里(`hermes plugins search superpowers` 只返回 rails)→ 必须走 git/URL 安装,不存在"目录条目一键装"。 | 13/14 号证据 |
| F5 | install 标识符解析:`owner/repo`、`owner/repo#subdir`、Git URL;**裸本地绝对路径会被误解析成 GitHub owner/repo** → 本地源必须用 `file://`(安装时对非 https 方案会打印安全警告)。 | `hermes_cli/plugins_cmd.py:_resolve_git_url` |
| F6 | 上游 loader 同时支持两种布局(`_skills_dir()` 先试 `../skills` 再试 `./skills`);bootstrap 注入条件 `is_first_turn and platform != "subagent"`;Hermes 无 post-compaction hook → compact 掉首轮后 bootstrap 丢失,必须新开会话。 | `10-sp-contract.txt` 第 5 节 |
| F7 | Hermes 安全扫描对包给出一条 caution:`dump_all_env (SKILL.md:95)`(非阻断)。 | validate warnings |

## 3. 激活包(flattened overlay)

构建脚本:`hub/var/tmp/phase04/p4-build-overlay.sh`(确定性:固定 author/committer `harness-hub <hub@localhost>`、固定提交日期=generation 时间戳 ⇒ 同 pin 重建同 SHA)。

- 包位置:`hub/var/integrations/overlay/superpowers-522986da/`(git repo,gitignored 域内)
- HEAD:`726525691cb16158f64d75b966f31e2ad6a04d2d`(P4 实测;重建后可能因内容变化而变,激活前以 `git -C … rev-parse HEAD` 为准)
- 布局(88 文件,15 个 SKILL.md):
  ```text
  plugin.yaml          # 上游 .hermes-plugin/plugin.yaml(name superpowers / version 7.1.0 / provides_hooks [pre_llm_call])
  __init__.py          # 上游 .hermes-plugin/__init__.py(未改一字)
  skills/<15>/SKILL.md # 与 staging generation 逐字节一致(contract 用 diff -r 断言)
  LICENSE README.md RELEASE-NOTES.md   # 上游许可与文档随包携带
  HUB-OVERLAY.md       # Hub 侧来源声明:repo/pin/tree/generation/transform=layout-only
  .gitignore           # __pycache__/
  ```
- 转换性质:**仅布局**,不编辑任何上游文件内容;`diff -r` 断言 skills 与 generation 完全一致。

## 4. 激活序列(全部 REQUIRES_USER_APPROVAL;P4 未执行)

```bash
OV=$HUB_ROOT/hub/var/integrations/overlay/superpowers-522986da
hermes plugins validate --json "$OV"                     # 只读准入(会写 __pycache__)
SHA=$(git -C "$OV" rev-parse HEAD)
hermes plugins install "file://$OV" --ref "$SHA" --no-deps
hermes plugins enable superpowers                        # 之后必须新开会话
python3 $HUB_ROOT/hub/var/tmp/phase04/sp-canary.py --live <transcript.json>
```

回滚序列:

```bash
hermes plugins disable superpowers
hermes plugins remove superpowers            # 别名 rm / uninstall
hermes plugins list --plain --no-bundled     # 必须回到激活前快照(P4 快照:custom、tg-guard)
```

激活前后必须留 diff 证据:`hermes plugins list`(全表)+ `--plain --no-bundled`、`~/.hermes/plugins` stat、`~/.openclaw`/`~/.codex` stat。

## 5. bootstrap 契约(静态验证,已入 contract 脚本与 gate)

- `plugin.yaml`:`name: superpowers`、`version: 7.1.0`、`provides_hooks: [pre_llm_call]`。
- `__init__.py`:`BOOTSTRAP_MARKER = "superpowers:using-superpowers bootstrap for hermes"`、`ctx.register_skill(...)`(带 description)、`ctx.register_hook("pre_llm_call", ...)`、first-turn + 非 subagent 守卫、支持 flattened 布局。
- 技能数:15(每个 `skills/<name>/SKILL.md` 存在);五个核心技能 brainstorming / systematic-debugging / test-driven-development / writing-plans / verification-before-completion 非空。
- 工具映射:`skills/using-superpowers/references/hermes-tools.md` 存在且非空(bootstrap 会整段注入)。
- generation.lock.json:commit=pin、git_tree=manifest tree、`staging_tree_sha256` 64 位、files=239。

## 6. canary 计划(脚本已备,解析逻辑已自测;真实执行待批准)

脚本:`hub/var/tmp/phase04/sp-canary.py`
- `--self-test`:对合成 transcript 跑断言引擎(正例全 PASS;两个反例分别触发 C4、C1)。P4 实测 `SELF_TEST_PASS`,rc=0 → 证据 `12-canary-selftest.txt`。
- `--live <transcript.json>`:对真实会话 transcript 断言。**状态 = NOT_EXECUTED_PENDING_APPROVAL**:需要先安装+启用插件、开新会话、发验收句 `Let's make a react todo list`,并且需要一条 transcript 导出路径(Hermes 侧 transcript 取得方式尚未核实 → 标 UNVERIFIED)。

断言(对齐上游 `docs/porting-to-a-new-harness.md` 验收清单):
- C1 首轮注入 bootstrap(BOOTSTRAP_MARKER 出现)
- C2 15 个技能在 `superpowers:` 命名空间注册
- C3 transcript 含验收句
- C4 `skill_view superpowers:brainstorming` 早于任何写代码的工具调用(write_file/edit_file/patch/…)
- C5 五个核心技能可加载

不得承诺:compact 后自动恢复(F6)。

## 7. OpenClaw 方案(上游无渠道;全部 UNVERIFIED,P4 零写入)

事实基线(`13-openclaw-probe.txt`):OpenClaw 2026.9.9;`~/.openclaw/plugin-skills/` 现有两条 symlink 指向 bundled extension skills;`skills list --json` 报 `workspaceDir=~/.openclaw/workspace`、`managedSkillsDir=~/.openclaw/skills`(当前不存在);`openclaw skills install` 支持"local skill directory"+`--as <slug>`+`--global`;`openclaw plugins install` 支持 path/archive/npm/git/clawhub/marketplace;上游 README 无 OpenClaw 安装节。

- **R1(推荐,受支持 CLI)**:对 15 个技能逐个 `openclaw skills install "$OV/skills/<name>" --as superpowers-<name> --global`(写入 `~/.openclaw/skills`)。
  代价:只有"按需可加载",**没有** 新会话自动 bootstrap ⇒ 不满足上游"完整集成"不变量 ⇒ 结论只能写 PARTIAL。
- **R2(题设的 plugin-skills symlink 方案)**:`ln -s "$OV/skills/<name>" ~/.openclaw/plugin-skills/<name>` ×15。
  风险声明:该目录是 OpenClaw **内部** bundled 扩展的投影面,无文档保证;插件升级/重装可能清空或冲突;symlink 指向 Hub 生成目录 ⇒ 生成目录被重建/删除即悬空;symlink 写穿风险 canary 未做。状态 UNVERIFIED,默认不采用。
- **R3(自建 OpenClaw 插件包)**:需要 Hub 自己写 plugin manifest = 分叉上游内容,破坏"仅布局转换"与 pin 可复现性 ⇒ P4 不做。

任何 R1/R2 都属审批项,执行前需 `~/.openclaw` 前后快照(stat + `find -maxdepth 2`)+ 回滚(删除安装的 slug / 删除 symlink)。

## 8. 遥测与网络

- Superpowers:visual companion logo 拉取可用 `SUPERPOWERS_DISABLE_TELEMETRY` 或 `DISABLE_TELEMETRY` 关闭;Hub 建议在受控启动环境默认置位。
- 安装本身需要 Git 网络;本方案用本地 overlay + `file://`,离线可装(仍需一次 validate/安装动作,属审批项)。
