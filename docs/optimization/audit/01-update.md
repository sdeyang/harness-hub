# 01 — update / uplock / upcache 审计(只读,2026-12-18)

范围:`internal/update/{transaction.go(1094), update.go(590), update_test.go(833)}` + `internal/uplock/{uplock.go(163), uplock_test.go(117)}` + `internal/upcache/{upcache.go(136), upcache_test.go(90)}`。
基线核对:go build/vet/test 全绿(共享上下文已给)。真实机器旁证:`hub integration verify` 实跑 rc=0(6 组件,3 OK 3 SKIP);`hub/var/cache/upstream/` 存在 basic-memory/skills-cli/superpowers(2026-12-12 建),**当前代码路径不写该目录**(见 H-5)。

发现格式:位置 + 函数 + 依据 + 严重级 + 处置。

---

## 1. 被忽略错误全清单与定性

### transaction.go

| # | 位置 | 代码 | 定性 | 严重级 | 依据与建议 |
|---|------|------|------|--------|-----------|
| T1 | :74,:317,:708 `Stage/applyExecute/Rollback` | `defer lock.Release()`;Release 内部 :95-96 忽略 flock-UN/Close 返回 | **清理错误** | — | 进程退出前解锁,失败无实际后果。可忽略 |
| T2 | :181 `stageUnlocked` | `_ = AppendHistory(stage 条目)` | **辅助错误** | Medium | 阶段事务已成功,历史是诊断记录;失败静默。建议:失败时把 "history append failed: %v" 拼入返回 Detail |
| T3 | :392 `applyExecute`(smoke 失败) | `_ = atomicSwitch(CurrentPath, prevTarget)` | **关键错误** | **Critical** | 这是恢复动作本身。失败被吞后 :404 仍记 `ROLLED_BACK` 且 Detail 断言 "current switched back to %s" —— 若 switch-back 失败,current 继续指向 smoke 失败的代,报告谎称已恢复。建议:检查返回值,失败则 verdict 降级为 "ROLLED_BACK_FAILED"(或 FAILED)+ 明确恢复失败文本 |
| T4 | :394 同函数 | `_ = os.Remove(CurrentPath)`(无 prev 分支) | **关键错误** | **Critical** | 同上:失败后 Detail 谎称 "current removed (zero-activation state restored)"。用户以为回到零激活,实际 current 指向坏代 |
| T5 | :397 同函数 | `_ = WriteGenerationLock(releaseDir, &gl)`(标 rolled-back) | **辅助错误(偏关键)** | High | 失败后 release lock 保持 Activation="active",与指针状态矛盾;doctor `generation-consistency` 只查锁文件存在性(doctor_p6.go:93-98),不查 activation 值 → 矛盾不被任何检查发现。建议:失败记入 Detail |
| T6 | :423 `recordApplyVerdict` | `_ = AppendHistory(terminal verdict)` | **关键错误** | **Critical** | 历史不只是日志:Rollback 靠历史里 `apply/ACTIVATED` 条目找 current/prev(transaction.go:720-730)。ACTIVATED 条目丢失 → Rollback 找不到 prevGen → 静默跳过切换并报告成功(见 R-2)。历史写失败=恢复能力丢失,必须至少报告 |
| T7 | :488-490 `backupState` | `write := func(...) { _ = os.WriteFile(...) }` | **关键错误** | **Critical** | 步骤 3 安全网的**全部**落盘写(manifest 拷贝/pointer-state/current gen lock 拷贝)被吞,函数恒返 nil。磁盘满/权限错 → 备份目录存在但空,事务照常执行并宣称 "backup=<dir>"。事后恢复无据。建议:任一 write 失败即返回 error 阻断事务(备份是策略 §1 step3 前置条件) |
| T8 | :491 `backupState` | `if raw, err := os.ReadFile(manifest); err == nil` | **关键错误(同源)** | High | manifest 读失败(存在但不可读)→ 静默跳过备份;与 T7 同族。建议:区分 os.IsNotExist(可接受)与读失败(阻断) |
| T9 | :498/:500 `backupState` | Readlink/ReadFile 的 `err == nil` 模式 | 辅助 | Medium | current 存在但 readlink 失败(权限/非 symlink)→ 备份把 current_target 记成 "ABSENT"(假记录);gen lock 读失败静默跳过。建议:非 NotExist 错误记入 pointer-state 的 note 字段 |
| T10 | :506 `backupState` | `if err == nil { write(pointer-state) }` | **清理错误** | — | `map[string]string` marshal 不可能失败。可忽略 |
| T11 | :646 `atomicSwitch` | `_ = os.Remove(tmpLink)`(清 stale tmp) | **清理错误** | — | 失败无恶化:残留 tmp 使后续 Symlink 报 EEXIST → atomicSwitch 返错 → FAILED verdict,fail-closed。可忽略 |
| T12 | :651 `atomicSwitch` | rename 失败后 `os.Remove(tmpLink)` 返回值忽略 | **清理错误** | — | 清不掉只是留垃圾,下次运行 T11 再清。可忽略 |
| T13 | :756 `Rollback` | rename 失败后 `os.Remove(tmpLink)` | **清理错误** | — | 同 T12 |
| T14 | :783 `Rollback` | `_ = AppendHistory(rollback 结果)` | **辅助错误** | Medium | 回滚结果(含 FAILED)不落历史,无诊断。建议:失败拼入 Detail |
| T15 | :818-827 `dirHash` | `_ = filepath.WalkDir(...)` 返回值丢弃 + 回调 `if err != nil { return nil }` | **关键错误** | **Critical** | 遍历中途权限/IO 错误被吞 → 部分文件列表参与哈希,且 WalkDir 整体失败也不报。产物进入 `UserDataPreserved = before == after`(:770)判定 → 校验形同虚设(真丢数据可比出"相等")。已确认事实的定性:关键(数据安全校验路径) |
| T16 | :1017-1025 `countFiles` | 回调 `return nil` 吞 err(外层 err 恒 nil) | **辅助错误** | Low | 少计数;后果 fail-closed(file-count 测试 FAIL → core-gate 阻断)。建议加 note 即可 |
| T17 | :823 `dirHash` | `rel, _ := filepath.Rel(dir, path)` | 清理 | — | dir 是绝对路径前缀,Rel 不会失败。可忽略 |
| T18 | :465/:471 `preflight` | Statfs/Readlink 的 `err == nil` 门 | 辅助 | Low | Statfs 失败、current 非 symlink 时静默跳过检查(preflight 本身 advisory)。建议加 note |
| T19 | :735 `Rollback` | `if link, err := os.Readlink(currentPath); err == nil` | **关键错误(静默无操作)** | High | current 存在但 readlink 失败(被换成真实目录/权限)→ currentTarget="" → 切换块整体跳过 → UserDataPreserved=true、smoke 通过 → **Success=true,指针未动,谎报"rollback complete"** |
| T20 | :748 `Rollback` | `if _, err := os.Stat(prevPath); err == nil` | **关键错误(静默无操作)** | High | prev staging 目录不存在(被清理/从未 stage)→ 切换静默跳过,Detail 无任何提示,Success 照算。用户以为已回滚 |
| T21 | :905-910 `Status` | `gl, err := ReadGenerationLock(...); if err == nil && ...` | 辅助 | Low | 不健康代只计数,坏锁文件原因不可见。可接受 |
| T22 | :918-924 `Status` | ReadDir releases `err == nil` | 清理 | — | releases 不存在=零激活,合法状态。可忽略 |

### update.go

| # | 位置 | 代码 | 定性 | 严重级 | 依据与建议 |
|---|------|------|------|--------|-----------|
| U1 | :527 `AppendHistory` | `if raw, err := os.ReadFile(path); err == nil { _ = json.Unmarshal(raw, &entries) }` | **关键错误** | **High** | 历史文件损坏(外部编辑/截断)→ Unmarshal 失败静默 → entries=nil → **整库历史被重置为空再追加**,durable 记录不可逆丢失;Rollback 依赖历史 → 恢复能力随之消失。建议:Unmarshal 失败时拒绝写(改名损坏文件留证)或至少返错 |
| U2 | :577-589 `HasApproval` | 读/解析/字段校验失败 → 一律 false | **清理错误(方向正确)** | — | fail-closed:坏标记=无批准=干跑。可忽略 |
| U3 | :244/:247/:269 `CompareSemver/BumpType` | `strconv.Atoi(...)` 错误忽略(且 `FieldsFunc(...)[0]` 对纯非数字段会 panic) | 辅助 | Medium | "v1.x.y" 类 tag 使 FieldsFunc 返回空切片 → `[0]` 越界 panic,`hub update check` 对外部上游 tag 格式零防御。建议:安全解析,失败按 UNKNOWN |
| U4 | :309-313 `Check` | fetchLatestRelease 错误 → OFFLINE 继续 | 辅助(设计) | — | 逐组件记录 detail,整体不中断。合理 |

### uplock.go

| # | 位置 | 代码 | 定性 | 严重级 | 依据与建议 |
|---|------|------|------|--------|-----------|
| L1 | :62/:69 `Acquire` | `host, _ := os.Hostname()`、`raw, _ := json.MarshalIndent(...)` | **清理错误** | — | 主机名失败仅缺元数据;marshal 纯标量结构不可能失败。可忽略 |
| L2 | :95-96 `Release` | flock-UN / Close 返回值忽略(无返回通道) | **清理错误** | — | 见 T1。可忽略 |
| L3 | :143 `Probe` | 探测后 `syscall.Flock(...LOCK_UN)` 忽略 | **清理错误** | — | 紧随 f.Close() 释放全部。可忽略 |
| L4 | :150-162 `RemoveStale` | Probe(stale)→ os.Remove 之间无原子性 | 状态一致性(非吞错) | Medium | 竞态:Probe 判 stale 后、Remove 前,事务 Acquire 持锁 → Remove 删掉活锁文件;下一 Acquire 新建文件,两进程同时自认持锁。缓解:生产无调用者(仅测试;doctor 只 WARN 不删,doctor_p6.go:30)。建议:若保留,Remove 前 fcntl 重验/用 rename-to-trash;当前作为删除候选证据不足(它是 doctor WARN 的既定补救 API)→ 保留+注释警告 |
| L5 | :53-61 `Acquire` | flock 失败时 `ReadHolder` 可为 nil(损坏元数据)→ "another process" | 清理 | — | 保守方向,信息降级而已。可忽略 |

### upcache.go

| # | 位置 | 代码 | 定性 | 严重级 | 依据与建议 |
|---|------|------|------|--------|-----------|
| C1 | :39-45 `CloneAt` | 已存在目录:HEAD 匹配→复用;否则报错(含 rev-parse 失败) | 状态一致性 | Medium | init 成功但 fetch/checkout 失败 → 留下无 HEAD 残dir → 之后对同 dir 的每次 CloneAt 报 "cache dir exists but HEAD= != <commit>",**毒化缓存,无自愈/清理路径**。stage 场景 cloneDir 带时间戳每次全新(危害=垃圾目录);缓存场景危害实在。建议:CloneAt 失败时清理半成品 dir |
| C2 | :41-43 `CloneAt` | 复用缓存不跑 Verify(工作树洁净度/树哈希) | 状态一致性 | Medium | 被篡改的缓存目录 HEAD 不变即命中"already cached",脏内容直接进 staging。建议:复用分支调用 Verify 或至少 `git status --porcelain` |
| C3 | :47 `CloneAt` | `git(".", "ls-remote", ...)` 以进程 cwd 执行 | 清理 | Low | ls-remote 与 cwd 无关;仅洁癖问题 |

---

## 2. 专项检查结果

### 2.1 generation.lock / 锁状态一致性
- **获取/释放**:Acquire 的 Truncate/WriteAt/Sync 失败路径正确回滚(unlock+close+返错,uplock.go:70-84);Release 故意留文件,doctor 报 "stale lock reclaimable"(WARN),下次 Acquire 经 flock 自然接管 —— 闭环成立。
- **stale 回收**:RemoveStale 语义正确(拒删活锁)但存在 L4 竞态;生产无调用者,doctor 只 WARN。稳态 rc=1 含该 WARN 属设计内(AGENTS.md 已载)。
- **generation.lock 写入**:WriteGenerationLock(update.go:465-478)tmp+rename 原子,OK。
- **矛盾态无检**::370-381 atomicSwitch 失败时,releaseDir 已带 Activation="active" 且不再被改写(见 2.3);doctor `generation-consistency` 只查锁存在性不查 activation 与指针的一致性(doctor_p6.go:85-99)→ "锁说 active、指针不在场"的孤儿 release 永不被报。Medium(建议:switch 失败把锁标 "failed-promotion",或先写 "staged" 切换成功后再写 "active")。
- **Rollback 目标漂移**:apply 把 current 指向 `releases/<gen>`,Rollback 把 current 指回 `staging/<prevGen>`(:747,设计注释见 :361-364)→ 同一指针语义在 releases/ 与 staging/ 间漂移;回滚后 release 目录锁仍为 "active"(未标 superseded),`Status` 的 releases 列表与历史叙事分叉。Medium(设计债,文档化或统一目标)。

### 2.2 备份完整性(backupState + copyDirTree)
- **backupState**:见 T7/T8/T9 —— 名义备份,失败全吞,Critical。备份内容本身(manifest 原文、pointer-state JSON、当前 gen lock 拷贝)覆盖合理;不含 approvals 标记与历史文件(历史是 Rollback 功能依赖,备份缺它,Medium)。
- **copyDirTree(transaction.go:595-622)语义**:目录/常规文件/symlink 三类;symlink 以原 target 字符串复制(相对链接同构解析,断链保留)——正确。缺陷:
  - 权限:MkdirAll/OpenFile 的 perm 受 **umask 掩蔽**(0644 在 umask 077 下变 0600),不忠实保留源模式;无创建后 Chmod 补救。Medium。
  - **mtime/atime 不保留**(无 Chtimes);hardlink 解引用为独立文件;device/FIFO 走 default 分支当普通文件复制(理论卡死,git 克隆场景罕见)。Low。
  - 无 fsync:崩溃可留半份 `releases/<gen>`;gen id 含时间戳,重跑换新 id,半份目录成孤儿,无清理/识别路径。Low-Medium。
  - 错误传播:回调对 err 正确 return err,WalkDir 错误能上抛 → 失败进 FAILED verdict(:366-369),这部分是好的。

### 2.3 原子切换(atomicSwitch)失败后的可识别性
- Symlink 失败:tmp 不存在/已清,current 原样 → 可识别(FAILED 历史 + 旧 current)。✔
- Rename 失败:tmp 被清(:651),current 原样 → 可识别。✔
- 崩溃窗口(symlink 成功后、rename 前):残留 `.apply.tmp`;下次 atomicSwitch 清(T11 容忍),preflight 不报。Low。
- **不可识别点**:copyDirTree+WriteGenerationLock 成功、atomicSwitch 失败 → releases/<gen> 存在且锁 Activation="active",current 未切换 → 假 active 孤儿(见 2.1)。Medium。
- prevTarget 读取时机正确(:377 在切换前),smoke 回切有正确的前值可用。

### 2.4 smoke test 失败后的恢复路径
- 路径逻辑本身完整:hadPrev → 切回 prevTarget;无 prev → Remove current;锁标 rolled-back;verdict ROLLED_BACK。
- **三个恢复动作全被 `_ =` 吞(T3/T4/T5)**:恢复失败时事务报告与磁盘真实状态相反(谎报已恢复),这是全模块最危险的一条。Critical。
- runSmokeTest(:868-875)硬编码 `HOME=/home/user` + 依赖 PATH 上的 `hub`:非 primary 机器上 smoke 门必然失真(误回滚真实激活,或环境巧合下假通过)。High(已确认事实,定性=High 正确性/可移植性,激活门核心)。
- smokeVerdict(:845-866)逻辑与注释自洽(rc=1 且仅 readiness WARN 放行;BLOCK 子串匹配偏保守,fail-closed,Low)。有纯函数单测,质量好。

### 2.5 历史记录失败对事务结果的影响
- 事务返回值不受影响(report 正常返回,CLI 正常渲染)——设计自述一致("infrastructure failures ... return a Go error",历史不算)。
- 但历史是 **Rollback 的功能依赖**(:713-730 从历史找 ACTIVATED 代):
  - AppendHistory 失败被吞(T6)+ 损坏历史静默清空(U1)→ Rollback 静默退化为"什么都不做但报成功"(R-2/T20 联动)。
  - 结论:历史写失败至少必须进 Detail/警告;U1 的静默重置必须修。

### 2.6 Rollback `return result, nil` 语义问题(任务点 3)
transaction.go:751-758:symlink/rename 失败 → `return result, nil`(无 error)。
- CLI 侧可用:p6.go:323 以 `!result.Success` 映射 rc=1 —— 退出码不失真。
- 问题:
  1. **零值假断言**:该路径 result 的 `UserDataPreserved=false`、`SmokeTestPassed=false` 是 Go 零值,并非测量结果(数据未动过、smoke 未跑)。JSON 消费方(mcp/脚本)读到 "user_data_preserved: false" = 谎称用户数据受损。High。建议:结构体字段用 `*bool`/omitempty,失败早退路径明确 "not-verified"。
  2. **同函数内失败语义不一致**:快照失败走 `return nil, err`,切换失败走 `return result, nil` —— 调用方需要两套错误处理。Medium。
  3. **无历史**:早退跳过 :783 的 AppendHistory → 失败的回滚不留任何痕迹(与 :783 只在完整路径写相互印证)。Medium。
  4. 顺带:`currentGen`(:719-724)赋值后从未被消费(死变量);Rollback 不清 `.rollback.tmp`(atomicSwitch 会清 `.apply.tmp`),崩溃残留会让后续每次 Rollback 报 "symlink failed: file exists" 直到手工清理。Medium。

---

## 3. 测试清单(update_test.go 21 个测试 + uplock 6 + upcache 3)

**已覆盖**:resolveRepoURL(7 例)、smokeVerdict(6 分支)、Check offline、Plan offline/not-found、Stage(锁文件/测试/历史)、Stage 锁互斥、Apply 干跑×2(无批准/强制,零写断言含 current absent+history 空+无 staging)、Apply ACTIVATED 全路径(指针→releases、release 锁 active、staging 原件保 staged、src 已提升、历史、备份目录存在、用户数据快照不变+文件断言)、Apply PARTIAL(旧版保留/不提升/锁含 FAIL/历史)、Apply core-gate FAILED(current absent/不提升/历史)、Apply ROLLED_BACK×2(无 prev→current 移除;有 prev→切回 old-gen)、Apply 锁互斥、Status(计数/告警)、History(stage 写入、干跑零写)、Rollback no-current、NormalizeVersion、CompareSemver、BumpType、SelfUpdate offline。
uplock:Acquire/Release/stale 探测/互斥/RemoveStale×2/裸 flock 并发 —— 锁语义覆盖扎实。upcache:CloneAt+Verify 全绿、篡改经 worktree 检出、ls-remote 失配拒克隆。

**关键路径缺口(全部无测试)**:
1. dirHash:内容变更→摘要不变(现实现下测不出)、读失败 vs 目录缺失不可分 —— 无测试;`snapshotUserData` 恒返 nil error 的死管道亦无测试。
2. Rollback 真实切换路径(current+prev 俱在)—— 唯一 Rollback 测试是 no-current;symlink/rename 失败→`return result,nil` 零值语义无测试;历史缺 ACTIVATED → 静默假成功无测试;Rollback smoke 失败→FAILED 历史无测试。
3. backupState 失败(manifest 不可读/写盘失败)→ 空备份仍放行 —— 无测试。
4. copyDirTree 失败 → FAILED verdict —— 无测试。
5. WriteGenerationLock(releaseDir)失败、atomicSwitch 失败及其残留 —— 无测试。
6. AppendHistory 写失败、损坏历史被静默重置(U1)—— 无测试。
7. runSmokeTest 本体(HOME 硬编码/PATH 依赖)—— 无测试(仅纯函数 smokeVerdict 被单测)。
8. upcache CloneAt 缓存复用分支、毒化缓存(C1)—— 无测试。uplock Acquire 写失败三分支、Probe "存在不可开" 分支 —— 无测试。

优先级建议:Rollback 切换路径与历史缺失假成功 > 备份/恢复动作失败注入 > AppendHistory 损坏重置 > dirHash 内容敏感化(先修再测)。

---

## 4. 功能清单:update 包导出函数 → 调用者(全树 grep,非测试)

| 导出 | 外部调用者 |
|------|-----------|
| Stage | cli/p6.go:171(`update stage`;`integration stage` cli.go:573 复用) |
| Apply | cli/p6.go:209(`update apply`;`integration apply`/`integration activate` cli.go:576-581 复用) |
| Rollback | cli/p6.go:308(`update rollback`) |
| Status | cli/p6.go:244;mcp/tools.go:357 |
| Check | cli/p6.go:94 |
| Plan | cli/p6.go:129 |
| SelfUpdate | cli/p6.go:335 |
| ReadHistory | cli/p6.go:281;mcp/tools.go:371 |
| WriteJSON | **零调用者**(synclayer 有同名独立实现)→ 删除候选(单二进制无外部 Go 消费者;包内亦未用) |
| TransactionSteps / GenerationID / WriteGenerationLock / ReadGenerationLock / ListGenerations / AppendHistory / HasApproval / NormalizeVersion / CompareSemver / BumpType / WriteJSON / 路径函数(StagingRoot/ReleasesRoot/StateRoot/CurrentPath/HistoryPath/ApprovalPath)/ 全部类型 | 仅包内(含测试)使用,无外部调用者 → 导出面过宽(非删除证据,记录为 Low 可维护性:收窄为 unexported 不影响任何调用) |

关联模块:uplock 被 update(Acquire×3)+ doctor(Probe)使用;upcache 被 update(CloneAt/ComponentDir)+ integration.Verify/plan.go(×3)使用。

---

## 5. 汇总(按严重级)

**Critical(数据安全)**
- C-1 backupState 吞掉全部备份写失败,恒报成功 → 15 步事务在空安全网上执行(T7/T8)。
- C-2 smoke 失败恢复三动作(atomicSwitch/os.Remove/WriteGenerationLock)全被吞 → 报告谎称 ROLLED_BACK/已恢复,current 可实际指向 smoke 失败代(T3/T4/T5)。
- C-3 历史链断裂静默:recordApplyVerdict 吞 AppendHistory + AppendHistory 对损坏历史静默清空整库 → durable 记录丢失且 Rollback 恢复能力静默丧失(T6/U1)。
- C-4 UserDataPreserved 校验形同虚设:dirHash 只哈希路径列表 + WalkDir 双层吞错 → "用户数据已保全" 是假阳性(T15,含已确认事实定性)。

**High(正确性)**
- H-1 Rollback 完全忽略 opts.ToGeneration;CLI `--to` 静默无效(p6.go:308 ↔ transaction.go:702)。
- H-2 Rollback 静默假成功:current readlink 失败或 prev staging 目录缺失 → 切换跳过,Success=true(T19/T20)。
- H-3 Rollback symlink/rename 失败 `return result,nil`:零值字段谎断 UserDataPreserved=false/SmokeTestPassed=false,且不留历史(§2.6)。
- H-4 runSmokeTest 硬编码 HOME=/home/user:非本机环境激活门失真(§2.4)。
- H-5 CachePath 指向从未被现码写入的目录:stage 克隆进 staging/<gen>/src,`hub/var/cache/upstream` 为遗留产物(实机 verify 靠旧缓存通过);generation lock 记录悬空 + 内容三份复制(staging/release/cache)(transaction.go:136,170)。
- H-6 atomicSwitch 失败留下 Activation="active" 的孤儿 release,doctor 一致性检查看不见(§2.1/2.3)。

**Medium(可靠性)**:copyDirTree umask 掩蔽权限/无 mtime;upcache 毒化缓存 C1、缓存复用不验脏 C2;uplock RemoveStale 竞态 L4(生产无调用者);adapter-replay 测试恒 PASS 的门面测试(runStageTests:1069-1074);Rollback 目标 staging/ 与 apply 目标 releases/ 漂移;`.rollback.tmp` 无自愈;U3 semver 解析 panic 面;preflight doctor 门 TODO(已文档化);currentGen 死变量;staging 目录无 GC。

**Low(可维护性)**:导出面过宽;WriteJSON 零调用者(删除候选);smokeVerdict BLOCK 子串匹配;doctor backup-availability 写探针文件与 "All read-only" 注释相悖(doctor_p6.go:113-117);countFiles 吞错(fail-closed)。

**清理错误确认可忽略**:T1/T10/T11/T12/T13/T17/L1/L2/L3/L5/U2/C3/T22。
**辅助错误(完成但要留诊断)**:T2/T5(偏关键)/T9/T14/T16/T18。
