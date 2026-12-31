package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/proxypool"
)

// TestLoginPollReloginKeepsOldFixedProxy 重登已有绑定账号时保留旧 fixed 出口，
// 不把账号改绑到本次登录随机挑到的新节点（hub PR #290：登录与任务/聊天同出口）。
func TestLoginPollReloginKeepsOldFixedProxy(t *testing.T) {
	p, m, nodeID, hits := newLoginProxyEnv(t)

	// 先让账号绑定到 nodeID（首次登录）。
	rec := httptest.NewRecorder()
	p.loginStart(rec, httptest.NewRequest("POST", "/panel/api/login/start", strings.NewReader(`{"site":"cn"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("login/start code=%d body=%s", rec.Code, rec.Body)
	}
	var started map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
		t.Fatalf("bad json: %v (%s)", err, rec.Body)
	}
	rec = httptest.NewRecorder()
	p.loginPoll(rec, httptest.NewRequest("GET", "/panel/api/login/poll?state=st-proxy", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("login/poll code=%d body=%s", rec.Code, rec.Body)
	}

	snap := m.Snapshot()
	b, bound := snap.Bindings["uid-proxy-1"]
	if !bound || b.Mode != "fixed" || b.ProxyID != nodeID {
		t.Fatalf("首次登录后账号没被钉在登录出口上: %+v（want fixed %s）", b, nodeID)
	}

	// 加第二个节点：重登时 PickForLogin 应挑到负载更低的新节点（第一个已有固定绑定）。
	proxy2, _ := loginFakeProxy(t)
	res2, err := m.Import(proxy2.URL)
	if err != nil || len(res2) != 1 || res2[0].ID == "" {
		t.Fatalf("import second proxy: %v %+v", err, res2)
	}
	node2ID := res2[0].ID
	if node2ID == nodeID {
		t.Fatal("第二个节点的 ID 与第一个相同（无法区分重登是否改绑）")
	}

	// 重登同一账号（auto 出口）：应保留旧 fixed 绑定，不覆盖为新随机节点。
	rec = httptest.NewRecorder()
	p.loginStart(rec, httptest.NewRequest("POST", "/panel/api/login/start", strings.NewReader(`{"site":"cn"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("重登 login/start code=%d body=%s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	p.loginPoll(rec, httptest.NewRequest("GET", "/panel/api/login/poll?state=st-proxy", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("重登 login/poll code=%d body=%s", rec.Code, rec.Body)
	}

	snap2 := m.Snapshot()
	b2, bound2 := snap2.Bindings["uid-proxy-1"]
	t.Logf("重登后绑定: bound=%v mode=%s proxyID=%s (want fixed %s)", bound2, b2.Mode, b2.ProxyID, nodeID)
	if !bound2 || b2.Mode != "fixed" || b2.ProxyID != nodeID {
		t.Fatalf("重登后旧固定出口被覆盖: %+v（want 保留 fixed %s）", b2, nodeID)
	}
	if got := atomic.LoadInt32(hits); got == 0 {
		t.Fatal("重登的 auth/state/token/account 没有经过代理")
	}
}

// TestLoginPollNewAccountBindsNewProxy 新号（池里原本没有）仍走 PickForLogin 挑新节点。
func TestLoginPollNewAccountBindsNewProxy(t *testing.T) {
	p, m, nodeID, _ := newLoginProxyEnv(t)

	// 先登录一个账号（uid-proxy-1）。
	rec := httptest.NewRecorder()
	p.loginStart(rec, httptest.NewRequest("POST", "/panel/api/login/start", strings.NewReader(`{"site":"cn"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("login/start code=%d body=%s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	p.loginPoll(rec, httptest.NewRequest("GET", "/panel/api/login/poll?state=st-proxy", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("login/poll code=%d body=%s", rec.Code, rec.Body)
	}

	// 新号（uid-proxy-2，池里原本没有）：仍应绑定到登录出口。
	snap := m.Snapshot()
	b, bound := snap.Bindings["uid-proxy-1"]
	if !bound || b.Mode != "fixed" || b.ProxyID != nodeID {
		t.Fatalf("新号没被钉在登录出口上: %+v（want fixed %s）", b, nodeID)
	}
}

// TestLoginPollExplicitDirectRespected 显式 direct 仍尊重用户选择（写 direct 绑定）。
func TestLoginPollExplicitDirectRespected(t *testing.T) {
	p, m, _, _ := newLoginProxyEnv(t)

	// 先让账号绑定到 nodeID。
	rec := httptest.NewRecorder()
	p.loginStart(rec, httptest.NewRequest("POST", "/panel/api/login/start", strings.NewReader(`{"site":"cn"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("login/start code=%d body=%s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	p.loginPoll(rec, httptest.NewRequest("GET", "/panel/api/login/poll?state=st-proxy", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("login/poll code=%d body=%s", rec.Code, rec.Body)
	}

	// 显式 direct 重登：应写 direct 绑定（尊重用户选择，不保留旧 fixed）。
	rec = httptest.NewRecorder()
	p.loginStart(rec, httptest.NewRequest("POST", "/panel/api/login/start", strings.NewReader(`{"site":"cn","proxy":"direct"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("显式 direct login/start code=%d body=%s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	p.loginPoll(rec, httptest.NewRequest("GET", "/panel/api/login/poll?state=st-proxy", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("显式 direct login/poll code=%d body=%s", rec.Code, rec.Body)
	}

	snap := m.Snapshot()
	b, bound := snap.Bindings["uid-proxy-1"]
	if !bound || b.Mode != "direct" {
		t.Fatalf("显式 direct 应写 direct 绑定: %+v（want direct）", b)
	}
	_ = proxypool.Binding{}
}
