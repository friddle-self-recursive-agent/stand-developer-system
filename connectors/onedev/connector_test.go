package onedev

import (
	"encoding/json"
	"os"
	"testing"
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
	out, err := Invoke("onedev-project-list", Params{Offset: 0, Count: 100})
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
	out, err := Invoke("onedev-project-get", Params{ID: 149})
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
	out, err := Invoke("onedev-project-get", Params{Path: "inner_service/codie-bi-system"})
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
	out, err := Invoke("onedev-build-list", Params{Offset: 0, Count: 50})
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
	out, err := Invoke("onedev-build-list", Params{Offset: 0, Count: 50, ProjectID: 149})
	if err != nil {
		t.Fatalf("onedev-build-list(projectId=149): %v", err)
	}
	var builds []map[string]any
	if err := json.Unmarshal(out, &builds); err != nil {
		t.Fatalf("响应非数组: %v", err)
	}
	for _, b := range builds {
		prj, _ := b["project"].(map[string]any)
		if prj == nil {
			t.Fatalf("build 记录缺 project 字段")
		}
		if id, _ := prj["id"].(float64); id != 149 {
			t.Fatalf("过滤失败：出现 projectId=%v", prj["id"])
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
	if _, err := Invoke("onedev-project-list", Params{Offset: 0, Count: 100}); err == nil {
		t.Fatal("缺环境变量应显式报错")
	}
}
