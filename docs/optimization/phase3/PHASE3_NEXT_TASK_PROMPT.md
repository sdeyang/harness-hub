# NEXT_TASK_PROMPT — PHASE 3B:低风险重复实现精简(A 类提案执行)

前置状态(2026-12-18,3A 完成):
- HEAD 见 git log(3A 交付文档已由同步机制推送);工作树含未提交的 3A 汇编文档(交付时一并处理)。
- 基线实测:go build/vet/test -count=1 ./... 全绿(31 包 ok);真实根 doctor 27 PASS+2 WARN;39 入口 rc 基线由 TestRcBaseline 钉死。
- 3A 全部发现与证明:docs/optimization/phase3/(AUDIT_SUMMARY/BASELINE/DEPENDENCY_MAP/PACKAGE_REVIEW/DUPLICATION_REVIEW/COMPLEXITY_HOTSPOTS/DELETION_CANDIDATES/REFACTOR_PROPOSALS/REMAINING_ISSUES)。
- 4 项新 P1 已探针复现并分级,**未授权修复,3B 禁碰**(session Seal 编号/锁、cas BlobPath 输入门、conflict 删除可见性、Append×Seal 竞态)。

## 3B 唯一目标

按 PHASE3_REFACTOR_PROPOSALS.md 执行 A 类提案,顺序:
1. R-01 hashx.Hex 收口(9 站点,逐字同体;export.hexSHA 壳并入删除)
2. R-04 OverlayDir 单一实现(transaction.go:601 → integration.OverlayDir)
3. R-07 壳层清理(root.SysRoot/SharedRoot/ProjectsRoot、mcp.okText、p5.short、integration.dirExists;逐文件独立提交,提交信息附零引用证明命令)
4. R-09 注释修正(cli.go:148)
5. R-02 gitcmd 漏网收编(9 处;错误文案逐字比对,文案不一致的站点保留并在报告记录)
6. R-03 update 两处 tmp+rename 入 atomicio(事务链上,按 D 级流程:先特征测试锁 generation.lock/history 文件字节序与并发行为,RED 实证固定 temp 名相撞,再改)
7. R-23 sqlQuote/sqlStr 统一(导出 kbindex.SQLQuote,kbvec 委托;先写注入特征测试)

R-05(doctor.Run 分文件)、R-08(CLI case 提取)属 3C;R-06/R-10 属 B 类须先出评审;R-11/R-12/R-13/R-20..R-22 属 C/D 类**禁碰**。

## 纪律(逐条)

- 每项先特征测试(锁定现有行为)→ 改动 → 全量回归;纯重构项以「前后行为特征测试全绿」为完成标准,不写新断言语义。
- 不改:CLI 命令/参数/rc/输出格式、MCP 工具名/schema/顺序/数量、数据文件格式、目录布局、安全策略、权限约定。
- 特别保护:internal 六钩子、rc 基线 39 入口、tools/list 字节序、27 PASS+2 WARN doctor 基线、gc --json 形状、6 项遗留决策、phase2 全部安全机制(只加不减)。
- 不新增依赖、不新建包、不 mock 真边界、不删测试、不降断言。
- 每提案独立提交(git diff --check 先行);提交信息描述真实改动;推送遵循 AGENTS.md 同步铁律(hub 源码=GitHub origin)。
- 源码变更同轮跑 integrations/hub-publish-public.sh。
- 批末:`go build/vet/test -count=1 ./...` + 改动包 `-race` + 真实根 `hub doctor`(基线比对)+ `hub gc --json` 形状 + NOT_IMPLEMENTED 文案探针。

## 验收标准

- 31 包全绿 + race 干净;doctor/gc/rc 三基线零移位;每提案一节 FIX_REPORT(RED/GREEN 证据)+ TEST_REPORT 记录。
- 剩余重复计数相对 3A 基线(DUPLICATION_REVIEW 24 项)单调下降,且无新增抽象层。

## 停止条件

7 项执行完毕(或某项被现场证据阻塞并记录)即停止,生成四件套(FIX/TEST/REMAINING/NEXT),等待用户验收。禁止进入 3C。

## 已知风险与禁忌

- 4 项 P1 未修:3B 期间禁止顺带修(范围蔓延=违规);若 3B 改动恰好触碰其代码路径,记录并停止该项,报告用户。
- 双机同步:3B 提交会经 hook 推 origin;主机侧若有并发改动,先 fetch 对齐再动手,禁 reset --hard/force push。
- hub-sync-audit cron 会自动补提交工作树变更:3B 期间保持工作树每项改动即时提交,不留半成品过夜。
