# stand-developer-system

[独立开发工作台与跨 Pod 调用](docs/stand.md) · `go run github.com/friddle-self-recursive-agent/stand-developer-system/cmd/stand@master` · 默认端口 `7811`

开发者流水线执行器：stand 体系内所有「拉代码 / 改代码 / 提交触发 CICD / 看 build 状态 / 仓库↔系统组建对账」动作收敛到一个入口；
纳管 OneDev（git 服务 + CI/CD + issue），凭据一律 `secret:` 引用式取值——**零明文红线：任何 token/密码不进仓**。

标准修改流水线：`repo-pull → code-edit → code-commit → onedev CICD → 镜像更新 → deploy-system 发布`。

## 结构

```
system.yaml                 # ServiceDesc（serviceGroup: inner-services，纯展示分组）
docs/{goal,desc}.md         # 目标 + 描述（含 OneDev 接入实测与仓库↔部署台账）
objects/mapping.yaml        # 仓库↔部署一一匹配台账（机器可读）
objects/providers/          # onedev / inner-git Provider（引用式取值）
objects/connector-ops/      # ConnectorOps + WorkService（onedev 六面体）
connectors/onedev/          # Go OpsConnector 骨架（cli 通道 curl argv；HTTP 可选）
interfaces/README.md        # developer-pipeline 契约说明
```

## OneDev 接入（真实实测 2026-12-05）

| 项 | 值 |
|---|---|
| server | `http://<onedev-host>:6610` |
| REST 前缀 | `/~api`，鉴权=HTTP basic 任意用户名 + access_token 作密码 |
| 列表类接口 | 必须带 `offset`&`count` |
| git clone | `http://oauth2:<token>@<onedev-host>:6610/<path>` |
| token | `secret:developer/onedev-token`（真实值只在部署侧 secret 库，不进仓） |

## 仓库↔部署台账

见 docs/desc.md 与 objects/mapping.yaml（2026-12-05 实测，9 对一一匹配 + repo-only / deploy-only 清单）。

## 已知限制

- `/~api/builds` 为全局列表，不支持按项目过滤（实测 Unexpected query params），项目级过滤客户端侧做。
- connector 已落地真实实现 v0.3.0：七 op 全 cli 通道（curl argv / cmd/devctl binary），HTTP 通过 Stand Service 调用；逐 op 通道决策表见 connectors/onedev/opschannel.go（唯一 http 候选 build-watch 经评审维持 cli：OneDev 无推送 REST，服务化不减少调用次数）。
- 实测（2026-12-05，真实 OneDev）：project-list 200 条、build-list+客户端过滤、build-get/watch 终态、issue-create 均通过（测试 issue #1/#2 留于 inner_service/codie-bi-system，可关闭）。
- push 到 GitHub 需走代理 `<proxy-url>`（本机 ~/.gitconfig 旧 proxy 已失效）：
  `git -c http.https://github.com/.proxy=<proxy-url> push`
