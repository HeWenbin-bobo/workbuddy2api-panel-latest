package server

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/session"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// issue #474 端到端：Claude Code 走 /v1/messages 时 metadata.user_id 带 _session_<uuid>，
// 但 messages 转换只把 user_id 写到 OpenAI user 字段且 system/首条 user 常动态变化——
// 同一会话的多次请求必须命中同一个上游账号（验证 X-User-Id / Authorization 对应的账号身份一致）。
func TestMessagesEndpointStickyBySessionUUIDAcrossDynamicBody(t *testing.T) {
	h, seenPtr := newStickyTestHandler(t)

	sessUUID := "9c0dca10-1110-4bd0-9bc0-9dc9f3440631"
	for i := 0; i < 4; i++ {
		body := fmt.Sprintf(`{"model":"glm-5.2","stream":true,"max_tokens":64,"metadata":{"user_id":"user_abc_account_def_session_%s"},"system":"Claude Code 动态系统提示 版本%d 当前时间戳 %d","messages":[{"role":"user","content":"第 %d 轮开场白各不相同"}]}`,
			sessUUID, i, 1700000000+i*37, i)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatalf("第 %d 次 /v1/messages 应 200，实际 %d body=%s", i, rec.Code, rec.Body.String())
		}
	}
	seenAuth := *seenPtr
	if len(seenAuth) != 4 {
		t.Fatalf("上游应恰好收到 4 次请求，实际 %d：%v", len(seenAuth), seenAuth)
	}
	for _, tok := range seenAuth {
		if tok != seenAuth[0] {
			t.Fatalf("同一 _session_ 会话的 4 次 /v1/messages 未保持粘性（落到了不同账号）：%v", seenAuth)
		}
	}
}

// newStickyTestHandler 起 6 个 CN 假号并记录每次上游 Authorization，供会话头粘性测试复用。
func newStickyTestHandler(t *testing.T) (*Handler, *[]string) {
	t.Helper()
	seenAuth := make([]string, 0)
	up := newFakeUpstream(t, func(authz string) (int, string, bool) {
		seenAuth = append(seenAuth, authz)
		return 200, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"glm-5.2\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"ok\"}}]}\n\n" +
			"data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"glm-5.2\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2}}\n\ndata: [DONE]\n\n", true
	})
	auths := make([]*auth.Auth, 0, 6)
	for i := 0; i < 6; i++ {
		auths = append(auths, &auth.Auth{
			UID: fmt.Sprintf("stick-u%d", i), AccessToken: fmt.Sprintf("at-stick-token-%d", i),
			ExpiresAt: 9999999999, Domain: "www.codebuddy.cn",
		})
	}
	p := testPoolWith(auths...)
	uids := []string{"stick-u0", "stick-u1", "stick-u2", "stick-u3", "stick-u4", "stick-u5"}
	sess := session.New(session.Config{TTL: time.Minute, Available: func() []string { return uids }, HistoryDepth: 3})
	return NewHandler(Config{Pool: p, Upstream: up, Session: sess, MaxRotate: 3}), &seenAuth
}

// issue #474 补充：客户端/中转只发 conversation-id 或 X-Conversation-ID 头（body 无显式会话字段、
// system/首条 user 逐轮变化）时，同一会话仍应命中同一上游账号；且 X-BuddyHub-Session-ID 优先于它们。
func TestChatStickyByConversationIDHeaderHints(t *testing.T) {
	h, seen := newStickyTestHandler(t)
	send := func(path string, hdrs map[string]string, seed int) {
		t.Helper()
		body := fmt.Sprintf(`{"model":"glm-5.2","stream":true,"max_tokens":64,"user":"plain-user-no-session","messages":[{"role":"system","content":"动态系统 %d"},{"role":"user","content":"第 %d 条不同问题"}]}`,
			seed*13, seed)
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		for k, v := range hdrs {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("%s 应 200，实际 %d body=%s", path, rec.Code, rec.Body.String())
		}
	}

	// A: conversation-id 头，4 次 body 全不同 → 同号
	for i := 0; i < 4; i++ {
		send("/v1/chat/completions", map[string]string{"conversation-id": "conv-hint-alpha-001"}, i)
	}
	// B: X-Conversation-ID 头，4 次 body 全不同（走 /v1/messages 同样生效，且 body 连 user 都没有）→ 同号
	for i := 0; i < 4; i++ {
		b := fmt.Sprintf(`{"model":"glm-5.2","stream":true,"max_tokens":64,"system":"sys-%d","messages":[{"role":"user","content":"q-%d"}]}`, i, i)
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(b))
		req.Header.Set("X-Conversation-ID", "conv-hint-beta-002")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("/v1/messages 应 200，实际 %d body=%s", rec.Code, rec.Body.String())
		}
	}
	if len(*seen) != 8 {
		t.Fatalf("上游应收到 8 次请求，实际 %d：%v", len(*seen), *seen)
	}
	for i := 1; i < 4; i++ {
		if (*seen)[i] != (*seen)[0] {
			t.Fatalf("conversation-id 头提示未保持粘性：%v", *seen)
		}
		if (*seen)[4+i] != (*seen)[4] {
			t.Fatalf("X-Conversation-ID 头提示在 /v1/messages 未保持粘性：%v", *seen)
		}
	}

	// C: X-BuddyHub-Session-ID 优先于 conversation-id 头（两组不同 conversation-id、同一 BuddyHub 头 → 全部同号）
	*seen = (*seen)[:0]
	for i := 0; i < 4; i++ {
		send("/v1/chat/completions", map[string]string{
			session.SessionHeader: "buddyhub-explicit-session-xyz",
			"conversation-id":     fmt.Sprintf("conv-other-%d", i),
		}, i+100)
	}
	if len(*seen) != 4 {
		t.Fatalf("C 组上游应收到 4 次请求，实际 %d", len(*seen))
	}
	for i := 1; i < 4; i++ {
		if (*seen)[i] != (*seen)[0] {
			t.Fatalf("X-BuddyHub-Session-ID 未优先于 conversation-id 头：%v", *seen)
		}
	}
}
