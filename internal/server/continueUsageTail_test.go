package server

import (
	"io"
	"strings"
	"testing"
)

// TestContinueReaderNoTrailingUsageAfterStop 上游在 stop 帧之后又发纯 usage 帧（choices:[]）时，
// usage 只并入 stop 终态帧一次，后面绝不再回放尾帧（空 delta 帧或第二条 usage 帧）。
// 同时验证带正文的后续帧仍能正常入 tail（不误吞有内容的数据）。
func TestContinueReaderNoTrailingUsageAfterStop(t *testing.T) {
	const seg = `data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"hello"}}]}` + "\n\n" +
		`data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":12,"total_tokens":32}}` + "\n\n" +
		`data: {"id":"c1","object":"chat.completion.chunk","model":"m","choices":[],"usage":{"prompt_tokens":20,"completion_tokens":12,"total_tokens":32}}` + "\n\n" +
		"data: [DONE]\n\n"
	up, _ := fakeContinueUpstream(t, func(int) (int, string) { return 200, seg })
	r := newTestContinueReader(t, up, `{"model":"m","messages":[{"role":"user","content":"hi"}]}`, io.NopCloser(strings.NewReader(seg)))
	raw, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("read err: %v", err)
	}
	s := string(raw)
	// 不应出现 normalizeFrame 产生的 "finish_reason" 缺失的 delta 空帧；直接按 data 行检查 finish 后无有效非 DONE 帧
	var frames []string
	for _, ln := range strings.Split(s, "\n") {
		ln = strings.TrimSpace(ln)
		if strings.HasPrefix(ln, "data:") {
			frames = append(frames, strings.TrimSpace(ln[5:]))
		}
	}
	var nonDoneAfterFinish int
	seenFinish := false
	for _, f := range frames {
		if f == "[DONE]" {
			continue
		}
		if seenFinish {
			nonDoneAfterFinish++
		}
		if strings.Contains(f, `"finish_reason":"stop"`) {
			seenFinish = true
		}
	}
	if nonDoneAfterFinish != 0 {
		t.Fatalf("finish 之后不应再出现非 [DONE] 帧（tail 混入了尾随纯 usage 帧），实有 %d 帧:\n%s", nonDoneAfterFinish, s)
	}
	if !strings.Contains(s, `"completion_tokens":12`) || !strings.Contains(s, "hello") {
		t.Fatalf("正文或合计 usage 丢失:\n%s", s)
	}
}
