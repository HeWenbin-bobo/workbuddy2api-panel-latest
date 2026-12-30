package panel

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/loginsite"
	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// loginPollState 为状态机测试构造最小真实 Pool + Upstream（全部指向本地 httptest）。
func loginPollPanel(t *testing.T, base string) *Panel {
	t.Helper()
	up := upstream.New()
	up.HTTP = http.DefaultClient
	up.ChatBaseCN = base
	up.BillingBaseCN = base
	up.ChatBaseGlobal = base
	up.BillingBaseGlobal = base
	withTestSite(t, base, loginsite.SiteCN)
	return New(Config{
		Pool:      pool.New(""),
		Upstream:  up,
		AuthDir:   t.TempDir(),
		ConfigPath: "",
	})
}

// TestLoginPoll12151ReusesIssuedToken 已签发 token 后取账号遇 12151：下轮 poll 必须复用缓存 token
// 重试 login/account，绝不重新请求 /auth/token（旧实现每轮重取 token 丢弃上次凭证，tokenCalls 会 >1）。
func TestLoginPoll12151ReusesIssuedToken(t *testing.T) {
	var tokenCalls, acctCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/v2/plugin/auth/token"):
			tokenCalls.Add(1)
			fmt.Fprint(w, `{"code":0,"msg":"ok","data":{"accessToken":"at-fixed-1","refreshToken":"rt-fixed-1","expiresIn":3600}}`)
		case strings.HasSuffix(r.URL.Path, "/v2/plugin/login/account"):
			n := acctCalls.Add(1)
			if r.Header.Get("Authorization") != "Bearer at-fixed-1" {
				t.Errorf("account 请求 Authorization=%q want Bearer at-fixed-1", r.Header.Get("Authorization"))
			}
			if n == 1 {
				fmt.Fprint(w, `{"code":12151,"msg":"account not ready yet"}`)
				return
			}
			fmt.Fprint(w, `{"code":0,"msg":"ok","data":{"uid":"u-12151-x","nickname":"测试12151"}}`)
		default:
			fmt.Fprint(w, `{"code":0,"msg":"ok","data":{}}`)
		}
	}))
	defer srv.Close()
	p := loginPollPanel(t, srv.URL)
	p.loginMu.Lock()
	p.logins["st12151"] = loginSession{created: time.Now(), realm: "cn", site: loginsite.SiteCN}
	p.loginMu.Unlock()

	// 第一次：token 签发 + account 12151 → done=false，会话保留且 tok 已缓存。
	rec1 := httptest.NewRecorder()
	p.loginPoll(rec1, httptest.NewRequest("GET", "/panel/api/login/poll?state=st12151", nil))
	if rec1.Code != http.StatusOK {
		t.Fatalf("poll1 code=%d body=%s", rec1.Code, rec1.Body.String())
	}
	var r1 map[string]any
	_ = json.Unmarshal(rec1.Body.Bytes(), &r1)
	if r1["done"] != false || r1["fatal"] == true {
		t.Fatalf("12151 应继续轮询而非完成/终态: %v", r1)
	}

	// 第二次：直接用缓存 token 重试 account 成功。
	rec2 := httptest.NewRecorder()
	p.loginPoll(rec2, httptest.NewRequest("GET", "/panel/api/login/poll?state=st12151", nil))
	var r2 map[string]any
	_ = json.Unmarshal(rec2.Body.Bytes(), &r2)
	if r2["done"] != true || r2["uid"] != "u-12151-x" {
		t.Fatalf("poll2 应成功入池: %v", r2)
	}
	if got := tokenCalls.Load(); got != 1 {
		t.Fatalf("auth/token 只应被请求 1 次（token 缓存复用），实际 %d 次", got)
	}
	if got := acctCalls.Load(); got != 2 {
		t.Fatalf("login/account 应请求 2 次，实际 %d 次", got)
	}
	// 成功后会话立即摘除，后续迟到 poll 返回 410 不再重取 token。
	rec3 := httptest.NewRecorder()
	p.loginPoll(rec3, httptest.NewRequest("GET", "/panel/api/login/poll?state=st12151", nil))
	if rec3.Code != http.StatusGone {
		t.Fatalf("成功后迟到 poll 应 410，实得 %d", rec3.Code)
	}
	if got := tokenCalls.Load(); got != 1 {
		t.Fatalf("迟到 poll 不应再请求 auth/token，tokenCalls=%d", got)
	}
}

// TestLoginPollTTLExpiryReturns410 超过 loginTTL 未完成的会话在 poll 入口即回收并返回 410
// （旧代码只在 loginStart 顺带清扫、loginPoll 根本不查 TTL，注释承诺的 410 从未兑现）。
func TestLoginPollTTLExpiryReturns410(t *testing.T) {
	p := New(Config{})
	p.logins = map[string]loginSession{
		"st-old": {created: time.Now().Add(-loginTTL - time.Minute), realm: "cn", site: loginsite.SiteCN},
	}
	rec := httptest.NewRecorder()
	p.loginPoll(rec, httptest.NewRequest("GET", "/panel/api/login/poll?state=st-old", nil))
	if rec.Code != http.StatusGone {
		t.Fatalf("过期 state 应返回 410，实得 %d body=%s", rec.Code, rec.Body.String())
	}
	if _, ok := p.logins["st-old"]; ok {
		t.Fatal("过期 state 应从 p.logins 清除")
	}
}

// TestLoginAccountCarriesDeviceToken login/account 取账号端点与 auth/state、auth/token 同源携带 X-Device-Token。
func TestLoginAccountCarriesDeviceToken(t *testing.T) {
	t.Setenv("CODEBUDDY_LOGIN_DEVICE_TOKEN", "v3:logintoken-fixture-0123456789")
	var accountDT atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/v2/plugin/auth/token"):
			fmt.Fprint(w, `{"code":0,"msg":"ok","data":{"accessToken":"at-dt-1","refreshToken":"rt-dt-1","expiresIn":3600}}`)
		case strings.HasSuffix(r.URL.Path, "/v2/plugin/login/account"):
			accountDT.Store(r.Header.Get("X-Device-Token"))
			fmt.Fprint(w, `{"code":0,"msg":"ok","data":{"uid":"u-dt-1","nickname":"DT"}}`)
		default:
			fmt.Fprint(w, `{"code":0,"msg":"ok","data":{}}`)
		}
	}))
	defer srv.Close()
	p := loginPollPanel(t, srv.URL)
	p.logins["stdt"] = loginSession{created: time.Now(), realm: "cn", site: loginsite.SiteCN}
	rec := httptest.NewRecorder()
	p.loginPoll(rec, httptest.NewRequest("GET", "/panel/api/login/poll?state=stdt", nil))
	if got, _ := accountDT.Load().(string); got != "v3:logintoken-fixture-0123456789" {
		t.Fatalf("login/account X-Device-Token=%q，未与登录令牌同源下发", got)
	}
}
