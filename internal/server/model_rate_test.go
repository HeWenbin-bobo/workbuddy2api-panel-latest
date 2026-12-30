package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

func assertModelCooling(t *testing.T, p *pool.Pool, uid, model string, duration time.Duration) {
	t.Helper()
	s, _ := p.Status(uid)
	if s.Cooling || len(s.RateLimitedModels) != 1 || s.RateLimitedModels[0].Model != model {
		t.Fatalf("expected only %s cooling, status=%+v", model, s)
	}
	remaining := time.Until(s.RateLimitedModels[0].Until)
	if remaining <= duration-3*time.Second || remaining > duration+time.Second {
		t.Fatalf("model cooldown=%s want ~%s", remaining, duration)
	}
}

func TestSoftRatePolicyIsolatesEveryResponseForm(t *testing.T) {
	reset := time.Now().Add(20 * time.Minute).In(upstream.SoftRateResetLoc()).Format("2006-01-02 15:04:05")
	for _, tc := range []struct {
		name, body string
		retry      time.Duration
		want       time.Duration
	}{
		{"plain429", `{"msg":"rate limit"}`, 0, time.Minute},
		{"6004WithoutReset", `{"code":6004,"msg":"model usage limit exceeded"}`, 0, time.Minute},
		{"retryAfter", `{"msg":"rate limit"}`, 5 * time.Minute, 5 * time.Minute},
		{"non6004Reset", `{"code":11140,"msg":"将在 ` + reset + ` UTC+8 重置"}`, time.Minute, 20 * time.Minute},
		{"6004Reset", `{"code":6004,"msg":"将在 ` + reset + ` UTC+8 重置"}`, 0, 20 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testPoolWith(&auth.Auth{UID: "u1"})
			h := NewHandler(Config{Pool: p, SoftCooldown: time.Minute})
			h.applyErrorPolicy("u1", upstream.ErrSoftRate, tc.body, "kimi-k3.1-pro", &upstream.Error{RetryAfter: tc.retry})
			assertModelCooling(t, p, "u1", "kimi-k3.1-pro", tc.want)
			if p.PickByUIDForModel("u1", "deepseek-v4.1-flash") == nil {
				t.Fatal("unrelated model must remain selectable through sticky path")
			}
			if p.PickExcludingForModel(nil, "kimi-k3.1-pro") != nil {
				t.Fatal("fallback must not bypass model cooldown")
			}
			// 冷却期间的同模型请求必须本地返回 429，不能误报不存在或访问上游。
			if !upstream.IsModelRateLimit(tc.body) {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"kimi-k3.1-pro","messages":[]}`)))
				if rec.Code != http.StatusTooManyRequests {
					t.Fatalf("cooled model status=%d body=%s", rec.Code, rec.Body)
				}
			}
		})
	}
}

func TestChatKimiRateLimitStillAllowsDeepSeekSameAccount(t *testing.T) {
	calls := 0
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		calls++
		if calls == 1 {
			return 429, `{"msg":"rate limit"}`, false
		}
		return 200, sseOK, true
	})
	p := testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up, SoftCooldown: time.Minute})
	chat := func(model string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"`+model+`","messages":[]}`)))
		return rec.Code
	}
	if code := chat("cn:kimi-k3.1-pro"); code != 429 {
		t.Fatalf("first status=%d", code)
	}
	if code := chat("kimi-k3.1-pro"); code != 429 {
		t.Fatalf("cooled model status=%d", code)
	}
	if calls != 1 {
		t.Fatal("cooled model must not issue another upstream call")
	}
	if code := chat("deepseek-v4.1-flash"); code != 200 {
		t.Fatalf("other model status=%d", code)
	}
	if calls != 2 {
		t.Fatalf("upstream calls=%d", calls)
	}
	assertModelCooling(t, p, "u1", "kimi-k3.1-pro", time.Minute)
}

// TestSoftRateModelBlock429CarriesRetryAfter 普通模型限流（非 6004 配额）全池冷却时，
// 429 必须带标准 Retry-After（借鉴 TraeWorkAssistant#289）：没有这个头，Agent CLI 等
// 标准客户端只按 429 状态码 1s 级重试，把本地冷却放大成重试风暴。头上限 maxRetryAfterSec
// （600s），不把整段冷却原样报给不设上限的客户端。
func TestSoftRateModelBlock429CarriesRetryAfter(t *testing.T) {
	for _, tc := range []struct {
		name     string
		cooldown time.Duration
		want     string
	}{
		{"short cooldown 报剩余秒数", 2 * time.Minute, "120"},
		{"long cooldown 封顶 600", 30 * time.Minute, "600"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at-u1", ExpiresAt: 9999999999})
			p.CooldownSoftForModel("u1", tc.cooldown, time.Time{}, "glm-5.2", "429 model rate limit: rate limit")
			up := newFakeUpstream(t, func(string) (int, string, bool) {
				t.Errorf("全池模型限流冷却时不应打上游")
				return 500, "", false
			})
			h := NewHandler(Config{Pool: p, Upstream: up})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
				strings.NewReader(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`)))
			if rec.Code != http.StatusTooManyRequests {
				t.Fatalf("code=%d body=%s (want 429)", rec.Code, rec.Body)
			}
			if got := rec.Header().Get("Retry-After"); got != tc.want {
				t.Errorf("Retry-After=%q want %q", got, tc.want)
			}
		})
	}
}

// TestModelPoolLimit14024CoolsModelOnly 14024（UsageLimitExceededModelPool）只冷却该账号的
// 这个模型，同账号其他模型照常可选；带重置文案时对齐墙钟。
func TestModelPoolLimit14024CoolsModelOnly(t *testing.T) {
	p := testPoolWith(&auth.Auth{UID: "u1"})
	h := NewHandler(Config{Pool: p, SoftCooldown: time.Minute})
	h.applyErrorPolicy("u1", upstream.ErrSoftRate, `{"code":14024,"msg":"model pool limit"}`, "claude-sonnet-4.6", nil)
	assertModelCooling(t, p, "u1", "claude-sonnet-4.6", time.Minute)
	if p.PickByUIDForModel("u1", "deepseek-v4.1-flash") == nil {
		t.Fatal("14024 只锁该模型，同账号其他模型必须仍可选")
	}

	reset := time.Now().Add(20 * time.Minute).In(upstream.SoftRateResetLoc()).Format("2006-01-02 15:04:05")
	p2 := testPoolWith(&auth.Auth{UID: "u2"})
	h2 := NewHandler(Config{Pool: p2, SoftCooldown: time.Minute})
	h2.applyErrorPolicy("u2", upstream.ErrSoftRate, `{"code":14024,"msg":"将在 `+reset+` UTC+8 重置"}`, "claude-sonnet-4.6", nil)
	assertModelCooling(t, p2, "u2", "claude-sonnet-4.6", 20*time.Minute)
}

// TestModelQuotaCodePreserves14024 14024 全池模型配额冷却时 error.code 必须如实透出 14024，
// 不能被 modelQuotaCode 兜底谎报成 6004；同时 HasBusinessCode 不得把 140240 误配成 14024。
func TestModelQuotaCodePreserves14024(t *testing.T) {
	if got := modelQuotaCode(`{"code":14024,"msg":"model pool limit"}`); got != 14024 {
		t.Fatalf("14024 被谎报为 %d", got)
	}
	if got := modelQuotaCode(`{"code":"14024"}`); got != 14024 {
		t.Fatalf("字符串 14024 被谎报为 %d", got)
	}
	if got := modelQuotaCode(`{"code":6004}`); got != 6004 {
		t.Fatalf("6004=%d", got)
	}
	if got := modelQuotaCode(`{"code":6000}`); got != 6000 {
		t.Fatalf("6000=%d", got)
	}
	if got := modelQuotaCode(`{"code":60040}`); got != 6004 {
		t.Fatalf("非配额码兜底应为 6004，实际 %d", got)
	}
}
