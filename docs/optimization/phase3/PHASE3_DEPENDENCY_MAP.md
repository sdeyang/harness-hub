# PHASE3_DEPENDENCY_MAP — 包级依赖图重绘(2026-12-18,PHASE 3A 任务 2)

生成方式:本次从当前源码 `go list -json ./...` 实测重建(HEAD 68bc572),非复制旧版 `audit/00-deps.md`;与旧版差异单列。工具输出:`/home/user/.hermes/cache/scratch/p3a_pkgs.json`、`p3a_api.json`。

## 1. 总判定

- **循环依赖:无**(DFS 实测,34 包)。
- 分层清晰:基础层(pathsec/tomlmini/hashx/gitcmd/version/atomicio/gen/uplock/root)→ 数据层(cas/config/manifest/kbindex/session/…)→ 服务层(update/doctor/gc/export/…)→ 接口层(cli fan-out=25、mcp fan-out=14,均只被 main 或彼此单向引用,api 面极小:cli 仅导出 Run,mcp 仅 13 个符号)。

## 2. 包表(LOC=非测试行,tLOC=测试行;fan-in/out 为 hub 内部包)

| 包 | loc | tLOC | fan-in | fan-out | 导出 API 数 | 职责 | 生产调用者 | 测试专用 importer |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| root | 168 | 99 | 21 | 1 | 8 | 三域根解析/校验/ExistsDir/UTCStamp | 几乎所有包 | (被测试普遍使用) |
| atomicio | 243 | 239 | 12 | 0 | 5 | 原子写/Sweep/白名单原语 | config,project,skillpipe,session,cas,gc,hubinit,mcp,memseal,bundle,doctor,cli | doctor,gc |
| config | 67 | 119 | 9 | 2 | 8 | 配置路径与装载 | bundle,cas,conflict,doctor,hubinit,machine,project,session,skillpipe | doctor,hubinit,machine,session,status |
| version | 13 | 0 | 8 | 0 | 1 | 版本常量 | cli,export,hubinit,kbvec,machine,mcp,project,status | export,mcp |
| gen | 149 | 235 | 6 | 0 | 3 | generation 布局/AtomicSwitch/Activate | cli,doctor,gc,integration,machine,update | integration |
| hashx | 35 | 0 | 6 | 0 | 2 | sha256 Hex/File | bundle,cas,conflict,export,session,skillpipe | —(经调用方测试覆盖) |
| kbindex | 531 | 355 | 6 | 1 | 13 | FTS5 索引/RunSQL | cli,doctor,kbvec,mcp,memseal,status | kbvec,status |
| gitcmd | 41 | 0 | 5 | 0 | 2 | git -C 包装 | bundle,integration,machine,project,upcache | —(经调用方测试覆盖) |
| tomlmini | 188 | 57 | 5 | 0 | 5 | 扁平 TOML 解析/Unquote | config,hubinit,manifest,project,root | config |
| cas | 387 | 268 | 4 | 4 | 12 | CAS blob/refs/verify | cli,doctor,gc,mcp | gc |
| doctor | 737 | 405 | 3 | 10 | 2 | 体检+fix 白名单 | cli,mcp,status | — |
| domain | 198 | 112 | 3 | 2 | 5 | 域路由/SharedContentGuard/路径策略 | cli,mcp,skillpipe | — |
| integration | 417 | 317 | 3 | 5 | 9 | manifest 集成 plan/stage/verify | cli,mcp,update | — |
| machine | 158 | 98 | 3 | 5 | 6 | 机器身份采集 | cli,mcp,status | — |
| manifest | 195 | 118 | 3 | 1 | 8 | manifest.lock.toml 解析 | doctor,integration,update | update |
| pathsec | 93 | 73 | 3 | 0 | 4 | 路径安全原语 | domain,mcp,project | — |
| session | 641 | 481 | 3 | 4 | 13 | 会话 seal/import/索引+flock | cli,doctor,mcp | doctor |
| synclayer | 172 | 93 | 3 | 1 | 8 | Syncthing 层描述/校验 | cli,doctor,hubinit | — |
| conflict | 350 | 253 | 2 | 4 | 10 | 三方冲突记录/扫描 | cli,mcp | — |
| gc | 556 | 362 | 2 | 4 | 12 | 收集报告/SweepTmp 单一删除边界 | cli,doctor | doctor |
| project | 503 | 272 | 2 | 7 | 7 | 项目生命周期/archive | cli,mcp | — |
| upcache | 176 | 156 | 2 | 1 | 5 | 上游缓存 clone/verify(白名单 transport) | integration,update | integration |
| update | 1876 | 1537 | 2 | 6 | 43 | 15 步激活事务/rollback/self | cli,mcp | — |
| uplock | 191 | 175 | 2 | 0 | 9 | 更新锁 flock/RemoveStale | doctor,update | — |
| bundle | 307 | 280 | 1 | 5 | 9 | bundle 导出/导入 | cli | — |
| canary | 289 | 94 | 1 | 0 | 14 | 金丝雀断言评估 | cli | — |
| export | 743 | 295 | 1 | 3 | 5 | 导出工件构建 | cli | — |
| hubinit | 380 | 134 | 1 | 6 | 1 | 根初始化 | cli | **14 个包的测试 fixture**(bundle,cas,cli,conflict,doctor,export,gc,kbindex,kbvec,machine,mcp,project,session,status) |
| kbvec | 609 | 502 | 1 | 3 | 13 | 向量索引/embed 门 | cli | — |
| mcp | 1463 | 1932 | 1 | 14 | 13 | MCP stdio 服务器 | cli | — |
| memseal | 137 | 117 | 1 | 3 | 5 | 记忆封存 | cli | — |
| skillpipe | 948 | 1067 | 1 | 5 | 16 | 技能 import/adopt/provenance | cli | — |
| status | 156 | 136 | 1 | 5 | 5 | 状态汇总报告 | cli | — |
| cli | 2745 | 189 | 0 | 25 | 1 | CLI 分发/解析/渲染 | main | — |

## 3. 与旧版 audit/00-deps.md 的差异(= 第二阶段新增边)

- 新增基础包:`hashx`(被 bundle/cas/conflict/export/session/skillpipe)、`gitcmd`(被 bundle/integration/machine/project/upcache)。
- 新增边:doctor→**gc**(批 5,--fix 复用 gc.SweepTmp 单一删除边界,**设计内,勿拆**);cas/conflict/session/bundle/export→atomicio/hashx(批 3/8 收编);skillpipe→domain(批 3 SharedContentGuard 迁移);manifest→tomlmini(批 8 unquote 去重);update→gen(批 7 AtomicSwitch 单实现委托)。
- doctor 不再直接依赖 atomicio(旧版有):fix 路径收口到 gc 后该边消失,与报告一致。
- 其余边与旧版逐条一致;无新增循环、无新增跨层违规。

## 4. 跨层/依赖质量判定(逐条给依据)

1. **cli fan-out=25 不是问题**:cli 仅导出 `Run`,分发器形态;rc 基线测试(39 入口)锁死其外部面。
2. **mcp fan-out=14 与 cli 平行**:两传输面共享同一服务层,无相互依赖(mcp 不 import cli),重复面仅限参数解析薄层,phase2 已判定保留(两协议参数形态不同)。
3. **doctor fan-out=10**:doctor 的定义就是跨模块体检聚合器,依赖方向全部指向下层,无回边。
4. **hubinit 被 14 个包的测试 import 作 fixture**:生产调用者仅 cli。职责=根初始化,测试复用其布局函数是合理 fixture 模式;若未来要动 hubinit,爆炸半径是 14 个测试包——记录为维护成本,不建议拆(拆分=14 处 fixture 迁移,收益为负)。
5. **status→doctor、doctor→gc**:均为服务层→服务层单向边,聚合器形态,无环。
6. **无包依赖 cli/mcp**(接口层纯净)。
7. **不必要依赖**:未发现(逐边核对均服务于调用方功能;`hashx`/`gitcmd` 微包 fan-out=0,零依赖泄漏)。

## 5. 重复职责初筛(详判见 PHASE3_DUPLICATION_REVIEW.md)

- doctor 与 status:doctor=检查器,status=汇总渲染器,status 调 doctor,职责不重复(实测 status.Collect 内调用 doctor 检查函数,非复制)。
- cli 与 mcp 的参数/渲染双实现:协议形态不同,phase2 已收编可共享部分(encodeJSON 等),残余差异属协议固有。
- session 与 skillpipe 的 provenance/append 模式:结构相似但数据格式不同(JSONL 事件 vs JSON 记录),强并=不同语义合并,判不合并(子代理复核中)。
