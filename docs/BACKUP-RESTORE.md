# BACKUP & RESTORE — 备份恢复指南(P7 演练依据)

备份根:`hub/var/backup/`(gitignored、可重建、**永不入 Git**)。doctor 检查 `backup-availability`(目录存在且可写)。

## 1. 自动备份(hub write)

每次 `hub write` 在原子替换目标前,先把**旧内容**备份到 `hub/var/backup/<UTC 时间戳>/<原相对路径>/`。新文件(此前不存在)无旧内容可备,故不产生备份条目。

- 备份目录布局:`hub/var/backup/20261213T022200.123456789Z/shared/knowledge/notes.md`(时间戳 + 原始相对路径,保留域前缀)。
- 列出:`hub backup list`(逐行打印备份内文件的绝对路径)。
- 恢复:`hub backup restore --from <备份目录> --to <KIND:PATH>`;恢复同样经 `path check` 策略校验(跨域/越界拒绝),再原子写回。

## 2. 更新回滚保用户数据(P6 事务,P7 复验)

`hub update rollback [--to GEN]` 恢复上一 generation 时,**绝不删除**用户数据:

- 受保护用户数据:`shared/` 内的 Skills / Knowledge / Memory / Session / Data,以及 `projects/<n>/data`。
- 机制:回滚前 `snapshotUserData` 计算用户数据清单 sha256;回滚后重算;`user_data_preserved = (before == after)`。P7 gate 实测 `user_data_preserved=True`、用户数据 diff=0。
- 回滚后重做 bootstrap smoke(`smoke_test_passed`);不可回滚的迁移**不自动执行**(只标记)。
- 回滚同样持更新锁(flock 互斥),与 stage/apply 串行。

## 3. 冲突备份(绝不删除)

`hub conflict backup` 把 `*.sync-conflict-*` 工件**拷贝**到 `hub/var/backup/`;**原件保留在原位**(检测+备份,从不删除)。`hub conflict find` 仅列出(存在时 `rc=1`),`hub conflict scan` 三方比对报告 CONFLICT(`rc=1`),绝不 last-write-wins——两个版本都保留,待人工解决。

## 4. P7 备份恢复演练结论

| 演练项 | 命令/机制 | 结果 |
|---|---|---|
| 写入自动备份 | `hub write`(旧内容入 backup/) | 备份目录存在且可写(doctor `backup-availability` pass) |
| 备份列举 | `hub backup list` | rc=0,逐条列出 |
| 备份恢复 | `hub backup restore --from --to KIND:PATH` | 经策略校验后原子写回;缺参 ⇒ usage error |
| 回滚保用户数据 | `hub update rollback` | `user_data_preserved=True`,用户数据 diff=0(P7 gate 实测) |
| 回滚后 smoke | rollback 内置 bootstrap smoke | `smoke_test_passed=True`(fixture 实测) |
| 冲突备份 | `hub conflict backup` | 拷贝到 backup/,原件保留(P5 gate 实测 copied=1,原件仍在) |
| staging 失败隔离 | `hub update stage`(坏 commit) | `rc=1` 拒绝,`releases/` 仍 0(P7 gate 实测) |

## 5. 不可恢复 / 需审批项(只标记不执行)

- **真实激活**(`update apply` 完整 15 步执行 + 原子切换 current):需用户放置审批标记 `hub/var/integrations/approvals/<id>.json`(A12)。本交付结束态 `current` = ABSENT,无审批标记。
- **systemd timer 安装**(`self update` 只生成方案):A13,未启用。
- 备份目录本身在 gitignored 的 `hub/var/` 下 ⇒ 跨设备同步**不**携带备份(属本机运行态);用户数据的跨设备保护由 shared/ 的 Git + Syncthing 边界负责(见 `hub sync boundaries`)。
