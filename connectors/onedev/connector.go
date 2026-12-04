// Package onedev —— connectops-onedev：OneDev 工具调用域 OpsConnector。
// cli 通道=curl argv（exec.Command 直调，不经 shell）；http 通道 declared-deferred：
// 显式报错，不静默降级。
// token/地址一律环境变量注入（ONEDEV_URL / ONEDEV_TOKEN），实现侧零明文。
// 实测口径（2026-12-05）：server http://203.0.113.12:6610，REST 前缀 /~api，
// 鉴权=HTTP basic 任意用户名 + access_token 作密码；列表类接口必须带 offset&count；
// /~api/builds 为全局列表，不支持按项目过滤（projectId 由客户端按返回 project 字段过滤）；
// git clone=http://oauth2:<token>@203.0.113.12:6610/<path>。
package onedev

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// TypeName 注册名。
const TypeName = "connectops-onedev"

// Version 实现版本。
const Version = "0.2.0"

// ChannelCLI / ChannelHTTP 双通道标识（http 本版 declared-deferred）。
const (
	ChannelCLI  = "cli"
	ChannelHTTP = "http"
)

// 环境变量名（token/url 只经 env 注入，零明文入库）。
const (
	EnvURL   = "ONEDEV_URL"
	EnvToken = "ONEDEV_TOKEN"
)

// 列表分页上限（project-list 多页循环总条数上限）。
const maxListTotal = 500

// ErrHTTPDeferred http 通道声明未落地（显式报错）。
var ErrHTTPDeferred = errors.New("connectops-onedev: http 通道 declared-deferred（本版仅 cli=curl argv）")

// Params op 入参（schema 见 objects/connector-ops/connectops-onedev.yaml tools.params）。
type Params struct {
	Path        string `json:"path,omitempty"`        // 项目 path，如 inner_service/codie-bug-management
	ID          int    `json:"id,omitempty"`          // 项目 id（project-get 二选一：id 或 path）
	ProjectID   int    `json:"projectId,omitempty"`   // 项目 id（build-list 客户端过滤）
	Offset      int    `json:"offset,omitempty"`      // 列表分页 offset（列表类必填，可为 0）
	Count       int    `json:"count,omitempty"`       // 列表分页 count（列表类必填）
	BuildNumber int    `json:"buildNumber,omitempty"` // build 编号
	Repo        string `json:"repo,omitempty"`        // 仓库名（commit/issue 用）
	CommitHash  string `json:"commitHash,omitempty"`  // 提交 hash（commit 触发后回读关联）
	Title       string `json:"title,omitempty"`       // issue 标题
	Body        string `json:"body,omitempty"`        // issue 正文
}

// Validate 参数校验（具体判据随协议实现落地）。
func (p Params) Validate(op string) error {
	switch op {
	case "onedev-project-list", "onedev-build-list":
		if p.Count <= 0 {
			return fmt.Errorf("%s 需要 count（列表类接口必须带 offset&count，实测必填）", op)
		}
	case "onedev-project-get":
		if p.Path == "" && p.ID <= 0 {
			return fmt.Errorf("onedev-project-get 需要 path 或 id")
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

// Invoke 执行一次 op（配置经环境变量注入；通道默认 cli）。
func Invoke(op string, p Params) ([]byte, error) {
	return InvokeConfig(context.Background(), ChannelFromEnv(), op, p)
}

// ChannelFromEnv 通道选择（本版固定 cli；http declared-deferred）。
func ChannelFromEnv() string { return ChannelCLI }

// InvokeConfig 显式配置执行。cli 通道走 curl argv（exec.Command，不经 shell，
// token 只以 argv 元素形态出现且取自环境变量，零明文入库）。
func InvokeConfig(ctx context.Context, channel, op string, p Params) ([]byte, error) {
	if !hasOp(op) {
		return nil, fmt.Errorf("op %s 不在 %s 声明集 %v", op, TypeName, Ops())
	}
	if err := p.Validate(op); err != nil {
		return nil, err
	}
	switch channel {
	case ChannelCLI:
		return invokeCLI(ctx, op, p)
	case ChannelHTTP:
		return nil, ErrHTTPDeferred
	default:
		return nil, fmt.Errorf("未知通道 %q（仅支持 cli|http）", channel)
	}
}

// invokeCLI cli 通道实现：curl argv 直调 OneDev REST。
func invokeCLI(ctx context.Context, op string, p Params) ([]byte, error) {
	base := strings.TrimRight(os.Getenv(EnvURL), "/")
	token := os.Getenv(EnvToken)
	if base == "" || token == "" {
		return nil, fmt.Errorf("缺少环境变量 %s / %s（token 只经环境变量注入）", EnvURL, EnvToken)
	}

	var (
		path string
		q    url.Values
	)
	if p.Count <= 0 {
		p.Count = 100 // project-get(path) 复用分页时的默认页大小
	}
	switch op {
	case "onedev-project-list":
		path = "/~api/projects"
		q = url.Values{"offset": {strconv.Itoa(p.Offset)}, "count": {strconv.Itoa(p.Count)}}
	case "onedev-project-get":
		if p.ID > 0 {
			path = "/~api/projects/" + strconv.Itoa(p.ID)
		} else {
			// path 查询：/~api/projects 实测不支持 path query（406），
			// 走分页列表客户端过滤（复用 project-list 分页循环）。
			path = "/~api/projects"
			q = url.Values{"offset": {"0"}, "count": {strconv.Itoa(p.Count)}}
		}
	case "onedev-build-list":
		path = "/~api/builds"
		q = url.Values{"offset": {strconv.Itoa(p.Offset)}, "count": {strconv.Itoa(p.Count)}}
	default:
		return nil, fmt.Errorf("connectops-onedev %s(cli): 实现待落地轮", op)
	}

	target := base + path
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	argv := []string{"-sf", "-u", "oauth2:" + token, target, "-H", "Accept: application/json"}

	cmd := exec.CommandContext(ctx, "curl", argv...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("curl %s 失败: %v; stderr=%s", path, err, strings.TrimSpace(stderr.String()))
	}

	if op == "onedev-project-list" {
		return paginateProjects(ctx, base, token, p, out)
	}
	if op == "onedev-project-get" && p.ID <= 0 {
		// path 查询：分页拉全量（客户端过滤），取首个 path 匹配记录。
		all, err := paginateProjects(ctx, base, token, p, out)
		if err != nil {
			return nil, err
		}
		var arr []json.RawMessage
		if err := json.Unmarshal(all, &arr); err != nil {
			return nil, fmt.Errorf("project-get(path) 响应非数组: %w", err)
		}
		for _, raw := range arr {
			var rec struct {
				Path string `json:"path"`
			}
			if err := json.Unmarshal(raw, &rec); err != nil {
				continue
			}
			if rec.Path == p.Path {
				return raw, nil
			}
		}
		return nil, fmt.Errorf("project-get: 项目 %q 不存在（已扫描 %d 条）", p.Path, len(arr))
	}
	if op == "onedev-build-list" {
		return filterBuilds(out, p.ProjectID)
	}
	return out, nil
}

// paginateProjects project-list 多页循环：首页 count 由入参给出，返回<count 即止；
// 总条数上限 maxListTotal（实测不带 offset&count 会 406/400）。
func paginateProjects(ctx context.Context, base, token string, p Params, first []byte) ([]byte, error) {
	all := []json.RawMessage{}
	if err := json.Unmarshal(first, &all); err != nil {
		return nil, fmt.Errorf("project-list 响应非数组: %w", err)
	}
	offset := p.Offset + len(all)
	for len(all) >= p.Count && len(all) < maxListTotal && offset < maxListTotal {
		page := p.Count
		if remain := maxListTotal - len(all); page > remain {
			page = remain
		}
		q := url.Values{"offset": {strconv.Itoa(offset)}, "count": {strconv.Itoa(page)}}
		argv := []string{"-sf", "-u", "oauth2:" + token, base + "/~api/projects?" + q.Encode(), "-H", "Accept: application/json"}
		cmd := exec.CommandContext(ctx, "curl", argv...)
		out, err := cmd.Output()
		if err != nil {
			return nil, fmt.Errorf("project-list 翻页 offset=%d 失败: %w", offset, err)
		}
		var batch []json.RawMessage
		if err := json.Unmarshal(out, &batch); err != nil {
			return nil, fmt.Errorf("project-list 翻页响应非数组: %w", err)
		}
		all = append(all, batch...)
		offset += len(batch)
		if len(batch) < page {
			break
		}
	}
	return json.Marshal(all)
}

// filterBuilds build-list：全局列表，projectId 由客户端按返回 project 字段过滤。
func filterBuilds(out []byte, projectID int) ([]byte, error) {
	var all []json.RawMessage
	if err := json.Unmarshal(out, &all); err != nil {
		return nil, fmt.Errorf("build-list 响应非数组: %w", err)
	}
	if projectID <= 0 {
		return json.Marshal(all)
	}
	filtered := []json.RawMessage{}
	for _, raw := range all {
		var rec struct {
			Project *struct {
				ID int `json:"id"`
			} `json:"project"`
		}
		if err := json.Unmarshal(raw, &rec); err != nil {
			continue
		}
		if rec.Project != nil && rec.Project.ID == projectID {
			filtered = append(filtered, raw)
		}
	}
	return json.Marshal(filtered)
}
