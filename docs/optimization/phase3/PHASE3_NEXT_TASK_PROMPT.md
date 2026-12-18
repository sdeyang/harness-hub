# NEXT_TASK_PROMPT — 第三阶段完结,遗留排期

**状态(2026-12-18):3A/3B/3C/3D 全部完成。** 3C:69f2f04(doctor 拆分)/5bc91ef(CLI case 提取)/c268e6d(P2 两项);3D:2c14c20(删除候选)。终验:全量 31 包零失败、改动包 -race 干净、真实根 doctor 27PASS+2WARN rc=1、gc gate 形状、rc 基线零移位。

## 剩余排期(需用户授权,按价值排序)

1. **P2 可靠性批**(3E 候选):export 三 exec 零超时零 context(213/410/430,挂起=命令永久挂起);cas Put 固定名 `.tmp-<sha>` O_EXCL 并发失败+崩溃残留永久堵 Put(147-151);cas 尺寸门在读后才查(99-105,实测 1.2 GiB 分配);integration compDir=="" 读进程 CWD(plan.go:148-152);conflict Find 吞 WalkDir 错(294-296);project Archive 全文入内存(451/475);project Adopt 搬运 .git 含 hooks(227-262/344);skillpipe Import/Adopt 孪生块提取(compareSkillTrees/writeSkillFile,403-434 vs 741-761、439-476 vs 798-823)。
2. **语义决策(等拍板)**:R-11 MCP 三工具 limit 语义统一(C 类,改 MCP 行为面);R-12 generation.lock 三解析器归 gen(D 类,锁语义);R-13 doctor --fix 与 update 加锁互斥(C 类,新阻塞面)。
3. 判保留 7 项删除候选:维持不动(理由见 PHASE3_DELETION_CANDIDATES.md)。

纪律沿用:RED→GREEN、特征测试先行、rc/doctor/gc/tools 基线零移位、独立提交、发布脚本同轮、完成即停止。
