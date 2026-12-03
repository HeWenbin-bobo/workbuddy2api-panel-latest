// protocol_fixes_test.go 2026-12-03 协议审查的三条 HIGH 回归位。
//
// 三条都是「静默丢内容」型缺陷：客户端不报错、网关日志不异常，只是
// 输出少了东西。没有测试钉住，下一次改动就会复发。
package server

import (
	"encoding/json"
	"testing"
)

// H1：Responses 的 max_output_tokens 必须翻译成 chat 的 max_tokens。
func TestResponsesMaxOutputTokensTranslated(t *testing.T) {
	src := []byte(`{"model":"gpt-5.3-codex","input":"hi","max_output_tokens":4096}`)
	got, _, _, err := responsesToChat(src)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(got, &obj); err != nil {
		t.Fatal(err)
	}
	if _, ok := obj["max_output_tokens"]; ok {
		t.Fatalf("max_output_tokens 不该透传给上游: %v", obj)
	}
	if obj["max_tokens"] != float64(4096) {
		t.Fatalf("max_tokens=%v want 4096", obj["max_tokens"])
	}
	// 显式 max_tokens 优先：客户端同时给两个键时以 chat 语义为准。
	got, _, _, _ = responsesToChat([]byte(`{"model":"m","input":"hi","max_tokens":100,"max_output_tokens":4096}`))
	_ = json.Unmarshal(got, &obj)
	if obj["max_tokens"] != float64(100) {
		t.Fatalf("显式 max_tokens 应优先，得到 %v", obj["max_tokens"])
	}
}

// H3：正文与 finish_reason 同帧时，正文必须先下发（否则续写接缝丢一段）。
// stripFinishForEmit 是这条修复的核心：拆出无终态的纯 delta 帧。
func TestStripFinishForEmit(t *testing.T) {
	// 正文 + finish 同帧 → 拆出保留正文、去掉 finish_reason 的帧。
	p := `{"choices":[{"index":0,"delta":{"content":"最后一段"},"finish_reason":"length"}]}`
	got, ok := stripFinishForEmit(p)
	if !ok {
		t.Fatal("含可见正文的同帧应可拆分")
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(got), &obj); err != nil {
		t.Fatal(err)
	}
	ch := obj["choices"].([]any)[0].(map[string]any)
	if _, has := ch["finish_reason"]; has {
		t.Fatalf("拆出的帧不该带 finish_reason（客户端会以为本段已结束）: %s", got)
	}
	if d := ch["delta"].(map[string]any); d["content"] != "最后一段" {
		t.Fatalf("正文丢失: %v", d)
	}

	// 纯 finish 帧（无可见 delta）→ 不拆，整帧继续走 tail。
	if _, ok := stripFinishForEmit(`{"choices":[{"index":0,"delta":{},"finish_reason":"length"}]}`); ok {
		t.Fatal("无可见正文的 finish 帧不该拆")
	}
	// 非法 JSON → 不拆（保持原样回放）。
	if _, ok := stripFinishForEmit(`{not json`); ok {
		t.Fatal("非法 JSON 不该拆")
	}
}
