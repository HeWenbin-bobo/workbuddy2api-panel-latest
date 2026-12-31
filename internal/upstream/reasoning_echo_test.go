package upstream

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

const echoReasoningR = "我们需要先仔细分析这个问题的背景与约束条件，然后逐步推导出正确的答案。" // 31 字 ≥16

func collectStreamContents(t *testing.T, raw string) (string, int, int) {
	t.Helper()
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(raw), nil); err != nil {
		t.Fatalf("StreamHint err: %v", err)
	}
	body := rec.Body.String()
	var sb strings.Builder
	finCount := 0
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "data: ") || line == "data: [DONE]" {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(line[6:]), &m) != nil {
			continue
		}
		chs, _ := m["choices"].([]any)
		if len(chs) == 0 {
			continue
		}
		c := chs[0].(map[string]any)
		if fr, ok := c["finish_reason"].(string); ok && fr != "" {
			finCount++
		}
		if d, ok := c["delta"].(map[string]any); ok {
			if s, ok := d["content"].(string); ok {
				sb.WriteString(s)
			}
		}
	}
	doneCount := strings.Count(body, "data: [DONE]")
	return sb.String(), finCount, doneCount
}

func sseLines(chunks ...string) string {
	out := ""
	for _, c := range chunks {
		out += "data: " + c + "\n\n"
	}
	return out + "data: [DONE]\n\n"
}

func TestAggregateStripsReasoningEcho(t *testing.T) {
	mk := func(content string) string {
		b, _ := json.Marshal(map[string]any{
			"id": "e1", "object": "chat.completion", "model": "deepseek-v4.1-flash",
			"choices": []any{map[string]any{"index": 0, "message": map[string]any{
				"role": "assistant", "reasoning_content": echoReasoningR, "content": content,
			}, "finish_reason": "stop"}},
		})
		return sseLines(string(b))
	}
	cases := []struct{ in, want string }{
		{echoReasoningR, ""},
		{echoReasoningR + echoReasoningR + "正文答案", "正文答案"},
		{" \n" + echoReasoningR + "正文答案", "正文答案"},
		{"这是完全不一样的正常回答。", "这是完全不一样的正常回答。"},
	}
	for i, tc := range cases {
		resp, err := Aggregate(strings.NewReader(mk(tc.in)))
		if err != nil {
			t.Fatalf("case %d Aggregate err: %v", i, err)
		}
		msg := resp["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
		got, _ := msg["content"].(string)
		if got != tc.want {
			t.Fatalf("case %d 非流式回显剥离不符：got %q want %q", i, got, tc.want)
		}
	}
	// 短思考（<16 字）不剥，且未剥到回显时原样保留首尾空白
	shortB, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{
		"message": map[string]any{"reasoning_content": "短思考十个字左右吧", "content": "  短思考十个字左右吧开头"}, "finish_reason": "stop",
	}}})
	resp, _ := Aggregate(strings.NewReader(sseLines(string(shortB))))
	msg := resp["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
	if msg["content"] != "  短思考十个字左右吧开头" {
		t.Fatalf("未剥到回显时应逐字节保留原 content：%q", msg["content"])
	}
}

func TestStreamHintStripsReasoningEchoPerRune(t *testing.T) {
	// reasoning 逐字分片 → content 逐字分片发同样的 R → 再发正文
	frames := []string{}
	for _, r := range echoReasoningR {
		b, _ := json.Marshal(map[string]any{"id": "s1", "model": "deepseek-v4.1-flash", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"reasoning_content": string(r)}}}})
		frames = append(frames, string(b))
	}
	for _, r := range echoReasoningR {
		b, _ := json.Marshal(map[string]any{"id": "s1", "model": "deepseek-v4.1-flash", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": string(r)}}}})
		frames = append(frames, string(b))
	}
	b, _ := json.Marshal(map[string]any{"id": "s1", "model": "deepseek-v4.1-flash", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": "真正的正文答案"}}}})
	frames = append(frames, string(b))
	frames = append(frames, `{"id":"s1","model":"deepseek-v4.1-flash","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`)

	got, fin, done := collectStreamContents(t, sseLines(frames...))
	if got != "真正的正文答案" {
		t.Fatalf("流式逐字回显应剥净只留正文：got %q want %q", got, "真正的正文答案")
	}
	if fin != 1 || done != 1 {
		t.Fatalf("终态与 [DONE] 必须恰好各 1 个：fin=%d done=%d", fin, done)
	}
}

func TestStreamHintEchoNormalReplyAndFlushBoundaries(t *testing.T) {
	// ① 正常回复首字就分叉：立即完整透传（不等后续）
	bR, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"reasoning_content": echoReasoningR}}}})
	bC, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": "答案与思考完全不同"}}}})
	got, _, _ := collectStreamContents(t, sseLines(string(bR), string(bC), `{"choices":[{"delta":{},"finish_reason":"stop"}]}`))
	if got != "答案与思考完全不同" {
		t.Fatalf("正常分叉正文不得被扣留或改写：%q", got)
	}

	// ② 已剥掉第 1 次完整回显后，第 2 段只发了 R 的前 10 字（仍是 target 前缀未证伪）就 EOF：
	// 前 10 字残余缓冲必须经 end() 吐出（客户端收 part），且不能重吐第 1 次已剥的 R。
	part := string([]rune(echoReasoningR)[:10])
	bR, _ = json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"reasoning_content": echoReasoningR}}}})
	b1, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": echoReasoningR}}}})
	bP, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": part}}}})
	gotEOF, _, _ := collectStreamContents(t, "data: "+string(bR)+"\n\ndata: "+string(b1)+"\n\ndata: "+string(bP)+"\n\n")
	if gotEOF != part {
		t.Fatalf("剥过 1 次后 EOF 残余前缀处理错误：got %q want %q（不得多吐已剥的 R 也不得丢 part）", gotEOF, part)
	}

	// ③ 双次回显 + tool_calls 帧触发 flush：正文剥净、恰好一个 finish_reason=tool_calls
	bR2, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"reasoning_content": echoReasoningR}}}})
	echoDouble := echoReasoningR + echoReasoningR
	bD, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"content": echoDouble + "工具前正文"}}}})
	bTool := `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"Read","arguments":"{\"a\":1}"}}]}}]}`
	got2, _, done2 := collectStreamContents(t, sseLines(string(bR2), string(bD), bTool, `{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`))
	if got2 != "工具前正文" || done2 != 1 {
		t.Fatalf("双次回显+工具帧结果不符：got=%q want='工具前正文' done=%d", got2, done2)
	}
}
