package upstream

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestFinishReasonErrorIsNotSuccess 部分上游把「本回合失败」表达成 finish_reason="error"
// （OpenAI 生态与 ithtelab/workbuddy-manager 0118 补丁都提到该形态），不另发 error 帧。
// 若把它当普通终态，非流式聚合会得到「零正文 + finish=error」的正常回执，客户端看到
// 空回答而不是失败；流式也不会产生任何错误信号。
func TestFinishReasonErrorIsNotSuccess(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":"error"}],"usage":{"prompt_tokens":5,"completion_tokens":0,"total_tokens":5}}`,
		`data: [DONE]`,
	}, "\n")
	resp, err := Aggregate(strings.NewReader(sse))
	if err == nil && resp != nil {
		msg := resp["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
		if s, _ := msg["content"].(string); s == "" {
			t.Fatalf("finish_reason=error 的零产出回执被当正常成功聚合（应报错让上层换号/如实失败）: %v", resp)
		}
	}
	var fe *StreamFrameError
	if err != nil && !errors.As(err, &fe) {
		t.Fatalf("应产生流内错误（StreamFrameError 或等价），实际: %v", err)
	}
}

// TestFinishReasonErrorStreamNotConvertedToStop 流式下 finish_reason="error" 必须原样交付
// （客户端据它判定本回合失败），不能被归一成 stop 或吞掉；首帧否决窗口里若它携带的是
// 失败语义且零产出，也不该被当成「正常可见产出」而直接开流假装成功。
func TestFinishReasonErrorStreamNotConvertedToStop(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"答了一半"},"finish_reason":null}]}`,
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"error"}],"usage":{"prompt_tokens":5,"completion_tokens":4,"total_tokens":9}}`,
		`data: [DONE]`,
	}, "\n")
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(sse), nil); err != nil {
		t.Fatalf("StreamHint 失败: %v", err)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"finish_reason":"error"`) {
		t.Fatalf("finish_reason=error 被吞或改写:\n%s", body)
	}
	if !strings.Contains(body, "答了一半") {
		t.Fatalf("已生成正文不得因 error 终态被丢弃:\n%s", body)
	}
	if (strings.Count(body, "data: [DONE]")) != 1 {
		t.Fatalf("[DONE] 必须恰好一次:\n%s", body)
	}
}

// 没有任何正文时，聚合不应把它当成「正常 stop 零产出」：上游已明确告知被过滤，应按
// 内容拦截错误交给上层（不能当作普通空完成吞掉原因）。
func TestContentFilterStopsWithoutBodyNotEmpty(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":"content_filter"}]}`,
		`data: [DONE]`,
	}, "\n")
	resp, err := Aggregate(strings.NewReader(sse))
	if err != nil {
		t.Fatalf("content_filter 零产出不应整体报错（原因要如实透传给客户端）: %v", err)
	}
	if EmptyCompletion(resp) {
		t.Fatal("finish_reason=content_filter 被 EmptyCompletion 判成普通空完成（原因丢失）")
	}
	c0 := resp["choices"].([]any)[0].(map[string]any)
	if c0["finish_reason"] != "content_filter" {
		t.Fatalf("content_filter 终态必须原样保留: %v", resp)
	}
}
