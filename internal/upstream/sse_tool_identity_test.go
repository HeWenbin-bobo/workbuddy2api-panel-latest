package upstream

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func toolStreamFrames(t *testing.T, raw string) []map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(raw), nil); err != nil {
		t.Fatalf("StreamHint: %v", err)
	}
	var out []map[string]any
	for _, line := range strings.Split(rec.Body.String(), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		p := strings.TrimSpace(strings.TrimPrefix(line, "data: "))
		if p == "" || p == "[DONE]" {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(p), &m) == nil {
			out = append(out, m)
		}
	}
	return out
}

func firstTool(t *testing.T, f map[string]any) map[string]any {
	t.Helper()
	chs := f["choices"].([]any)
	c := chs[0].(map[string]any)
	d := c["delta"].(map[string]any)
	tcs, _ := d["tool_calls"].([]any)
	if len(tcs) == 0 {
		t.Fatalf("no tool_calls in frame: %#v", f)
	}
	return tcs[0].(map[string]any)
}

// TestStreamHintKeepsFirstToolCallID 借鉴 ithtelab 0081 / #547：后续分片带 id:"" 或重复 id
// 时不得写出（防累加型拼成两个 id、覆盖型被清空）；首片带 id/type 原样保留。
func TestStreamHintKeepsFirstToolCallID(t *testing.T) {
	raw := "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_real\",\"type\":\"function\",\"function\":{\"name\":\"lookup\",\"arguments\":\"{\"}}]}}]}\n\n" +
		"data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"\",\"type\":\"\",\"function\":{\"name\":\"lookup\",\"arguments\":\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n" +
		"data: [DONE]\n\n"
	frames := toolStreamFrames(t, raw)
	if len(frames) != 2 {
		t.Fatalf("frames=%d want 2", len(frames))
	}
	f0 := firstTool(t, frames[0])
	if f0["id"] != "call_real" || f0["type"] != "function" {
		t.Fatalf("首片 id/type 丢失: %#v", f0)
	}
	fn0 := f0["function"].(map[string]any)
	if fn0["name"] != "lookup" {
		t.Fatalf("首片 name 丢失: %#v", f0)
	}
	f1 := firstTool(t, frames[1])
	if _, ok := f1["id"]; ok {
		t.Fatalf("后续分片不应带 id 键: %#v", f1)
	}
	if _, ok := f1["type"]; ok {
		t.Fatalf("后续分片空白 type 应删键: %#v", f1)
	}
	fn1 := f1["function"].(map[string]any)
	if _, ok := fn1["name"]; ok {
		t.Fatalf("已发过 name 后重复 name 应被 stripToolCallNames 删除: %#v", f1)
	}
	if fn1["arguments"] != "}" {
		t.Fatalf("arguments 不应受影响: %#v", f1)
	}
}

// TestStreamHintFillsBlankFirstToolCallIDAndLateName 首片 id 空白补 call_wb_、type 补 function；
// 首片缺 name 时后到的 name 不被删（stripToolCallNames 既有 latch 语义保留）。
func TestStreamHintFillsBlankFirstToolCallIDAndLateName(t *testing.T) {
	raw := "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"   \",\"function\":{\"arguments\":\"{\"}}]}}]}\n\n" +
		"data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"\",\"function\":{\"name\":\"lookup\",\"arguments\":\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n" +
		"data: [DONE]\n\n"
	frames := toolStreamFrames(t, raw)
	f0 := firstTool(t, frames[0])
	id, _ := f0["id"].(string)
	if !strings.HasPrefix(id, "call_wb_") || len(id) <= len("call_wb_") {
		t.Fatalf("首片空白 id 应补 call_wb_xxx，got %q", id)
	}
	if f0["type"] != "function" {
		t.Fatalf("首片空白 type 应补 function: %#v", f0)
	}
	f1 := firstTool(t, frames[1])
	fn1 := f1["function"].(map[string]any)
	if fn1["name"] != "lookup" {
		t.Fatalf("首片缺 name 时后片 name 必须保留: %#v", f1)
	}
	if _, ok := f1["id"]; ok {
		t.Fatalf("后片 id 不应写出: %#v", f1)
	}
}

// TestAggregateToolCallIdentityStability Aggregate 合并：id/type/name 不被后续空白或覆盖分片改写，
// 整条流未给 id/type 时收尾补齐，保证非空（OpenAI message.tool_calls 规范）。
func TestAggregateToolCallIdentityStability(t *testing.T) {
	// 合并按 index 归位：测同一 index 的后续覆盖分片不得覆盖首个非空 id/name。
	raw := "data: {\"id\":\"x1\",\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"lookup\",\"arguments\":\"{\"}}]}}]}\n\n" +
		"data: {\"id\":\"x1\",\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_other\",\"function\":{\"name\":\"other\",\"arguments\":\"}\"}}]}}]}\n\n" +
		"data: {\"id\":\"x1\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n" +
		"data: [DONE]\n\n"
	resp, err := Aggregate(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	calls := resp["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)["tool_calls"].([]map[string]any)
	tc := calls[0]
	fn := tc["function"].(map[string]any)
	if tc["id"] != "call_1" || fn["name"] != "lookup" || fn["arguments"] != "{}" {
		t.Fatalf("后续分片覆盖了首个非空 id/name 或参数拼接错误: %#v", tc)
	}

	// 整条流无 id/type：
	raw2 := "data: {\"id\":\"x1\",\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"name\":\"lookup\",\"arguments\":\"{}\"}}]}}]}\n\n" +
		"data: {\"id\":\"x1\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n" +
		"data: [DONE]\n\n"
	resp2, err := Aggregate(strings.NewReader(raw2))
	if err != nil {
		t.Fatal(err)
	}
	tc2 := resp2["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)["tool_calls"].([]map[string]any)[0]
	if id, _ := tc2["id"].(string); !strings.HasPrefix(id, "call_wb_") {
		t.Fatalf("缺 id 的聚合 tool_call 应补非空 id: %#v", tc2)
	}
	if tc2["type"] != "function" {
		t.Fatalf("缺 type 的聚合 tool_call 应补 function: %#v", tc2)
	}
}

// TestStreamHintNoIndexMultipleToolCallsKeepIDs 钉住评审 HIGH #1：上游不发 index、靠 id 区分
// 并行工具调用时，第二个（及同帧多个）未见过的新 id 绝不能被删；其后的空白 id 延续分片也不带 id。
func TestStreamHintNoIndexMultipleToolCallsKeepIDs(t *testing.T) {
	// 同帧两个无 index 的调用 + 跨帧延续 + 跨帧第二个调用
	raw := "data: {\"choices\":[{\"delta\":{\"tool_calls\":[" +
		"{\"id\":\"call_A\",\"function\":{\"name\":\"foo\",\"arguments\":\"{\"}}," +
		"{\"id\":\"call_B\",\"function\":{\"name\":\"bar\",\"arguments\":\"{\\\"x\\\":\"}}" +
		"]}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"id\":\"\",\"function\":{\"arguments\":\"1}\"}}]}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"id\":\"call_C\",\"function\":{\"name\":\"baz\",\"arguments\":\"{}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n" +
		"data: [DONE]\n\n"
	frames := toolStreamFrames(t, raw)
	if len(frames) != 3 {
		t.Fatalf("frames=%d want 3", len(frames))
	}
	// 第 1 帧有 2 个 tool_calls
	tcs0 := frames[0]["choices"].([]any)[0].(map[string]any)["delta"].(map[string]any)["tool_calls"].([]any)
	if tcs0[0].(map[string]any)["id"] != "call_A" || tcs0[1].(map[string]any)["id"] != "call_B" {
		t.Fatalf("同帧无 index 多调用的 id 被删: %#v", tcs0)
	}
	// 第 2 帧延续分片：不带 id
	tc1 := firstTool(t, frames[1])
	if _, ok := tc1["id"]; ok {
		t.Fatalf("延续分片不应带 id: %#v", tc1)
	}
	// 第 3 帧新调用 call_C：必须保留 id
	tc2 := firstTool(t, frames[2])
	if tc2["id"] != "call_C" {
		t.Fatalf("跨帧第二个无 index 调用 id 被删: %#v", tc2)
	}
}

// TestStreamHintRepeatedNonEmptyTypeStripped 后续分片重复非空 type（"function"）也删除，防累加客户端拼出 functionfunction。
func TestStreamHintRepeatedNonEmptyTypeStripped(t *testing.T) {
	raw := "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"f\",\"arguments\":\"{\"}}]}}]}\n\n" +
		"data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"type\":\"function\",\"function\":{\"arguments\":\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n" +
		"data: [DONE]\n\n"
	frames := toolStreamFrames(t, raw)
	f1 := firstTool(t, frames[1])
	if _, ok := f1["type"]; ok {
		t.Fatalf("后续分片非空 type 也应删除: %#v", f1)
	}
}

// TestNewToolCallIDNoCollision 连续生成 1000 个兜底 id 无碰撞且长度充足（不截断时间戳段）。
func TestNewToolCallIDNoCollision(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		id := newToolCallID()
		if !strings.HasPrefix(id, "call_wb_") || len(id) != len("call_wb_")+32 {
			t.Fatalf("unexpected id format %q", id)
		}
		if seen[id] {
			t.Fatalf("collision at %q", id)
		}
		seen[id] = true
	}
}
