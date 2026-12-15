# ADR-0002 — 多设备同步:Git 与 Syncthing 分工

状态:已决策(accepted,2026-12-12,P0)。来源:V6 任务书 + 本机 Syncthing 只读探测(`EV/05-syncthing-readonly.txt`)。

## 背景

本机 Syncthing v2.2.0 运行中【事实】,配置真身 `~/.local/state/syncthing/config.xml`;现有若干 folder 与 peer 设备;尚无 harness-hub folder。Git 2.56.1 可用。

## 决策

1. **模型**:所有机器平等 peer;最终一致、异步合并;不提供跨机器强一致锁;不承诺离线并发修改同一可变文件自动合并。machine-id=UUID 存 `hub/etc/machine.toml`,不入同步数据不入 Git。
2. **Git 管版本化内容**:hub/、shared/ 版本化资产与项目源码经 remote 或不可变 `git bundle`(放 `shared/artifacts/git-bundles/`)交换;bundle 必须校验→导入本机 Git→显式 merge/rebase;bundle 存在≠历史已合并。无 remote 时保留本机历史+生成 bundle,跨机历史状态标 `PENDING`。支持多 remote(peer/LAN bare repo/自有服务)。
3. **Syncthing 只管非 Git 数据**。默认可同步白名单:shared/data CAS Blob(显式启用)、已封存 sessions 分片、已封存 inbox 事件包、git-bundles、`projects/<name>/project.toml`(冲突人工)、用户显式 opt-in 的项目 data。
4. **绝不同步**:所有 `.git/`、`.hub/`、`hub/var/`、`hub/dist/`、`hub/etc/`;SQLite DB/WAL/SHM、索引、cache、tmp、log、pid、socket、lock;Harness 用户配置与任何凭证;项目 Git 工作树整体;项目 data(除非 opt-in)。
5. **Hub 不接管 Syncthing**:只读检查+生成建议模板 `.hub-syncignore`;未经批准不改设备/folder type/`.stignore`/versioning/不重启服务;`.stfolder`/`.stversions` 容忍不删。现有 hermes-webchat folder 的 `.stignore` 含 `.git/`,证明该模式已在用户环境实践【事实,EV/05】。
6. **冲突与恢复**:Git 冲突用 Git 工具,保留原分支与工作区;`*.sync-conflict-*` 只检测/列举/diff/备份,绝不自动删;JSONL 事件用 per-device 封存分片+稳定 event_id,导入去重,禁止多写者读改写同一文件;CAS 按 hash 验证,Blob 未到返回 `SYNC_PENDING`;project.toml 用 base hash 三方比较,不用 last-write-wins;flock 仅本机有效,禁止用 Syncthing 做伪分布式锁;GC 检查全部已知 peer 引用+离线宽限期,无法确认只报告不删除。

## 后果

- 正面:复用用户既有 Syncthing 基础设施;Git 历史不被文件同步破坏;离线可继续工作。
- 代价:真实双机验收依赖用户提供第二设备,否则 P5 标 PARTIAL;多写者场景需应用层分片纪律。
- 待决策:harness-hub folder 是否建立、sendreceive 还是 staged、与哪些 peer 共享——均属用户审批项。
