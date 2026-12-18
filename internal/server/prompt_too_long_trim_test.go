// 对照 hub context_budget.py：11115「prompt is too long」先裁掉一半估算历史、同号
// 重试一次；仍超限才把上游原文透传回 400。裁完的历史只丢整轮（tool 配对不切坏）。
package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

func TestPromptTooLongTrimsAndRetriesOnce(t *testing.T) {
	var calls atomic.Int32
	up := newFakeUpstream(t, func(authz string) (int, string, bool) {
		n := calls.Add(1)
		if n == 1 {
			return http.StatusBadRequest, `{"code":11115,"msg":"prompt is too long: 300000 tokens > 200000 maximum"}`, false
		}
		return http.StatusOK, `data: {"choices":[{"index":0,"delta":{"content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}` + "\n\ndata: [DONE]\n\n", true
	})
	p := testPoolWith(&auth.Auth{UID: "p1", AccessToken: "at-p1", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up})

	// 两轮历史：第一轮足够长（估算 > 目标的一半），裁掉后落进 before/2。
	longText := strings.Repeat("a", 4000)
	body := `{"model":"glm-5.2","stream":true,"messages":[` +
		`{"role":"user","content":"` + longText + `"},` +
		`{"role":"assistant","content":"ok"},` +
		`{"role":"user","content":"hi"}]}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s (want 200 after trim retry)", rec.Code, rec.Body)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("calls=%d want 2（一次 11115 + 一次裁剪后重试）", got)
	}
}

func TestPromptTooLongSingleRoundStillReturns400(t *testing.T) {
	up := newFakeUpstream(t, func(authz string) (int, string, bool) {
		return http.StatusBadRequest, `{"code":11115,"msg":"prompt is too long: 300000 tokens > 200000 maximum"}`, false
	})
	p := testPoolWith(&auth.Auth{UID: "p2", AccessToken: "at-p2", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up})
	body := `{"model":"glm-5.2","stream":true,"messages":[{"role":"user","content":"` + strings.Repeat("a", 4000) + `"}]}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "prompt_too_long") {
		t.Fatalf("code=%d body=%s (want 400 prompt_too_long，单轮无历史可裁)", rec.Code, rec.Body)
	}
}
