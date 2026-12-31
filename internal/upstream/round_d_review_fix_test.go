package upstream

import (
	"strings"
	"testing"
)

// TestAggregateFinishErrorWithContentKeepsContent 有正文时 finish_reason=error 必须保留
// 产出（err == nil），不能被误改成「任何 error 终态都返回错误」而丢内容。
func TestAggregateFinishErrorWithContentKeepsContent(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"答了一半"},"finish_reason":null}]}`,
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"error"}],"usage":{"prompt_tokens":5,"completion_tokens":4,"total_tokens":9}}`,
		`data: [DONE]`,
	}, "\n")
	resp, err := Aggregate(strings.NewReader(sse))
	if err != nil {
		t.Fatalf("有正文时 error 终态不应报错: %v", err)
	}
	msg := resp["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
	if got, _ := msg["content"].(string); got != "答了一半" {
		t.Fatalf("有正文时内容被丢: %q", got)
	}
	if fr := resp["choices"].([]any)[0].(map[string]any)["finish_reason"]; fr != "error" {
		t.Fatalf("error 终态必须原样保留: %v", fr)
	}
}

// TestParseRateResetRejectsNonRateLimitBody 非限流 JSON 里的 reset_at（如密码重置时间、
// 企业配额同名字段）不能被当成限流恢复时刻。
func TestParseRateResetRejectsNonRateLimitBody(t *testing.T) {
	for _, body := range []string{
		`{"error":{"reset_at":1780315200},"message":"bad request"}`,
		`{"reset_at":1780315200,"note":"password will be reset"}`,
		`{"enterprise_quota":{"reset_at":1780315200},"status":"ok"}`,
	} {
		if got, ok := ParseRateReset(body); ok {
			t.Errorf("非限流 body 的 reset_at 不应被采信，却返回 %v（body=%s）", got, body)
		}
	}
}

// TestReasoningOfEmptyCanonicalFallsBackToAlias reasoning_content 为空串但 reasoning
// 非空时必须回落 reasoning（Aggregate / messageDeltaState / continueReader 同源）。
func TestReasoningOfEmptyCanonicalFallsBackToAlias(t *testing.T) {
	m := map[string]any{"reasoning_content": "", "reasoning": "让我想一"}
	got, ok := reasoningOf(m)
	if !ok || got != "让我想一" {
		t.Fatalf("空 canonical 应回落 alias，实际 got=%q ok=%v", got, ok)
	}
	// 两个键都为空：保留「键存在但为空」语义。
	m2 := map[string]any{"reasoning_content": "", "reasoning": ""}
	got2, ok2 := reasoningOf(m2)
	if !ok2 || got2 != "" {
		t.Fatalf("双空应返回空串+true，实际 got=%q ok=%v", got2, ok2)
	}
	// canonical 非空时优先。
	m3 := map[string]any{"reasoning_content": "主", "reasoning": "备"}
	got3, _ := reasoningOf(m3)
	if got3 != "主" {
		t.Fatalf("canonical 非空应优先，实际 %q", got3)
	}
}

// TestAggregateEmptyCanonicalReasoningAliasPreserved 聚合层对「reasoning_content 空 +
// reasoning 非空」的 delta 必须保留思考段（此前 reasoningOf 直接返回空串导致丢失）。
func TestAggregateEmptyCanonicalReasoningAliasPreserved(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"","reasoning":"让我想一"},"finish_reason":null}]}`,
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"reasoning_content":"","reasoning":"想，再算一下。"},"finish_reason":null}]}`,
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"答案是 42。"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":8,"total_tokens":11}}`,
		`data: [DONE]`,
	}, "\n")
	resp, err := Aggregate(strings.NewReader(sse))
	if err != nil {
		t.Fatalf("聚合失败: %v", err)
	}
	msg := resp["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
	if got, _ := msg["reasoning_content"].(string); got != "让我想一想，再算一下。" {
		t.Fatalf("空 canonical + 非空 alias 的思考段未保留: %q", got)
	}
	if got, _ := msg["content"].(string); got != "答案是 42。" {
		t.Fatalf("正文丢失: %q", got)
	}
}
