package server

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// TestResponsesFinishErrorMapsToFailed Responses 适配器必须把上游 finish_reason=error
// 映射为 response.failed，不能落默认 completed（否则客户端把失败当成功收尾）。
func TestResponsesFinishErrorMapsToFailed(t *testing.T) {
	sseErr := "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"答了一半\"},\"finish_reason\":null}]}\n\n" +
		"data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"error\"}],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":4,\"total_tokens\":9}}\n\n" +
		"data: [DONE]\n\n"
	up := newFakeUpstream(t, func(string) (int, string, bool) { return 200, sseErr, true })
	p := testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"glm-5.2","input":"hi","stream":true}`))
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	if !strings.Contains(body, `"response.failed"`) {
		t.Fatalf("finish_reason=error 必须映射为 response.failed，实际:\n%s", body)
	}
	if strings.Contains(body, `"response.completed"`) {
		t.Fatalf("error 终态不能映射为 response.completed:\n%s", body)
	}
	if !strings.Contains(body, "答了一半") {
		t.Fatalf("已有正文不得因 error 终态被丢弃:\n%s", body)
	}
}

// TestMessagesFinishErrorEmitsErrorEvent Messages 适配器必须把上游 finish_reason=error
// 映射为协议 error 事件，不能当普通 end_turn 收尾。
func TestMessagesFinishErrorEmitsErrorEvent(t *testing.T) {
	sseErr := "data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"答了一半\"},\"finish_reason\":null}]}\n\n" +
		"data: {\"id\":\"x\",\"object\":\"chat.completion.chunk\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"error\"}],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":4,\"total_tokens\":9}}\n\n" +
		"data: [DONE]\n\n"
	up := newFakeUpstream(t, func(string) (int, string, bool) { return 200, sseErr, true })
	p := testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"glm-5.2","max_tokens":16,"messages":[{"role":"user","content":"hi"}],"stream":true}`))
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	types := sseTypes(body)
	if !containsStr(types, "error") {
		t.Fatalf("finish_reason=error 必须产生 error 事件，types=%v body=%s", types, body)
	}
	// error 事件后不应再有 message_stop（error 是终态）。
	if containsStr(types, "message_stop") {
		t.Fatalf("error 终态后不应再发 message_stop: types=%v", types)
	}
	if !strings.Contains(body, "答了一半") {
		t.Fatalf("已有正文不得因 error 终态被丢弃:\n%s", body)
	}
}

// TestResponsesFinishErrorStatusFromFinish responsesStatusFromFinish 对 error 返回 failed。
func TestResponsesFinishErrorStatusFromFinish(t *testing.T) {
	status, details := responsesStatusFromFinish("error")
	if status != "failed" || details != nil {
		t.Fatalf("responsesStatusFromFinish(error)=%q,%v want failed,nil", status, details)
	}
}

