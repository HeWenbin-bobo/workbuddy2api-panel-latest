// 对照 hub #162：GLM 常见字段形态（thinking.clear_thinking、thinking.type=adaptive、
// enable_thinking 与 thinking/reasoning_effort 共存、空串 reasoning_effort）出站前
// 不应被网关改写或删除（透传由上游自行处理；网关只做自己的档位对齐）。
package upstream

import (
	"encoding/json"
	"testing"
)

func TestGLMThinkingFieldsPassThrough(t *testing.T) {
	efforts := map[string][]string{"glm-5.4": {"low", "high", "max"}}
	body := `{"model":"glm-5.4","messages":[{"role":"user","content":"hi"}],` +
		`"thinking":{"type":"adaptive","clear_thinking":false},` +
		`"enable_thinking":true,"reasoning_effort":"high"}`
	out := PrepareBodyOptWithEfforts([]byte(body), false, efforts)
	var obj map[string]any
	if err := json.Unmarshal(out, &obj); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	th, ok := obj["thinking"].(map[string]any)
	if !ok || th["type"] != "adaptive" || th["clear_thinking"] != false {
		t.Fatalf("thinking 字段被改坏: %v", obj["thinking"])
	}
	if obj["enable_thinking"] != true {
		t.Fatalf("enable_thinking 被丢: %v", obj["enable_thinking"])
	}
	if obj["reasoning_effort"] != "high" {
		t.Fatalf("reasoning_effort=%v want high", obj["reasoning_effort"])
	}
}

func TestGLMEmptyReasoningEffortPassThrough(t *testing.T) {
	efforts := map[string][]string{"glm-5.4": {"low", "high", "max"}}
	body := `{"model":"glm-5.4","messages":[{"role":"user","content":"hi"}],"reasoning_effort":""}`
	out := PrepareBodyOptWithEfforts([]byte(body), false, efforts)
	var obj map[string]any
	if err := json.Unmarshal(out, &obj); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if v, ok := obj["reasoning_effort"]; !ok || v != "" {
		t.Fatalf("空串 reasoning_effort 应原样透传（上游自处理），got %v", v)
	}
}
