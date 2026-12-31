package upstream

import (
	"strings"
	"testing"
)

// ithtelab PR #632 原夹具形态：拒答正文在 refusal 字段，finish_reason 仍是 stop，
// reasoning_content 里可能是拒答解释性思考（不能把思考当正文 content 发出去）。
func TestAggregateRefusalPreservedAndNotEmpty(t *testing.T) {
	snapSSE := "data: {\"id\":\"r1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"glm-5.2\",\"choices\":[{\"index\":0,\"message\":{\"role\":\"assistant\",\"refusal\":\"denied\",\"reasoning_content\":\"not-answer\"},\"finish_reason\":\"stop\"}]}\n\n" +
		"data: {\"id\":\"r1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"glm-5.2\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":5,\"completion_tokens\":3,\"total_tokens\":8}}\n\ndata: [DONE]\n\n"

	resp, err := Aggregate(strings.NewReader(snapSSE))
	if err != nil {
		t.Fatalf("Aggregate 失败：%v", err)
	}
	ch := resp["choices"].([]any)[0].(map[string]any)
	msg := ch["message"].(map[string]any)
	if got := msg["refusal"]; got != "denied" {
		t.Fatalf("message 快照聚合丢失 refusal：got=%#v 完整 message=%v", got, msg)
	}
	if c, _ := msg["content"].(string); strings.Contains(c, "not-answer") {
		t.Fatalf("拒答场景不应把 reasoning_content 混入 content：%q", c)
	}
	if EmptyCompletion(resp) {
		t.Fatalf("带非空 refusal 的响应不能被判成 EmptyCompletion：%v", resp)
	}

	// delta 分片 refusal 跨片拼接
	deltaSSE := "data: {\"id\":\"r2\",\"model\":\"glm-5.2\",\"choices\":[{\"index\":0,\"delta\":{\"refusal\":\"den\"}}]}\n\n" +
		"data: {\"id\":\"r2\",\"model\":\"glm-5.2\",\"choices\":[{\"index\":0,\"delta\":{\"refusal\":\"ied\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
	r2, err := Aggregate(strings.NewReader(deltaSSE))
	if err != nil {
		t.Fatalf("delta Aggregate 失败：%v", err)
	}
	m2 := r2["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
	if m2["refusal"] != "denied" {
		t.Fatalf("delta.refusal 分片拼接丢失：%#v", m2["refusal"])
	}

	// 流内迟到 error 帧 + 已产出 refusal：refusal 属于已交付产出，不该判成零产出错误
	errFrameSSE := "data: {\"id\":\"r3\",\"model\":\"glm-5.2\",\"choices\":[{\"index\":0,\"delta\":{\"refusal\":\"denied\"}}]}\n\n" +
		"data: {\"error\":{\"code\":\"rate_limit\",\"message\":\"quota\"}}\n\n" +
		"data: {\"id\":\"r3\",\"model\":\"glm-5.2\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
	r3, err := Aggregate(strings.NewReader(errFrameSSE))
	if err != nil {
		t.Fatalf("已有 refusal 产出的流不应因迟到 error 帧判失败：%v", err)
	}
	m3 := r3["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
	if m3["refusal"] != "denied" {
		t.Fatalf("迟到 error 帧场景下 refusal 丢失：%v", m3)
	}
}
