package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/session"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

func newCancelStickyEnv(transport roundTripFunc, pseudo bool) (*Handler, *session.Router, context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	up := &upstream.Client{
		HTTP: &http.Client{Transport: transport}, ChatHTTP: &http.Client{Transport: transport},
		ChatBaseCN:    "https://fake.example",
		BillingBaseCN: "https://fake.example",
	}
	p := testPoolWith(
		&auth.Auth{UID: "u1", AccessToken: "at-u1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "u2", AccessToken: "at-u2", ExpiresAt: 9999999999},
	)
	uids := []string{"u1", "u2"}
	sess := session.New(session.Config{TTL: time.Minute, Available: func() []string { return uids }, HistoryDepth: 3})
	sess.Bind("conv-cancel", "u2")
	sess.Bind("conv-cancel", "u1") // MRU = [u1, u2]，lead = u1
	h := NewHandler(Config{
		Pool: p, Upstream: up, Session: sess, SoftCooldown: time.Minute,
		MaxRotate: 3, PseudoStream: pseudo,
	})
	return h, sess, ctx, cancel
}

// 借鉴 yreidev 068ee51 残余点①：响应头之前客户端断连（transport error 且 ctx.Err() != nil）
// 只应停止本次请求，不该 Demote 会话粘性 lead（解绑会让下次请求落到冷号全量重算前缀）。
func TestChatTransportCancelBeforeHeaderKeepsStickyLead(t *testing.T) {
	h, sess, ctx, cancel := newCancelStickyEnv(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		<-r.Context().Done() // 阻塞到客户端取消
		return nil, r.Context().Err()
	}), false)
	req := httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"glm-5.2","stream":true,"messages":[{"role":"user","content":"hi"}],"metadata":{"conversation_id":"conv-cancel"}}`)).WithContext(ctx)
	done := make(chan struct{})
	go func() { h.ServeHTTP(httptest.NewRecorder(), req); close(done) }()
	time.Sleep(80 * time.Millisecond) // 确保已发上游请求并阻塞在响应头前
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("handler 未在客户端取消后退出")
	}
	if cands := sess.CandidatesForModel("conv-cancel", "cn:glm-5.2", nil); len(cands) == 0 || cands[0] != "u1" {
		t.Fatalf("客户端取消不该 Demote 粘性 lead（仍应为 u1），实际 MRU=%v", cands)
	}
}

// 借鉴 yreidev 068ee51 残余点②：伪流式聚合期间客户端取消，同样不应 Demote 粘性 lead。
func TestChatPseudoStreamCancelKeepsStickyLead(t *testing.T) {
	upCtxSeen := make(chan context.Context, 1)
	h, sess, ctx, cancel := newCancelStickyEnv(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		upCtxSeen <- r.Context()
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(ctxBlockingReader{ctx: r.Context()}),
		}, nil
	}), true)
	_ = upCtxSeen
	req := httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"glm-5.2","stream":true,"messages":[{"role":"user","content":"hi"}],"metadata":{"conversation_id":"conv-cancel"}}`)).WithContext(ctx)
	done := make(chan struct{})
	go func() { h.ServeHTTP(httptest.NewRecorder(), req); close(done) }()
	time.Sleep(120 * time.Millisecond) // 进入伪流式聚合
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("handler 未在伪流式取消后退出")
	}
	if cands := sess.CandidatesForModel("conv-cancel", "cn:glm-5.2", nil); len(cands) == 0 || cands[0] != "u1" {
		t.Fatalf("伪流式客户端取消不该 Demote 粘性 lead（仍应为 u1），实际 MRU=%v", cands)
	}
}
