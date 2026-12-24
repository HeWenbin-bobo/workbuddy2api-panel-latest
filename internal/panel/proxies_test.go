package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
	"github.com/misakano7545/workbuddy2api-panel/internal/proxypool"
)

func TestProxyAPIAuthenticationBindingAndRemoval(t *testing.T) {
	manager, err := proxypool.New(filepath.Join(t.TempDir(), "proxy-pool.json"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	accounts := pool.New("")
	accounts.Add(&auth.Auth{UID: "u1", AccessToken: "token"})
	p := New(Config{Pool: accounts, ProxyPool: manager, APIKey: "panel-key"})
	call := func(method, path, body, key string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/panel/api/"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, req)
		return rec
	}
	for _, route := range []struct{ method, path string }{
		{"GET", "proxies"}, {"POST", "proxies"}, {"PATCH", "proxies/missing"},
		{"DELETE", "proxies/missing"}, {"POST", "proxies/check"}, {"POST", "proxies/missing/check"},
		{"PUT", "proxies/health"}, {"PUT", "accounts/u1/proxy"}, {"PUT", "proxies/realm/cn"},
	} {
		if got := call(route.method, route.path, "{}", "wrong"); got.Code != http.StatusUnauthorized {
			t.Fatalf("unauthorized %s %s: %d", route.method, route.path, got.Code)
		}
	}
	imported := call("POST", "proxies", `{"lines":"http://user:TOPSECRET@localhost:8080\nbad://host\nhttp://user:TOPSECRET@localhost:8080"}`, "panel-key")
	if imported.Code != 200 || strings.Contains(imported.Body.String(), "TOPSECRET") {
		t.Fatalf("import: %d %s", imported.Code, imported.Body.String())
	}
	var data struct {
		Results []proxypool.ImportResult `json:"results"`
	}
	if err := json.Unmarshal(imported.Body.Bytes(), &data); err != nil || len(data.Results) != 3 {
		t.Fatalf("results=%+v err=%v", data, err)
	}
	id := data.Results[0].ID
	for _, route := range []struct {
		method, path, body string
		want               int
	}{
		{"GET", "proxies", "", 200},
		{"PATCH", "proxies/" + id, `{"name":"Office","password":""}`, 200},
		{"PUT", "accounts/u1/proxy", `{"mode":"fixed","proxy_id":"` + id + `"}`, 200},
		{"DELETE", "proxies/" + id, "", 409},
		{"POST", "proxies/" + id + "/check", "", 202},
		{"POST", "proxies/check", "", 202},
		{"POST", "proxies/missing/check", "", 404},
		{"POST", "proxies", `{"lines":"http://localhost:1234"} {}`, 400},
		{"PUT", "accounts/missing/proxy", `{"mode":"direct"}`, 404},
		{"PUT", "accounts/u1/proxy", `{"mode":"fixed","proxy_id":"missing"}`, 404},
		{"PUT", "accounts/u1/proxy", `{"mode":"bogus"}`, 400},
		{"PUT", "proxies/health", `{"url":"file:///tmp/check","interval_seconds":60}`, 400},
		// realm 默认出口（issue #39 P3）：只认 cn/global，绑不存在的代理 404。
		{"PUT", "proxies/realm/cn", `{"mode":"fixed","proxy_id":"` + id + `"}`, 200},
		{"PUT", "proxies/realm/global", `{"mode":"direct"}`, 200},
		{"PUT", "proxies/realm/us", `{"mode":"direct"}`, 400},
		{"PUT", "proxies/realm/global", `{"mode":"fixed","proxy_id":"missing"}`, 404},
		// 绑了 realm 默认的代理不许直接删（删掉等于整域静默掉回随机池）。
		{"DELETE", "proxies/" + id, "", 409},
		{"PUT", "proxies/realm/cn", `{"mode":"random"}`, 200},
		{"POST", "accounts/u1/remove", "", 200},
		{"DELETE", "proxies/" + id, "", 200},
	} {
		got := call(route.method, route.path, route.body, "panel-key")
		if got.Code != route.want || strings.Contains(got.Body.String(), "TOPSECRET") {
			t.Fatalf("%s %s: %d %s; want %d", route.method, route.path, got.Code, got.Body.String(), route.want)
		}
	}
	if len(manager.Snapshot().Bindings) != 0 {
		t.Fatal("account removal retained binding")
	}
}

func TestProxyAPIRejectsOversizedBody(t *testing.T) {
	m, err := proxypool.New("", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	p := New(Config{Pool: pool.New(""), ProxyPool: m})
	body := `{"lines":"` + strings.Repeat("x", 1<<20) + `"}`
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, httptest.NewRequest("POST", "/panel/api/proxies", strings.NewReader(body)))
	if rec.Code != http.StatusBadRequest || len(m.Snapshot().Proxies) != 0 {
		t.Fatalf("oversized request: %d", rec.Code)
	}
}

// TestProxyRepairEndpoint 手动修复接口：鉴权、未知字段 400、dry_run 默认 true（不落盘）、
// apply 落盘并返回 moves。
func TestProxyRepairEndpoint(t *testing.T) {
	manager, err := proxypool.New(filepath.Join(t.TempDir(), "proxy-pool.json"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	accounts := pool.New("")
	accounts.Add(&auth.Auth{UID: "u1", AccessToken: "t1"})
	accounts.Add(&auth.Auth{UID: "u2", AccessToken: "t2"})
	p := New(Config{Pool: accounts, ProxyPool: manager, APIKey: "panel-key"})
	call := func(method, path, body, key string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/panel/api/"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+key)
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, req)
		return rec
	}
	// 鉴权：无 key 401。
	if got := call("POST", "proxies/repair", `{}`, "wrong"); got.Code != http.StatusUnauthorized {
		t.Fatalf("无 key 应 401，得到 %d", got.Code)
	}
	// 未知字段 400。
	if got := call("POST", "proxies/repair", `{"bogus":1}`, "panel-key"); got.Code != http.StatusBadRequest {
		t.Fatalf("未知字段应 400，得到 %d %s", got.Code, got.Body.String())
	}
	// 非法 realm 400。
	if got := call("POST", "proxies/repair", `{"realm":"us"}`, "panel-key"); got.Code != http.StatusBadRequest {
		t.Fatalf("非法 realm 应 400，得到 %d", got.Code)
	}
	// 造一个节点：导入后把 u1 固定绑定上去；dry_run 默认 true 不落盘。
	imported := call("POST", "proxies", `{"lines":"http://127.0.0.1:1080\nhttp://127.0.0.1:1081"}`, "panel-key")
	if imported.Code != 200 {
		t.Fatalf("import: %d %s", imported.Code, imported.Body.String())
	}
	var imp struct {
		Results []proxypool.ImportResult `json:"results"`
	}
	if err := json.Unmarshal(imported.Body.Bytes(), &imp); err != nil || len(imp.Results) != 2 {
		t.Fatalf("import results: %v %+v", err, imp.Results)
	}
	if got := call("PUT", "accounts/u1/proxy", `{"mode":"fixed","proxy_id":"`+imp.Results[0].ID+`"}`, "panel-key"); got.Code != 200 {
		t.Fatalf("bind: %d %s", got.Code, got.Body.String())
	}
	before := len(manager.Snapshot().Bindings)
	// 默认 dry_run=true：对健康节点不产生迁移（没有 unhealthy/retired 绑定），也不落盘。
	dry := call("POST", "proxies/repair", `{}`, "panel-key")
	if dry.Code != 200 || !strings.Contains(dry.Body.String(), `"dry_run":true`) {
		t.Fatalf("默认 dry_run 应为 true: %d %s", dry.Code, dry.Body.String())
	}
	if len(manager.Snapshot().Bindings) != before {
		t.Fatal("dry_run 不应改绑定")
	}
	// apply（dry_run=false）也返回 200 且结构完整。
	apply := call("POST", "proxies/repair", `{"dry_run":false,"include_unhealthy":true,"include_retired":true}`, "panel-key")
	if apply.Code != 200 || !strings.Contains(apply.Body.String(), `"dry_run":false`) {
		t.Fatalf("apply 应 200: %d %s", apply.Code, apply.Body.String())
	}
	// 未知 UID → skipped not_found，而不是 404 整个请求。
	missing := call("POST", "proxies/repair", `{"uids":["ghost"],"dry_run":true}`, "panel-key")
	if missing.Code != 200 || !strings.Contains(missing.Body.String(), "not_found") {
		t.Fatalf("未知 UID 应记 not_found: %d %s", missing.Code, missing.Body.String())
	}
}

// TestProxySnapshotFields GET /panel/api/proxies 必须包含 auto_switch_enabled /
// switch_summary / capacity_headroom，且 max_switch_per_day=0 仍原样返回（omitempty 回归）。
func TestProxySnapshotFields(t *testing.T) {
	manager, err := proxypool.New(filepath.Join(t.TempDir(), "proxy-pool.json"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if err := manager.ConfigureSubscriptions(proxypool.SubscriptionConfig{SSRFMode: proxypool.SSRFModeLenient, MaxSwitchPerDay: 0}); err != nil {
		t.Fatal(err)
	}
	p := New(Config{Pool: pool.New(""), ProxyPool: manager, APIKey: "panel-key"})
	req := httptest.NewRequest("GET", "/panel/api/proxies", nil)
	req.Header.Set("Authorization", "Bearer panel-key")
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("GET proxies: %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{`"auto_switch_enabled":false`, `"switch_summary"`, `"capacity_headroom"`, `"max_switch_per_day":0`} {
		if !strings.Contains(body, want) {
			t.Errorf("GET /panel/api/proxies 缺少 %s: %s", want, body)
		}
	}
}

// TestProxyDistributeEndpoint 批量分配接口：账号清单以服务端池为准，前端只传范围。
func TestProxyDistributeEndpoint(t *testing.T) {
	manager, err := proxypool.New(filepath.Join(t.TempDir(), "proxy-pool.json"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	accounts := pool.New("")
	accounts.Add(&auth.Auth{UID: "u1", AccessToken: "t1"})
	accounts.Add(&auth.Auth{UID: "u2", AccessToken: "t2"})
	p := New(Config{Pool: accounts, ProxyPool: manager, APIKey: "panel-key"})
	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/panel/api/"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer panel-key")
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, req)
		return rec
	}
	imported := call("POST", "proxies", `{"lines":"http://127.0.0.1:1080\nhttp://127.0.0.1:1081"}`)
	if imported.Code != 200 {
		t.Fatalf("import: %d %s", imported.Code, imported.Body.String())
	}
	got := call("POST", "proxies/distribute", `{"realm":"","overwrite":false}`)
	if got.Code != 200 {
		t.Fatalf("distribute: %d %s", got.Code, got.Body.String())
	}
	if n := len(manager.Snapshot().Bindings); n != 2 {
		t.Fatalf("应给池里两个号都分配，实际 %d 条绑定", n)
	}
	// 空池报错要显式（400），不能 200 + 静默 0。
	empty, _ := proxypool.New("", nil, nil)
	empty.Close()
	p2 := New(Config{Pool: accounts, ProxyPool: empty, APIKey: "panel-key"})
	req := httptest.NewRequest("POST", "/panel/api/proxies/distribute", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer panel-key")
	rec := httptest.NewRecorder()
	p2.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("无可用节点应 400，实际 %d", rec.Code)
	}
}

func TestProxyAPIRegionSettingsAndValidation(t *testing.T) {
	m, err := proxypool.New(filepath.Join(t.TempDir(), "proxy-pool.json"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	p := New(Config{Pool: pool.New(""), ProxyPool: m, APIKey: "panel-key"})
	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/panel/api/"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer panel-key")
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, req)
		return rec
	}
	base := `"url":"http://localhost:1/health","interval_seconds":60,"timeout_seconds":10,"failure_threshold":3,"success_threshold":2`
	rec := call("PUT", "proxies/health", `{`+base+`,"max_bindings_per_proxy":2,"rebind_minutes":30}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("save region settings: %d %s", rec.Code, rec.Body)
	}
	if s := m.Snapshot().Health; s.MaxBindingsPerProxy != 2 || s.RebindMinutes != 30 {
		t.Fatalf("region settings not saved: %+v", s)
	}
	for _, body := range []string{
		`{` + base + `,"max_bindings_per_proxy":1001}`,
		`{` + base + `,"rebind_minutes":-1}`,
	} {
		if rec := call("PUT", "proxies/health", body); rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid region settings should be 400: %d %s", rec.Code, rec.Body)
		}
	}
	p.cfg.Pool.Add(&auth.Auth{UID: "u1", AccessToken: "token"})
	for _, body := range []string{
		`{"mode":"region"}`,
		`{"mode":"region","region":"CN|广东"}`,
		`{"mode":"fixed","proxy_id":"missing","region":"CN|广东"}`,
	} {
		if rec := call("PUT", "accounts/u1/proxy", body); rec.Code != http.StatusBadRequest && rec.Code != http.StatusNotFound {
			t.Fatalf("invalid region binding should fail (%s): %d %s", body, rec.Code, rec.Body)
		}
	}
}
