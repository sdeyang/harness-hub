# PHASE3_FIX_REPORT — 第三阶段修复记录(2026-12-18)

## P1 专项(用户「批」授权,提交 8a54c91)

四项全部「探针转 RED → 最小修复 → GREEN」,四包 -race 干净:

1. **session.Seal 编号销毁数据**(P1-1):编号从「已封存数+1」改为「最高编号+1」,目标存在即拒(锁内判定)。
   RED:TestSealNumberingSurvivesGap(删 0001 后再 Seal,原实现覆盖销毁 0002 内容)。
2. **Append×Seal 竞态**(P1-2):Seal 纳入 Append 的 open-shard flock(同一 `.open-<mid>.jsonl.lock`)。
   RED:TestSealRespectsAppendLock(持锁时 Seal 原实现直接完成)。
3. **cas 垃圾名致 hub gc panic**(P1-3):cas.GC 非 64-hex 名进新增 `malformed` 诊断字段,不再流入 BlobPath;gc.collectCAS 加 ValidSHA 防御纵深。
   RED:TestGCRejectsMalformedBlobName + 端到端探针(touch shared/data/cas/ab/x && hub gc → 原 rc=2 panic,现 rc=0)。
4. **conflict 本机删除隐形**(P1-4):删除以 `absent` 哨兵参与三方判定,verdict=CHANGED,文案「local copy deleted: restore it, or accept the deletion with conflict record --rebase」。
   RED:TestScanLocalDeletionVisible(原实现 verdict=CLEAN)。

外部契约核查:gc --json 的 cas 键集不变(malformed 为 cas.GCReport 新键,空时 omitempty,真实根 16 断言全过);conflict --json 形状不变(verdict 枚举值不变,values 数组可含 "absent" 值);Seal 正常路径编号序列不变(无空洞时最高+1==计数+1)。

## 3B A 类七项(提交 b3de95f)

| 提案 | 内容 | 行为锁 |
| --- | --- | --- |
| R-01 | hashx.Hex 收口 9 站点 + export.hexSHA 壳内联 | 逐字同体;全量回归 |
| R-02 | gitcmd 收编 6 站点(status/doctor×3/export/transaction) | cmd.Dir 形态 3 站点按设计保留;调用方测试+全量 |
| R-03 | update generation.lock/history 入 atomicio(唯一 temp+fsync) | batch9 字节序/模式/追加锁 |
| R-04 | replayAdapter → integration.OverlayDir | 现值相同,消除漂移;transaction 测试 |
| R-07 | 删 root 三访问器/okText/short/dirExists(零调用者 grep 证明) | 编译即证明 |
| R-09 | trunc 注释修正(sha8 有意孪生) | 文档 |
| R-23 | kbvec.sqlStr → kbindex.SQLQuote(注入防线单一实现) | batch9 注入转义 5 例字节锁 |

过程记录:R-01 首轮 import 批处理误把 read_file 行号前缀写回 8 个文件 → `git checkout` 回滚,全程改用 patch 工具重做,构建恢复后 24 项补丁全过。

## 未动(边界)

C 类 R-11(MCP limit)/R-13(doctor --fix 锁)、D 类 R-12(lock 三解析器)、3C(doctor.Run 拆分、CLI case 提取)、3D(删除候选执行)、P2 组其余项(export 超时、cas Put 并发/尺寸门、integration CWD、project 内存/.git、skillpipe 孪生块、session Import 吞错)——全部保留,见 REMAINING_ISSUES。
