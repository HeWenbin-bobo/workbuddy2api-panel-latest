package upstream

import "testing"

// TestStripToolCallNamesDropsLeadingEmptyName 首片或中间片下发 "name":"" 占位时
// 必须删除 name 键（防客户端 name ?? prev 把已有工具名覆盖成空串），且不污染 seen，
// 后片到达的真实 name 仍能正常发出；signature 与只动 name 的契约不变。
func TestStripToolCallNamesDropsLeadingEmptyName(t *testing.T) {
	mk := func(name any, args string, withName bool) map[string]any {
		fn := map[string]any{"arguments": args}
		if withName {
			fn["name"] = name
		}
		return map[string]any{"choices": []any{map[string]any{"delta": map[string]any{
			"tool_calls": []any{map[string]any{"index": float64(0), "id": "call_1", "type": "function", "function": fn}},
		}}}}
	}
	fnOf := func(f map[string]any) map[string]any {
		return f["choices"].([]any)[0].(map[string]any)["delta"].(map[string]any)["tool_calls"].([]any)[0].(map[string]any)["function"].(map[string]any)
	}

	seen := map[string]bool{}
	// 第 0 片：空串 name + arguments → name 键被删，seen 不置位
	f0 := mk("", `{"a":`, true)
	stripToolCallNames(f0, seen)
	if _, ok := fnOf(f0)["name"]; ok {
		t.Fatalf("首片空串 name 应被删除: %#v", fnOf(f0))
	}
	if seen["i:0"] {
		t.Fatal("空串 name 不得置 seen")
	}
	f0tc := f0["choices"].([]any)[0].(map[string]any)["delta"].(map[string]any)["tool_calls"].([]any)[0].(map[string]any)
	if f0tc["id"] != "call_1" || f0tc["type"] != "function" || fnOf(f0)["arguments"] != `{"a":` {
		t.Fatalf("只应删空 name，id/type/arguments 不得改动: %#v", f0tc)
	}
	// 第 1 片：无 name 键 → 不补键、不误删
	f1 := mk(nil, `"x"`, false)
	stripToolCallNames(f1, seen)
	if _, ok := fnOf(f1)["name"]; ok {
		t.Fatalf("无 name 的分片不应多出 name 键: %#v", fnOf(f1))
	}
	// 第 2 片：真实 name 到达 → 正常保留并置 seen
	f2 := mk("Read", `}`, true)
	stripToolCallNames(f2, seen)
	if got := fnOf(f2)["name"]; got != "Read" {
		t.Fatalf("后到的真实 name 应保留，得到 %v", got)
	}
	if !seen["i:0"] {
		t.Fatal("真实 name 发出后应置 seen")
	}
	// 第 3 片：重复非空 name 与空串 name 都删，id/arguments 原样
	f3 := mk("Read", "z", true)
	stripToolCallNames(f3, seen)
	if _, ok := fnOf(f3)["name"]; ok {
		t.Fatal("seen 后重复 name 应删")
	}
	tc := f3["choices"].([]any)[0].(map[string]any)["delta"].(map[string]any)["tool_calls"].([]any)[0].(map[string]any)
	if tc["id"] != "call_1" || tc["type"] != "function" || fnOf(f3)["arguments"] != "z" {
		t.Fatalf("只应删 name，其它字段被动了: %#v", tc)
	}
}
