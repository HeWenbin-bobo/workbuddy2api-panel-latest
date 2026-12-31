package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

func refusalSSEFrames(finish string) string {
	// refusal + reasoning_content + stop 组合（上游常见拒答形态：带思考过程但正文为空、拒答在 refusal）
	return `data: {"id":"rf1","model":"glm-5.2","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"我在权衡这个请求"}}]}` + "\n\n" +
		`data: {"id":"rf1","model":"glm-5.2","choices":[{"index":0,"delta":{"refusal":"抱歉，我无法协助该请求"}}]}` + "\n\n" +
		`data: {"id":"rf1","model":"glm-5.2","choices":[{"index":0,"delta":{},"finish_reason":"` + finish + `"}],"usage":{"prompt_tokens":10,"completion_tokens":20,"total_tokens":30}}` + "\n\n" +
		"data: [DONE]\n\n"
}

func TestStarvedGuardsIgnoreRefusal(t *testing.T) {
	// 无 refusal 时这两个原判据成立（证明夹具本身有效），加 refusal 后必须为 false
	baseMsg := map[string]any{"content": "", "reasoning_content": "thinking hard"}
	respNoRef := map[string]any{"choices": []any{map[string]any{"message": baseMsg, "finish_reason": "stop"}}}
	body := []byte(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`)
	if !nonStreamStarvedReasoningOnly(respNoRef, body) {
		t.Fatal("基线夹具应触发 nonStreamStarvedReasoningOnly（否则本测试无鉴别力）")
	}
	respRef := map[string]any{"choices": []any{map[string]any{
		"message": map[string]any{"content": "", "refusal": "denied", "reasoning_content": "thinking hard"}, "finish_reason": "stop",
	}}}
	if nonStreamStarvedReasoningOnly(respRef, body) {
		t.Fatal("有非空 refusal 时不应判为思考饥饿（refusal 就是给用户的答复）")
	}

	respLenNoRef := map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": ""}, "finish_reason": "length"}}}
	if !aggregateStarved(respLenNoRef) {
		t.Fatal("基线 length 空正文夹具应触发 aggregateStarved")
	}
	respLenRef := map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "", "refusal": "denied"}, "finish_reason": "length"}}}
	if aggregateStarved(respLenRef) {
		t.Fatal("有非空 refusal 时不应判为 aggregateStarved")
	}

	r := &continueReader{ctx: t.Context(), body: body}
	// 通过既有 frame(payload) 入口喂思考帧与 refusal 帧，旧代码不认识 refusal 字段时判空正文（RED），新代码识别后不误判。
	r.frame(`{"id":"r","choices":[{"index":0,"delta":{"reasoning_content":"thinking"}}]}`)
	r.frame(`{"id":"r","choices":[{"index":0,"delta":{"refusal":"denied"}}]}`)
	r.frame(`{"id":"r","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`)
	if r.emptiedByThinking() {
		t.Fatal("经 frame() 收到非空 refusal 后不得判 emptiedByThinking")
	}
}

func TestMessagesAndResponsesRefusalNoStarvedRetry(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		stream           bool
	}{
		{"messages 非流式 refusal", "/v1/messages", `{"model":"glm-5.2","max_tokens":256,"stream":false,"messages":[{"role":"user","content":"hi"}]}`, false},
		{"messages 流式 refusal", "/v1/messages", `{"model":"glm-5.2","max_tokens":256,"stream":true,"messages":[{"role":"user","content":"hi"}]}`, true},
		{"responses 非流式 refusal", "/v1/responses", `{"model":"glm-5.2","stream":false,"input":"hi"}`, false},
		{"responses 流式 refusal", "/v1/responses", `{"model":"glm-5.2","stream":true,"input":"hi"}`, true},
		// DeepSeek 系支持关思考饥饿重发：钉住 sawRefusal 守卫确实拦住对拒答的关思考重发（联合去守卫变异必红）
		{"chat deepseek 可关思考模型 refusal 不重发", "/v1/chat/completions", `{"model":"deepseek-v4.1-flash","max_tokens":256,"reasoning_effort":"high","stream":false,"messages":[{"role":"user","content":"REFUSAL_STREAM_TEST ds1"}]}`, false},
		{"chat 流式 deepseek 可关思考模型 refusal 不重发", "/v1/chat/completions", `{"model":"deepseek-v4.1-flash","max_tokens":256,"reasoning_effort":"high","stream":true,"messages":[{"role":"user","content":"REFUSAL_STREAM_TEST ds2"}]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			up := newFakeUpstream(t, func(string) (int, string, bool) {
				calls.Add(1)
				return 200, refusalSSEFrames("stop"), true
			})
			p := testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999})
			h := NewHandler(Config{Pool: p, Upstream: up})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
			if rec.Code != 200 {
				t.Fatalf("拒答应按正常业务答复返回 200，实际 %d body=%s", rec.Code, rec.Body.String())
			}
			out := rec.Body.String()
			if !strings.Contains(out, "抱歉，我无法协助该请求") {
				t.Fatalf("回程未包含拒答文本（refusal 被丢弃）：\n%s", out)
			}
			if got := calls.Load(); got != 1 {
				t.Fatalf("拒答绝不应触发饥饿救援重发上游，上游被调用 %d 次（期望 1 次）", got)
			}
			if strings.Contains(tc.path, "messages") {
				if !strings.Contains(out, `"stop_reason":"refusal"`) {
					t.Fatalf("/v1/messages 拒答 stop_reason 应为 refusal：\n%s", out)
				}
			} else {
				if strings.Contains(out, `"code":"empty_reasoning_only"`) || strings.Contains(out, "response.failed") {
					t.Fatalf("/v1/responses 拒答不应被判 empty_reasoning_only/failed：\n%s", out)
				}
			}
		})
	}
}

func TestMessagesStopReasonToolUseWithStopFinish(t *testing.T) {
	// 非流式：tool_calls + finish_reason="stop"（上游漏给 tool_calls finish）→ stop_reason=tool_use
	nonStreamSSE := `data: {"id":"t1","model":"glm-5.2","choices":[{"index":0,"message":{"role":"assistant","tool_calls":[{"id":"call_1","type":"function","function":{"name":"Read","arguments":"{\"file_path\":\"a.go\"}"}}]},"finish_reason":"stop"}]}` + "\n\n" +
		`data: {"id":"t1","model":"glm-5.2","choices":[{"index":0,"delta":{}}],"usage":{"prompt_tokens":5,"completion_tokens":5,"total_tokens":10}}` + "\n\n" + "data: [DONE]\n\n"
	up := newFakeUpstream(t, func(string) (int, string, bool) { return 200, nonStreamSSE, true })
	h := NewHandler(Config{Pool: testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999}), Upstream: up})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"glm-5.2","max_tokens":128,"stream":false,"messages":[{"role":"user","content":"read a.go"}]}`)))
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var obj map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &obj); err != nil {
		t.Fatalf("非 JSON: %v %s", err, rec.Body.String())
	}
	if obj["stop_reason"] != "tool_use" {
		t.Fatalf("含 tool_use 块且 finish=stop 时 stop_reason 应为 tool_use，实际 %v", obj["stop_reason"])
	}

	// length 截断的残缺工具参数不得标成 tool_use（必须保留 max_tokens）
	upLen := newFakeUpstream(t, func(string) (int, string, bool) {
		return 200, strings.Replace(nonStreamSSE, `"finish_reason":"stop"`, `"finish_reason":"length"`, 1), true
	})
	hLen := NewHandler(Config{Pool: testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999}), Upstream: upLen})
	recLen := httptest.NewRecorder()
	hLen.ServeHTTP(recLen, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"glm-5.2","max_tokens":128,"stream":false,"messages":[{"role":"user","content":"read"}]}`)))
	var objLen map[string]any
	_ = json.Unmarshal(recLen.Body.Bytes(), &objLen)
	if objLen["stop_reason"] != "max_tokens" {
		t.Fatalf("length 截断工具调用必须保留 max_tokens，实际 %v", objLen["stop_reason"])
	}

	// 流式：delta.tool_calls + finish_reason="stop" → message_delta stop_reason=tool_use
	streamSSE := `data: {"id":"t2","model":"glm-5.2","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"Read","arguments":"{}"}}]}}]}` + "\n\n" +
		`data: {"id":"t2","model":"glm-5.2","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":5,"total_tokens":10}}` + "\n\n" + "data: [DONE]\n\n"
	upS := newFakeUpstream(t, func(string) (int, string, bool) { return 200, streamSSE, true })
	hS := NewHandler(Config{Pool: testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999}), Upstream: upS})
	recS := httptest.NewRecorder()
	hS.ServeHTTP(recS, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"glm-5.2","max_tokens":128,"stream":true,"messages":[{"role":"user","content":"read"}]}`)))
	if !strings.Contains(recS.Body.String(), `"stop_reason":"tool_use"`) {
		t.Fatalf("流式 tool_calls + finish=stop 的 stop_reason 应为 tool_use：\n%s", recS.Body.String())
	}
}
