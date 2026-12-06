---
name: stand-developer-system-desc
docType: Desc
scope: stand-developer-system
ownerRefs: [{kind: ServiceDesc, name: stand-developer-system}]
---
# Desc — stand-developer-system

## overview

开发者流水线执行器。向下纳管 OneDev（git 服务 + CI/CD + issue），向上提供 developer-pipeline 契约五 op：repo-pull（onedev git pull）、code-edit（编辑规则受控修改）、code-commit（提交触发 onedev CICD）、build-status（build 状态监控）、system-compose（仓库→system 组建/对账）。

## boundaries

**是**：代码修改与提交触发 CICD 的统一入口 + OneDev 接入台账 + 仓库↔部署匹配台账。
**不是**：不做部署执行（归 stand-deploy-system）、不做镜像构建/存储、不做业务编排。

## OneDev 接入（真实实测 2026-12-05）

| 项 | 值 |
|---|---|
| server | `http://<onedev-host>:6610` |
| REST 前缀 | `/~api` |
| 鉴权 | HTTP basic，任意用户名 + access_token 作密码 |
| 列表类接口 | 必须带 `offset`&`count` 参数，否则报错 |
| git clone | `http://oauth2:<token>@<onedev-host>:6610/<path>` |
| token | 引用式 `secret:developer/onedev-token`（真实值只在部署侧 secret 库，不进仓） |

实测接口行为：

- `GET /~api/projects?offset=0&count=N` → 项目列表，`path` 字段即 git clone 路径（如 `inner_service/codie-bug-management`）。
- `GET /~api/builds?offset=0&count=N` → 全局 build 列表，**不支持按项目过滤**（`project`/`projectId` 等参数均报 Unexpected query params）；项目级过滤客户端侧按 commitHash/jobName 做。
- `GET /~api/issues?offset=0&count=N` → issue 列表（编辑规则/优化建议走 issue 建单）。
- commit 触发 CICD：push 到受监视分支即触发（OneDev branch update trigger）。

## 编辑规则（code-edit 受控约束）

标准修改流水线：`repo-pull → code-edit → code-commit → onedev CICD → 镜像更新 → deploy-system 发布`。

- edit 只在 repo-pull 拉取的工作区内进行；不直接改远端。
- 一次 edit 对应一个可独立回滚的变更单元；commit message 引用变更单元。
- 禁改文件：凭据/secret 文件、`.git/`、其他系统台账（objects/mapping.yaml 修改需走 system-compose 对账后进行）。
- 凭据零明文红线：任何 token/密码不进仓，一律 `secret:` 引用式取值。

## 仓库↔部署一一匹配台账（2026-12-05 实测）

OneDev `inner_service` 组 ↔ kube-inner namespace `service` deployment。机器可读台账：`objects/mapping.yaml`。

规则：默认一个项目（仓库）= 一个系统；部署名 = 仓库名下划线 → 连字符。

| OneDev 项目 | kube-inner deployment |
|---|---|
| inner_service/codie-bug-management | codie-bug-management |
| inner_service/sybran_kol_contract | sybran-kol-contract |
| inner_service/codie-erp-system | codie-erp-system |
| inner_service/codie-feedback-system | codie-feedback-system |
| inner_service/codie-financial-system | codie-financial-system |
| inner_service/sybran-employee-system | sybran-employee-system |
| inner_service/codie-version-manager | codie-version-manager |
| inner_service/annimation_manage | annimation-manage |
| inner_service/inner-service-chrome-driverless | chrome-driverless |

仅仓库无部署：

- `inner_service/codie-bi-system`、`inner_service/codiehub-bi-system`（+子仓 `-show`）
- `inner_service/secret-and-api-proxy`（svc 在、deployment 暂缺）

仅部署无仓库：homeassistant、private-contract-view、trivy-server（third-party / 非 inner_service 组）。

## constraints

- 凭据零明文：地址可写明，token/密码一律 `secret:<path>` 引用（provider.md：明文永不入库）。
- 列表类 OneDev 接口必须带 offset&count。
- `serviceGroup` 为管理分组纯展示属性，实现面禁止读其做路由/调度决策（servicedesc.md §3.1）。
- push 到 GitHub 需走代理 `http://203.0.113.14:7890`（本机 ~/.gitconfig 旧 proxy 已失效）。
