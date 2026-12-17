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
