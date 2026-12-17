package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// redactFakeUpstream 记录出站请求体，并按「回显上一次出站里看到的第一个占位符」造 SSE：
// 模拟模型复述占位符（脱敏的还原路径）。echo 为 nil 时回固定占位符 tok。
type redactFakeUpstream struct {
	mu      sync.Mutex
	bodies  []string
	echoTok func(outBody string) string
}

func (f *redactFakeUpstream) client() *upstream.Client {
	return &upstream.Client{
		HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(r.Body)
			f.mu.Lock()
			f.bodies = append(f.bodies, string(raw))
			f.mu.Unlock()
			tok := f.echoTok(string(raw))
			// 帧里回显占位符（stream:true 路径，chatCompletions 统一走 SSE）
			chunk := map[string]any{
				"id": "chatcmpl-r", "object": "chat.completion.chunk", "created": 1, "model": "glm-5.2",
				"choices": []any{map[string]any{
					"index": 0, "delta": map[string]any{"role": "assistant", "content": "echo " + tok},
					"finish_reason": nil,
				}},
			}
			fin := map[string]any{
				"id": "chatcmpl-r", "object": "chat.completion.chunk", "created": 1, "model": "glm-5.2",
				"choices": []any{map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"}},
			}
			b1, _ := json.Marshal(chunk)
			b2, _ := json.Marshal(fin)
			body := "data: " + string(b1) + "\n\ndata: " + string(b2) + "\n\ndata: [DONE]\n\n"
			return &http.Response{StatusCode: 200, Header: sseHdr(), Body: io.NopCloser(strings.NewReader(body))}, nil
		})},
		ChatBaseCN:    "https://fake.example",
		BillingBaseCN: "https://fake.example",
	}
}

func newRedactHandler(f *redactFakeUpstream) *Handler {
	p := testPoolWith(&auth.Auth{UID: "r1", AccessToken: "at", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"})
	return NewHandler(Config{Pool: p, Upstream: f.client()})
}

func redactBody(secret string) string {
	return `{"model":"glm-5.2","stream":true,"messages":[{"role":"user","content":"key ` + secret + `"}]}`
}

func firstPlaceholder(s string) string {
	i := strings.Index(s, "{{API_KEY_")
	if i < 0 {
		return ""
	}
	j := strings.Index(s[i:], "}}")
	if j < 0 {
		return ""
	}
	return s[i : i+j+2]
}

// TestChatRedactEndToEndRestoresSameRequest 同一请求：出站把 key 换成占位符，回复里
// 占位符按本请求会话换回原值（流式路径）。
func TestChatRedactEndToEndRestoresSameRequest(t *testing.T) {
	upstream.SetRedact(true, nil, nil)
	defer upstream.SetRedact(false, nil, nil)
	secret := "sk-test1234567890abcdef123456"
	f := &redactFakeUpstream{echoTok: firstPlaceholder}
	h := newRedactHandler(f)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(redactBody(secret))))
	if rec.Code != 200 {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(f.bodies) != 1 || strings.Contains(f.bodies[0], secret) {
		t.Fatalf("出站未脱敏: %v", f.bodies)
	}
	if !strings.Contains(rec.Body.String(), secret) {
		t.Fatalf("同请求回复未还原原值: %s", rec.Body.String())
	}
}

// TestChatRedactDoesNotLeakAcrossRequests 跨请求隔离：A 请求的占位符在 B 请求的回复里
// 出现时不得还原成 A 的原值（B 没登记过它）。
func TestChatRedactDoesNotLeakAcrossRequests(t *testing.T) {
	upstream.SetRedact(true, nil, nil)
	defer upstream.SetRedact(false, nil, nil)
	secretA := "sk-testAAAA1111111111111111111111"
	secretB := "sk-testBBBB2222222222222222222222"
	var tokA string
	f := &redactFakeUpstream{echoTok: func(outBody string) string {
		if tokA == "" {
			tokA = firstPlaceholder(outBody)
		}
		return tokA // 无论哪个请求，都回显 A 的占位符（模拟复述 / 注入 / 回放）
	}}
	h := newRedactHandler(f)

	recA := httptest.NewRecorder()
	h.ServeHTTP(recA, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(redactBody(secretA))))
	if recA.Code != 200 || !strings.Contains(recA.Body.String(), secretA) {
		t.Fatalf("A 请求应还原自己的原值: code=%d body=%s", recA.Code, recA.Body.String())
	}
	recB := httptest.NewRecorder()
	h.ServeHTTP(recB, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(redactBody(secretB))))
	if recB.Code != 200 {
		t.Fatalf("B code=%d body=%s", recB.Code, recB.Body.String())
	}
	if strings.Contains(recB.Body.String(), secretA) {
		t.Fatalf("跨请求泄露：B 的回复里出现了 A 的原值: %s", recB.Body.String())
	}
	if !strings.Contains(recB.Body.String(), tokA) {
		t.Fatalf("B 应原样保留占位符: %s", recB.Body.String())
	}
}
