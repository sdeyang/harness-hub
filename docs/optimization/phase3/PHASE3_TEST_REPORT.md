# PHASE3_TEST_REPORT — 第三阶段测试记录(2026-12-18)

## 新增测试(batch9,共 9 个)

| 测试 | 包 | 钉住 |
| --- | --- | --- |
| TestSealNumberingSurvivesGap | session | P1-1 空洞不复用编号、victim 分片字节不变 |
| TestSealRespectsAppendLock | session | P1-2 持锁时 Seal 阻塞,释放后完成 |
| TestGCRejectsMalformedBlobName | cas | P1-3 垃圾名进 malformed,不进 unreferenced |
| TestGetRejectsShortSHA | cas | Get sha 门(既有契约显式化) |
| TestValidSHA | cas | 64-hex 判定 |
| TestScanLocalDeletionVisible | conflict | P1-4 删除→CHANGED+文案 |
| TestGenerationLockBytesAndMode | update | R-03 锁文件字节/尾换行/0644/固定 temp 名消失 |
| TestAppendHistoryBytesModeAndAppend | update | R-03 history 0600/追加语义 |
| TestSQLStrInjectionEscapeByteExact | kbvec | R-23 注入转义 5 例字节锁 |

## 终验(本次实测)

- `go build ./...` + `go vet ./...` 干净
- 全量 `go test -count=1 ./...`:31 包 ok,零失败
- `-race` 17 包(cas/session/conflict/gc + update/kbvec/status/doctor/export/kbindex/project/mcp/skillpipe/integration/cli/root/memseal):干净
- 真实根 doctor:rc=1,27 PASS + 2 WARN + 0 FAIL(基线零移位)
- 真实根 `gc --json`:F5 gate 16 断言全过(含 cas 键集、deleted==swept、keep==2、protected≥5、actions==5)
- rc 基线探针:`--version`=3、裸 `cas`=3、`doctor --jsonx`=1(文案逐字)

## 3C/3D 终验(本次实测)

- 3C:全量 31 包零失败;doctor/cli/session -race 干净;真实根 doctor 27PASS+2WARN+0FAIL rc=1
- 3D:全量 31 包零失败;gc/mcp/update -race 干净;真实根 doctor 27PASS+2WARN、gc gate 形状断言、rc 探针(--version=3/裸cas=3/--jsonx=1)全零移位
- 新增测试:TestCheckSequenceSnapshot(26 检查快照)、TestStrayProjectsDirIgnored、TestImportManifestWriteFailureNoted

## 3E 终验(本次实测)

batch10 三测试:TestPutSurvivesCrashLeftoverTemp、TestPutConcurrentSameBlob(8 路并发+无 temp 残留)、TestPlanEmptyCompDirIgnoresCWD(诱饵 CWD 15 skills,去守卫即 RED)。全量 31 包零失败;cas/export/integration/conflict/project/skillpipe 六包 -race 干净;真实根 doctor 27PASS+2WARN rc=1、gc gate 形状、rc(--version=3/裸cas=3)、conflict find rc=0 全零移位。

## 3F 终验(本次实测)

batch11 测试:project 泄漏探针、mcp argLimit 语义表、gen 双 schema+字节兼容、doctor 锁互斥(含控制组)。全量 31 包零失败;project/mcp/gen/doctor/update/integration/cli 七包 -race 干净;真实根 doctor 27PASS+2WARN rc=1、gc gate 形状、rc 探针(--version=3/裸cas=3/--jsonx=1)、skills list rc=0 全零移位。

## P3 收口批终验(本次实测)

新增 batch12 测试:hubinit TestGitignoreBytes(生成字节钉死)、doctor TestIsIgnoredPrefixSingleSource、cli rcbaseline reindex 域用例。全量 31 包零失败;cli/update/kbindex/hubinit/doctor 五包 -race 干净;真实根 doctor 27PASS+2WARN rc=1、gc 形状、reindex --domain bogus rc=1、--version=3、裸 cas=3 全零移位。

## 提交

- `8a54c91` P1 专项(已推 origin,公开仓 dde2d6c)
- `b3de95f` 3B 七项(推送+发布随本笔)
