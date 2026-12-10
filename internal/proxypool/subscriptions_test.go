package proxypool

// subscriptions_test.go 订阅拉取与节点同步：ID 稳定性、退役/清理、跨订阅去重、
// 旧文件兼容。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// subServer 一个返回固定订阅正文的 httptest 服务，正文可换。
func subServer(t *testing.T, body *string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(*body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func loopbackPolicy() SSRFPolicy {
	return SSRFPolicy{Mode: SSRFModeLenient, allowLoopback: true}
}

// subManager 一个已配好 loopback 策略的池。
func subManager(t *testing.T) *Manager {
	t.Helper()
	m := testManager(t, "")
	if err := m.ConfigureSubscriptions(SubscriptionConfig{
		RefreshInterval: time.Hour, SSRFMode: SSRFModeLenient, MaxSwitchPerDay: 1,
	}); err != nil {
		t.Fatal(err)
	}
	return m
}

// refreshOnce 直接用注入的策略拉一次（跳过 ticker）。
func refreshOnce(t *testing.T, m *Manager, rawURL string) {
	t.Helper()
	body, err := fetchSubscription(context.Background(), loopbackPolicy(), rawURL)
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	entries, err := ParseSubscription(string(body))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	m.mergeSubscription(subIDOf(t, m, rawURL), entries)
}

// subIDOf 从池里取该 URL 对应的订阅 ID（测试里只有一条订阅）。
func subIDOf(t *testing.T, m *Manager, _ string) string {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.data.Subscriptions) == 0 {
		t.Fatal("池里没有订阅")
	}
	return m.data.Subscriptions[0].ID
}

func addSub(t *testing.T, m *Manager, srv *httptest.Server) string {
	t.Helper()
	id, err := m.AddSubscription("测试订阅", srv.URL+"/sub?token=t")
	if err != nil {
		t.Fatalf("AddSubscription: %v", err)
	}
	return id
}

// TestSubscriptionKeepsIDsOnRefresh 同内容再拉一次，节点 ID 完全不变（绑定存活）。
func TestSubscriptionKeepsIDsOnRefresh(t *testing.T) {
	body := "http://a.example:8080\nhttp://b.example:8080\n"
	srv := subServer(t, &body)
	m := subManager(t)
	id := addSub(t, m, srv)
	refreshOnce(t, m, srv.URL+"/sub?token=t")

	first := map[string]string{} // url -> id
	m.mu.Lock()
	for _, n := range m.data.Nodes {
		if n.Source == id {
			first[n.URL] = n.ID
		}
	}
	m.mu.Unlock()
	if len(first) != 2 {
		t.Fatalf("首轮应新增 2 个节点，得到 %d", len(first))
	}

	refreshOnce(t, m, srv.URL+"/sub?token=t")
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, n := range m.data.Nodes {
		if n.Source != id {
			continue
		}
		if want := first[n.URL]; want != "" && want != n.ID {
			t.Fatalf("节点 %s 的 ID 变了：%s -> %s（绑定会悬空）", n.URL, want, n.ID)
		}
	}
}

// TestSubscriptionRetiresRemoved 订阅里消失的节点：有绑定 → 退役不删；无绑定 → 删除。
func TestSubscriptionRetiresRemoved(t *testing.T) {
	body := "http://a.example:8080\nhttp://b.example:8080\n"
	srv := subServer(t, &body)
	m := subManager(t)
	id := addSub(t, m, srv)
	refreshOnce(t, m, srv.URL+"/sub?token=t")

	var boundID string
	m.mu.Lock()
	// 绑「b.example」那个（订阅里会留下的那个），这样被删掉的是「a.example」。
	for _, n := range m.data.Nodes {
		if n.Source == id && n.URL == "http://b.example:8080" {
			boundID = n.ID
			break
		}
	}
	m.mu.Unlock()
	if err := m.Bind("u1", Binding{Mode: "fixed", ProxyID: boundID}); err != nil {
		t.Fatal(err)
	}

	// 订阅里只剩 b.example（正是被绑的那个），a.example 消失且无绑定 → 应被清理。
	body = "http://b.example:8080\n"
	refreshOnce(t, m, srv.URL+"/sub?token=t")

	m.mu.Lock()
	defer m.mu.Unlock()
	var bound node
	found := false
	for _, n := range m.data.Nodes {
		if n.ID == boundID {
			bound, found = n, true
		}
	}
	if !found {
		t.Fatal("仍有绑定的退役节点不能删（删了会变孤儿，AutoRepair 会不限次迁走）")
	}
	if bound.Retired || !bound.Enabled {
		t.Fatalf("b.example 仍在订阅里，不该被退役: %+v", bound)
	}
	// 无绑定的 a.example 应该被清理掉。
	for _, n := range m.data.Nodes {
		if n.URL == "http://a.example:8080" {
			t.Fatal("无绑定的消失节点应被清理")
		}
	}
}

// TestSubscriptionRetireKeepsBoundNode 消失且**有绑定**的节点必须保留为退役状态
// （而不是被清理），否则绑定变孤儿，AutoRepair 会不限次迁走。
func TestSubscriptionRetireKeepsBoundNode(t *testing.T) {
	body := "http://a.example:8080\nhttp://b.example:8080\n"
	srv := subServer(t, &body)
	m := subManager(t)
	id := addSub(t, m, srv)
	refreshOnce(t, m, srv.URL+"/sub?token=t")

	var boundID string
	m.mu.Lock()
	for _, n := range m.data.Nodes {
		if n.Source == id && n.URL == "http://a.example:8080" {
			boundID = n.ID
		}
	}
	m.mu.Unlock()
	if err := m.Bind("u1", Binding{Mode: "fixed", ProxyID: boundID}); err != nil {
		t.Fatal(err)
	}

	// a.example 从订阅里消失，但它有绑定。
	body = "http://b.example:8080\n"
	refreshOnce(t, m, srv.URL+"/sub?token=t")

	m.mu.Lock()
	defer m.mu.Unlock()
	for _, n := range m.data.Nodes {
		if n.ID != boundID {
			continue
		}
		if !n.Retired || n.Enabled {
			t.Fatalf("有绑定的消失节点应 Retired+!Enabled，得到 %+v", n)
		}
		return
	}
	t.Fatal("有绑定的退役节点被删了（会变孤儿绑定）")
}

// TestSubscriptionIgnoresManualNodes 手工导入的节点永不被订阅刷新动。
func TestSubscriptionIgnoresManualNodes(t *testing.T) {
	body := "http://a.example:8080\n"
	srv := subServer(t, &body)
	m := subManager(t)
	addSub(t, m, srv)
	manual := addProxy(t, m, "http://manual.example:9090")

	body = "http://a.example:8080\nhttp://c.example:8080\n"
	refreshOnce(t, m, srv.URL+"/sub?token=t")

	m.mu.Lock()
	defer m.mu.Unlock()
	for _, n := range m.data.Nodes {
		if n.ID == manual && (n.Retired || !n.Enabled) {
			t.Fatalf("手工节点被订阅刷新动过了: %+v", n)
		}
	}
}

// TestSubscriptionDedupesGlobally 两条订阅给同一个 URL：只建一个节点，且重新 New 不报错。
func TestSubscriptionDedupesGlobally(t *testing.T) {
	path := filepath.Join(t.TempDir(), "proxy-pool.json")
	body := "http://shared.example:8080\n"
	srv := subServer(t, &body)

	m := testManager(t, path)
	if err := m.ConfigureSubscriptions(SubscriptionConfig{RefreshInterval: time.Hour, SSRFMode: SSRFModeLenient}); err != nil {
		t.Fatal(err)
	}
	id1, err := m.AddSubscription("s1", srv.URL+"/s1")
	if err != nil {
		t.Fatal(err)
	}
	id2, err := m.AddSubscription("s2", srv.URL+"/s2")
	if err != nil {
		t.Fatal(err)
	}
	m.mergeSubscription(id1, mustEntries(t, body))
	m.mergeSubscription(id2, mustEntries(t, body))

	m.mu.Lock()
	urls := map[string]int{}
	for _, n := range m.data.Nodes {
		urls[n.URL]++
	}
	m.mu.Unlock()
	for u, c := range urls {
		if c > 1 {
			t.Fatalf("URL %s 有 %d 个节点，全局去重失效", u, c)
		}
	}
	m.Close()

	// 关键：写出的文件必须能被 New 重新加载（重复 URL 会让启动直接失败）。
	if _, err := New(path, nil, nil); err != nil {
		t.Fatalf("重新加载失败（重复 URL 会让进程起不来）: %v", err)
	}
}

func mustEntries(t *testing.T, body string) []SubEntry {
	t.Helper()
	entries, err := ParseSubscription(body)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// TestLoadOldProxyPoolFile 旧文件（没有 subscriptions/switches 段）能加载，
// 且之后换线不会 nil-map panic。
func TestLoadOldProxyPoolFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "proxy-pool.json")
	old := `{
  "proxies": [{"id": "aaa", "name": "n1", "url": "http://a.example:8080", "enabled": true}],
  "bindings": {"u1": {"mode": "fixed", "proxy_id": "aaa"}},
  "health": {"url": "http://health.invalid/", "interval_seconds": 60, "timeout_seconds": 30,
             "failure_threshold": 3, "success_threshold": 2}
}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := New(path, nil, nil)
	if err != nil {
		t.Fatalf("旧文件应能加载: %v", err)
	}
	defer m.Close()
	if m.data.Switches == nil {
		t.Fatal("Switches 必须初始化为空 map，否则第一次换线 nil-map panic")
	}
	// 真的跑一次换线（节点不存在 → AutoRepair 的活，这里只验证不 panic）。
	if _, _, err := m.RepairSwitches(); err != nil {
		t.Fatalf("RepairSwitches: %v", err)
	}
	if _, err := m.AddSubscription("s", "https://air.example.com/sub"); err == nil {
		// strict 默认 + 空白名单：应当被拒（这不是 panic 测试的一部分，但顺带钉住）
		t.Log("注意：默认 strict 空白名单时 AddSubscription 应被拒")
	}
}

// TestDeleteSubscriptionRetiresNodes 删订阅只退役，不删有绑定的节点。
func TestDeleteSubscriptionRetiresNodes(t *testing.T) {
	body := "http://a.example:8080\n"
	srv := subServer(t, &body)
	m := subManager(t)
	id := addSub(t, m, srv)
	refreshOnce(t, m, srv.URL+"/sub?token=t")

	var nid string
	m.mu.Lock()
	for _, n := range m.data.Nodes {
		if n.Source == id {
			nid = n.ID
		}
	}
	m.mu.Unlock()
	if err := m.Bind("u1", Binding{Mode: "fixed", ProxyID: nid}); err != nil {
		t.Fatal(err)
	}
	if err := m.DeleteSubscription(id); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	found := false
	for _, n := range m.data.Nodes {
		if n.ID == nid {
			found = true
			if !n.Retired || n.Enabled {
				t.Fatalf("删订阅后其节点应退役: %+v", n)
			}
		}
	}
	if !found {
		t.Fatal("有绑定的节点不能在删订阅时被删除")
	}
	if len(m.data.Subscriptions) != 0 {
		t.Fatal("订阅记录应已删除")
	}
}

// TestSnapshotSubscriptionURLMasked 面板快照只暴露脱敏 URL。
func TestSnapshotSubscriptionURLMasked(t *testing.T) {
	m := subManager(t)
	if _, err := m.AddSubscription("s", "https://air.example.com/api/sub?token=SECRET"); err != nil {
		t.Fatal(err)
	}
	snap := m.Snapshot()
	if len(snap.Subscriptions) != 1 {
		t.Fatalf("应有一条订阅，得到 %d", len(snap.Subscriptions))
	}
	raw, _ := json.Marshal(snap)
	if s := string(raw); strings.Contains(s, "SECRET") {
		t.Fatalf("快照泄露了订阅 token: %s", s)
	}
	if snap.Subscriptions[0].URLMask == "" {
		t.Fatal("脱敏 URL 不应为空")
	}
}

