package upstream

// 出站历史里截断 tool_calls 的成对剔除（hub v2.8.2）：
// 断流后客户端把 arguments 半截 JSON 的 tool_call 写回历史，出站原样带上去会被上游
// 11133 拒整包。复用 isTruncatedArguments：非空且 JSON 解析失败判残缺，与结果成对剔除；
// 空串（无参工具）/ 合法 JSON 原样保留（零改动）。
import (
	"reflect"
	"testing"
)

func TestCleanupOrphanToolCallsTruncatedArgs(t *testing.T) {
	assistant := func(calls ...any) map[string]any {
		return map[string]any{"role": "assistant", "content": "", "tool_calls": calls}
	}
	call := func(id, name, args string) map[string]any {
		return map[string]any{"id": id, "type": "function",
			"function": map[string]any{"name": name, "arguments": args}}
	}
	tool := func(id, out string) map[string]any {
		return map[string]any{"role": "tool", "tool_call_id": id, "content": out}
	}
	user := func(txt string) map[string]any { return map[string]any{"role": "user", "content": txt} }

	t.Run("truncated call and its result dropped in pair", func(t *testing.T) {
		in := []any{
			user("q"),
			assistant(call("c1", "Bash", `{"cmd":"ls`), call("c2", "Read", `{"path":"a.txt"}`)),
			tool("c1", "half"),
			tool("c2", "ok"),
			user("next"),
		}
		out, changed := cleanupOrphanToolCalls(in)
		if !changed {
			t.Fatal("应发生删除")
		}
		// assistant 只剩 c2；c1 的 tool 结果也删掉。
		asst := out[1].(map[string]any)
		tcs := asst["tool_calls"].([]any)
		if len(tcs) != 1 || tcs[0].(map[string]any)["id"] != "c2" {
			t.Fatalf("应只保留 c2，实际 %v", tcs)
		}
		// 结果只剩 c2。
		var toolIDs []string
		for _, m := range out {
			if mm, ok := m.(map[string]any); ok && mm["role"] == "tool" {
				toolIDs = append(toolIDs, mm["tool_call_id"].(string))
			}
		}
		if !reflect.DeepEqual(toolIDs, []string{"c2"}) {
			t.Fatalf("tool 结果应只剩 c2，实际 %v", toolIDs)
		}
	})

	t.Run("valid and empty arguments untouched", func(t *testing.T) {
		in := []any{
			user("q"),
			assistant(call("c1", "Bash", `{"cmd":"ls"}`), call("c2", "Ping", "")),
			tool("c1", "ok"),
			tool("c2", "pong"),
		}
		out, changed := cleanupOrphanToolCalls(in)
		if changed {
			t.Fatalf("合法/空参数不应改动: %v", out)
		}
		if len(out) != 4 {
			t.Fatalf("消息数变了: %d", len(out))
		}
	})

	t.Run("only truncated call leaves no tool_calls key", func(t *testing.T) {
		in := []any{
			user("q"),
			assistant(call("c1", "Bash", `{"cmd":`)),
			tool("c1", "x"),
			user("next"),
		}
		out, changed := cleanupOrphanToolCalls(in)
		if !changed {
			t.Fatal("应发生删除")
		}
		for _, m := range out {
			mm := m.(map[string]any)
			if mm["role"] == "assistant" {
				if _, has := mm["tool_calls"]; has {
					t.Fatalf("只剩残缺调用时应删掉 tool_calls 键: %v", mm)
				}
			}
			if mm["role"] == "tool" {
				t.Fatalf("孤儿 tool 结果应被删: %v", mm)
			}
		}
	})
}
