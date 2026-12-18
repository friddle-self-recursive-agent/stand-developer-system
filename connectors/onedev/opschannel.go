// opschannel.go 记录 OneDev 的默认执行方式。调用方可通过 ONEDEV_CHANNEL=http
// 使用 Stand Service。服务端仍使用本地工具，远程失败不会降级到本机。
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
// 默认执行方式为 CLI。OneDev 的构建观察每 5 秒轮询一次。
// 通过 Stand Service 调用时，轮询在该服务内完成。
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
