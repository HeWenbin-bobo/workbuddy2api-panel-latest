// hub #720：429 响应除 Retry-After 外还带两个绝对恢复时刻头
// （X-RateLimit-Reset epoch 秒 + X-RateLimit-Reset-At ISO-8601 UTC）。
// 拿不到可用时刻时不发——错的恢复时刻比没有更糟。
package server

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// 全池该模型被 6004 用量配额挡住：429 + 重置头（epoch 与 ISO 同源、同一时刻）。
func TestRateLimitResetHeadersOnModelQuota429(t *testing.T) {
	reset := time.Now().Add(2 * time.Hour).Unix()
	up := newFakeUpstream(t, func(authz string) (int, string, bool) {
		return 200, `data: {"choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4,"quota":{"model":"glm-5.2","percent":95,"reset_at":"` + strconv.FormatInt(reset, 10) + `","shared_models":[]}}}` + "\n\ndata: [DONE]\n\n", false
	})
	p := testPoolWith(&auth.Auth{UID: "q1", AccessToken: "at-q1", ExpiresAt: 9999999999})
	p.SetModelQuotaSkipPercent(90)
	h := NewHandler(Config{Pool: p, Upstream: up})

	body := `{"model":"glm-5.2","stream":true,"messages":[{"role":"user","content":"hi"}]}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("首发 code=%d body=%s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("停车后 code=%d body=%s (want 429)", rec.Code, rec.Body)
	}
	if got := rec.Header().Get("X-RateLimit-Reset"); got == "" {
		t.Fatalf("429 缺 X-RateLimit-Reset；headers=%v", rec.Header())
	}
	if got := rec.Header().Get("X-RateLimit-Reset-At"); got == "" || !strings.HasSuffix(got, "Z") {
		t.Fatalf("429 缺 X-RateLimit-Reset-At（ISO-8601 UTC）；headers=%v", rec.Header())
	}
}

// 无确定重置时刻的 429（池满在途 pool_busy）：不发重置头，也不拿 now+猜一个。
func TestRateLimitResetHeadersAbsentWhenNoResetTime(t *testing.T) {
	// 直接验证 setRateLimitResetHeaders 的「无时刻不发」契约即可（池满路径的 429 本身
	// 已有 busy_test 覆盖；这里钉住不凑数的判据）。
	rec := httptest.NewRecorder()
	setRateLimitResetHeaders(rec, time.Time{})
	if rec.Header().Get("X-RateLimit-Reset") != "" || rec.Header().Get("X-RateLimit-Reset-At") != "" {
		t.Fatalf("零值时刻不应发头：%v", rec.Header())
	}
	rec = httptest.NewRecorder()
	setRateLimitResetHeaders(rec, time.Now().Add(-time.Minute))
	if rec.Header().Get("X-RateLimit-Reset") != "" {
		t.Fatalf("过去时刻不应发头：%v", rec.Header())
	}
	rec = httptest.NewRecorder()
	until := time.Now().Add(30 * time.Minute).UTC().Truncate(time.Second)
	setRateLimitResetHeaders(rec, until)
	if rec.Header().Get("X-RateLimit-Reset") == "" || rec.Header().Get("X-RateLimit-Reset-At") == "" {
		t.Fatalf("未来时刻应发两个头：%v", rec.Header())
	}
}
