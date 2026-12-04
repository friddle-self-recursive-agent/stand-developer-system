---
name: stand-developer-system-goal
docType: Goal
scope: stand-developer-system
ownerRefs: [{kind: ServiceDesc, name: stand-developer-system}]
---
# Goal — stand-developer-system

## intent

开发者流水线执行器：stand 体系内所有「拉代码 / 改代码 / 提交触发 CICD / 看 build 状态 / 仓库↔系统组建对账」的动作收敛到本系统一个入口。向下纳管 OneDev（git 服务 + CI/CD + 项目/issue），凭据一律 `secret:` 引用式取值、零明文入库。

## acceptance

- A1. repo-pull：从 OneDev git 拉取任一 inner_service 仓库到本地工作区，可追溯（一次调用→一次执行记录）。
- A2. code-edit：在编辑规则约束下对拉取的工作区做受控修改（规则见 docs/desc.md 编辑规则）。
- A3. code-commit：提交并 push 触发 OneDev CICD；build-status：监控 build 状态直至终态。
- A4. system-compose：按仓库↔部署匹配台账做仓库→system 组建/对账（台账见 objects/mapping.yaml）。
- A5. 红线：任何 token/密码不进仓（provider 只允许 `secret:` 引用式取值）。
