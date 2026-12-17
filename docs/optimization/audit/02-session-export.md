# Hub 0.9.2-s4 审计 — internal/session + internal/export(第一阶段,只读)

- 审计日期: 2026-12-18。基线: `go build/vet/test -count=1 ./...` 全绿(本机复测:session 3 测试 PASS,export 4 测试 PASS)。
- 实际规模: `internal/session/session.go` **595 行**(任务书写的 751 不符),`internal/export/export.go` **682 行**(任务书写的 888 不符)。测试: session_test.go 156 行 / 3 个测试,export_test.go 206 行 / 4 个测试。
- 证据方式: 静态阅读 + 在 scratch 的**模块副本**(`/home/user/.hermes/cache/scratch/hub-audit/probe/src`,仓库零改动,`git -C hub status` 干净)跑了 9 个探针测试,下列每条"依据"都是真实运行输出,非推测。
- 仓库状态: 未修改任何被审计文件。

---

## 第一部分 internal/session

### A. 功能清单(导出符号 + 调用者,全仓 grep)

| 导出符号 | 作用 | 调用者(包外) |
|---|---|---|
| `Event` / `Shard` / `Report` | 事件、分片描述、导入报告 | `cli/p5.go`(打印 + `--json`)、`mcp/tools.go`(`okJSON`) |
| `SessionsRoot(r)` | `shared/artifacts/sessions` 路径 | `doctor/doctor_p5.go:23` |
| `Append(r,harness,kind,payload)` | 追加一条事件到本机 open 分片(flock 下单写者) | `cli/p5.go:100`(`hub session append`)、`mcp/tools.go:507`(`hub_session_append`) |
| `Seal(r,harness)` | open 分片改名封存 + 写 manifest + 置 0444 + 登记本地索引 | `cli/p5.go:118`(`hub session seal`) |
| `List(r,harness)` | 列出全部分片(open/sealed,含 sha256 与事件数) | `cli/p5.go:133`、`mcp/tools.go:389`(`hub_session_list`) |
| `Inbox(r)` | 列出对端已封存、本机未摄取的分片 | `cli/p5.go:154`(`hub session inbox`) |
| `Import(r,fromDir)` | 拷贝对端封存分片 + 按 event_id 去重摄取 | `cli/p5.go:179`(`hub session import`) |
| `DuplicateEventIDs(r)` | 本机分片内重复 event_id(append-only 体检) | `doctor/doctor_p5.go:58` |
| `SealedExt` / `ManifestExt` | `.sealed.jsonl` / `.sealed.json` | `doctor/doctor_p5.go:48-49` |
| `HashFile(p)` | 文件 sha256+size | **包外零调用者**(仅 Seal/List/Import 内部) |
| `SeenPath(r)` / `ShardIndexPath(r)` | 本机索引路径 | **包外零调用者**(仅包内) |

CLI 侧: `hub session` 子命令 append/seal/list/inbox/import 全部落到本包;`hub_session_append`/`hub_session_list` 两个 MCP 工具落到本包。

### C. 冗余

1. **导出面过宽(Low)**:`HashFile`、`SeenPath`、`ShardIndexPath` 全仓零包外调用者(grep 见 A 表),仅包内使用 → 建议降为非导出。处置:精简(不改行为)。
2. **同一文件被重复读 2–3 遍(Medium)**:`List` 对每个分片做 `HashFile` + `countLines`;`Import` 对每个分片做 `HashFile` + `readEvents`;`Append` 每次追加都 `countLines` 整个 open 分片。`hub session list` / `hub_session_list` 每次调用都对整棵树做全量 sha256。处置:单次流式遍历同时得 hash/行数/事件,不改协议。
3. **跨包重复实现(Low,合并候选,禁删)**:`copyFile`/`copyTree`/`fileSHA`/`hashFile` 在 export、project、bundle、conflict、update、atomicio 共 6 处各写一份,语义略有差异(project 保留 symlink 与 mode,export 一律 0644)。处置:抽公共 helper,逐调用点保留原语义。
4. **`saveIndex` 手搓原子写(Low)**:`.tmp-<base>` + rename 模式在仓内已有 `internal/atomicio` 统一实现(cas/bundle/gc 走它),session 自己写了一份,且 tmp 名固定 → 见 D-S2 的真实并发故障。处置:改用 atomicio(顺带修缺陷)。
5. **`session_test.go:151 stringsTrim`** 重复实现 `strings.TrimSuffix`(见 F)。
6. `seen` 索引存的 `ts` 值全仓无人读取(只用 key 判存在)。保留(取证价值),不动。

### D. 缺陷

> 每条:文件:函数 + 依据(探针实测)+ 严重级 + 处置。约束:事件格式/导入协议/包结构一律不变,修复只做"多校验、多报告"。

**D-S1|Critical|Import 分片冲突会丢失对端事件,并把它们标成"已摄取"**
`session.go: Import`(470–511 行)。依据(探针 S3):同名分片内容不同时,note 写 `"CONFLICT (same shard name, different content, kept both)"`,实测盘上只有本机那份(`files on disk after conflict: [0001.sealed.json 0001.sealed.jsonl]`,存 1 个事件),对端 2 个事件**没有被存到任何地方**;但代码仍执行 `sidx[key]=sha`(把对端 sha 记成分片索引)+ 把这 2 个 event_id 写入 `seen`。后果:后续真分片再导入时被算作 duplicate,`Inbox()` 也不再提供该分片 → 对端事件在本机永久不可达,且系统认为已摄取。触发条件现实存在:克隆 `machine.toml` 造成两机同 machine-id(各自写 0001/0002),或对端删除封存分片后 `Seal` 的"计数+1"编号复用。处置:冲突时把来件写到消歧名(如 `0001-<mid>.conflict-<sha8>.sealed.jsonl` + manifest),从该副本索引,note 保留原文案(改掉 "kept both" 的虚假陈述)。

**D-S2|High|本机索引文件完全没有并发保护(flock 只保护 open 分片)**
`session.go: Import / Seal / saveIndex`。依据(探针 S4,8 个并发 Import 各导不同源):`shard_index_keys=1 want 8`、`seen_event_ids=1 want 8`,且 4/8 次调用直接返回 `rename .../var/state/.tmp-session-seen.json ...: no such file or directory`(saveIndex 的 tmp 名固定,并发者先 rename 走后,后来者 rename 失败)。根因:索引是"整读→改→整写"的 read-modify-write,无任何锁;`Append` 有 `syscall.Flock`,`Seal`/`Import` 没有。后果:去重索引静默退化(分片被重复提供、事件被重复计新),并发 Import 直接报错。处置:对 `hub/var/state/session.lock` 加 `LOCK_EX` 包住 Seal/Import 的索引读改写;tmp 名加随机后缀(用 atomicio)。

**D-S3|High|Import 从不校验 manifest,sha256 可以撒谎**
`session.go: Import`(502–508)。依据(探针 S1):manifest 里 `sha256` 写成全 0 的分片,导入返回 rc=0、`copied=1 new=2`、无任何 note,manifest 原样拷贝(实测 `manifest says 0000…0 ; real shard sha 151b624d… ; equal=false`)。全仓 grep:manifest 的 `sha256`/`size`/`event_ids` 字段**没有任何代码读取校验**,唯一消费者是 doctor 检查"存在性",且只查本机自己 machine-id 的分片(`doctor_p5.go` 的 `d.Name() == mid`)。即接收侧对交换数据零完整性校验。处置:导入时重算分片 sha 与 manifest 比对,不符 → 记 note 并跳过(不索引),不改文件布局。

**D-S4|High|Import 吞掉读取失败,部分导入被报成成功**
`session.go: Import`(440 行 `filepath.WalkDir(...)` 返回值直接丢弃;441–443 回调对所有 err 返回 nil)。依据(探针 S2):源根下 harness 目录 chmod 000 → `rc=0 shards_seen=0 copied=0 notes=[]`,索引照常落盘,调用方看到"导入成功、什么都没看到"。处置:接住 WalkDir 返回值,并对每个不可读目录记 note(不改协议)。

**D-S5|Medium|畸形 JSONL 行被静默丢弃,同一文件出现两个事件数**
`session.go: readEvents`(296 行 `json.Unmarshal` 失败即跳过)。依据(探针 S6):2 行(1 行坏 JSON)的分片导入后 `events_total=1 new=1 notes=[]`,而 `countLines` 报 2。于是 `Shard.Events`(countLines)与 manifest 的 `events`(len(readEvents))对同一文件给出 2 与 1,谁都不报错。处置:统计跳过行数并记 note;原始文件保持不动(append-only 不变)。

**D-S6|Medium|半完成导入不可见:manifest 写失败被忽略,doctor 也看不见**
`session.go: Import`(506 `_ = os.WriteFile(...)`)。依据(探针 S5):预先把 manifest 目标做成目录 → 分片拷贝成功、manifest 写失败,`rc=0 copied=1 notes=[]`;doctor 的 manifest 检查只覆盖本机分片,对端分片缺 manifest 永不被标记。处置:写失败记 note;doctor 检查扩展到所有分片。

**D-S7|Medium|崩溃残留的 `.tmp-*` 被当成分片摄取并同步给对端**
`session.go: Import`(488 tmp 命名)+ `List`(311/326 过滤只看后缀)。依据(探针 S8):源树里放 `.tmp-0001.sealed.jsonl` → `copied=1 new=1`,List 列出 `name=".tmp-0001.sealed.jsonl" state=sealed events=1`,再导入算 skipped(自洽地把垃圾固化)。tmp 名以 SealedExt 结尾,布局过滤无法排除。处置:List/Import 跳过以 `.` 开头的名字(布局规范从不以点命名分片)。

**D-S8|Medium|Seal 无锁;编号"已封存文件数+1",可静默覆盖已封存分片**
`session.go: Seal`(205–213)。`os.Rename` 语义是覆盖:若某个 `NNNN-<mid>.sealed.jsonl` 被删过,下一次 Seal 复用同一编号 → 直接覆盖既有已封存内容,这是全包唯一能破坏封存数据的路径(并发双 Seal 场景下第二次 rename 因 open 分片已被搬走而 ENOENT 报错,无损失)。处置:rename 前 stat 目标,存在即拒绝并换号。

**D-S9|Low|`countLines` 读失败返回 0**(119–124)→ `Seq` 中途回到 1,产生重复 `(machine_id, seq)`;seq 非去重键,无数据损失。
**D-S10|Low|`Import` 忽略 `config.MachineID` 错误**(420)→ 取不到 machine-id 时"跳过本机分片"逻辑失效,本机会重新导入自己的分片(事件已在 seen,只多计 duplicate)。
**D-S11|Low|拷贝后 `Chmod` 失败 `return nil`**(498–500):分片已落盘但不计 `ShardsCopied`、不写索引(下次导入可自愈),报告口径与磁盘不一致。
**D-S12|Low|`resolveSessionsRoot` 要求 basename == "sessions"**(544):把对端目录改名成 `peer-sessions/` 即被拒(布局正确也不行)。

**关于"sealed 是否真正不可变"(专项回答)**:不可变性靠**命名约定 + 0444 权限位**,没有任何写路径显式检查 sealed。现状是安全的:唯一写者 `Append` 只写 `open-<mid>.jsonl`;`Seal` 只 rename 一次;`Import` 对已存在目标只做 hash 比对后跳过、从不截断;全包唯一 `os.Remove` 只删自己的导入 tmp。缺口三条:(a) 没有"写前检查是否 sealed"的守卫,保护完全依赖命名;(b) 0444 挡不住同 uid 的 chmod+重写,父目录可写 ⇒ 可 unlink 替换;(c) 真正的代码级破坏路径是 D-S8 的编号复用。doctor 只校验 manifest 存在性,不校验内容/权限。

### E. 测试覆盖(session)

已有测试(全部实测 PASS):`TestAppendSealImportIdempotent`(append→seal→import→二次 import 幂等、HUB_ROOT 入口、Inbox 清空)、`TestSealWithoutOpenShard`、`TestDuplicateEventIDsDetected`。

未覆盖的关键路径:
- Import 冲突分支(D-S1 全路径)、manifest 拷贝与一致性(D-S3/S6)、来件目录不可读(D-S4)、畸形行(D-S5)、`.tmp-*` 残留(D-S7);
- 并发:并发 Import、Import×Seal(D-S2)零覆盖;
- `Seal` 编号复用/覆盖(D-S8)、多次 Seal 后 seq 重启;
- 索引损坏:`seen.json` 被写坏时 `loadIndex` 的 `json.Unmarshal` 错误会让**每次 Import 硬失败且无自愈路径**(未测);
- `Inbox` 混合本机/对端分片、`List` 的 harness 过滤与 3 段布局过滤;
- CLI 层(`hub session *`)与 MCP 工具层无任何测试(CONTEXT 已注明 main/cli 无测试文件)。

### F. 删除候选(session)

结论:**本包无可删除代码**。逐项证明:
- `Inbox`:调用者 `cli/p5.go:154`,是"待摄取"唯一信号 → 保留。
- `DuplicateEventIDs`:调用者 `doctor_p5.go:58` → 保留。
- `HashFile`/`SeenPath`/`ShardIndexPath`:包内有真实使用者,包外零调用者 → 只降可见性,不删。
- `Report.ShardConflicts`:`cli/p5.go` 打印 → 保留。
- `.sealed.json` manifest:**不是**删除候选 —— 属 ADR-0002 交换协议一部分,doctor 依赖其存在,对端是消费者;正确处置是"加校验"而不是删。
- 唯一可证删除:`session_test.go:151 stringsTrim` —— 仅测试文件内 1 处调用、无外部依赖、语义与 `strings.TrimSuffix` 完全等价 → 删除候选(安全)。

---

## 第二部分 internal/export

### A. 功能清单

| 导出符号 | 作用 | 调用者 |
|---|---|---|
| `Build(r, Options) (*Result, error)` | 构建交付包并自校验(rc 契约 0/1) | **唯一调用者** `cli/cli.go:1431`(`hub export`) |
| `Options{Out,SkipTests,Now}` | 输出目录/跳过测试/时间锚 | cli 传 Out+SkipTests;`Now` 仅测试用于确定性构建 |
| `Result` / `SpotCheck` | 构建结果 | cli 打印 Package/Version/Files/Bytes/Tarball*/ManifestRows/SumsLines/SumsChecked/SumsOK/SpotChecks;`--json` 编码全量;`verdictExport`(cli.go:1456)读 `SumsOK` |
| `TarballName` | `hub-source.tar.gz` | README 生成、export_test |

其余全部非导出:`resolveOut`、`gitHead`、`copyDocs`、`copyAcceptance`、`etcTemplates`、`buildTarball`、`writeTarFile`、`writeTestResults`、`writeREADME`、`writeManifest`、`resVersion`、`writeSums`、`verifySums`、`spotCheck`、`hexSHA`、`fileSHA`、`walkFiles`、`countTree`、`copyFile`、`copyTree`。

### C. 冗余

1. **`copyTree(src,dst,excludes)` 的 `excludes` 参数是死代码(Low)**:全仓唯一调用点 `export.go:202` 传 `nil`,排除分支永不执行 → 精简签名,函数保留(copyDocs 需要拷贝)。
2. **`resVersion()`**(468)单行包装 `version.Version`,单调用点(Low,可内联)。
3. **`countTree` 为求字节和把整包再全量哈希一遍**(634–648):一次 Build 对整棵树做 4 次全文读(writeManifest、writeSums、verifySums、countTree),其中两次已算过 size。Medium(Build 成本),处置:复用已有 size。
4. 跨包重复 `copyFile`/`copyTree`/`fileSHA`/`hexSHA`(同 session C.3)。
5. `Result.Sections` 只在 `--json` 出现、文本输出不打印 → 保留(对外契约),不动。

### D. 缺陷

**E-D1|High|子命令执行失败被完全忽略,包却宣称"测试跑过"**
`export.go: writeTestResults`(379 `b, _ := cmd.Output()`、385 `out, _ := cmd.Output()`)。依据(探针 2,PATH 置空):`Build` 返回 rc=0、`SumsOK=true`、`TestsRan=true`,`gotest.json` **0 字节**,`gotest-summary.txt` = `"go test ./... -json: packages_pass=*** packages_fail=0"`,`gofmt-l-..txt` 0 字节。即:一次测试都没跑,交付包里的 test-results/ 断言"零失败"。退出码、stderr(`cmd.Output()` 的 `ExitError.Stderr`)全部丢弃。处置:用 `cmd.Run()` 捕获 exit code,工件里写 `EXIT <n>` / `ERROR: exec go: ...`,`TestsRan=false`,并在 README/Result 标 `TESTS_UNAVAILABLE`(命令与目录结构不变)。

**E-D2|High|输出文件写入失败被忽略 → 不完整但自校验通过的包**
`export.go: writeTestResults`(372、380、386、417 全为 `_ = os.WriteFile`)。依据(探针 3,预先把 `test-results/gotest.json` 做成目录):`err=<nil> sums_ok=true files=11`,该工件根本不存在,包"校验通过"。与 E-D1 合起来正是任务问的"不完整但看起来成功的交付包":SHA256SUMS 只证明"树和自己一致",不证明"树完整"。处置:逐个检查 WriteFile 错误;在 Build 自校验里加"应有工件清单"(README 已列出各节),逐项断言存在且非空。

**E-D3|High|重跑时 MANIFEST.md 写入自身旧哈希(破坏文档化不变量)**
`export.go: writeManifest`(454–457 只 `continue` 掉 `"SHA256SUMS"`,没排除 `"MANIFEST.md"`)。依据(探针 1,同目录 Build 两次):`rerun manifest_rows=8 sums_lines=8`(首建应为 rows = sums-1),自指行 `8a1823d7…  793  MANIFEST.md`,而当前 MANIFEST.md 实际哈希 `b62753fe…`。README 明写"MANIFEST.md and SHA256SUMS are excluded (a manifest cannot carry its own hash)",首建测试断言的 `ManifestRows == SumsLines-1` 不变量在重跑时被破坏(重跑测试只查 `SumsOK`,所以全绿)。处置:writeManifest 同时跳过 `MANIFEST.md` 与 `SHA256SUMS`。

**E-D4|Medium|hub/src 缺失也能产出"成功"的源码包**
`export.go: buildTarball`(275、297 `err != nil && !os.IsNotExist(err)`)。依据(探针 4,删掉 `hub/src`):`rc=0 sums_ok=true tarball_entries=4 tarball_bytes=1185`(只有 LICENSE/.gitignore + 2 个 etc 模板)。处置:src 缺失或条目为 0 时直接失败(不改包结构)。

**E-D5|Medium|SHA256SUMS 自校验是"自洽校验",不是"完整性校验"**
`export.go: verifySums`(493–519):只重算清单内文件、`return checked > 0`,**不检测清单之外多出来的文件**;而本包设计是"永不删除、写进旧目录",于是上次失败/旧构建的残留会静默混入本次交付(见 E-D7)。`spotCheck`(523–592)只取 3 个成员(首/中/尾),tarball 内部逐成员完整性未覆盖(tarball 整体有 SHA256SUMS 覆盖)。处置:verifySums 增加"树中不得有清单外文件"断言;spot-check 数量作为下限写进 README。

**E-D6|Medium|`--out` 禁入 shared 的边界是纯词法检查**
`export.go: resolveOut`(180–183 只做 `filepath.Rel` + `..` 前缀,无 `EvalSymlinks`)。依据(探针 5,`--out` 是指向 `shared/pkg-target` 的符号链接):守卫**通过**(未报 "must not point inside the shared domain"),Build 之后才因 `walkFiles` 把符号链接根当文件而报 `read .../link: is a directory` —— 边界靠副作用守住,不靠设计。处置:两侧 `EvalSymlinks` 后再比较,并拒绝包根是符号链接。

**E-D7|Medium|旧构建残留被当作本次产物计入 MANIFEST/SHA256SUMS**
设计边界"永不删除"(包注释 + `TestRerunIntoExistingPackageIsIdempotent` 主动写入 `docs/STALE.md` 并断言成功)。结果:重跑包可能"新 tarball + 旧 docs 文件"混合,且 README 不提示。约束必须保留(不得改为删除);合规缓解:写一份 `BUILD-REPORT.json` 列出本次构建的确切文件集,README 声明"未列出者为残留"。

**E-D8|Low|`gitHead` 吞掉 exec 错误**(190–196)→ README/Result 写 "UNKNOWN"(注释已说明,可接受)。
**E-D9|Low|tarball 成员无逐条 sha256 记录**:整包哈希 + 3 点抽检(见 E-D5),文档化即可。
**E-D10|Low|`fileSHA`/`copyFile` 全文读进内存**(599–609、650–656):docs 快照大时内存放大,仓内已有 `io.Copy` 写法。
**E-D11|Low|README/MANIFEST/SHA256SUMS 无 fsync/原子改名**:崩溃留下截断工件,下次构建覆盖(在"可重跑"设计下可接受)。

### E. 测试覆盖(export)

已有测试(全部实测 PASS):`TestBuildPackageStructureAndSelfVerify`(结构、大日志不外泄、真 config 不外泄、行数不变量、3 点抽检、tarball 名单、README 关键词)、`TestRerunIntoExistingPackageIsIdempotent`、`TestOutValidation`、`TestDefaultOutIsVersionStamped`。

准确性评估:4 个测试里 3 个用 `SkipTests=true` → **真实测试执行路径(`writeTestResults` 的 go test/vet/gofmt 与 `-json` 汇总解析器)零覆盖**,而这正是 E-D1/E-D2 所在处。`TestBuildPackageStructureAndSelfVerify` 的计数不变量只在首建成立(E-D3 在重跑时被破坏);`TestRerunIntoExistingPackageIsIdempotent` 只断言 `SumsOK`,抓不到 E-D3。

未覆盖关键路径:工具链缺失/子命令非零退出;写失败;`hub/src`/`integrations` 缺失;重跑 MANIFEST 自指;`verifySums` 畸形行与"清单内文件缺失";`spotCheck` 不匹配导致 Build 失败的路径;`copyAcceptance` 的 ReadDir 失败分支;tar/tar.gz Close 错误;`resolveOut` 符号链接;`--json` 全量编码。

### F. 删除候选(export)

结论:**无可删除函数**(每个非导出 helper 都从 `Build` 可达;`TarballName` 被 README 与测试使用)。可证项:
- `resVersion()`:单调用点、无行为 → 内联(证明:grep 仅 451 行使用)。
- `copyTree` 的 `excludes` 参数:唯一调用点传 nil → 死分支(证明:`export.go:202`)。精简,函数保留。
- `Options.Now`:生产侧仅测试使用,但它是确定性构建的时间锚 → 保留。
- `acceptance-logs/` 节:F5 交付契约(README 与测试均断言)+ 门禁证据 → 保留,非删除候选。
- `Result.Sections`:`--json` 契约 → 保留。

---

## 修复时必须保持不变的约束(两包共同,写进所有建议)

1. **事件格式不变**:JSONL `Event{event_id, harness, machine_id, seq, ts, kind, payload}` 字段名/类型/append-only 语义不动;`event_id` 仍是唯一去重键;不新增必填字段;`kind` 自由字符串。
2. **导入协议不变**:布局 `shared/artifacts/sessions/<harness>/<machine-id>/{open-<mid>.jsonl, NNNN-<mid>.sealed.jsonl, NNNN-<mid>.sealed.jsonl 的 sidecar manifest}`;封存=不可变+0444;本机索引(`session-seen.json`/`session-shards.json`)留在 `hub/var`,永不同步;重复导入必须继续是 no-op;`hub session` 子命令与退出码契约(0/1/2/3/4)不变。
3. **交付包结构不变**:七节(README.md、MANIFEST.md、SHA256SUMS、hub-source.tar.gz、docs/、acceptance-logs/、test-results/)、SHA256SUMS 的 `<sha>  ./path` 格式与 `LC_ALL=C sha256sum -c` 可用性、"永不删除/写入既有目录"边界、硬排除清单(真 `hub/etc`、`hub/var`、`.git`、密钥、`projects/`)全部保持。
4. 修复方向一律是**加校验、加报告、加锁**,不重命名工件、不改目录结构、不删证据文件;所有 D 级修复都可用现有测试 + 追加断言验证。

## 探针证据(可复跑)

`/home/user/.hermes/cache/scratch/hub-audit/probe/src`(hub/src 的完整副本,新增 9 个探针测试):
`go test ./internal/session/ -run TestProbe -v` → S1 manifest 撒谎被接受;S2 不可读目录静默零导入;S3 冲突丢对端事件且标已摄取;S4 并发 8 路索引 1/8 + 4 路 rename 失败;S5 manifest 写失败静默;S6 畸形行静默;S7 封存编号/seq 行为;S8 `.tmp-*` 残留被当分片。
`go test ./internal/export/ -run TestProbe -v` → 1 重跑 MANIFEST 自指旧哈希;2 工具链缺失仍报 tests_ran=true/packages_fail=0;3 写失败被吞且 sums_ok=true;4 无 src 仍出包;5 符号链接 `--out` 越过 shared 守卫。
