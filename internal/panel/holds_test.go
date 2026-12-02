// holds_test.go 面板「派发暂停」卡片与「恢复派发」按钮的接线：
// overview 透出 holds、POST /panel/api/holds/release 落到注入的恢复函数上、
// 未知 realm/kind 一律 400（默认拒绝，不静默当成「全解」）。
package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
)

func TestOverviewExposesHolds(t *testing.T) {
	p := pool.New("")
	p.Add(&auth.Auth{UID: "u1", Nickname: "A", AccessToken: "at1"})
	pn := New(Config{Version: "test", Pool: p})
	read := func() []HoldView {
		rec := httptest.NewRecorder()
		pn.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/panel/api/overview", nil))
		if rec.Code != 200 {
			t.Fatalf("overview code=%d", rec.Code)
		}
		var d struct {
			Holds []HoldView `json:"holds"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		return d.Holds
	}
	if got := read(); len(got) != 0 {
		t.Fatalf("未注入/无暂停时 holds 应为空，得到 %+v", got)
	}
	pn.SetHolds(func() []HoldView {
		return []HoldView{{Realm: "cn", Kind: "gateway401", Label: "401 连坐", RemainingSec: 600, Streak: 2}}
	}, func(string, string) bool { return true })
	got := read()
	if len(got) != 1 || got[0].Realm != "cn" || got[0].Kind != "gateway401" || got[0].RemainingSec != 600 {
		t.Fatalf("holds = %+v want 一行 cn/gateway401/600s", got)
	}
}

func TestReleaseHoldEndpoint(t *testing.T) {
	pn := New(Config{Version: "test"})
	var gotRealm, gotKind string
	pn.SetHolds(func() []HoldView { return nil }, func(realm, kind string) bool {
		gotRealm, gotKind = realm, kind
		return true
	})
	call := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		pn.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/panel/api/holds/release", strings.NewReader(body)))
		return rec
	}
	rec := call(`{"realm":"cn","kind":"gateway401"}`)
	if rec.Code != 200 || gotRealm != "cn" || gotKind != "gateway401" {
		t.Fatalf("release code=%d realm=%q kind=%q body=%s", rec.Code, gotRealm, gotKind, rec.Body)
	}
	var d struct {
		OK       bool `json:"ok"`
		Released bool `json:"released"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil || !d.OK || !d.Released {
		t.Fatalf("release 响应 = %s", rec.Body)
	}
	// kind 省略 = 两类都解（服务端归一成空串交给 ReleaseHold）。
	call(`{"realm":"global"}`)
	if gotRealm != "global" || gotKind != "" {
		t.Fatalf("省略 kind 应透传空串，realm=%q kind=%q", gotRealm, gotKind)
	}
	// 默认拒绝：未知 realm / kind 一律 400，且不得触达恢复函数。
	gotRealm, gotKind = "", ""
	for _, body := range []string{
		`{"realm":"","kind":"gateway401"}`,
		`{"realm":"eu","kind":"gateway401"}`,
		`{"realm":"cn","kind":"bogus"}`,
		`not json`,
	} {
		if rec := call(body); rec.Code != 400 {
			t.Fatalf("body=%s code=%d want 400", body, rec.Code)
		}
	}
	if gotRealm != "" || gotKind != "" {
		t.Fatalf("非法请求不得触达恢复函数，realm=%q kind=%q", gotRealm, gotKind)
	}
}

// 未注入（裸面板/测试路径）→ 501，不是静默成功。
func TestReleaseHoldNotConfigured(t *testing.T) {
	pn := New(Config{Version: "test"})
	rec := httptest.NewRecorder()
	pn.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/panel/api/holds/release",
		strings.NewReader(`{"realm":"cn"}`)))
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("未注入时 code=%d want 501", rec.Code)
	}
}
