package server

import "testing"

// TestNonStreamStarvedReasoningOnly 非流式「只吐思考就 stop」判据与流式 emptiedByThinking 对齐。
func TestNonStreamStarvedReasoningOnly(t *testing.T) {
	body := []byte(`{"model":"deepseek-v4.1-flash","messages":[{"role":"user","content":"hi"}]}`)
	yes := map[string]any{"choices": []any{map[string]any{
		"finish_reason": "stop",
		"message":       map[string]any{"role": "assistant", "content": "  ", "reasoning_content": "我先想想……"},
	}}}
	if !nonStreamStarvedReasoningOnly(yes, body) {
		t.Fatal("reasoning-only + stop + 空白正文 应判为可救援空响应")
	}
	noCases := []map[string]any{
		{"choices": []any{map[string]any{"finish_reason": "length", "message": map[string]any{"content": "", "reasoning_content": "想"}}}},
		{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": "答案", "reasoning_content": "想"}}}},
		{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": "", "reasoning_content": "想", "tool_calls": []any{map[string]any{"id": "c1"}}}}}},
		{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": ""}}}}, // 无思考的空回复不猜
	}
	for i, m := range noCases {
		if nonStreamStarvedReasoningOnly(m, body) {
			t.Fatalf("反例 %d 不应判为 reasoning-only stop 救援对象", i)
		}
	}
}
