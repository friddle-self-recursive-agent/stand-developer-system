// opschannel.go —— connectops-onedev 通道决策表（connector.md cli|http 双通道口径）。
// 决策依据：延迟敏感/一次性短调用 → cli binary（cmd/devctl 内嵌 curl argv，按需拉起）；
// 仅「需要服务侧长驻连接才能高效」的流式 op 才考虑 http 服务化。本版全 op cli；
// http 通道 declared-deferred（显式报错，不静默降级）。
package onedev

import "fmt"

// OpChannel 单 op 通道决策。
type OpChannel struct {
	Op      string
	Channel string // cli | http
	Reason  string
}

// DecisionTable 逐 op 通道决策表（2026-12-05 评审口径）。
//
// 结论：全部 cli。唯一候选 http 的是 onedev-build-watch（长轮询），但 OneDev 实测
// 无服务端推送 REST（/~api 只有轮询语义），客户端轮询间隔 5s 与"是否常驻"无关，
// 服务化不减少任何调用次数，反增运维面 → 维持 cli（调用进程内轮询直至终态）。
func DecisionTable() []OpChannel {
	return []OpChannel{
		{"onedev-project-list", ChannelCLI, "一次性短查询；分页循环在调用进程内完成，无常驻价值"},
		{"onedev-project-get", ChannelCLI, "一次性短查询（id 直取 / path 分页+客户端过滤）"},
		{"onedev-build-list", ChannelCLI, "一次性短查询；全局列表客户端过滤，无服务端长连接需求"},
		{"onedev-build-get", ChannelCLI, "一次性短查询 GET /~api/builds/{id}"},
		{"onedev-build-watch", ChannelCLI, "轮询直至终态（OneDev 无推送 REST，http 服务化不减少调用次数）；调用进程内 5s 间隔轮询，内部上限 10m，ctx 可取消"},
		{"onedev-commit", ChannelCLI, "push 后轮询全局 builds 等待 commitHash 命中（验证 CICD 触发）；同上无常驻价值"},
		{"onedev-issue-create", ChannelCLI, "一次性短写 POST /~api/issues"},
	}
}

// ChannelFor 单 op 查询（InvokeConfig 之前可调用，显式暴露决策）。
func ChannelFor(op string) (string, error) {
	for _, d := range DecisionTable() {
		if d.Op == op {
			return d.Channel, nil
		}
	}
	return "", fmt.Errorf("未知 op %q", op)
}
