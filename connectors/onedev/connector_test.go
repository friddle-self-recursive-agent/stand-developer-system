package onedev

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// itEnv 就绪判定：ONEDEV_IT=1 且 ONEDEV_URL/ONEDEV_TOKEN 已注入（真实集成测试）。
func itEnv(t *testing.T) (url, token string) {
	t.Helper()
	if os.Getenv("ONEDEV_IT") != "1" {
		t.Skip("ONEDEV_IT!=1，跳过真实集成测试")
	}
	url = os.Getenv(EnvURL)
	token = os.Getenv(EnvToken)
	if url == "" || token == "" {
		t.Skip("ONEDEV_URL/ONEDEV_TOKEN 未注入，跳过真实集成测试")
	}
	return
}

// TestITProjectList 真实：GET /~api/projects?offset=0&count=100，断言含 codie-bi-system。
func TestITProjectList(t *testing.T) {
	itEnv(t)
	out, err := InvokeSimple("onedev-project-list", Params{Offset: 0, Count: 100})
	if err != nil {
		t.Fatalf("onedev-project-list: %v", err)
	}
	var projects []map[string]any
	if err := json.Unmarshal(out, &projects); err != nil {
		t.Fatalf("响应非数组: %v; body=%s", err, out)
	}
	found := false
	for _, prj := range projects {
		if path, _ := prj["path"].(string); path == "inner_service/codie-bi-system" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("project-list 未含 path=inner_service/codie-bi-system，共 %d 条", len(projects))
	}
	t.Logf("project-list ok: %d 条（含 inner_service/codie-bi-system）", len(projects))
}

// TestITProjectGet 真实：GET /~api/projects/149，断言 name=codie-bi-system。
func TestITProjectGet(t *testing.T) {
	itEnv(t)
	out, err := InvokeSimple("onedev-project-get", Params{ID: 149})
	if err != nil {
		t.Fatalf("onedev-project-get(id=149): %v", err)
	}
	var prj map[string]any
	if err := json.Unmarshal(out, &prj); err != nil {
		t.Fatalf("响应非对象: %v; body=%s", err, out)
	}
	if name, _ := prj["name"].(string); name != "codie-bi-system" {
		t.Fatalf("project-get id=149 name=%v，期望 codie-bi-system", prj["name"])
	}
	t.Logf("project-get ok: id=149 name=codie-bi-system")
}

// TestITProjectGetByPath 真实：path 查询端到端。
func TestITProjectGetByPath(t *testing.T) {
	itEnv(t)
	out, err := InvokeSimple("onedev-project-get", Params{Path: "inner_service/codie-bi-system"})
	if err != nil {
		t.Fatalf("onedev-project-get(path): %v", err)
	}
	var prj map[string]any
	if err := json.Unmarshal(out, &prj); err != nil {
		t.Fatalf("响应非对象: %v", err)
	}
	if prj["path"] != "inner_service/codie-bi-system" {
		t.Fatalf("project-get path 查询返回 path=%v", prj["path"])
	}
	t.Logf("project-get(path) ok")
}

// TestITBuildList 真实：GET /~api/builds?offset=0&count=50，只验 API 通（返回数组即可，可能为空）。
func TestITBuildList(t *testing.T) {
	url, _ := itEnv(t)
	out, err := InvokeSimple("onedev-build-list", Params{Offset: 0, Count: 50})
	if err != nil {
		t.Fatalf("onedev-build-list: %v", err)
	}
	var builds []map[string]any
	if err := json.Unmarshal(out, &builds); err != nil {
		t.Fatalf("响应非数组: %v; body=%s", err, out)
	}
	t.Logf("build-list ok: %d 条（%s）", len(builds), url)
}

// TestITBuildListFilter 真实：projectId 客户端过滤（用 project-get id=149 校验自洽）。
func TestITBuildListFilter(t *testing.T) {
	itEnv(t)
	out, err := InvokeSimple("onedev-build-list", Params{Offset: 0, Count: 50, ProjectID: 149})
	if err != nil {
		t.Fatalf("onedev-build-list(projectId=149): %v", err)
	}
	var builds []map[string]any
	if err := json.Unmarshal(out, &builds); err != nil {
		t.Fatalf("响应非数组: %v", err)
	}
	for _, b := range builds {
		if id, _ := b["projectId"].(float64); id != 149 {
			t.Fatalf("过滤失败：出现 projectId=%v", b["projectId"])
		}
	}
	t.Logf("build-list(projectId=149) ok: %d 条", len(builds))
}

// TestValidateUnit 非集成参数校验单测（不触网）。
func TestValidateUnit(t *testing.T) {
	if err := (Params{Count: 0}).Validate("onedev-project-list"); err == nil {
		t.Fatal("project-list 缺 count 应报错")
	}
	if err := (Params{}).Validate("onedev-project-get"); err == nil {
		t.Fatal("project-get 无 path/id 应报错")
	}
	if err := (Params{Count: 50, ProjectID: 149}).Validate("onedev-build-list"); err != nil {
		t.Fatalf("build-list 合法参数误报: %v", err)
	}
}

// TestMissingEnvUnit 未注入环境变量时显式报错（不触网）。
func TestMissingEnvUnit(t *testing.T) {
	t.Setenv(EnvURL, "")
	t.Setenv(EnvToken, "")
	if _, err := InvokeSimple("onedev-project-list", Params{Offset: 0, Count: 100}); err == nil {
		t.Fatal("缺环境变量应显式报错")
	}
}

// TestITProbe 真实：通道可达性探测（不产生副作用）。
func TestITProbe(t *testing.T) {
	itEnv(t)
	if err := Probe(context.Background()); err != nil {
		t.Fatalf("Probe: %v", err)
	}
	t.Log("probe ok: OneDev /~api/projects 可达")
}

// TestITBuildGet 真实：取全局 build-list 第一条 id，再 GET /~api/builds/{id} 校验自洽。
func TestITBuildGet(t *testing.T) {
	itEnv(t)
	out, err := InvokeSimple("onedev-build-list", Params{Offset: 0, Count: 1})
	if err != nil {
		t.Fatalf("build-list: %v", err)
	}
	var arr []map[string]any
	if err := json.Unmarshal(out, &arr); err != nil || len(arr) == 0 {
		t.Fatalf("build-list 空或非数组: %v", err)
	}
	id := int(arr[0]["id"].(float64))
	out, err = InvokeSimple("onedev-build-get", Params{BuildNumber: id})
	if err != nil {
		t.Fatalf("build-get id=%d: %v", id, err)
	}
	var b map[string]any
	if err := json.Unmarshal(out, &b); err != nil {
		t.Fatalf("build-get 响应非对象: %v", err)
	}
	if int(b["id"].(float64)) != id {
		t.Fatalf("build-get 返回 id=%v 期望 %d", b["id"], id)
	}
	t.Logf("build-get ok: id=%d status=%v", id, b["status"])
}

// TestITBuildWatch 真实：对一条已终态 build 做 watch，应立即返回该终态。
func TestITBuildWatch(t *testing.T) {
	itEnv(t)
	out, err := InvokeSimple("onedev-build-list", Params{Offset: 0, Count: 1})
	if err != nil {
		t.Fatalf("build-list: %v", err)
	}
	var arr []map[string]any
	if err := json.Unmarshal(out, &arr); err != nil || len(arr) == 0 {
		t.Fatalf("build-list 空或非数组")
	}
	id := int(arr[0]["id"].(float64))
	out, err = InvokeSimple("onedev-build-watch", Params{BuildNumber: id})
	if err != nil {
		t.Fatalf("build-watch id=%d: %v", id, err)
	}
	var b map[string]any
	_ = json.Unmarshal(out, &b)
	if !buildTerminalStatuses[b["status"].(string)] {
		t.Fatalf("build-watch 返回非终态: %v", b["status"])
	}
	t.Logf("build-watch ok: id=%d 终态=%v", id, b["status"])
}

// TestITIssueCreate 真实：在 inner_service/codie-bi-system 建联调测试 issue（可关闭）。
func TestITIssueCreate(t *testing.T) {
	itEnv(t)
	title := fmt.Sprintf("connectops-onedev 联调测试 issue（可关闭）%s", time.Now().Format("0102-150405"))
	out, err := InvokeSimple("onedev-issue-create", Params{
		Repo:  "inner_service/codie-bi-system",
		Title: title,
		Body:  "stand-developer-system connectors/onedev onedev-issue-create 真实验证（2026-12-05 集成测试产物，非缺陷，可关闭）。",
	})
	if err != nil {
		t.Fatalf("onedev-issue-create: %v", err)
	}
	var res map[string]any
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("issue-create 响应非对象: %v; body=%s", err, out)
	}
	num, _ := res["number"].(float64)
	if num <= 0 {
		t.Fatalf("issue-create 未返回 issue number: %s", out)
	}
	t.Logf("issue-create ok: number=%d url=%v（测试 issue，可关闭）", int(num), res["url"])
}

// TestDecisionTableUnit 通道决策表单测：全 op 有决策且默认 cli。
func TestDecisionTableUnit(t *testing.T) {
	for _, op := range Ops() {
		c, err := ChannelFor(op)
		if err != nil {
			t.Fatalf("op %s 无通道决策: %v", op, err)
		}
		if c != ChannelCLI {
			t.Fatalf("op %s 决策=%s，本版应为 cli", op, c)
		}
	}
	t.Setenv("STAND_ENDPOINT","")
	if _, err := InvokeConfig(context.Background(), ChannelHTTP, "onedev-project-list", Params{Offset: 0, Count: 1}); err != ErrHTTPDeferred {
		t.Fatalf("http 通道应显式报 ErrHTTPDeferred，得到 %v", err)
	}
}

func TestProjectPathBeyondListLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("offset") == "600" {
			fmt.Fprint(w, `[{"path":"team/target","id":601}]`)
			return
		}
		projects := make([]map[string]string, 100)
		for i := range projects {
			projects[i] = map[string]string{"path": "other"}
		}
		_ = json.NewEncoder(w).Encode(projects)
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := projectByPath(ctx, server.URL, "test-token", "team/target", 100)
	if err != nil || string(out) != `{"path":"team/target","id":601}` {
		t.Fatalf("projectByPath = %s, %v", out, err)
	}
}
