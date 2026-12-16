package panel

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// TestPackagesCacheAndConcurrency /panel/api/packages 的服务端短缓存 + 并发上限：
// 首次请求实时查上游；TTL 内二次请求命中缓存不再打上游；?refresh=1 绕过并刷新缓存；
// TTL 过期重新聚合；账号列表变化（增删号）使缓存失效；并发查询不超过 packagesConcurrency。
func TestPackagesCacheAndConcurrency(t *testing.T) {
	oldTTL, oldConc := packagesCacheTTL, packagesConcurrency
	packagesCacheTTL, packagesConcurrency = 90*time.Second, 3
	t.Cleanup(func() { packagesCacheTTL, packagesConcurrency = oldTTL, oldConc })

	var calls atomic.Int32
	var inFlight, maxInFlight atomic.Int32
	up := &upstream.Client{
		HTTP: &http.Client{Transport: fakeRoundTripper(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			n := inFlight.Add(1)
			for {
				m := maxInFlight.Load()
				if n <= m || maxInFlight.CompareAndSwap(m, n) {
					break
				}
			}
			time.Sleep(15 * time.Millisecond)
			inFlight.Add(-1)
			body := `{"code":0,"data":{"Response":{"Data":{"Accounts":[` +
				`{"PackageName":"gift","CycleCapacitySize":100,"CycleCapacityRemain":80,"CycleCapacityUsed":20}` +
				`]}}}}`
			return &http.Response{StatusCode: 200,
				Header: http.Header{"Content-Type": []string{"application/json"}},
				Body:   io.NopCloser(strings.NewReader(body))}, nil
		})},
		ChatBaseCN:    "https://cn.example",
		BillingBaseCN: "https://cn.example",
	}
	p := pool.New("")
	for _, uid := range []string{"u1", "u2", "u3", "u4", "u5", "u6", "u7"} {
		p.Add(&auth.Auth{UID: uid, AccessToken: "at-" + uid, ExpiresAt: 9999999999, Domain: "www.workbuddy.cn"})
	}
	pn := New(Config{Version: "test", APIKey: "k", Pool: p, Upstream: up})

	get := func(query string) (int, bool, int, []packageRow) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/panel/api/packages"+query, nil)
		req.Header.Set("Authorization", "Bearer k")
		pn.ServeHTTP(rec, req)
		var resp struct {
			Accounts []packageRow `json:"accounts"`
			Cached   bool         `json:"cached"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		return rec.Code, resp.Cached, int(calls.Load()), resp.Accounts
	}

	code, cached, n1, rows := get("")
	if code != 200 || cached || n1 != 7 || len(rows) != 7 {
		t.Fatalf("首次请求: code=%d cached=%v calls=%d rows=%d", code, cached, n1, len(rows))
	}
	if maxInFlight.Load() > 3 {
		t.Fatalf("并发超过上限：max=%d want<=3", maxInFlight.Load())
	}
	if rows[0].Remain != 80 || rows[0].Plan == "" {
		t.Fatalf("行数据不完整: %+v", rows[0])
	}
	// TTL 内二次请求：命中缓存，不再打上游。
	if code, cached, n2, _ := get(""); code != 200 || !cached || n2 != n1 {
		t.Fatalf("TTL 内二次请求应命中缓存: code=%d cached=%v calls=%d want=%d", code, cached, n2, n1)
	}
	// ?refresh=1 绕过缓存并刷新。
	if code, cached, n3, _ := get("?refresh=1"); code != 200 || cached || n3 != n1+7 {
		t.Fatalf("refresh=1 应绕过缓存: code=%d cached=%v calls=%d want=%d", code, cached, n3, n1+7)
	}
	// 刷新后再次普通请求命中新缓存。
	if code, cached, n4, _ := get(""); code != 200 || !cached || n4 != n1+7 {
		t.Fatalf("refresh 后应命中缓存: code=%d cached=%v calls=%d", code, cached, n4)
	}
	// TTL 过期后重新聚合。
	pn.packagesMu.Lock()
	pn.packagesCacheAt = time.Now().Add(-2 * packagesCacheTTL)
	pn.packagesMu.Unlock()
	if code, cached, n5, _ := get(""); code != 200 || cached || n5 != n1+14 {
		t.Fatalf("TTL 过期应重新聚合: code=%d cached=%v calls=%d want=%d", code, cached, n5, n1+14)
	}
	// 账号列表变化（新增一个号）使缓存 key 失效（此时 8 个号 → 多打 8 次）。
	p.Add(&auth.Auth{UID: "u8", AccessToken: "at-u8", ExpiresAt: 9999999999, Domain: "www.workbuddy.cn"})
	if code, cached, n6, rows8 := get(""); code != 200 || cached || n6 != n1+14+8 || len(rows8) != 8 {
		t.Fatalf("账号增删应失效缓存: code=%d cached=%v calls=%d rows=%d", code, cached, n6, len(rows8))
	}
}
