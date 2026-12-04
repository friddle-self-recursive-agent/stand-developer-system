// Package onedev —— connectops-onedev：OneDev 工具调用域 OpsConnector 骨架。
// 定义与代码同仓（connector.md 规则 12）；本版 cli 通道=curl argv，
// http 通道 declared-deferred：显式报错，不静默降级。
// token 一律 Provider secret 引用式取值（环境变量注入 ONEDRV_TOKEN），实现侧零明文。
// 实测台账（2026-12-05）：server http://203.0.113.12:6610，REST 前缀 /~api，
// 鉴权=HTTP basic 任意用户名 + access_token 作密码；列表类接口必须带 offset&count；
// /~api/builds 为全局列表，不支持按项目过滤；git clone=http://oauth2:<token>@203.0.113.12:6610/<path>。
package onedev

import (
	"context"
	"errors"
	"fmt"
)

// TypeName 注册名。
const TypeName = "connectops-onedev"

// Version 实现版本。
const Version = "0.1.0"

// ChannelCLI / ChannelHTTP 双通道标识（http 本版 declared-deferred）。
const (
	ChannelCLI  = "cli"
	ChannelHTTP = "http"
)

// ErrHTTPDeferred http 通道声明未落地（显式报错）。
var ErrHTTPDeferred = errors.New("connectops-onedev: http 通道 declared-deferred（本版仅 cli=curl argv）")

// Params op 入参（schema 见 objects/connector-ops/connectops-onedev.yaml tools.params）。
type Params struct {
	Path        string `json:"path,omitempty"`        // 项目 path，如 inner_service/codie-bug-management
	Offset      int    `json:"offset,omitempty"`      // 列表分页 offset（列表类必填，可为 0）
	Count       int    `json:"count,omitempty"`       // 列表分页 count（列表类必填）
	BuildNumber int    `json:"buildNumber,omitempty"` // build 编号
	Repo        string `json:"repo,omitempty"`        // 仓库名（commit/issue 用）
	CommitHash  string `json:"commitHash,omitempty"`  // 提交 hash（commit 触发后回读关联）
	Title       string `json:"title,omitempty"`       // issue 标题
	Body        string `json:"body,omitempty"`        // issue 正文
}

// Validate 参数校验（骨架：具体判据随协议实现落地）。
func (p Params) Validate(op string) error {
	switch op {
	case "onedev-project-list", "onedev-build-list":
		if p.Count <= 0 {
			return fmt.Errorf("%s 需要 count（列表类接口必须带 offset&count，实测必填）", op)
		}
	case "onedev-project-get":
		if p.Path == "" {
			return fmt.Errorf("onedev-project-get 需要 path")
		}
	case "onedev-build-get", "onedev-build-watch":
		if p.BuildNumber <= 0 {
			return fmt.Errorf("%s 需要 buildNumber", op)
		}
	case "onedev-commit":
		if p.Repo == "" || p.CommitHash == "" {
			return fmt.Errorf("onedev-commit 需要 repo 与 commitHash")
		}
	case "onedev-issue-create":
		if p.Repo == "" || p.Title == "" {
			return fmt.Errorf("onedev-issue-create 需要 repo 与 title")
		}
	}
	return nil
}

// Ops op 集（⊆ WorkService onedev.tools 声明）。
func Ops() []string {
	return []string{
		"onedev-project-list", "onedev-project-get",
		"onedev-build-list", "onedev-build-get", "onedev-build-watch",
		"onedev-commit", "onedev-issue-create",
	}
}

func hasOp(op string) bool {
	for _, o := range Ops() {
		if o == op {
			return true
		}
	}
	return false
}

// Invoke 执行一次 op（配置经环境变量注入；ONEDRV_CHANNEL 决定通道，默认 cli）。
func Invoke(op string, p Params) ([]byte, error) {
	return InvokeConfig(context.Background(), ChannelFromEnv(), op, p)
}

// ChannelFromEnv 通道选择（骨架：ONEDRV_CHANNEL，默认 cli）。
func ChannelFromEnv() string { return ChannelCLI }

// InvokeConfig 显式配置执行（骨架：协议实现待落地轮，cli 通道走 curl argv）。
func InvokeConfig(ctx context.Context, channel, op string, p Params) ([]byte, error) {
	if !hasOp(op) {
		return nil, fmt.Errorf("op %s 不在 %s 声明集 %v", op, TypeName, Ops())
	}
	if err := p.Validate(op); err != nil {
		return nil, err
	}
	switch channel {
	case ChannelCLI:
		// TODO(落地轮): curl -u "<user>:<$ONEDRV_TOKEN 引用注入>" argv 执行；
		// token 只经环境变量注入，argv 组装时零明文。
		return nil, fmt.Errorf("connectops-onedev %s(cli): curl argv 实现待落地轮", op)
	case ChannelHTTP:
		return nil, ErrHTTPDeferred
	default:
		return nil, fmt.Errorf("未知通道 %q（仅支持 cli|http）", channel)
	}
}
