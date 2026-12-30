package server

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// 本文件钉住「12153 域级连坐止损与现有 hold401 同源、无平行状态」的安全契约：
//   - 铁证（revoked / refresh_token_expired）直禁也喂 hold401：命中后立即停止当前请求换号轮转，
//     不再把下一个健康号送进 401/12153；可用号 ≤1 时不触发域暂停；
//   - 裸 invalid_grant 不是吊销铁证（PR #277）：走 VerifySessionByRefresh 求证，不在 chat 分支一击永禁；
//   - 预刷新 ErrSessionDead 且 AT 不可用直禁也喂同一 hold401；
//   - 绝不另调 pool.SetRealmHold 覆盖既有 HoldsActive 回调。

func TestRevoked12153TriggersHold401AndStopsRotation(t *testing.T) {
	var chatCalls atomic.Int32
	up := &upstream.Client{
		HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			chatCalls.Add(1)
			return &http.Response{StatusCode: 401, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"code":12153,"msg":"invalid_grant: refresh token revoked"}`))}, nil
		})},
		ChatBaseCN: "https://fake.example", BillingBaseCN: "https://fake.example",
	}
	p := testPoolWith(
		&auth.Auth{UID: "rv-a", AccessToken: "at-a", RefreshToken: "rt-a", ExpiresAt: 9999999999},
		&auth.Auth{UID: "rv-b", AccessToken: "at-b", RefreshToken: "rt-b", ExpiresAt: 9999999999},
		&auth.Auth{UID: "rv-c", AccessToken: "at-c", RefreshToken: "rt-c", ExpiresAt: 9999999999},
	)
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 3})
	p.SetRealmHold(h.HoldsActive)

	rec := doFallbackChat(h, "deepseek-v4.1-flash")
	if got := chatCalls.Load(); got != 1 {
		t.Fatalf("revoked 铁证触发 hold401 后本请求必须立即停手，chat 上游调用=%d want 1", got)
	}
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Get("Retry-After") == "" ||
		!strings.Contains(rec.Body.String(), "realm_auth_hold") {
		t.Fatalf("触发暂停的请求本身也应 503 realm_auth_hold + Retry-After: code=%d retry=%q body=%s",
			rec.Code, rec.Header().Get("Retry-After"), rec.Body.String())
	}
	// 触发号已禁用，其余号绝不能被连带禁用（只暂停派发）。
	disabledCount := 0
	for _, uid := range []string{"rv-a", "rv-b", "rv-c"} {
		if st, ok := p.Status(uid); ok && st.Disabled {
			disabledCount++
		}
	}
	if disabledCount != 1 {
		t.Fatalf("只有触发铁证的 1 个号应被禁用，实际禁用 %d 个", disabledCount)
	}
	if d := h.hold401.remaining("cn"); d <= 0 {
		t.Fatal("revoked 铁证在 3 号池应触发 hold401 域暂停")
	}
	snap := h.HoldsSnapshot()
	if len(snap) != 1 || snap[0].Kind != "gateway401" || snap[0].Realm != "cn" {
		t.Fatalf("HoldsSnapshot 应走 gateway401 同源视图: %+v", snap)
	}
	// 暂停期内后续请求零上游调用；手动 ReleaseHold 恢复。
	doFallbackChat(h, "deepseek-v4.1-flash")
	if got := chatCalls.Load(); got != 1 {
		t.Fatalf("暂停期内后续请求不应再打上游，calls=%d", got)
	}
	if !h.ReleaseHold("cn", "gateway401") {
		t.Fatal("ReleaseHold 应解除 gateway401 暂停")
	}
}

func TestRevoked12153SingleAccountNoDomainHold(t *testing.T) {
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		return 401, `{"code":12153,"msg":"refresh token expired"}`, false
	})
	p := testPoolWith(&auth.Auth{UID: "rv-solo", AccessToken: "at-s", RefreshToken: "rt-s", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 3})
	p.SetRealmHold(h.HoldsActive)
	doFallbackChat(h, "deepseek-v4.1-flash")
	st, _ := p.Status("rv-solo")
	if !st.Disabled {
		t.Fatal("单号池触发号自身仍应按铁证禁用")
	}
	if h.hold401.remaining("cn") != 0 {
		t.Fatal("单号池（可用号 ≤1）没有其余号要保护，不应触发域暂停")
	}
}

func TestBareInvalidGrantDoesNotHardDisable(t *testing.T) {
	// chat 回 12153 + 裸 invalid_grant，refresh 回 200 → 会话仍活，不得一击 Disable。
	var chatHits atomic.Int32
	up := &upstream.Client{
		HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.Contains(r.URL.Path, "refresh") {
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}},
					Body: io.NopCloser(strings.NewReader(`{"code":0,"data":{"accessToken":"at-new","refreshToken":"rt-new","expiresIn":3600}}`))}, nil
			}
			chatHits.Add(1)
			return &http.Response{StatusCode: 401, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"code":12153,"msg":"invalid_grant"}`))}, nil
		})},
		ChatBaseCN: "https://fake.example", BillingBaseCN: "https://fake.example",
	}
	p := testPoolWith(&auth.Auth{UID: "ig-1", AccessToken: "at1", RefreshToken: "rt1", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 1})
	doFallbackChat(h, "deepseek-v4.1-flash")
	st, _ := p.Status("ig-1")
	if st.Disabled {
		t.Fatal("裸 invalid_grant 且 refresh 成功时不应被硬禁用")
	}
	if st.SessionDeadFails != 0 {
		t.Fatalf("refresh 求证 Alive 后 session dead 计数应清零，实得 %d", st.SessionDeadFails)
	}
}

func TestApplyErrorPolicyBareInvalidGrantVerifiesBeforeDisable(t *testing.T) {
	// 直接走 applyErrorPolicy：裸 invalid_grant 必须进入 VerifySessionByRefresh（mock refresh 判死）
	// 而不是一击 Disable（单池 1 号需连续阈值才禁，且只记 1 次 session_dead）。
	refreshHits := 0
	up := &upstream.Client{
		HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			refreshHits++
			return &http.Response{StatusCode: 400, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"error":"invalid_grant"}`))}, nil
		})},
		ChatBaseCN: "https://fake.example", BillingBaseCN: "https://fake.example",
	}
	p := testPoolWith(&auth.Auth{UID: "ig-direct", AccessToken: "at1", RefreshToken: "rt1", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 1})
	h.applyErrorPolicy("ig-direct", upstream.ErrSessionDead, `{"code":12153,"msg":"invalid_grant"}`, "m", nil)
	st, _ := p.Status("ig-direct")
	if refreshHits != 1 {
		t.Fatalf("裸 invalid_grant 应先走一次 refresh 求证，refreshHits=%d", refreshHits)
	}
	if st.Disabled || st.SessionDeadFails != 1 {
		t.Fatalf("首次判死应记 1 次阈值而不一击禁用，got disabled=%v fails=%d", st.Disabled, st.SessionDeadFails)
	}
}

func TestRevokedHoldRespectsAuthHoldSwitch(t *testing.T) {
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		return 401, `{"code":12153,"msg":"refresh token revoked"}`, false
	})
	p := testPoolWith(
		&auth.Auth{UID: "sw-1", AccessToken: "at-a", RefreshToken: "rt-a", ExpiresAt: 9999999999},
		&auth.Auth{UID: "sw-2", AccessToken: "at-b", RefreshToken: "rt-b", ExpiresAt: 9999999999},
	)
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 3})
	h.SetHolds(false, true, time.Minute) // 关掉 401 连坐开关
	p.SetRealmHold(h.HoldsActive)
	for i := 0; i < 3; i++ {
		_ = doFallbackChat(h, "deepseek-v4.1-flash")
	}
	if h.hold401.remaining("cn") != 0 || len(h.HoldsSnapshot()) != 0 {
		t.Fatal("auth_hold_enabled=false 时 revoked 铁证也不应触发域暂停或残留可展示的域暂停")
	}
}
