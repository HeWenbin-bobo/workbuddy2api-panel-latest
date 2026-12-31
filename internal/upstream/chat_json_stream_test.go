package upstream

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// TestChatStreamJSONSingleFrameNotEmptyStream 上游以 application/json 单帧 chat.completion
// 回应 stream:true 时，不能被当成空流（否则整池换号后 503）。
// 对照 ithtelab/workbuddy-manager PR #632（0118 补丁 chatJSONStream）。
func TestChatStreamJSONSingleFrameNotEmptyStream(t *testing.T) {
	jsonBody := `{"id":"chatcmpl-1","object":"chat.completion","created":1700000000,"model":"glm-5.2","choices":[{"index":0,"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		io.WriteString(w, jsonBody)
	}))
	defer srv.Close()

	c := New()
	c.HTTP, c.ChatBaseCN, c.BillingBaseCN = srv.Client(), srv.URL, srv.URL
	a := &auth.Auth{UID: "u-json", AccessToken: "at"}

	rc, status, _, err := c.ChatStream(a, []byte(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}],"stream":true}`), "1.2.3.4", ChatMeta{})
	if err != nil {
		t.Fatalf("application/json 单帧回应 stream:true 不应报错: %v", err)
	}
	if status != 200 {
		t.Fatalf("status=%d want 200", status)
	}
	defer rc.Close()
	body, _ := io.ReadAll(rc)
	bodyStr := string(body)
	// 必须能读出正文（不能把 application/json 单帧当空流）
	if !strings.Contains(bodyStr, "answer") {
		t.Fatalf("单帧 JSON 正文被当空流丢弃: %q", bodyStr)
	}
}

// TestStreamHintJSONSingleFrameProducesOutput StreamHint 直接喂 application/json 单帧
// chat.completion 时，必须产出有效帧（validFrames>0），不能返回 HeadVetoError 或空流错误。
// 这是 ChatStream 的 wrapJSONChatCompletionAsSSE 包装后的实际效果：body 被包成
// `data: <json>\n\ndata: [DONE]\n\n`，StreamHint 能正常解析。
func TestStreamHintJSONSingleFrameProducesOutput(t *testing.T) {
	jsonBody := `{"id":"chatcmpl-1","object":"chat.completion","created":1700000000,"model":"glm-5.2","choices":[{"index":0,"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`
	// 模拟 wrapJSONChatCompletionAsSSE 的输出：data: <json>\n\ndata: [DONE]\n\n
	sseBody := "data: " + jsonBody + "\n\ndata: [DONE]\n\n"
	rec := httptest.NewRecorder()
	err := StreamHint(rec, strings.NewReader(sseBody), nil)
	if err != nil {
		t.Fatalf("StreamHint 处理包装后的 JSON 单帧不应报错: %v", err)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "answer") {
		t.Fatalf("StreamHint 未产出正文: %q", body)
	}
	if strings.Count(body, "data: [DONE]") != 1 {
		t.Fatalf("[DONE] 必须恰好一次: %q", body)
	}
}

// TestStreamHintRawJSONSingleFrameNotEmpty 直接喂原始 application/json 单帧（未包装）时，
// StreamHint 应该把它当作一帧 chat.completion（而不是空流）。
// 这是 wrapJSONChatCompletionAsSSE 要解决的场景：上游以 application/json 回应 stream:true。
func TestStreamHintRawJSONSingleFrameNotEmpty(t *testing.T) {
	jsonBody := `{"id":"chatcmpl-1","object":"chat.completion","created":1700000000,"model":"glm-5.2","choices":[{"index":0,"message":{"role":"assistant","content":"answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`
	rec := httptest.NewRecorder()
	err := StreamHint(rec, strings.NewReader(jsonBody), nil)
	// 未包装的原始 JSON 单帧：StreamHint 应该识别为有效帧（而不是 HeadVetoError/空流）。
	if err != nil {
		t.Fatalf("StreamHint 处理原始 JSON 单帧不应报错: %v", err)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "answer") {
		t.Fatalf("原始 JSON 单帧正文被当空流丢弃: %q", body)
	}
}
