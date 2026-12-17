# PHASE2_TEST_REPORT — 第二阶段测试报告(第一批 + 第二批)

环境: go 1.27.5 linux/amd64,全部结果来自实测输出。

## 第一批修复后执行的命令与结果

| 命令 | 结果 |
|---|---|
| `go build ./...` | rc=0 |
| `go vet ./...` | rc=0 |
| `go test -count=1 -v ./internal/update/` | 34 测试全 PASS(22 原有 + 12 新增) |
| `go test -count=1 -run 'TestAppendHistory\|TestCompareSemver\|TestBumpTypeHostile\|TestBackupState' -v ./internal/update/` | 12 个新增全 PASS |
| `go test -count=30 ./internal/bundle/` | ok(竞态修复后 30 连发) |
| `go test -count=1 ./...`(并行,两轮) | 30 包全 ok,零失败行 |
| `go test -race -count=1 ./internal/update/ ./internal/bundle/` | 全 ok |

## 未通过项目

无。

## 无法运行的项目

无。`-race` 可用且通过(全量 race 基线在第一批后为 rc=0;本批后对改动包复跑 race 通过)。

## 说明

- 新增测试先以 RED 确认(引用未定义的 `backupStateTo` 编译失败 + 断言在旧行为下必炸),修复后 GREEN;未修改任何原有测试预期(唯一测试文件改动是 bundle harness 的时间戳固定,断言零削弱)。
- 全量 `-race -count=1 ./...` 将在每批收口时复跑(基线 rc=0,耗时约 6s)。

---

## 第二批修复后执行的命令与结果

| 命令 | 结果 |
|---|---|
| `go test -count=1 -run <batch2> -v ./internal/skillpipe/` | RED 确认:符号链接泄密/INVALID 缺失/半套残留 6 项全炸 |
| `go test -count=1 ./internal/skillpipe/ ./internal/upcache/` | 全 ok(skillpipe 33=25 原有+8 新增;upcache 5=3+2) |
| `go vet ./...` | rc=0 |
| `go test -count=1 ./...`(全量并行) | 零失败行,30 包全 ok |
| `go test -race -count=1 ./internal/skillpipe/ ./internal/upcache/ ./internal/update/` | 全 ok |

未通过项目:无。无法运行项目:无。

RED 证据样例(修复前实测):`adopt followed a symlink; secret landed at .../agent-b/skills/gamma/ref/leak.txt`;`symlinked file was imported — content of an arbitrary host file entered the synced shared domain`;`half-adopted skill left behind ... (collision gate would REJECT the name forever)`。

---

# 第三批测试(2026-12-18)

| 命令 | 结果 |
|---|---|
| `go test -count=1 -run <batch3> -v ./internal/{cas,conflict,kbvec,skillpipe}/` | RED 确认:cas 2 炸(假命中/静默覆盖)、conflict 1 炸(吞错)、kbvec 2 炸(无门)、skillpipe 2 炸(token 入库) |
| `go build ./... && go vet ./...` | rc=0 |
| `go test -count=1 ./...`(全量并行) | 零失败行,30 包全 ok |
| 逐包计数 | cas 8(5+3)、conflict 6(4+2)、kbvec 13(10+3)、atomicio 9(7+2)、session 4(3+1)、bundle 5(4+1)、skillpipe 36(33+3)、mcp 58(不变)、domain 4(含守卫迁移后) |
| `go test -race -count=1 ./internal/{cas,conflict,kbvec,atomicio,session,bundle,skillpipe,mcp}/` | 全 ok |

未通过项目:无。无法运行项目:无。

RED 证据样例(修复前实测):size 相同内容被篡改的 blob 被 Put 报 `existed=true` 假命中;machine.toml 删除后 Scan 返回成功报告(本机一侧静默消失);kb_vec_meta 清空后 Search 照常打分;正文含 `/home/user/...` 的技能经 Import 落入 shared(git+Syncthing 面)。

---

# 第四批测试(2026-12-18)

| 命令 | 结果 |
|---|---|
| `go test -count=1 -run <batch4> -v ./internal/update/` | RED 确认:11 项全炸(红线 1、锁标记 WARN 1、历史吞错 4、dirHash/snapshot 5) |
| `go build ./... && go vet ./...` | rc=0 |
| `go test -count=1 -run <batch4+健康路径> -v ./internal/update/` | 12/12 PASS |
| `go test -count=1 ./...`(全量并行) | 零失败行,30 包全 ok |
| update 包计数 | 46(34 原有+12 新增) |
| `go test -race -count=1 ./internal/update/` | ok |

未通过项目:无。无法运行项目:无。

---

# 第五批测试(2026-12-18)

| 命令 | 结果 |
|---|---|
| `go test -count=1 -run <batch5> -v ./internal/doctor/ ./internal/session/` | RED 确认:D1 越界删除实证(backup 证据文件被删)、D-S1 对端事件丢失实证 |
| `go build ./... && go vet ./...` | rc=0 |
| `go test -count=1 ./internal/doctor/ ./internal/session/ ./internal/gc/` | 全 ok(doctor 6、session 6、gc 3) |
| `go test -count=1 ./...`(全量并行) | 零失败行,30 包全 ok |
| `go test -race -count=1 ./internal/doctor/ ./internal/session/ ./internal/gc/` | 全 ok |

未通过项目:无。无法运行项目:无。

---

# 第六批测试(2026-12-18)

| 命令 | 结果 |
|---|---|
| `go test -count=1 -run <batch6> -v ./internal/{doctor,gc,export,session}` | RED 确认 11 项(staging/sessions/shared 假 pass 与危险指令、lock 被删、清扫假成功、manifest 自指、测试调用假成功、工件吞写、src 缺失假包、索引并发摧毁、零 sha 照收、WalkDir 吞错) |
| `go build ./... && go vet ./...` | rc=0 |
| `go test -count=1 ./internal/doctor/ ./internal/gc/ ./internal/export/ ./internal/session/` | 全 ok(doctor 10、gc 6、export 8、session 9) |
| `go test -count=1 ./...`(全量) | 零失败行,30 包全 ok |
| `go test -race -count=1 ./internal/{doctor,gc,export,session}` | 全 ok |

未通过项目:无。无法运行项目:无。

---

# 第七批测试(2026-12-18)

| 命令 | 结果 |
|---|---|
| `go test -count=1 -run <batch7> -v ./internal/{update,atomicio,gc,gen,uplock,doctor,mcp}` | RED 确认(--to 忽略实证、H-2 假陈述、H-3 nil 谎报、H-4 硬编码 HOME、门槛缺失、Activate 指向缺失代、锁竞态删除、探针文件落证据目录、审计缺口不可见) |
| `go build ./... && go vet ./...` | rc=0 |
| `go test -count=1 ./internal/update/ ./internal/gen/ ./internal/uplock/ ./internal/atomicio/ ./internal/gc/ ./internal/doctor/ ./internal/mcp/` | 全 ok(update 52、gen+uplock+atomicio 23、gc 7、doctor 11、mcp 59) |
| `go test -count=1 ./...`(全量) | 零失败行,30 包全 ok |
| `go test -race -count=1` 改动 7 包 | 全 ok |

fixture 适配说明(断言零削弱):gen 两测试补建激活目标目录(M4 新增校验的合法前置);gc/doctor/atomicio 清扫测试经 `SweepMinAge=0` seam 显式表达即时清扫;batch4 Rollback 历史测试补 old-gen ACTIVATED 条目(H-1 目标解析以 history 为据)。
未通过项目:无。无法运行项目:无。

---

# 第八批测试记录(P3,2026-12-18)

| 命令 | 结果 |
| --- | --- |
| `go test -count=1 -run <batch8/flagedge/rc> -v ./internal/{cli,integration,project,mcp}` | RED 确认(`--dryrun` 激活事务真跑、`--jsonx` 降级 rc=0、`REJECT: REJECT:` 前缀叠加、Verify 六面/Archive 确定性/并发派发零测试基线) |
| `go build ./... && go vet ./...` | rc=0 |
| `go test -count=1 -v ./internal/cli/` | 4 PASS(TestRcBaseline 39 入口 rc 表、TestFlagEdgeRc、TestFlagscanBasics、TestParseLimitForms) |
| `go test -count=1 -v ./internal/mcp/` | 61 PASS(59 存量 + TestServeStreamRoundTrip + TestConcurrentToolDispatch) |
| `go test -count=1 -v ./internal/{integration,project}` | 3 PASS / 5 PASS(新增 TestVerifyFourStates、TestArchiveDeterministicBytes) |
| `go test -count=1 ./...`(全量) | 零失败行,30 包全 ok |
| `go test -race -count=1` 改动 13 包(cli/mcp/project/integration/root/gen/update/pathsec/bundle/doctor/hubinit/hashx/atomicio/gc) | 全 ok(hashx 无测试文件) |
| 真实根 `/tmp/hub-b8 doctor` | rc=1,27 PASS + 2 WARN + 0 FAIL(基线保持) |
| 真实根 `/tmp/hub-b8 gc --json` | 103-f5-gate 14 条形状断言逐项过(含 `deleted_files==tmp.swept`、`dry_run is False`) |
| 真实根 NOT_IMPLEMENTED 探针 | `--version`/裸 cas 文案与 rc=3 逐字未动;`--limit abc` rc=1 文案不变 |

RED 证据(修复前实测):`--dryrun` 让 15 步激活事务真跑;`--jsonx` 把 JSON 请求降级为人读输出 rc=0;cas 拒绝文案渲染为 `REJECT: REJECT: content mismatch`;toolList 拆分前后 tools/list 22 工具顺序内容逐字一致(流式往返测试锁定)。
未通过项目:无。无法运行项目:无。
