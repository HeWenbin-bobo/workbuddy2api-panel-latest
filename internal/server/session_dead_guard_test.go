package server

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// 本组测试钉住「非铁证业务 12153 先 refresh 求证 + 连续阈值才禁用」：
// 与 AGENTS.md「12153 会话失效需连续 3 次才禁用（中间任何一次 refresh 成功即 ClearSessionDead 清零）」
// 保持一致，且复用网关 401 的 gw401 5s 合并窗避免并发波一次打满阈值。
// 借鉴 justin0406/workbuddy2api-hub bbdc326（业务 12153 先 refresh 求证再定禁用）。

func TestBusiness12153RefreshAliveNotDisabled(t *testing.T) {
	// chat 回 12153，refresh 回 200 正常轮换令牌 → 会话实际存活，绝不能禁用。
	up := &upstream.Client{
		HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.Contains(r.URL.Path, "refresh") {
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}},
					Body: io.NopCloser(strings.NewReader(`{"code":0,"data":{"accessToken":"at-new","refreshToken":"rt-new","expiresIn":3600}}`))}, nil
			}
			return &http.Response{StatusCode: 401, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"code":12153,"msg":"Offline user session not found"}`))}, nil
		})},
		ChatBaseCN: "https://fake.example", BillingBaseCN: "https://fake.example",
	}
	p := testPoolWith(&auth.Auth{UID: "u-alive-12153", AccessToken: "at1", RefreshToken: "rt1", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 1})
	rec := doFallbackChat(h, "glm-5.2")
	_ = rec
	st, _ := p.Status("u-alive-12153")
	if st.Disabled || st.SessionDeadFails != 0 {
		t.Fatalf("refresh 成功时应清零不禁用，实得 disabled=%v fails=%d", st.Disabled, st.SessionDeadFails)
	}
}

func TestBusiness12153RevokedDisablesImmediately(t *testing.T) {
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		return 401, `{"code":12153,"msg":"invalid_grant: refresh token revoked"}`, false
	})
	p := testPoolWith(&auth.Auth{UID: "u-revoked-12153", AccessToken: "at1", RefreshToken: "rt1", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 1})
	doFallbackChat(h, "glm-5.2")
	st, _ := p.Status("u-revoked-12153")
	if !st.Disabled {
		t.Fatalf("明确 revoked/invalid_grant 铁证应立即禁用，实得 %+v", st)
	}
}

func TestBusiness12153VerifiedDeadNeedsThreshold(t *testing.T) {
	newUp := func() *upstream.Client {
		return &upstream.Client{
			HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				// chat 与 refresh 都明确回 401 12153（非 revoked/invalid_grant 字样）
				return &http.Response{StatusCode: 401, Header: http.Header{"Content-Type": []string{"application/json"}},
					Body: io.NopCloser(strings.NewReader(`{"code":12153,"msg":"Offline user session not found"}`))}, nil
			})},
			ChatBaseCN: "https://fake.example", BillingBaseCN: "https://fake.example",
		}
	}
	// 首次失败：refresh 也判死，但未达连续阈值，不得禁用（旧代码一击 Disable 必红）。
	p1 := testPoolWith(&auth.Auth{UID: "u-first-12153", AccessToken: "at1", RefreshToken: "rt1", ExpiresAt: 9999999999})
	h1 := NewHandler(Config{Pool: p1, Upstream: newUp(), MaxRotate: 1})
	doFallbackChat(h1, "glm-5.2")
	st1, _ := p1.Status("u-first-12153")
	if st1.Disabled || st1.SessionDeadFails != 1 {
		t.Fatalf("首次非铁证 12153 不应一击禁用，应计 1 次：disabled=%v fails=%d", st1.Disabled, st1.SessionDeadFails)
	}
	// 已达阈值边界（预置 2 次历史计数）后第 3 次失败 → 达阈禁用。
	p2 := testPoolWith(&auth.Auth{UID: "u-thresh-12153", AccessToken: "at1", RefreshToken: "rt1", ExpiresAt: 9999999999})
	p2.NoteSessionDeadWith("u-thresh-12153", "历史第 1 次")
	p2.NoteSessionDeadWith("u-thresh-12153", "历史第 2 次")
	h2 := NewHandler(Config{Pool: p2, Upstream: newUp(), MaxRotate: 1})
	doFallbackChat(h2, "glm-5.2")
	st2, _ := p2.Status("u-thresh-12153")
	if !st2.Disabled {
		t.Fatalf("连续 3 次 refresh 判死应达阈禁用，实得 %+v", st2)
	}
}
