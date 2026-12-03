// upstream_4xx_passthrough_test.go 上游 404 必须按 404 透传，不能兜底成 503。
//
// 2026-12-03 协议审查 M3（范围经三次测试反馈收窄到只接管 404）：终态错误映射的
// switch 只覆盖 ErrSoftRate / ErrUpstreamBusy / ErrHardCredit / ErrWafBlock /
// ErrModelMissing+ErrModelBlocked，ErrNotFound 落进默认的 503 no_healthy_account
// ——「服务端过载，可重试」。于是客户端对着必然失败的请求反复重试。
//
// 其余 4xx 有意保持 503，各有契约钉住（见终态映射 default 分支的注释）：
//   - TestChatSessionDeadDisables —— 12153 是服务端不可用语义；
//   - TestChatHTTP4xxClientDoesNotPenalize —— 未知业务码不伪装成「你的请求有问题」。
package server

import (
	"net/http"
		"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// 上游 404 → 透传 404。
func TestUnclassifiedUpstream404PassesThrough(t *testing.T) {
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		return 404, `{"code":88888,"msg":"endpoint gone"}`, false
	})
	p := testPoolWith(&auth.Auth{UID: "d1", AccessToken: "at-d1", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 1})

	if rec := doFallbackChat(h, "glm-5.2"); rec.Code != http.StatusNotFound {
		t.Fatalf("上游 404 应透传 404，得到 %d: %s", rec.Code, rec.Body)
	}
}

// 真正的本地调度失败（无可用账号）仍必须是 503——别把「池子空了」也改成 4xx。
func TestLocalNoAccountStill503(t *testing.T) {
	up := newFakeUpstream(t, func(string) (int, string, bool) { return 200, sseOK, true })
	p := testPoolWith() // 空池
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 1})

	if rec := doFallbackChat(h, "glm-5.2"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("本地无可用账号应保持 503，得到 %d: %s", rec.Code, rec.Body)
	}
}
