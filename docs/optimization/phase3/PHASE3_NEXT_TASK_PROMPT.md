# NEXT_TASK_PROMPT — PHASE 3C:复杂度治理(doctor.Run 拆分 + CLI case 提取)

前置状态(2026-12-18,3B 完成):
- HEAD 见 git log;P1 四项已修(8a54c91),3B 七项已修(b3de95f);全量 31 包绿、17 包 race 干净、doctor 27PASS+2WARN、gc gate 16 断言、rc 基线零移位。
- 3A 全部证据在 docs/optimization/phase3/;PHASE3_FIX_REPORT.md / PHASE3_TEST_REPORT.md 已闭环。

## 3C 唯一目标(需用户授权后执行)

1. **R-05 doctor.Run 按检查域分文件**(320 行/77 分支/29 检查):
   - 先写「检查名+级别+顺序」快照特征测试(27 PASS+2 WARN 基线逐条钉死,含文案);RED 即基线移位,停止并报告。
   - 检查项按域拆到 doctor_p*.go 注册表(每项 5-15 行),Run 仅顺序调度;检查名、顺序、文案、rc 语义逐字不变。
   - 拆 3-4 个提交,每段全量回归。
2. **R-08 CLI 平铺 switch 按 case 提取** run<Sub>(r, fs):cmdCAS/cmdSession/cmdBundle/cmdSkills;分发器只留路由;flagscan 解析层不动;rc 基线 39 入口 TestRcBaseline 全程钉死。
3. **顺带 P2**(仅此两项,不扩面):doctor.go:118 死代码守卫修正(杂散目录 WARN 语义,先写 RED);session Import 正常路径 manifest `_ =` 显式化(session.go:545)。

## 禁碰

- C 类语义决策:R-11(MCP limit 三样)、R-13(doctor --fix 加锁)——等用户单独拍板。
- D 类:R-12(generation.lock 三解析器归 gen)。
- 3D 删除候选(7 项,证明链已备好)属下一阶段。
- P2 组其余(export 超时、cas Put 并发/尺寸门、integration CWD、project 内存/.git、skillpipe 孪生块)属 3D+ 排期,3C 不扩面。

## 纪律(与 3B 相同)

特征测试先行;不改 CLI/MCP/rc/输出格式/数据格式/安全策略;不新增依赖/包;每提案独立提交;批末全量+race+真实根 doctor/gc/rc 三探针;源码变更同轮 hub-publish-public.sh;完成即停止等待验收,禁自行进入 3D。

## 已知风险与禁忌

- doctor 检查序快照测试必须先于任何拆分提交;若真实根基线与快照不一致(主机侧漂移),停止报告,不在 3C 内调和。
- 双机同步:提交经 hook 推 origin;主机侧并发改动先 fetch 对齐,禁 reset --hard/force push。
- hub-sync-audit cron 自动补提交:改动即时提交,不留半成品过夜。
