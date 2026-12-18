// Package onedev —— connectops-onedev：OneDev 工具调用域 OpsConnector。
// 通道决策见 opschannel.go（决策表）；本版全 op 默认 cli=curl argv（exec.Command
// 直调，不经 shell）；http 通道通过 Stand Service 调用。
// token/地址一律环境变量注入（ONEDEV_URL / ONEDEV_TOKEN），实现侧零明文。
//
// 实测口径（2026-12-05）：server http://<onedev-host>:6610，REST 前缀 /~api，
// 鉴权=HTTP basic 任意用户名 + access_token 作密码；
//   - 列表类接口（/projects /builds /issues）必须带 offset&count；
//   - /~api/builds 全局列表，不支持按项目过滤（projectId 客户端按返回字段过滤）；
//   - /~api/projects 不支持 path 查询（406），path 查询走分页+客户端过滤；
//   - GET /~api/builds/{id} 按 build id 取单个 build（status 等字段齐全）；
//   - POST /~api/issues body={"projectId","title","description"} → 返回 issue number。
//
// 五方法契约对齐 core_system connectors.OpsConnector（Type/Version/Ops/Invoke/Probe）。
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
	"time"

	"github.com/friddle-self-recursive-agent/stand-developer-system/connectors/standclient"
)

// TypeName 注册名。
const TypeName = "connectops-onedev"

// Version 实现版本。
const Version = "0.3.0"

// ChannelCLI / ChannelHTTP 双通道标识（http 走 Stand Service）。
const (
	ChannelCLI  = "cli"
	ChannelHTTP = "http"
)

// 环境变量名（token/url 只经 env 注入，零明文入库）。
const (
	EnvURL     = "ONEDEV_URL"
	EnvToken   = "ONEDEV_TOKEN"
	EnvChannel = "ONEDEV_CHANNEL" // cli|http，缺省 cli
)

// 列表分页上限（maxListTotal：project-list 多页循环总条数上限，防 500 截断误判全量）。
const maxListTotal = 500

// watch 轮询参数。
const (
	watchInterval = 5 * time.Second
	watchTimeout  = 10 * time.Minute
)

// ErrHTTPDeferred 保留原错误标识，HTTP 通道需要显式配置服务地址。
var ErrHTTPDeferred = errors.New("connectops-onedev: HTTP 通道需要 STAND_ENDPOINT")

// buildTerminalStatuses build 终结态（实测 OneDev status 字段词汇）。
var buildTerminalStatuses = map[string]bool{
	"SUCCESS": true, "FAILED": true, "CANCELLED": true,
	"ABORTED": true, "TIMEOUT": true, "TIMED_OUT": true,
}

// Params op 入参（schema 见 objects/connector-ops/connectops-onedev.yaml tools.params）。
type Params struct {
	Path        string `json:"path,omitempty"`        // 项目 path，如 inner_service/codie-bug-management
	ID          int    `json:"id,omitempty"`          // 项目 id（project-get 二选一：id 或 path）
	ProjectID   int    `json:"projectId,omitempty"`   // 项目 id（build-list 客户端过滤 / issue-create 直给）
	Offset      int    `json:"offset,omitempty"`      // 列表分页 offset（列表类必填，可为 0）
	Count       int    `json:"count,omitempty"`       // 列表分页 count（列表类必填）
	BuildNumber int    `json:"buildNumber,omitempty"` // build id（OneDev REST /~api/builds/{id} 按 id）
	Repo        string `json:"repo,omitempty"`        // 项目 path（commit/issue 用；issue-create 亦接受 projectId）
	CommitHash  string `json:"commitHash,omitempty"`  // 提交 hash（commit=等待该 hash 的 build 出现，验证 CICD 已触发）
	Title       string `json:"title,omitempty"`       // issue 标题
	Body        string `json:"body,omitempty"`        // issue 正文（映射 OneDev description）
}

// Validate 参数校验。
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
			return fmt.Errorf("%s 需要 buildNumber（OneDev REST /~api/builds/{id} 按 build id）", op)
		}
	case "onedev-commit":
		if p.CommitHash == "" {
			return fmt.Errorf("onedev-commit 需要 commitHash")
		}
	case "onedev-issue-create":
		if p.Title == "" {
			return fmt.Errorf("onedev-issue-create 需要 title")
		}
		if p.Repo == "" && p.ProjectID <= 0 {
			return fmt.Errorf("onedev-issue-create 需要 repo（项目 path）或 projectId")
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

// —— 五方法契约（对齐 core_system connectors.OpsConnector；本仓独立实现，不 import 契约仓）——

// Type ops 连接器类型标注。
func Type() string { return TypeName }

// Probe 通道可达性探测：GET /~api/projects?offset=0&count=1（不产生任何副作用）。
func Probe(ctx context.Context) error {
	if ChannelFromEnv() == ChannelHTTP {
		_, err := InvokeConfig(ctx, ChannelHTTP, "onedev-project-list", Params{Count: 1})
		return err
	}
	base, token := cfg()
	if base == "" || token == "" {
		return fmt.Errorf("Probe 缺少环境变量 %s / %s", EnvURL, EnvToken)
	}
	_, err := curlJSON(ctx, base, token, "/~api/projects?offset=0&count=1")
	return err
}

// Invoke 执行一次 op（调用即效果；params/result=JSON 字节，契约形态）。
func Invoke(ctx context.Context, op string, params []byte) ([]byte, error) {
	var p Params
	if len(params) > 0 {
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, fmt.Errorf("params 非法 JSON: %w", err)
		}
	}
	return InvokeConfig(ctx, ChannelFromEnv(), op, p)
}

// Invoke 兼容形态（省外部包封装样板）：直接以结构体调用。
func InvokeSimple(op string, p Params) ([]byte, error) {
	return InvokeConfig(context.Background(), ChannelFromEnv(), op, p)
}

// ChannelFromEnv 通道选择（本版全 op 默认 cli；http 走 Stand Service）。
func ChannelFromEnv() string {
	if c := os.Getenv(EnvChannel); c != "" {
		return c
	}
	return ChannelCLI
}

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
		if os.Getenv("STAND_ENDPOINT") == "" {
			return nil, ErrHTTPDeferred
		}
		return standclient.Invoke(ctx, op, p)
	default:
		return nil, fmt.Errorf("未知通道 %q（仅支持 cli|http）", channel)
	}
}

func cfg() (base, token string) {
	return strings.TrimRight(os.Getenv(EnvURL), "/"), os.Getenv(EnvToken)
}

// curlJSON cli 通道原子操作：curl argv 直调一个 GET 端点，返回原始 JSON 字节。
func curlJSON(ctx context.Context, base, token, pathAndQuery string) ([]byte, error) {
	argv := []string{"-sf", "-u", "oauth2:" + token, base + pathAndQuery, "-H", "Accept: application/json"}
	cmd := exec.CommandContext(ctx, "curl", argv...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("curl %s 失败: %v; stderr=%s", pathAndQuery, err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// invokeCLI cli 通道实现。
func invokeCLI(ctx context.Context, op string, p Params) ([]byte, error) {
	base, token := cfg()
	if base == "" || token == "" {
		return nil, fmt.Errorf("缺少环境变量 %s / %s（token 只经环境变量注入）", EnvURL, EnvToken)
	}
	if p.Count <= 0 {
		p.Count = 100 // 分页复用时的默认页大小
	}

	switch op {
	case "onedev-project-list":
		out, err := curlJSON(ctx, base, token, "/~api/projects?"+url.Values{
			"offset": {strconv.Itoa(p.Offset)}, "count": {strconv.Itoa(p.Count)},
		}.Encode())
		if err != nil {
			return nil, err
		}
		return paginateProjects(ctx, base, token, p, out)

	case "onedev-project-get":
		if p.ID > 0 {
			return curlJSON(ctx, base, token, "/~api/projects/"+strconv.Itoa(p.ID))
		}
		return projectByPath(ctx, base, token, p.Path, p.Count)

	case "onedev-build-list":
		out, err := curlJSON(ctx, base, token, "/~api/builds?"+url.Values{
			"offset": {strconv.Itoa(p.Offset)}, "count": {strconv.Itoa(p.Count)},
		}.Encode())
		if err != nil {
			return nil, err
		}
		return filterBuilds(out, p.ProjectID)

	case "onedev-build-get":
		return curlJSON(ctx, base, token, "/~api/builds/"+strconv.Itoa(p.BuildNumber))

	case "onedev-build-watch":
		return watchBuild(ctx, base, token, p.BuildNumber)

	case "onedev-commit":
		return awaitCommitBuild(ctx, base, token, p)

	case "onedev-issue-create":
		return issueCreate(ctx, base, token, p)
	}
	return nil, fmt.Errorf("connectops-onedev %s(cli): 未实现", op)
}

// watchBuild build-watch：轮询 /~api/builds/{id} 直至终结态；ctx 超时/上限双保险。
func watchBuild(ctx context.Context, base, token string, buildID int) ([]byte, error) {
	deadline := time.Now().Add(watchTimeout)
	for {
		out, err := curlJSON(ctx, base, token, "/~api/builds/"+strconv.Itoa(buildID))
		if err != nil {
			return nil, err
		}
		var b struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal(out, &b); err != nil {
			return nil, fmt.Errorf("build-watch 响应非对象: %w", err)
		}
		if buildTerminalStatuses[b.Status] {
			return out, nil
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("build-watch: ctx 取消/超时（最后一次 status=%s）: %w", b.Status, ctx.Err())
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("build-watch: 超过内部上限 %v 仍未终态（最后一次 status=%s）", watchTimeout, b.Status)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(watchInterval):
		}
	}
}

// awaitCommitBuild onedev-commit：commitHash 已 push 后，轮询全局 build 列表
// （客户端按 commitHash 过滤，/~api/builds 不支持服务端过滤），等待首个匹配 build
// 出现即返回（CICD 已被 branch-update trigger 拉起的证据）。timeout 交给 ctx。
func awaitCommitBuild(ctx context.Context, base, token string, p Params) ([]byte, error) {
	deadline := time.Now().Add(watchTimeout)
	for {
		out, err := curlJSON(ctx, base, token, "/~api/builds?"+url.Values{
			"offset": {"0"}, "count": {strconv.Itoa(p.Count)},
		}.Encode())
		if err != nil {
			return nil, err
		}
		if m, err := filterBuilds(out, 0); err == nil {
			var all []json.RawMessage
			_ = json.Unmarshal(m, &all)
			for _, raw := range all {
				var rec struct {
					CommitHash string `json:"commitHash"`
					Project    *struct {
						Path string `json:"path"`
					} `json:"project"`
				}
				if err := json.Unmarshal(raw, &rec); err != nil {
					continue
				}
				if !strings.EqualFold(rec.CommitHash, p.CommitHash) {
					continue
				}
				if p.Repo != "" && rec.Project != nil && rec.Project.Path != "" && !strings.EqualFold(rec.Project.Path, p.Repo) {
					continue
				}
				return raw, nil
			}
		}
		if ctx.Err() != nil {
			return nil, fmt.Errorf("onedev-commit: ctx 取消/超时，未等到 commitHash=%s 的 build: %w", p.CommitHash, ctx.Err())
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("onedev-commit: %v 内未等到 commitHash=%s 的 build（确认已 push 且分支受监视）", watchTimeout, p.CommitHash)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(watchInterval):
		}
	}
}

// issueCreate onedev-issue-create：POST /~api/issues body={"projectId","title","description"}
// （实测：不支持 ?projectPath= query（406），body 里不认识的字段 400）。repo（path）
// 先解析成 projectId。返回 {"number": N}（issue number）。
func issueCreate(ctx context.Context, base, token string, p Params) ([]byte, error) {
	projectID := p.ProjectID
	if projectID <= 0 {
		raw, err := invokeCLI(ctx, "onedev-project-get", Params{Path: p.Repo, Count: p.Count})
		if err != nil {
			return nil, fmt.Errorf("issue-create 解析 repo=%s 失败: %w", p.Repo, err)
		}
		var prj struct {
			ID int `json:"id"`
		}
		if err := json.Unmarshal(raw, &prj); err != nil || prj.ID <= 0 {
			return nil, fmt.Errorf("issue-create: 项目 %s 响应缺 id", p.Repo)
		}
		projectID = prj.ID
	}
	body, _ := json.Marshal(map[string]any{
		"projectId":   projectID,
		"title":       p.Title,
		"description": p.Body,
	})
	argv := []string{
		"-sf", "-u", "oauth2:" + token,
		base + "/~api/issues",
		"-H", "Content-Type: application/json",
		"-H", "Accept: application/json",
		"-d", string(body),
	}
	cmd := exec.CommandContext(ctx, "curl", argv...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("issue-create POST 失败: %v; stderr=%s", err, strings.TrimSpace(stderr.String()))
	}
	// 返回=issue number（数字文本），包一层机读结构。
	var number int
	if err := json.Unmarshal(out, &number); err != nil {
		return nil, fmt.Errorf("issue-create 响应非 issue number: %s", out)
	}
	return json.Marshal(map[string]any{
		"number":    number,
		"projectId": projectID,
		"url":       fmt.Sprintf("%s/%s/~issues/%d", base, p.Repo, number),
	})
}

// projectByPath searches each page until the project is found or the API is exhausted.
func projectByPath(ctx context.Context, base, token, path string, count int) ([]byte, error) {
	for offset := 0; ; {
		q := url.Values{"offset": {strconv.Itoa(offset)}, "count": {strconv.Itoa(count)}}
		out, err := curlJSON(ctx, base, token, "/~api/projects?"+q.Encode())
		if err != nil {
			return nil, fmt.Errorf("project-get 翻页 offset=%d 失败: %w", offset, err)
		}
		var batch []json.RawMessage
		if err := json.Unmarshal(out, &batch); err != nil {
			return nil, fmt.Errorf("project-get(path) 响应非数组: %w", err)
		}
		for _, raw := range batch {
			var project struct {
				Path string `json:"path"`
			}
			if json.Unmarshal(raw, &project) == nil && project.Path == path {
				return raw, nil
			}
		}
		offset += len(batch)
		if len(batch) < count {
			return nil, fmt.Errorf("project-get: 项目 %q 不存在（已扫描 %d 条）", path, offset)
		}
	}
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
		out, err := curlJSON(ctx, base, token, "/~api/projects?"+q.Encode())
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

// filterBuilds build-list：全局列表，projectId 由客户端按返回字段过滤。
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
			ProjectID int `json:"projectId"`
		}
		if err := json.Unmarshal(raw, &rec); err != nil {
			continue
		}
		if rec.ProjectID == projectID {
			filtered = append(filtered, raw)
		}
	}
	return json.Marshal(filtered)
}
