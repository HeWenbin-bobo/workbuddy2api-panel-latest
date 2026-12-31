package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// H2：上游发出 refusal 后未给 finish_reason/[DONE] 就 EOF 时，拒答已是明确终态答复：
// 三个协议流式都必须正常终止交付（合成终态），不得补 upstream_stream_interrupted / response.failed / event: error，也不得换号重发。
func TestRefusalEOFWithoutFinishStillTerminatesCleanly(t *testing.T) {
	sse := `data: {"id":"rf-eof","model":"glm-5.2","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"思考"}}]}` + "\n\n" +
		`data: {"id":"rf-eof","model":"glm-5.2","choices":[{"index":0,"delta":{"refusal":"抱歉，我不能回答这个问题"}}]}` + "\n\n"
	for _, tc := range []struct {
		name, path, body string
	}{
		{"chat stream", "/v1/chat/completions", `{"model":"glm-5.2","stream":true,"messages":[{"role":"user","content":"hi"}]}`},
		{"messages stream", "/v1/messages", `{"model":"glm-5.2","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`},
		{"responses stream", "/v1/responses", `{"model":"glm-5.2","stream":true,"input":"hi"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			up := newFakeUpstream(t, func(string) (int, string, bool) {
				calls.Add(1)
				return 200, sse, true
			})
			p := testPoolWith(
				&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999},
				&auth.Auth{UID: "u2", AccessToken: "at2", ExpiresAt: 9999999999},
			)
			h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 3})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
			out := rec.Body.String()
			if strings.Contains(out, "upstream_stream_interrupted") || strings.Contains(out, "response.failed") || strings.Contains(out, "event: error") {
				t.Fatalf("已交付拒答后 EOF 不得按断流失败处理：%s", out)
			}
			if !strings.Contains(out, "我不能回答这个问题") {
				t.Fatalf("拒答内容丢失：%s", out)
			}
			if got := calls.Load(); got != 1 {
				t.Fatalf("拒答不应换号重发，上游被调用 %d 次 want 1", got)
			}
			switch tc.path {
			case "/v1/messages":
				if !strings.Contains(out, `"stop_reason":"refusal"`) || !strings.Contains(out, "message_stop") {
					t.Fatalf("/v1/messages 应有 stop_reason=refusal + message_stop：%s", out)
				}
			case "/v1/responses":
				if !strings.Contains(out, "response.completed") {
					t.Fatalf("/v1/responses 应为 response.completed：%s", out)
				}
			default:
				if !strings.Contains(out, `"finish_reason":"stop"`) {
					t.Fatalf("chat 流应有正常 finish_reason=stop：%s", out)
				}
			}
		})
	}
}

// M2：message 快照里的 refusal 与 usage 同帧且无 finish_reason 时不得被当纯空 delta 吞掉。
func TestContinueReaderMessageSnapshotRefusalNotSwallowedWithUsage(t *testing.T) {
	sse := `data: {"id":"m1","choices":[{"index":0,"message":{"role":"assistant","refusal":"denied"}}],"usage":{"prompt_tokens":5,"completion_tokens":5,"total_tokens":10}}` + "\n\n" +
		`data: {"id":"m1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
	up := &upstream.Client{}
	r := newContinueReader(context.Background(), up, &auth.Auth{UID: "u1", AccessToken: "at", ExpiresAt: 9999999999},
		[]byte(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`), "", upstream.ChatMeta{},
		io.NopCloser(strings.NewReader(sse)))
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read err=%v", err)
	}
	if !strings.Contains(string(out), "denied") {
		t.Fatalf("message 快照 refusal 与 usage 同帧被吞：%s", string(out))
	}
}

// M1：纯回显（content 只有 reasoning 的逐字重复、无真答案）在流式剥回显后正文为 0B，
// 必须与非流式一样触发饥饿救援关思考重发，而不是把空 stop 交给客户端。
func TestStreamPureEchoTriggersStarvedRescueLikeNonStream(t *testing.T) {
	const R = "我们需要先仔细分析这个问题的背景与约束条件，然后逐步推导出正确的答案。"
	b1, _ := json.Marshal(map[string]any{"id": "e1", "model": "deepseek-v4.1-flash", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "reasoning_content": R}}}})
	b2, _ := json.Marshal(map[string]any{"id": "e1", "model": "deepseek-v4.1-flash", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": R}}}})
	b3 := `{"id":"e1","model":"deepseek-v4.1-flash","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":80,"completion_thinking_tokens":40,"total_tokens":180}}`
	segEcho := "data: " + string(b1) + "\n\ndata: " + string(b2) + "\n\ndata: " + b3 + "\n\ndata: [DONE]\n\n"
	segGood := `data: {"id":"e2","model":"deepseek-v4.1-flash","choices":[{"index":0,"delta":{"content":"救援后真实答案"}}]}` + "\n\n" +
		`data: {"id":"e2","model":"deepseek-v4.1-flash","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":100,"completion_tokens":20,"total_tokens":120}}` + "\n\ndata: [DONE]\n\n"

	up := newFakeUpstream(t, func(string) (int, string, bool) { return 200, segGood, true })
	var reqs []string
	up.HTTP.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		reqs = append(reqs, string(raw))
		body := segEcho
		if len(reqs) > 1 {
			body = segGood
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	p := testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up})
	rec := httptest.NewRecorder()
	// max_tokens 512（limitSet=true）+ reasoning high：与 nonStreamStarvedReasoningOnly 救援条件一致
	body := `{"model":"cn:deepseek-v4.1-flash","stream":true,"max_tokens":512,"reasoning":{"effort":"high"},"messages":[{"role":"user","content":"hi"}]}`
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	if len(reqs) != 2 {
		t.Fatalf("流式纯回显剥后正文 0B 应触发 1 次饥饿救援（上游共 2 次请求），实际 %d 次，响应=%s", len(reqs), rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "救援后真实答案") {
		t.Fatalf("救援后的真实答案未下发：%s", rec.Body.String())
	}
}

// M3：上游同帧或相邻帧同时发 content 与相同 refusal 时，流式不得拼接出两份文本（与非流式去重一致）。
func TestStreamRefusalDeduplicatesWithContent(t *testing.T) {
	const txt = "抱歉，我无法协助该请求"
	sse := `data: {"id":"d1","model":"glm-5.2","choices":[{"index":0,"delta":{"content":"` + txt + `","refusal":"` + txt + `"},"finish_reason":"stop"}]}` + "\n\n" +
		`data: {"id":"d1","model":"glm-5.2","choices":[{"index":0,"delta":{}}],"usage":{"prompt_tokens":5,"completion_tokens":5,"total_tokens":10}}` + "\n\ndata: [DONE]\n\n"
	for _, tc := range []struct{ path, body string }{
		{"/v1/messages", `{"model":"glm-5.2","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`},
		{"/v1/responses", `{"model":"glm-5.2","stream":true,"input":"hi"}`},
	} {
		up := newFakeUpstream(t, func(string) (int, string, bool) { return 200, sse, true })
		h := NewHandler(Config{Pool: testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999}), Upstream: up})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
		// 分别按协议语义取「客户端最终可见正文」：messages 拼接 text_delta；responses 取 completed 快照 output 文本。
		var finalText strings.Builder
		if tc.path == "/v1/messages" {
			for _, l := range strings.Split(rec.Body.String(), "\n") {
				if strings.HasPrefix(l, "data: ") {
					var m map[string]any
					if json.Unmarshal([]byte(l[6:]), &m) == nil && m["type"] == "content_block_delta" {
						if d, ok := m["delta"].(map[string]any); ok {
							if t2, ok := d["text"].(string); ok {
								finalText.WriteString(t2)
							}
						}
					}
				}
			}
		} else {
			lines := strings.Split(rec.Body.String(), "\n")
			for i, l := range lines {
				if l == "event: response.completed" && i+1 < len(lines) && strings.HasPrefix(lines[i+1], "data: ") {
					var m map[string]any
					if json.Unmarshal([]byte(lines[i+1][6:]), &m) == nil {
						respObj, _ := m["response"].(map[string]any)
						outs, _ := respObj["output"].([]any)
						for _, it := range outs {
							im, _ := it.(map[string]any)
							cs, _ := im["content"].([]any)
							for _, c := range cs {
								cm, _ := c.(map[string]any)
								if t2, ok := cm["text"].(string); ok {
									finalText.WriteString(t2)
								}
							}
						}
					}
				}
			}
		}
		if finalText.String() != txt {
			t.Fatalf("%s 流式拒答最终可见文本应为单份 %q，实际 %q body=%s", tc.path, txt, finalText.String(), rec.Body.String())
		}
	}
}

// M5：Responses 非图片 input_file（文本/PDF 附件）不得在 convertContent 里被静默丢掉——
// 转成可读附件 text 交给上游，模型才知道用户发了附件及内容/名称。
func TestResponsesNonImageInputFileNotDropped(t *testing.T) {
	var lastUserContent any
	up := newFakeUpstream(t, func(string) (int, string, bool) { return 200, okChatSSE, true })
	origRT := up.HTTP.Transport
	up.HTTP.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		var obj map[string]any
		_ = json.Unmarshal(b, &obj)
		if msgs, ok := obj["messages"].([]any); ok {
			for _, m := range msgs {
				mm := m.(map[string]any)
				if mm["role"] == "user" {
					lastUserContent = mm["content"]
				}
			}
		}
		r2 := r.Clone(r.Context())
		r2.Body = io.NopCloser(strings.NewReader(string(b)))
		return origRT.RoundTrip(r2)
	})
	h := NewHandler(Config{Pool: testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at", ExpiresAt: 9999999999}), Upstream: up})
	// "aGVsbG8gZmlsZSBib2R5" = "hello file body"
	body := `{"model":"glm-5.2","stream":false,"input":[{"role":"user","content":[` +
		`{"type":"input_text","text":"总结附件"},` +
		`{"type":"input_file","filename":"notes.txt","file_data":"data:text/plain;base64,aGVsbG8gZmlsZSBib2R5"}` +
		`]}]}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	raw, _ := json.Marshal(lastUserContent)
	s := string(raw)
	if !strings.Contains(s, "notes.txt") || !strings.Contains(s, "hello file body") {
		t.Fatalf("非图片 input_file 的附件名/正文被静默丢掉（模型看不到附件）：%s", s)
	}
}

// Verifier 复核补充 1：伪流式（PseudoStream=true）下正常 refusal 与 refusal 后 EOF 都必须交付拒答文本且不罚号换号。
func TestPseudoStreamRefusalCompletesWithoutDroppingOrRotating(t *testing.T) {
	cases := []struct {
		name, upstream string
	}{
		{"伪流式正常refusal含finish与DONE",
			`data: {"id":"p1","model":"glm-5.2","choices":[{"index":0,"delta":{"reasoning_content":"想一下"},"finish_reason":null}]}` + "\n\n" +
				`data: {"id":"p1","model":"glm-5.2","choices":[{"index":0,"delta":{"refusal":"抱歉，我不能协助"}}]}` + "\n\n" +
				`data: {"id":"p1","model":"glm-5.2","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":6,"total_tokens":11}}` + "\n\ndata: [DONE]\n\n"},
		{"伪流式refusal后无finish直接EOF",
			`data: {"id":"p2","model":"glm-5.2","choices":[{"index":0,"delta":{"reasoning_content":"想一下"}}]}` + "\n\n" +
				`data: {"id":"p2","model":"glm-5.2","choices":[{"index":0,"delta":{"refusal":"抱歉，我不能协助"}}]}` + "\n\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, ep := range []struct{ path, body string }{
				{"/v1/chat/completions", `{"model":"glm-5.2","stream":true,"messages":[{"role":"user","content":"hi"}]}`},
				{"/v1/messages", `{"model":"glm-5.2","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`},
				{"/v1/responses", `{"model":"glm-5.2","stream":true,"input":"hi"}`},
			} {
				var calls atomic.Int32
				up := newFakeUpstream(t, func(string) (int, string, bool) {
					calls.Add(1)
					return 200, c.upstream, true
				})
				p := testPoolWith(
					&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999},
					&auth.Auth{UID: "u2", AccessToken: "at2", ExpiresAt: 9999999999},
				)
				h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 3, PseudoStream: true})
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest("POST", ep.path, strings.NewReader(ep.body)))
				out := rec.Body.String()
				// chat 流 delta.refusal / messages text_delta / responses output_text.delta 都应含中文原文
				if rec.Code != 200 || !strings.Contains(out, "我不能协助") {
					t.Fatalf("%s 伪流式拒答文本丢失：code=%d body=%s", ep.path, rec.Code, out)
				}
				if strings.Contains(out, "response.failed") || strings.Contains(out, "event: error") || strings.Contains(out, "no_healthy_account") {
					t.Fatalf("%s 伪流式拒答被误判失败：%s", ep.path, out)
				}
				if got := calls.Load(); got != 1 {
					t.Fatalf("%s 伪流式拒答应上游只调用 1 次（不换号不罚号），实际 %d 次", ep.path, got)
				}
				if ep.path == "/v1/messages" && !strings.Contains(out, `"stop_reason":"refusal"`) {
					t.Fatalf("/v1/messages 伪流式拒答 stop_reason 应为 refusal：%s", out)
				}
			}
		})
	}
}

// Verifier 复核补充 2：refusal 后收到 error 帧（error 即终态）时不得再追加合成 finish_reason=stop。
func TestChatRefusalThenErrorDoesNotAppendFinishAfterError(t *testing.T) {
	s := `data: {"id":"re","model":"glm-5.2","choices":[{"index":0,"delta":{"refusal":"I cannot help"}}]}` + "\n\n" +
		"data: {\"error\":{\"code\":6004,\"message\":\"rate limit\"}}\n\n"
	up := newFakeUpstream(t, func(string) (int, string, bool) { return 200, s, true })
	h := NewHandler(Config{Pool: testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999}), Upstream: up})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"glm-5.2","stream":true,"messages":[{"role":"user","content":"hi"}]}`)))
	dataLines := []string{}
	for _, l := range strings.Split(rec.Body.String(), "\n") {
		if strings.HasPrefix(l, "data: ") && l != "data: [DONE]" {
			dataLines = append(dataLines, l[6:])
		}
	}
	if len(dataLines) == 0 {
		t.Fatalf("应至少有拒答与 error 帧：%s", rec.Body.String())
	}
	last := dataLines[len(dataLines)-1]
	if !strings.Contains(last, `"error"`) {
		t.Fatalf("error 之后不得再追加 finish 或其它数据帧，最后一个数据事件应为 error，实际 last=%s（全部=%v）", last, dataLines)
	}
}

// Verifier 复核补充 3：流式 refusal 增量分片不做跨片子串误去重、不在相邻分片间插 \n。
func TestStreamMultiChunkRefusalPreservesExactText(t *testing.T) {
	sseList := []struct{ name, sse string }{
		{"增量分片无多余换行",
			`data: {"id":"m","model":"glm-5.2","choices":[{"index":0,"delta":{"refusal":"I cannot"}}]}` + "\n\n" +
				`data: {"id":"m","model":"glm-5.2","choices":[{"index":0,"delta":{"refusal":" help"}}]}` + "\n\n" +
				`data: {"id":"m","model":"glm-5.2","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"},
		{"message快照差分后增量为单字符不误杀",
			`data: {"id":"m","model":"glm-5.2","choices":[{"index":0,"message":{"role":"assistant","refusal":"abc"}}]}` + "\n\n" +
				`data: {"id":"m","model":"glm-5.2","choices":[{"index":0,"message":{"role":"assistant","refusal":"abcb"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"},
	}
	wants := []string{"I cannot help", "abcb"}
	for i, sc := range sseList {
		for _, ep := range []struct{ path, body string }{
			{"/v1/messages", `{"model":"glm-5.2","max_tokens":64,"stream":true,"messages":[{"role":"user","content":"hi"}]}`},
			{"/v1/responses", `{"model":"glm-5.2","stream":true,"input":"hi"}`},
		} {
			up := newFakeUpstream(t, func(string) (int, string, bool) { return 200, sc.sse, true })
			h := NewHandler(Config{Pool: testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999}), Upstream: up})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("POST", ep.path, strings.NewReader(ep.body)))
			got := extractFinalTextFromSSE(rec.Body.String(), ep.path)
			if got != wants[i] {
				t.Fatalf("%s %s 最终文本应为 %q，实际 %q", sc.name, ep.path, wants[i], got)
			}
		}
	}
}

func extractFinalTextFromSSE(body, path string) string {
	var out strings.Builder
	lines := strings.Split(body, "\n")
	for _, l := range lines {
		if !strings.HasPrefix(l, "data: ") {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(l[6:]), &m) != nil {
			continue
		}
		if path == "/v1/messages" {
			if m["type"] == "content_block_delta" {
				if d, ok := m["delta"].(map[string]any); ok {
					if t, ok := d["text"].(string); ok {
						out.WriteString(t)
					}
				}
			}
		} else if m["type"] == "response.completed" {
			respObj, _ := m["response"].(map[string]any)
			outs, _ := respObj["output"].([]any)
			for _, it := range outs {
				im, _ := it.(map[string]any)
				cs, _ := im["content"].([]any)
				for _, c := range cs {
					cm, _ := c.(map[string]any)
					if t, ok := cm["text"].(string); ok {
						out.WriteString(t)
					}
				}
			}
		}
	}
	return out.String()
}
