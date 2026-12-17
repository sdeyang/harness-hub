# AUDIT_BASELINE — Hub 0.9.2-s4 质量优化第一阶段基线

日期: 2026-12-18 (CST) · 审计对象: hub 仓 HEAD `4ab04ba`,`hub/src`(Go module `hub`, go 1.27.5, 全部 stdlib, 零外部依赖)

## 0. 编译与测试基线(审计开始时实测)

| 项 | 命令 | 结果 |
|---|---|---|
| 编译 | `go build ./...` | rc=0 |
| 静态检查 | `go vet ./...` | rc=0 |
| 全量测试 | `go test -count=1 ./...` | rc=0,30 包 ok;main/cli/version 无测试文件 |
| 竞态检测 | `go test -race -count=1 ./...` | rc=0 |
| 规模 | 生产码 15128 行 / 测试 7569 行 / 82 个 .go / 33 个包 | — |
| 测试函数 | 38 个测试文件,228 个 Test 函数 | 清单见 audit/00-test-inventory.txt |

已知基线例外(第一阶段后段发现):`internal/bundle` 的 `TestBundleExchangeConvergesHeads` 在并行负载下随机失败(约 1/30 概率),根因见 §5;已在第二阶段第一批修复测试 harness(固定提交时间戳),修复后 `-count=30` 全绿。

## 1. 模块清单与依赖

包依赖图见 `audit/00-deps.md`。要点:
- 入口链: `main` → `internal/cli`(2654 行, 47 函数, 72 个可调用入口)→ 其余全部业务包;`internal/mcp`(3243 行)为第二入口,复用 doctor/cas/session/update/project 等。
- 安全底座: `pathsec`(被 domain/mcp/project 用)、`atomicio`(被 9 包用)、`root`(被 22 包用)、`domain`。
- 无循环依赖;无跨层重复依赖(依赖方向单调: cli/mcp → 业务包 → 基础包)。

## 2. 缺陷清单(按模块,全文见 audit/0X-*.md)

### update(audit/01-update.md)
- C-1 `backupState`(transaction.go:488-490): 全部备份写失败被 `_ =` 吞,函数恒返 nil,15 步事务在空安全网上执行。→ 已修(第二批)
- C-2 smoke 失败恢复三动作全被吞(:392/:394/:397),失败时仍记 ROLLED_BACK 且 Detail 失真。→ 待处理
- C-3 `AppendHistory`(update.go:527): 损坏历史被静默清空再追加,审计轨迹丢失;`recordApplyVerdict`(:423)/`Rollback`(:783)/stage(:181) 调用点吞错。函数本体已修,调用点吞错待处理
- C-4 `dirHash`(:813): 只哈希相对路径列表不含内容;`snapshotUserData`(:793) 把一切错误吞成 "absent";WalkDir 错误双吞。"用户数据已保全"为假阳性。→ 待处理(第二批任务书未列,已入 REMAINING)
- H-1 `Rollback` 完全忽略 `opts.ToGeneration`,`hub update rollback --to` 静默无效。→ 待处理
- H-2 `Rollback` 静默假成功(current readlink 失败 / prev staging 缺失时切换整块跳过仍报 Success)。→ 待处理
- H-3 symlink/rename 失败 `return result,nil`,零值字段对外断言"数据受损"假信息,且跳过历史留痕。→ 待处理
- H-4 `runSmokeTest` 硬编码 `HOME=/home/user`。→ 待处理
- H-5 `upcache.CachePath` 悬空(gen lock 记录指向从不写入的目录,内容三份复制)。→ 待处理
- H-6 `atomicSwitch` 失败留下 Activation="active" 孤儿 release,doctor 不可见。→ 待处理
- Medium: copyDirTree 权限受 umask 掩蔽/无 mtime;upcache 复用不验脏;`RemoveStale` 竞态(生产无调用者);adapter-replay 恒 PASS 门面测试;Rollback 目标 staging/ 与 apply 目标 releases/ 漂移。

### session / export(audit/02-session-export.md)
- Critical: `Import` 分片冲突丢对端事件并标成已摄取(note 谎称 "kept both",event_id 已入 seen,真分片永久不可达)。
- High: session 索引无并发保护(8 路并发实测 shard index 1/8,seen 1/8,4/8 rename 失败);`Import` 从不校验 manifest(sha256 全 0 也 rc=0);`Import` 吞 WalkDir 读失败(不可读目录报"成功、shards_seen=0")。
- High: export `writeTestResults` 忽略子命令错误(实测 PATH 置空 → rc=0、TestsRan=true、0 字节 gotest.json、packages_fail=0);输出写失败被忽略(`_ = os.WriteFile` ×4 → 不完整包 sums_ok=true);`writeManifest` 重跑写入自身旧哈希,违反 README 不变量。
- Medium: 畸形 JSONL 静默丢弃;`.tmp-*` 崩溃残留被当 sealed 分片摄取;Seal 编号复用可覆盖已封存内容;`--out` shared 守卫纯词法(符号链接越界)。

### doctor / gc / status(audit/03-doctor-gc-status.md)
- Critical: `doctor --fix` 对 hub/ 与 projects/ 每个目录调 `atomicio.Sweep`,越界删用户数据(实证删 var/backup、dist/bin、项目工作树内 `.tmp-*`),违反 gc.go:32 声明的"hub/var/tmp 唯一可删"硬边界;无 dry-run、无清单。
- High: "不存在"与"无法读取"混为一谈 → 完整性检查假 pass + 危险补救指令(实证 5 项:staging/sessions/tmp-orphans/second-ssot/repo-boundary)。
- High: gc 宣称保护 lock 文件,清扫阶段实际删掉 `.tmp-update.lock`/`.hub-tmp-state.lock`,报告仍 `locks_preserved=2`。
- High: gc 清扫失败静默并把失败写成成功(`SweptBytes` 先全量求和;Sweep 吞 Remove 错误)。
- Medium: doctor p6 在声明 read-only 的检查看写 `var/backup/.p6-write-test`;`--fix` 失败无反馈。
- 去重点(具体函数对已列): gc.sweepTmp↔doctor --fix 两套 sweep 策略;genEntries 双遍历;porcelainCount↔machine 重复;countDirs 三实现;doctor 内同目录双解析;cas.GC 双遍历。

### cli(audit/04-cli.md)
- High D1: `extractFlags`(p6.go:35) 静默丢弃未知 flag,实测拼错 `--dryrun` 进入真实执行路径(修复改 rc 行为,标 REQUIRES_USER_APPROVAL)。
- High D4: `internal current-activate` 绕过激活审批门(直调 gen.TryActivate,不查 approval marker),help 未列出。
- Medium: `search --limit` 悬挂 flag 变查询词;`cas get --out` 覆盖已有文件无备份、产物 0444。
- 帮助文本缺 8 个子命令 + 5 个参数(逐条已列);72 入口兼容性基线表已建。
- `internal atomic-write|sweep` 审查结论: 测试故障注入工具(atomicio test hooks 唯一经 CLI 可达,是 P1 崩溃一致性验收唯一载体)→ 保留,补 help 与注释;`sweep` 有生产等价物是最强候选,但 USAGE/STATE/P1 gate 三处兼容依赖 → 保留。

### mcp(audit/05-mcp.md)
- Critical 0 / High 0;安全链(SharedTarget 白名单→前缀→受保护名→pathsec→domain 双检)无绕过路径;22 工具全部保留。
- Medium: 审计写失败仅 stderr(磁盘满=无声审计缺口);schema 层拒绝零审计痕迹(可见性不对称)。
- Low: 双重 REJECT 前缀;`toolList()` 410 行单函数;死赋值;Serve/ServeStdio 循环重复。
- 测试缺口: 并发与 ServeStdio 信号/oversize 零覆盖。

### 文件系统安全核心(audit/06-fs-core.md)
- High H1: skillpipe `filesUnder`(skillpipe.go:180-200)用 Walk+Lstat 把源树符号链接当正文列出,Import/Adopt 的 ReadFile 追链,把任意可读文件(实证私钥)写进 git 入库+Syncthing 同步的 shared 域;源为第三方引擎产物/peer 树 → 注入面现实。修复约 5 行。→ 第二批任务书已含
- Medium M1-M10: atomicio.Sweep 无 mtime 门槛(并发写 temp 被删);全树仅 atomicio fsync,10 处手写 tmp+rename 无 fsync;gen.Activate 无目录 fsync 且不校验 target;current 切换双实现(temp 名冲突互删);uplock.RemoveStale Probe→Remove 竞态;Import/Adopt 无回滚留半套技能;skillpipe 写 shared 不过 SharedContentGuard(token 入库实证);`AdoptCheck` 对 `.adopt.json` FromPath 零校验(实测 6 个 `..` 越出 HUB_ROOT 读任意文件);upcache.CloneAt 无 scheme 白名单(`ext::` 可两机执行命令)。→ 第二批任务书已含
- 删除候选(证明链齐): `gen.NewStagingID`/`NewStagingDir`(零引用)、`pathsec.SafeJoin`(仅测试,检查为 domain 真子集)、`gen.SweepOrphanLinkTemp`(仅测试;与 doctor --fix 收窄耦合)、`uplock.RemoveStale`(仅测试,建议接线修 M6)、`config.LoadTable`≡`tomlmini.ReadFile`、`manifest.unquote` 与 `tomlmini.unquote` 逐字重复。

### 数据模块 + 全树横切(audit/07-data-modules.md)
- Critical 0(模块内);CAS 读时复验、conflict 拒 LWW、bundle 三重校验均实装有测试。
- High(全树): CompareSemver `FieldsFunc[0]` 越界 panic(远端 tag 可控输入)→ 已修;AppendHistory/backupState 两吞错 → 已修。
- Medium: `cas.Put` 去重仅比 size 不复验内容;`conflict.Scan` 忽略 MachineID 错误;`kbvec.Search` 不读 meta(换 embedding 模型后新旧向量混算静默劣化);`skillpipe.Adopt` 正文成功+provenance 写失败留无来源技能;6 处手写 `.tmp-`+rename 绕过 atomicio。→ 第二批任务书已含
- 重复: sha256 文件哈希 4 份逐字重复(bundle.fileSHA/conflict.hashFile/session.HashFile/export.fileSHA)+ 字节哈希 3 份;kbindex.sqlite3↔kbvec.runSQL 近逐字;skillpipe Import/Adopt 两对孪生块。
- 全树 `_ = ` 22 处: 5 应处理(3 已修+transaction 回滚静默+export 吞写),17 可忽略(逐条定性在报告)。
- 未使用导出函数(163 个逐一验证): 完全死代码 3(`gen.NewStagingID`/`gen.Layout.NewStagingDir`/`update.WriteJSON`),测试专用 4(`kbvec.Count`/`kbvec.Meta`/`pathsec.SafeJoin`/`uplock.RemoveStale`);`gc.TreeSHA` 保留(承载零删除证明契约)。
- 测试缺口 Top2: project.Archive 跨运行确定性无测试;integration.Verify 四态 0 测试。

## 3. 冗余清单汇总

跨包重复(最小提取方案在各报告内,不建大工具包):哈希函数 7 份→2;runSQL 2 份→导出收编;doctor/gc sweep 2 套→1;porcelain 计数 2 份→machine 导出;countDirs/genEntries 3 份→gen 导出;CLI 7 套手写参数解析→1;28 处内联 JSON 输出块→包级助手;27 处 NOT_IMPLEMENTED 文案→2 助手;manifest/tomlmini unquote 重复;config.LoadTable≡tomlmini.ReadFile。

## 4. 删除候选汇总(全部附证明链)

可删: `update.WriteJSON`、`gen.NewStagingID`、`gen.Layout.NewStagingDir`、`pathsec.SafeJoin`、`config.LoadTable`(合并)、`manifest.unquote`(去重)。
条件删: `gen.SweepOrphanLinkTemp`(与 doctor --fix 收窄耦合)、`uplock.RemoveStale`(建议接线修 M6 后保留)。
判保留: `internal atomic-write|sweep|current-*|skill-import`(故障注入/验收载体/兼容依赖)、MCP 22 工具全部、canary/CAS/bundle/conflict/session 全部。

## 5. 基线例外:bundle 测试竞态(已修)

`TestBundleExchangeConvergesHeads` 依赖 A/B 两独立根的历史"恰好相关":两根初始提交只在同秒内 SHA 相同(同树+同身份+同消息+同秒),跨秒边界即 "refusing to merge unrelated histories"。并行负载下约 1/30 复现,`-count=20` 必现。修复:测试 harness 的 `commit()` 对 commit 命令固定 `GIT_AUTHOR_DATE/GIT_COMMITTER_DATE`,两根初始提交按设计逐字节相同;断言零削弱。修复后 `-count=30` 与全量并行两轮全绿。

## 6. 无法运行的测试

无。全部 30 包可编译可运行;`-race` 支持且通过。

## 7. 明细文件

audit/01-update.md · 02-session-export.md · 03-doctor-gc-status.md · 04-cli.md · 05-mcp.md · 06-fs-core.md · 07-data-modules.md(每条含 file:line、依据、严重级、处置建议;探针复跑路径在文内)。
