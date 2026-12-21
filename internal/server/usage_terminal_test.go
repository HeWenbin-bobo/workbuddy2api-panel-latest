package server

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// 本文件钉「usage 怎么收尾」这条协议契约（2026-12-11，经 new-api 调 Claude 断流）。
//
// 现场：31d1e21 为空 choices 帧补假 choice 的严格客户端兼容改动，把末段 usage 帧
// 变成了 `choices:[{index:0,delta:{}}] + usage`。OpenAI 兼容网关（new-api）的
// OpenAI→Claude 流转换只认两种收尾信号——(a) usage 帧 choices 为空数组；
// (b) finish_reason 与 usage 同帧——假 choice 帧两条都不满足，于是不补
// message_delta/message_stop，Claude Code 报 "Connection lost mid-response"，
// usage 与输出 token 全丢。
//
// 修复口径：usage 并进最后一条终态帧（走 (b)）；实在没有终态帧才退回标准纯
// usage 帧 choices:[]（走 (a)）。

// utParseChunks 把 continueReader 的输出拆成 JSON 帧与 [DONE] 条数。
func utParseChunks(t *testing.T, s string) (chunks []map[string]any, done int) {
	t.Helper()
	for _, f := range strings.Split(s, "\n\n") {
		line, ok := strings.CutPrefix(f, "data: ")
		if !ok || line == "" {
			continue
		}
		if line == "[DONE]" {
			done++
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(line), &obj); err != nil {
			t.Fatalf("帧不是合法 JSON: %v\n%s", err, line)
		}
		chunks = append(chunks, obj)
	}
	return chunks, done
}

// utAssertNoFakeChoiceUsage 全流不得出现「假 choice + usage」帧，也不得有 usage 之外的
// 空 choices 帧；usage 必须恰好出现一次且落在带 finish_reason 的终态帧上。
func utAssertNoFakeChoiceUsage(t *testing.T, chunks []map[string]any, wantFinish string) {
	t.Helper()
	usageFrames := 0
	for _, obj := range chunks {
		chs, _ := obj["choices"].([]any)
		u, hasUsage := obj["usage"].(map[string]any)
		if !hasUsage || u == nil {
			if len(chs) == 0 {
				t.Errorf("严格客户端会拒收的空 choices 帧: %v", obj)
			}
			continue
		}
		usageFrames++
		finish := ""
		for _, ci := range chs {
			c, _ := ci.(map[string]any)
			if c == nil {
				continue
			}
			if fr, _ := c["finish_reason"].(string); fr != "" {
				finish = fr
			}
			d, _ := c["delta"].(map[string]any)
			if finish == "" && len(d) == 0 {
				t.Errorf("假 choice + usage 帧（OpenAI 网关认不出收尾）: %v", obj)
			}
		}
		if finish != wantFinish {
			t.Errorf("usage 应并到 finish_reason=%q 的终态帧上，got finish=%q: %v", wantFinish, finish, obj)
		}
	}
	if usageFrames != 1 {
		t.Errorf("usage 帧数=%d want 1", usageFrames)
	}
}

// TestContinueReaderUsageRidesFinishFrame 正常续写收尾：usage 与 finish_reason=stop
// 同帧、恰好一条 [DONE]、没有假 choice 帧、没有空 choices 帧。
func TestContinueReaderUsageRidesFinishFrame(t *testing.T) {
	up, _ := fakeContinueUpstream(t, func(call int) (int, string) { return 200, testSeg2Text })
	r := newTestContinueReader(t, up, `{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`,
		io.NopCloser(strings.NewReader(testSeg1Text)))
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	chunks, done := utParseChunks(t, string(out))
	if done != 1 {
		t.Fatalf("[DONE] 条数=%d want 1（末段上游那条原样透传）:\n%s", done, out)
	}
	utAssertNoFakeChoiceUsage(t, chunks, "stop")
}

// TestContinueReaderTruncationTerminalCarriesUsage 断流降级路径（issue #418 之后）：
// 收尾补的是 error 帧（StreamInterruptedPayload，不再补 finish_reason=length），
// 跨段合计 usage 不能因此丢掉——没有任何带 finish_reason 的终态帧时回退成标准
// 纯 usage 帧 choices:[]（OpenAI 网关靠空 choices 的 usage 帧收尾），且绝不出现
// 「假 choice + usage」帧；同时断流 error 帧恰好一条、位于正文之后。
func TestContinueReaderTruncationTerminalCarriesUsage(t *testing.T) {
	cut := `data: {"id":"c1","model":"m","choices":[{"index":0,"delta":{"content":"半截正文"}}]}` + "\n\n" +
		`data: {"id":"c1","model":"m","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}` + "\n\n"
	up, _ := fakeContinueUpstream(t, func(call int) (int, string) { return 500, `{"code":11102,"msg":"boom"}` })
	r := newTestContinueReader(t, up, `{"model":"m","messages":[{"role":"user","content":"hi"}]}`,
		io.NopCloser(strings.NewReader(cut)))
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	chunks, _ := utParseChunks(t, string(out))
	// 断流收尾 = error 帧（恰好一条，不是 finish_reason=length）。
	errFrames, usageFrames := 0, 0
	usageOnFinish := false
	for _, obj := range chunks {
		if e, ok := obj["error"].(map[string]any); ok {
			if e["code"] == "upstream_stream_interrupted" {
				errFrames++
			}
			continue
		}
		chs, _ := obj["choices"].([]any)
		u, hasUsage := obj["usage"].(map[string]any)
		if !hasUsage || u == nil {
			if len(chs) == 0 {
				t.Errorf("严格客户端会拒收的空 choices 帧: %v", obj)
			}
			continue
		}
		usageFrames++
		if len(chs) == 0 {
			continue // 标准纯 usage 帧（(a) 分支）合法
		}
		for _, ci := range chs {
			c, _ := ci.(map[string]any)
			if c == nil {
				continue
			}
			d, _ := c["delta"].(map[string]any)
			if fr, _ := c["finish_reason"].(string); fr != "" {
				usageOnFinish = true
			} else if len(d) == 0 {
				t.Errorf("假 choice + usage 帧（OpenAI 网关认不出收尾）: %v", obj)
			}
		}
	}
	if errFrames != 1 {
		t.Errorf("断流 error 帧数=%d want 1:\n%s", errFrames, out)
	}
	if strings.Contains(string(out), `"finish_reason":"length"`) {
		t.Errorf("断流不该再补 finish_reason=length（issue #418）:\n%s", out)
	}
	if usageFrames != 1 {
		t.Errorf("usage 帧数=%d want 1（usage 不能丢）:\n%s", usageFrames, out)
	}
	_ = usageOnFinish
	if errIdx, bodyIdx := strings.Index(string(out), `"code":"upstream_stream_interrupted"`), strings.Index(string(out), "半截正文"); errIdx < 0 || bodyIdx < 0 || errIdx < bodyIdx {
		t.Errorf("error 帧必须在正文之后:\n%s", out)
	}
	if upstream.TruncationFinishReason != "length" {
		t.Fatalf("非流式聚合仍用 length 标截断，常量被改了: %q", upstream.TruncationFinishReason)
	}
}

// TestContinueReaderUsageOnlyStreamFallsBackToEmptyChoices 全程没有终态帧（异常路径：
// 只有一条纯 usage 帧就 EOF）→ 回退成标准纯 usage 帧 choices:[]，让 OpenAI 网关走
// 「空 choices 的 usage 帧」那条收尾分支；usage 不能因为没有终态帧就丢掉。
func TestContinueReaderUsageOnlyStreamFallsBackToEmptyChoices(t *testing.T) {
	only := `data: {"id":"c1","model":"m","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}` + "\n\n"
	up, reqs := fakeContinueUpstream(t, func(call int) (int, string) { return 200, testSeg2Text })
	r := newTestContinueReader(t, up, `{"model":"m","messages":[{"role":"user","content":"hi"}]}`,
		io.NopCloser(strings.NewReader(only)))
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(*reqs) != 0 {
		t.Fatalf("零输出段不该发盲重试，got=%d", len(*reqs))
	}
	chunks, _ := utParseChunks(t, string(out))
	if len(chunks) != 1 {
		t.Fatalf("应只有一条纯 usage 帧，got=%d:\n%s", len(chunks), out)
	}
	obj := chunks[0]
	u, ok := obj["usage"].(map[string]any)
	if !ok || u["completion_tokens"] != float64(5) {
		t.Fatalf("usage 丢了: %v", obj)
	}
	chs, ok := obj["choices"].([]any)
	if !ok || len(chs) != 0 {
		t.Fatalf("兜底纯 usage 帧必须是 choices:[]（OpenAI 网关靠它收尾）: %v", obj)
	}
}

// utGatewayClaudeEvents 复刻 OpenAI 兼容网关（new-api）OpenAI→Claude 流转换的收尾判据，
// 返回它会发给 Claude 客户端的事件序列。只有两种形态能补 message_delta/message_stop：
//   (a) usage 帧的 choices 是空数组；
//   (b) 带 finish_reason 的帧同帧带 usage。
//
// 其它帧只翻正文/终态，不产生收尾事件——这正是「假 choice + usage」帧致命的地方。
func utGatewayClaudeEvents(chunks []map[string]any) []string {
	events := []string{}
	for _, obj := range chunks {
		chs, _ := obj["choices"].([]any)
		usage, hasUsage := obj["usage"].(map[string]any)
		finish := false
		for _, ci := range chs {
			c, _ := ci.(map[string]any)
			if c == nil {
				continue
			}
			if d, _ := c["delta"].(map[string]any); d != nil {
				if s, _ := d["content"].(string); s != "" {
					events = append(events, "content_block_delta")
				}
			}
			if fr, _ := c["finish_reason"].(string); fr != "" {
				finish = true
			}
		}
		if finish {
			events = append(events, "content_block_stop")
		}
		if hasUsage && usage != nil && (len(chs) == 0 || finish) {
			if !finish { // (a) 分支：收尾前先把开着的 content block 关掉
				events = append(events, "content_block_stop")
			}
			events = append(events, fmt.Sprintf("message_delta(completion_tokens=%v)", usage["completion_tokens"]))
			events = append(events, "message_stop")
		}
	}
	return events
}

// TestOpenAIToClaudeGatewayTerminates 验收口径 2 的回归：本层输出经 OpenAI→Claude
// 转换后，必须以 content_block_stop → message_delta（含 usage）→ message_stop 结束。
//
// 变异对照：把同一份输出改回旧形态（终态帧剥掉 usage、末尾补「假 choice + usage」帧），
// 网关必须收不了尾——否则这个测试抓不住回归。
func TestOpenAIToClaudeGatewayTerminates(t *testing.T) {
	up, _ := fakeContinueUpstream(t, func(call int) (int, string) { return 200, testSeg2Text })
	r := newTestContinueReader(t, up, `{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`,
		io.NopCloser(strings.NewReader(testSeg1Text)))
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	chunks, _ := utParseChunks(t, string(out))
	events := utGatewayClaudeEvents(chunks)
	if len(events) < 3 {
		t.Fatalf("事件序列太短，网关没收尾: %v\n%s", events, out)
	}
	tail := events[len(events)-3:]
	if tail[0] != "content_block_stop" || !strings.HasPrefix(tail[1], "message_delta(") || tail[2] != "message_stop" {
		t.Fatalf("收尾事件序列不对（Claude Code 会判断流）: %v\n%s", tail, out)
	}
	if !strings.Contains(tail[1], "completion_tokens=12") {
		t.Fatalf("message_delta 应带跨段合计 completion_tokens=12: %v", tail[1])
	}

	// —— 变异对照：旧形态必须收不了尾 ——
	oldShape := make([]map[string]any, 0, len(chunks)+1)
	var lastUsage map[string]any
	for _, obj := range chunks {
		if u, ok := obj["usage"].(map[string]any); ok && u != nil {
			lastUsage = u
			cp := map[string]any{}
			for k, v := range obj {
				if k != "usage" {
					cp[k] = v
				}
			}
			obj = cp
		}
		oldShape = append(oldShape, obj)
	}
	if lastUsage == nil {
		t.Fatal("前置不对：新形态输出里没有 usage")
	}
	oldShape = append(oldShape, map[string]any{
		"id": "cmpl-2", "object": "chat.completion.chunk",
		"choices": []any{map[string]any{"index": 0, "delta": map[string]any{}}},
		"usage":   lastUsage,
	})
	for _, ev := range utGatewayClaudeEvents(oldShape) {
		if ev == "message_stop" || strings.HasPrefix(ev, "message_delta(") {
			t.Fatalf("变异对照失效：旧形态（假 choice + usage）不应能收尾: %v", oldShape)
		}
	}
}
