package upstream

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// TestReasoningFieldAliasVisibility 上游的「reasoning」与「reasoning_content」两种字段名
// 并存：本仓自己的 reasoning_mirror.go 就注明 Kimi/GLM/MiniMax/MiMo 系按 `reasoning`
// 读写思考段，部分中转/代理也只透传 `reasoning`。若出站只认 reasoning_content，
// 这类上游的思考段会整段消失（流式里被 normalizeFrame 白名单剥掉、聚合里不进 reasoning
// builder），正文又恰被 finish=stop 正常收尾时甚至触发「零产出」饥饿重发。
func TestReasoningFieldAliasVisibility(t *testing.T) {
	sse := strings.Join([]string{
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","reasoning":"让我想一"},"finish_reason":null}]}`,
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"reasoning":"想，再算一下。"},"finish_reason":null}]}`,
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"答案是 42。"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":8,"total_tokens":11}}`,
		`data: [DONE]`,
	}, "\n")

	resp, err := Aggregate(strings.NewReader(sse))
	if err != nil {
		t.Fatalf("聚合失败: %v", err)
	}
	msg := resp["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
	if got, _ := msg["content"].(string); got != "答案是 42。" {
		t.Fatalf("正文丢失: %q", got)
	}
	if got, _ := msg["reasoning_content"].(string); got != "让我想一想，再算一下。" {
		t.Fatalf("reasoning 别名思考段未聚合进 reasoning_content: got=%q want=%q fullmsg=%v", got, "让我想一想，再算一下。", msg)
	}
	if EmptyCompletion(resp) {
		t.Fatal("带思考段的回答不应判为空完成")
	}

	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(sse), nil); err != nil {
		t.Fatalf("StreamHint 失败: %v", err)
	}
	streamed := rec.Body.String()
	if !strings.Contains(streamed, `"reasoning_content":"让我想一"`) || !strings.Contains(streamed, `"reasoning_content":"想，再算一下。"`) {
		t.Fatalf("流式出口丢失 reasoning 别名思考段:\n%s", streamed)
	}
	if !strings.Contains(streamed, "答案是 42。") {
		t.Fatalf("流式正文丢失:\n%s", streamed)
	}
}
