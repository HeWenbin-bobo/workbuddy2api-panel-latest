package upstream

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestFinishErrorPayloadKindIsErrNone 合成 upstream_finish_error 必须被 FrameKind 精确
// 识别为 ErrNone（与 StreamInterruptedPayload 同待遇）：它是「上游用终态表达失败」的
// 网关合成错误，不是账号过错，绝不能被 Classify(400) 归 ErrClient 喂 NoteFailures。
func TestFinishErrorPayloadKindIsErrNone(t *testing.T) {
	payload := `{"error":{"message":"upstream reported finish_reason=error with no content","type":"upstream_error","code":"upstream_finish_error"}}`
	if got := FrameKind(payload); got != ErrNone {
		t.Fatalf("合成 upstream_finish_error 的 FrameKind=%v want ErrNone（会喂连败降权）", got)
	}
}

// TestStreamFinishErrorZeroOutputHeadVeto 流式零产出 finish_reason=error 必须在首帧否决
// 窗口里触发 HeadVetoError（零字节换号、不罚号），而不是被 pending 攒着照常 flush 成成功。
func TestStreamFinishErrorZeroOutputHeadVeto(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":"error"}]}`,
		`data: [DONE]`,
	}, "\n")
	rec := httptest.NewRecorder()
	err := StreamHint(rec, strings.NewReader(sse), nil)
	if err == nil {
		t.Fatalf("零产出 finish=error 应返回 HeadVetoError，实际无错误且已写出: %q", rec.Body.String())
	}
	var hv *HeadVetoError
	if !errors.As(err, &hv) {
		t.Fatalf("应返回 HeadVetoError，实际: %T %v", err, err)
	}
	if hv.Payload != "" {
		t.Fatalf("零产出 error 终态的 HeadVetoError.Payload 应为空（不罚号换号），实际: %s", hv.Payload)
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("首帧否决前不得向客户端写出任何字节，实际: %q", rec.Body.String())
	}
}

// TestStreamFinishErrorWithContentPassesThrough 已有正文时不能首帧否决（会丢内容），
// error 终态原样透传给客户端，由协议适配器映射为失败。
func TestStreamFinishErrorWithContentPassesThrough(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"答了一半"},"finish_reason":null}]}`,
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"error"}]}`,
		`data: [DONE]`,
	}, "\n")
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(sse), nil); err != nil {
		t.Fatalf("有正文时 error 终态应透传，不应否决: %v", err)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "答了一半") || !strings.Contains(body, `"finish_reason":"error"`) {
		t.Fatalf("正文或 error 终态被丢:\n%s", body)
	}
}
