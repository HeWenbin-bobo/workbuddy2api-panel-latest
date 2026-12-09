package panel

// subscriptions_test.go 订阅接口：鉴权、CRUD、**URL 脱敏**（本功能的安全红线）。

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/proxypool"
)

func newSubPanel(t *testing.T) *Panel {
	t.Helper()
	manager, err := proxypool.New(filepath.Join(t.TempDir(), "proxy-pool.json"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	// lenient：测试不需要配白名单。
	if err := manager.ConfigureSubscriptions(proxypool.SubscriptionConfig{
		SSRFMode: proxypool.SSRFModeLenient, MaxSwitchPerDay: 1,
	}); err != nil {
		t.Fatal(err)
	}
	return New(Config{Version: "test", APIKey: "panel-key", ProxyPool: manager})
}

func TestSubscriptionAPIAuth(t *testing.T) {
	p := newSubPanel(t)
	for _, path := range []string{"subscriptions", "subscriptions/x", "subscriptions/x/refresh"} {
		req := httptest.NewRequest(http.MethodGet, "/panel/api/"+path, nil)
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s 无 key 应 401，得到 %d", path, rec.Code)
		}
	}
}

func TestSubscriptionCRUDAndMasking(t *testing.T) {
	p := newSubPanel(t)
	const secret = "SUPERSECRETTOKEN"
	call := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/panel/api/"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer panel-key")
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, req)
		return rec
	}

	// 新增
	rec := call(http.MethodPost, "subscriptions",
		`{"name":"机场","url":"https://air.example.com/api/sub?token=`+secret+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("新增应 200，得到 %d (%s)", rec.Code, rec.Body)
	}
	// 列表：必须脱敏
	rec = call(http.MethodGet, "subscriptions", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("列表应 200，得到 %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, secret) {
		t.Fatalf("列表泄露了订阅 token: %s", body)
	}
	if !strings.Contains(body, "air.example.com") {
		t.Fatalf("脱敏后应保留主机便于识别: %s", body)
	}
	if !strings.Contains(body, "***") {
		t.Fatalf("脱敏形态应含 ***: %s", body)
	}

	// 取 id（响应是 {"ok":true,"id":"..."}）
	var id string
	if i := strings.Index(body, `"id":"`); i >= 0 {
		rest := body[i+len(`"id":"`):]
		if j := strings.IndexByte(rest, '"'); j > 0 {
			id = rest[:j]
		}
	}
	if id == "" {
		t.Fatalf("响应里没有 id: %s", body)
	}

	// 改名（url 留空 = 保持原值）
	rec = call(http.MethodPatch, "subscriptions/"+id, `{"name":"改名后"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("改名应 200，得到 %d (%s)", rec.Code, rec.Body)
	}
	rec = call(http.MethodGet, "subscriptions", "")
	if !strings.Contains(rec.Body.String(), "改名后") {
		t.Fatalf("改名未生效: %s", rec.Body)
	}
	if strings.Contains(rec.Body.String(), secret) {
		t.Fatal("改名后列表又泄露了 token")
	}

	// 立即刷新：202（异步）
	rec = call(http.MethodPost, "subscriptions/"+id+"/refresh", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("刷新应 202，得到 %d (%s)", rec.Code, rec.Body)
	}

	// 删除
	rec = call(http.MethodDelete, "subscriptions/"+id, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("删除应 200，得到 %d (%s)", rec.Code, rec.Body)
	}
	rec = call(http.MethodGet, "subscriptions", "")
	if strings.Contains(rec.Body.String(), "改名后") {
		t.Fatalf("删除后仍列出: %s", rec.Body)
	}
}

// TestSubscriptionStrictRequiresAllowHosts strict + 空白名单时必须拒绝并给出可操作提示。
func TestSubscriptionStrictRequiresAllowHosts(t *testing.T) {
	manager, err := proxypool.New(filepath.Join(t.TempDir(), "proxy-pool.json"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	if err := manager.ConfigureSubscriptions(proxypool.SubscriptionConfig{SSRFMode: proxypool.SSRFModeStrict}); err != nil {
		t.Fatal(err)
	}
	p := New(Config{Version: "test", APIKey: "panel-key", ProxyPool: manager})
	req := httptest.NewRequest(http.MethodPost, "/panel/api/subscriptions",
		strings.NewReader(`{"name":"x","url":"https://air.example.com/sub"}`))
	req.Header.Set("Authorization", "Bearer panel-key")
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("strict 空白名单应 400，得到 %d (%s)", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "ssrf_allow_hosts") {
		t.Fatalf("错误文案应指出该填哪个键: %s", rec.Body)
	}
}

// TestSubscriptionUnknownID 未知 id → 404。
func TestSubscriptionUnknownID(t *testing.T) {
	p := newSubPanel(t)
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPatch, "subscriptions/nope", `{"name":"x"}`},
		{http.MethodDelete, "subscriptions/nope", ""},
		{http.MethodPost, "subscriptions/nope/refresh", ""},
	} {
		req := httptest.NewRequest(tc.method, "/panel/api/"+tc.path, strings.NewReader(tc.body))
		req.Header.Set("Authorization", "Bearer panel-key")
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s 应 404，得到 %d", tc.method, tc.path, rec.Code)
		}
	}
}
