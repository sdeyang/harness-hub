# NEXT_TASK_PROMPT — 第三阶段完结,遗留排期

**状态(2026-12-18):3A/3B/3C/3D 全部完成。** 3C:69f2f04(doctor 拆分)/5bc91ef(CLI case 提取)/c268e6d(P2 两项);3D:2c14c20(删除候选)。终验:全量 31 包零失败、改动包 -race 干净、真实根 doctor 27PASS+2WARN rc=1、gc gate 形状、rc 基线零移位。

## 剩余排期(需用户授权,按价值排序)

1. ~~**P2 可靠性批**~~ ✅ 3E 已完成(cc5639e,七项 RED→GREEN)。唯一挂起:**P2-9 project Adopt 搬运 .git**(remote URL/hooks 进共享树)——修复改变外部行为(adopt 后 repo 无 .git、doctor 出现 project-repo WARN、TestAdopt 契约更新),等用户拍板。
2. **语义决策(等拍板)**:R-11 MCP 三工具 limit 语义统一(C 类,改 MCP 行为面);R-12 generation.lock 三解析器归 gen(D 类,锁语义);R-13 doctor --fix 与 update 加锁互斥(C 类,新阻塞面)。
3. 判保留 7 项删除候选:维持不动(理由见 PHASE3_DELETION_CANDIDATES.md)。

纪律沿用:RED→GREEN、特征测试先行、rc/doctor/gc/tools 基线零移位、独立提交、发布脚本同轮、完成即停止。

## 收官(2026-12-18,3F)

用户「完成所有阶段,不等我回消息」blanket 授权后,四项挂起全部执行完毕:
P2-9 adopt 排除 .git(a401f05)、R-11 MCP limit 统一(9cf3f0e)、R-12 锁解析器归 gen(0bb90df)、R-13 doctor --fix 锁互斥(bc66c27)。
**Hub 优化项目全部阶段(P1/P2 阶段八批 + 3A/3B/3C/3D/3E/3F)就此收官,零遗留挂起。**
终态:全量 31 包零失败;改动包 -race 干净;真实根 doctor 27 PASS + 2 WARN rc=1;gc gate 形状;rc 基线零移位;MCP 工具名/数量不变(schema 只增不减)。
