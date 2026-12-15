# LICENSE REPORT — 组件许可报告(P7 最终交付)

核验日期:2026-12-13。数据源:`hub/integrations/manifest.lock.toml`(license 字段)+ 上游 LICENSE 文件实测(P0 评估 INTEGRATIONS.md)。

## 1. hub 本体

- **LICENSE 文件**:hub 以 **PolyForm Noncommercial License 1.0.0** 发布(源码可见,全文见 `hub/LICENSE`,sha256 `c0ea4a89…`)。许可仅授予非商业目的;商用须由版权人(项目作者)另行授权;衍生/被引用同样仅限非商业(Changes and New Works 仅限 permitted=非商业目的)。注意:这是 source-available,**不是 OSI 开源**。组件各自独立许可(见 §2),进程隔离,互不传染。

## 2. 受管集成组件(六)

| 组件 | version | license | SPDX | 许可影响 |
|---|---|---|---|---|
| superpowers | v7.1.0 | MIT | `MIT` | 宽松;可自由集成。静态审查+哈希登记,Hub 默认不执行其脚本。 |
| skills-cli | 1.10.1 | MIT | `MIT` | 宽松;隔离组件目录安装(`npm --ignore-scripts`),不装全局 npm。 |
| basic-memory | v1.1.0 | **AGPL-3.0-or-later** | `AGPL-3.0-or-later` | **copyleft**:作为独立进程/MCP server 使用,**绝不链接进 Go 二进制**(进程隔离强制);`update plan` 自动标 `requires_user_approval=True`。 |
| skills-manager | v1.44.0 | MIT | `MIT` | 宽松;deferred(暂缓,未装)。 |
| agent-orchestrator | v0.16.0 | Apache-2.0 | `Apache-2.0` | 宽松+专利授权;deferred(未装)。 |
| cognee | v1.6.12 | Apache-2.0 | `Apache-2.0` | 宽松+专利授权;experimental(默认不装,不触碰生产数据)。 |

## 3. 系统组件(用本机既有服务,Hub 不接管)

| 组件 | 版本 | license | 说明 |
|---|---|---|---|
| syncthing | v2.2.0 | MPL-2.0 | 文件同步;Hub 不接管其配置/升级,拒绝写 `.stignore`。 |
| git | 2.56.1 | GPL-2.0 | 版本控制;hub 经 `os/exec` 调用 git CLI,不链接 git 库。 |
| Go 工具链 | go1.27.5 | BSD-3-Clause | 构建 hub 二进制;hub 零外部 Go 依赖(纯标准库)。 |

## 4. 许可合规要点

1. **AGPL 隔离(basic-memory)**:AGPL-3.0-or-later 具有强 copyleft/网络传染条款。hub 的处置:basic-memory 只作为**独立 MCP STDIO 进程**运行(uv 隔离环境),**绝不**以静态/动态链接方式进入 hub Go 二进制,从而避免 AGPL 传染到 hub 本体。此隔离在 P3 实测、P6 `update plan`(AGPL ⇒ 审批标记)与 doctor 中均有断言。
2. **copyleft 触发审批**:`update plan` 对 AGPL/GPL 组件自动标 `REQUIRES_USER_APPROVAL`,真实激活需用户审批(A12)。
3. **脚本不执行**:上游含脚本(superpowers hooks、skills-cli postinstall)的组件,Hub 默认**不执行**任何脚本(`npm --ignore-scripts`、静态审查+哈希登记)。
4. **第三方源码不入库**:上游组件源码不提交进 Hub Git;只 pin commit/tag + checksum。
5. **许可漂移监控**:`verified_at`=2026-12-13;任何 pin 变更或重新激活前必须重新核验上游 LICENSE(许可可能随版本变化)。

## 5. 未决许可项(只标记)

- hub 本体许可已定:**PolyForm Noncommercial 1.0.0**(见 §1)——用户 2026-12-13 拍板(源码可见、仅授权商用、衍生/被引用亦非商用)。
- basic-memory 的 AGPL 网络传染条款在「MCP 进程隔离」下的最终法律解释未经法律审查;工程处置(进程隔离)已实施,法律确认属用户决策。
