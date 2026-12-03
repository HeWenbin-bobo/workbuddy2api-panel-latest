// continue_sameref_test.go 「正文与 finish_reason 同帧」的回归位。
//
// 两处缺陷均来自 2026-12-03 协议审查 H3 的**未完成修复**（业务逻辑审查 H-1/H-2 发现）：
//   H-1 拆分逻辑被 `r.seg > 0` 门控 —— 首段（seg==0，即绝大多数「一次就截断」的
//       请求）根本没修到，同帧正文照样只进 tail；
//   H-2 拆出的纯 delta 帧已 emit，但**原始整帧又进了 tail** —— 续写失败回放 tail
//       时同一段正文出现两次（工具参数则拼成残 JSON）。
package server

import (
	"io"
	"strings"
	"testing"
)

// 首段就把「正文 + finish_reason=length」合在一帧：正文必须出现在客户端可见流里。
func TestSameFrameFirstSegmentTextNotDropped(t *testing.T) {
	// 段1：正文与 length 同帧。
	seg1 := `data: {"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","content":"开头正文"}}]}` + "\n\n" +
		`data: {"id":"c1","choices":[{"index":0,"delta":{"content":"末尾正文"},"finish_reason":"length"}]}` + "\n\n" +
		"data: [DONE]\n\n"
	// 续写段：自然收尾。
	seg2 := `data: {"id":"c2","choices":[{"index":0,"delta":{"content":"续写段"}}]}` + "\n\n" +
		`data: {"id":"c2","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\n" +
		"data: [DONE]\n\n"

	up, _ := fakeContinueUpstream(t, func(int) (int, string) { return 200, seg2 })
	r := newTestContinueReader(t, up, `{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`,
		io.NopCloser(strings.NewReader(seg1)))
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	s := string(out)
	// H-1：首段同帧的「末尾正文」必须可见。
	if !strings.Contains(s, "末尾正文") {
		t.Fatalf("首段与 finish 同帧的正文被丢弃（H-1）:\n%s", s)
	}
	// 续写仍应正常发生且不重复。
	if !strings.Contains(s, "续写段") {
		t.Fatalf("续写段缺失:\n%s", s)
	}
	if n := strings.Count(s, "末尾正文"); n != 1 {
		t.Fatalf("「末尾正文」应恰好出现 1 次，实际 %d 次（H-2 重复下发）:\n%s", n, s)
	}
}

// 续写失败时 tail 会被原样回放：同帧正文不能因此出现两次。
func TestSameFrameNoDuplicateOnContinueFailure(t *testing.T) {
	seg1 := `data: {"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","content":"前文"}}]}` + "\n\n" +
		`data: {"id":"c1","choices":[{"index":0,"delta":{"content":"末段"},"finish_reason":"length"}]}` + "\n\n" +
		"data: [DONE]\n\n"

	// 续写请求失败 → 触发 tail 回放。
	up, reqs := fakeContinueUpstream(t, func(int) (int, string) { return 500, `{"error":"boom"}` })
	r := newTestContinueReader(t, up, `{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`,
		io.NopCloser(strings.NewReader(seg1)))
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	s := string(out)
	_ = reqs
	if n := strings.Count(s, "末段"); n != 1 {
		t.Fatalf("续写失败回放后「末段」出现 %d 次，want 1（H-2）:\n%s", n, s)
	}
	// 回放应保住 length 终态（客户端要知道被截断）。
	if !strings.Contains(s, `"finish_reason":"length"`) {
		t.Fatalf("续写失败时应回放 length 终态:\n%s", s)
	}
}

// 工具参数分片与 finish 同帧：不能拼成残 JSON（重复下发会让客户端拿到半截串两遍）。
func TestSameFrameToolArgsNotDuplicated(t *testing.T) {
	seg1 := `data: {"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","function":{"name":"Bash","arguments":"{\"cmd\":\"ls\"}"}}]},"finish_reason":"length"}]}` + "\n\n" +
		"data: [DONE]\n\n"
	up, _ := fakeContinueUpstream(t, func(int) (int, string) { return 500, `{"error":"boom"}` })
	r := newTestContinueReader(t, up, `{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`,
		io.NopCloser(strings.NewReader(seg1)))
	out, _ := io.ReadAll(r)
	s := string(out)
	if n := strings.Count(s, `\"cmd\":\"ls\"`); n > 1 {
		t.Fatalf("工具参数被重复下发 %d 次（客户端会拼成残 JSON）:\n%s", n, s)
	}
}
