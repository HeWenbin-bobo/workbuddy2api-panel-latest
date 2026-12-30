// sse_snapshot_fix_test.go message 快照（choices[].message）在流式与非流式聚合中的正确归一回归。
//
// 覆盖三类本仓曾真实存在的缺陷（借鉴 ithtelab/workbuddy-manager #632 / 0118 思想，按本仓语义重写）：
//  1. Aggregate 用单一 gotAnyContent 守卫：已有正文 delta 后到达的 message.tool_calls 被整块丢弃；
//     只有 reasoning/tool_calls 分片尚无正文时 message 快照又把 reasoning/arguments 重复拼接翻倍。
//  2. 连续累计快照 message（"Hello" → "Hello world"）在 Aggregate 中被第二条跳过丢字，在
//     StreamHint 中无状态逐帧转 delta 导致客户端拼出 "HelloHello world"、arguments 拼接翻倍。
//  3. StreamHint 在 message→delta 转换之前跑工具名归一，message 里的 tool_calls 绕过 id/type 补齐；
//     object 非 chat.completion.chunk 时原样透传。
package upstream

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAggregateMessageSnapshotFieldSemantics(t *testing.T) {
	t.Run("reasoning_then_full_message_snapshot_no_double", func(t *testing.T) {
		s := "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"思考中\"}}]}\n\n" +
			"data: {\"choices\":[{\"message\":{\"role\":\"assistant\",\"content\":\"答案\",\"reasoning_content\":\"思考中\",\"tool_calls\":[{\"id\":\"c1\",\"type\":\"function\",\"function\":{\"name\":\"f\",\"arguments\":\"{\\\"a\\\":1}\"}}]}}]}\n\n" +
			"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n"
		resp, err := Aggregate(strings.NewReader(s))
		if err != nil {
			t.Fatalf("Aggregate err: %v", err)
		}
		ch := resp["choices"].([]any)[0].(map[string]any)
		msg := ch["message"].(map[string]any)
		if got := msg["reasoning_content"]; got != "思考中" {
			t.Fatalf("reasoning_content 被快照重复拼接，得到 %q 期望 %q", got, "思考中")
		}
		if got := msg["content"]; got != "答案" {
			t.Fatalf("content=%v want 答案", got)
		}
		tcs := toToolSlice(msg["tool_calls"])
		if len(tcs) != 1 {
			t.Fatalf("tool_calls 数量=%d want 1", len(tcs))
		}
		fn := tcs[0]["function"].(map[string]any)
		if got := fn["arguments"]; got != `{"a":1}` {
			t.Fatalf("arguments 拼接翻倍，得到 %q", got)
		}
	})

	t.Run("content_delta_then_message_tool_calls_not_dropped", func(t *testing.T) {
		s := "data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\n" +
			"data: {\"choices\":[{\"message\":{\"role\":\"assistant\",\"content\":\"你好\",\"tool_calls\":[{\"id\":\"t1\",\"type\":\"function\",\"function\":{\"name\":\"g\",\"arguments\":\"{\\\"x\\\":2}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n"
		resp, err := Aggregate(strings.NewReader(s))
		if err != nil {
			t.Fatalf("Aggregate err: %v", err)
		}
		msg := resp["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
		if got := msg["content"]; got != "你好" {
			t.Fatalf("content=%v want 你好（不重复拼接）", got)
		}
		tcs := toToolSlice(msg["tool_calls"])
		if len(tcs) != 1 {
			t.Fatalf("已有正文后到达的 message.tool_calls 被丢弃：len=%d want 1", len(tcs))
		}
	})

	t.Run("consecutive_incremental_snapshots_keep_full_text", func(t *testing.T) {
		s := "data: {\"choices\":[{\"message\":{\"role\":\"assistant\",\"content\":\"Hello\"}}]}\n\n" +
			"data: {\"choices\":[{\"message\":{\"content\":\"Hello world\"}}]}\n\n" +
			"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
		resp, err := Aggregate(strings.NewReader(s))
		if err != nil {
			t.Fatalf("Aggregate err: %v", err)
		}
		msg := resp["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
		if got := msg["content"]; got != "Hello world" {
			t.Fatalf("连续递增 message 快照丢后半段，content=%q want \"Hello world\"", got)
		}
	})
}

// 解析 StreamHint 输出的 SSE 流，按 OpenAI 客户端常规累加规则拼回 content / reasoning / tool_calls，
// 并收集每帧 object 与工具 name/id 出现次数。
func parseStreamHintOutput(t *testing.T, body string) (content, reasoning string, args string, names []string, objects []string, firstIDs []string) {
	t.Helper()
	toolSeen := map[int]bool{}
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(payload), &obj); err != nil {
			continue
		}
		if o, ok := obj["object"].(string); ok {
			objects = append(objects, o)
		}
		chs, _ := obj["choices"].([]any)
		for _, ci := range chs {
			c, _ := ci.(map[string]any)
			if c == nil {
				continue
			}
			d, _ := c["delta"].(map[string]any)
			if d == nil {
				continue
			}
			if s, ok := d["content"].(string); ok {
				content += s
			}
			if s, ok := d["reasoning_content"].(string); ok {
				reasoning += s
			}
			if tcs, ok := d["tool_calls"].([]any); ok {
				for ti, tci := range tcs {
					tc, _ := tci.(map[string]any)
					if tc == nil {
						continue
					}
					idx := ti
					if v, ok := tc["index"].(float64); ok {
						idx = int(v)
					}
					if fn, ok := tc["function"].(map[string]any); ok {
						if n, ok := fn["name"].(string); ok && n != "" {
							names = append(names, n)
						}
						if a, ok := fn["arguments"].(string); ok {
							args += a
						}
					}
					if id, ok := tc["id"].(string); ok && id != "" {
						firstIDs = append(firstIDs, id)
					}
					toolSeen[idx] = true
				}
			}
		}
	}
	return
}

func TestStreamHintMessageSnapshotDeltaConversion(t *testing.T) {
	s := "data: {\"id\":\"m1\",\"object\":\"chat.completion\",\"choices\":[{\"index\":0,\"message\":{\"role\":\"assistant\",\"content\":\"Hello\",\"tool_calls\":[{\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"fn\",\"arguments\":\"{\\\"pa\"}}]}}]}\n\n" +
		"data: {\"id\":\"m1\",\"object\":\"chat.completion\",\"choices\":[{\"index\":0,\"message\":{\"content\":\"Hello world\",\"tool_calls\":[{\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"fn\",\"arguments\":\"{\\\"path\\\":\\\"a\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n" +
		"data: [DONE]\n\n"
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(s), nil); err != nil {
		t.Fatalf("StreamHint err: %v", err)
	}
	content, _, args, names, objects, ids := parseStreamHintOutput(t, rec.Body.String())
	if content != "Hello world" {
		t.Fatalf("StreamHint 快照流正文拼接错误：content=%q want \"Hello world\"", content)
	}
	if args != `{"path":"a"}` {
		t.Fatalf("StreamHint 快照流工具参数拼接错误：args=%q want %q", args, `{"path":"a"}`)
	}
	if len(names) != 1 || names[0] != "fn" {
		t.Fatalf("工具 name 应只出现一次首片，实际 %v", names)
	}
	for _, o := range objects {
		if o != "chat.completion.chunk" {
			t.Fatalf("流式帧 object 应统一为 chat.completion.chunk，出现 %q", o)
		}
	}
	// id 只在首片出现（normalizeStreamToolCallIDs 契约），由 message 转来的 tool_calls 也必须遵守。
	if len(ids) != 1 {
		t.Fatalf("转换后的 tool_calls 应经过 id 归一（仅首片带 id），实际 id 出现次数=%d (%v)", len(ids), ids)
	}
}

func toToolSlice(v any) []map[string]any {
	switch t := v.(type) {
	case []map[string]any:
		return t
	case []any:
		out := make([]map[string]any, 0, len(t))
		for _, e := range t {
			if m, ok := e.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	}
	return nil
}
