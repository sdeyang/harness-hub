# PHASE3_BASELINE — 第三阶段真实基线(2026-12-18,PHASE 3A 任务 1)

以下全部为本次实测,非历史报告转抄。

## Git 状态

- `pwd` = `/home/user/harness-hub/hub/src`
- branch = `main`,跟踪 `origin/main`
- HEAD = `68bc57223aff1bf4e19cf6b2a513e294b7c29490`(docs(phase2): batch-8 test record)
- `git status --short` = **空(工作区干净,无用户未提交修改)**
- 最近 12 提交(新→旧):

```
68bc572 docs(phase2): batch-8 test record; NEXT_TASK_PROMPT -> phase closed + deferred-decision list
e40eed2 docs(phase2-batch8): fix report batch-8 section, remaining issues C8/C9/P3 closure
69dbc68 style: gofmt batch-8 touched files (gen/root/plan/config_test/gc_test)
41ebda9 fix(phase2-batch8): P3 dedup, deletion candidates, C8 unknown-flag rc, mcp registry split, gap tests
ecf9234 fix(update,gen,atomicio,gc,uplock,doctor,mcp): batch-7 P1 Rollback + P2 fs-core/doctor/mcp hardening
ce6c06d fix(doctor,gc,export,session): phase2 批6——doctor 三分/gc 口径/export/session 并发
b9297db fix(doctor,gc,session): phase2 批5——doctor --fix 白名单/session 冲突消歧
adb2a84 fix(update): phase2 批4——RECOVERY_FAILED 红线/AppendHistory/dirHash 内容化
4d3e0c2 fix(cas,conflict,kbvec,session,bundle,skillpipe,atomicio): phase2 批3
0c8df92 fix(skillpipe,upcache): phase2 批2
020efdb fix(update): phase2 批1
ca845a8 docs(optimization): 第一阶段审计基线
```

## 工具链

- `go version` = go1.27.5-X:nodwarf5 linux/amd6c → **go1.27.5 linux/amd64**(实测原文 `go1.27.5-X:nodwarf5`)
- `go env GOMOD` = `/home/user/harness-hub/hub/src/go.mod`
- `go list ./...` = 35 个包(main + 34 个 internal 包)

## 构建/静态检查/测试(本次实测)

| 命令 | 结果 |
| --- | --- |
| `go build ./...` | rc=0 |
| `go vet ./...` | rc=0 |
| `go test -count=1 ./...` | rc=0,**31 包 ok,零失败**(完整输出:`/home/user/.hermes/cache/scratch/p3a_fulltest.txt`) |

## 与第二阶段报告的一致性核对

- 报告终态(30 包全绿)vs 实测 31 包 ok:差异为计数口径——报告把「no test files」的包(hashx/gitcmd/version 等)排除在 30 之外;实测 `ok` 行 31 与「有测试文件的包数」一致,无矛盾。
- 报告记录 HEAD 链尾 `68bc572` = 实测 HEAD,一致。
- 第二阶段报告所述改动(41ebda9+69dbc68+e40eed2+68bc572)均在当前历史中,现场源码与报告描述一致,未发现漂移。

## 规模快照(本次实测,供后续阶段参照)

- 非测试代码约 14.9k 行,测试代码约 10.6k 行(逐包数字见 PHASE3_DEPENDENCY_MAP.md)。
- 最大包:cli(2745 行/4 文件)、update(1876)、mcp(1463 生产 + 1932 测试)、skillpipe(948)。
- 最长非测试函数 Top5:doctor.Run(320 行)、mcp.toolsOps(174)、cli.cmdCAS(171,p5.go:190)、cli.cmdSkills(167,cli.go:1127)、session.Import(162)。
  - 测量口径注:行跨度启发式(声明行到首个 col-0 `}`),对单行函数会虚增(如 cas.HashBytes 被计 119,实为 3 行),热点报告以人工复核后的数字为准。

## 本次审计授权边界

- PHASE 3A 只读:未修改任何源码/测试/配置/Git 历史;唯一新增 = `docs/optimization/phase3/` 交付文件本身。
- 未运行真实 Update/Rollback/Activate/GC 删除;未触碰真实 Hub 运行数据。
