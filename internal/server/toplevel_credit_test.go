// B-1：SSE chunk 顶层 credit 采集（hub 6ed5eed）。
//   - chatStatsReader：顶层 credit 与 usage.credit 共存取大值；非法值覆盖先前值；
//     无 usage 时补建（Credit() 有值）。
//   - continueReader：顶层 credit 跨段计入 billed / 客户端可见合计。
//   - upstream.Aggregate：非流式聚合同样采集顶层 credit。
package server

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/usage"
)

func TestChatStatsReaderTopLevelCredit(t *testing.T) {
	t.Run("顶层 credit 与 usage.credit 共存取大值", func(t *testing.T) {
		r := newChatStatsReaderSince(strings.NewReader(
			"data: {\"credit\":0.5,\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\n"+
				"data: {\"credit\":1.5,\"choices\":[],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2,\"credit\":1.0}}\n\n"+
				"data: [DONE]\n\n"), time.Now())
		_, _ = io.Copy(io.Discard, r)
		if c, ok := r.Credit(); !ok || c != 1.5 {
			t.Fatalf("credit=%v ok=%v want 1.5/true（顶层与 usage 取大值）", c, ok)
		}
	})
	t.Run("无 usage 时顶层 credit 补建", func(t *testing.T) {
		r := newChatStatsReaderSince(strings.NewReader(
			"data: {\"credit\":2.25,\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\n"+
				"data: [DONE]\n\n"), time.Now())
		_, _ = io.Copy(io.Discard, r)
		if c, ok := r.Credit(); !ok || c != 2.25 {
			t.Fatalf("credit=%v ok=%v want 2.25/true", c, ok)
		}
	})
	t.Run("非法顶层 credit 覆盖先前值", func(t *testing.T) {
		r := newChatStatsReaderSince(strings.NewReader(
			"data: {\"credit\":1.5,\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\n"+
				"data: {\"credit\":-0.1,\"choices\":[]}\n\n"+
				"data: [DONE]\n\n"), time.Now())
		_, _ = io.Copy(io.Discard, r)
		if _, ok := r.Credit(); ok {
			t.Fatal("非法顶层 credit 应覆盖先前值为未知")
		}
	})
	t.Run("usage.credit 更大时保留 usage", func(t *testing.T) {
		r := newChatStatsReaderSince(strings.NewReader(
			"data: {\"credit\":0.2,\"choices\":[{\"delta\":{\"content\":\"a\"}}]}\n\n"+
				"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2,\"credit\":3.0}}\n\n"+
				"data: [DONE]\n\n"), time.Now())
		_, _ = io.Copy(io.Discard, r)
		if c, ok := r.Credit(); !ok || c != 3.0 {
			t.Fatalf("credit=%v ok=%v want 3.0/true", c, ok)
		}
		if u := r.Usage(); !u.HasCredit || u.Credit != 3.0 {
			t.Fatalf("Usage() credit=%v has=%v want 3.0/true", u.Credit, u.HasCredit)
		}
	})
}

// TestContinueReaderTopLevelCredit 流式路径：顶层 credit 计入记账（billedUsage）与
// 客户端可见合计（usage 帧）。
func TestContinueReaderTopLevelCredit(t *testing.T) {
	up, _ := fakeContinueUpstream(t, func(int) (int, string) { return 200, testSeg2Text })
	seg := "data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"}}],\"credit\":1.25}\n\n" +
		"data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2}}\n\n" +
		"data: [DONE]\n\n"
	r := newTestContinueReader(t, up, `{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`,
		io.NopCloser(strings.NewReader(seg)))
	out, _ := io.ReadAll(r)
	_ = out
	billed := r.billedUsage()
	if billed == nil {
		t.Fatal("billedUsage nil")
	}
	if c, ok := billed["credit"].(float64); !ok || c != 1.25 {
		t.Fatalf("billed credit=%v want 1.25", billed["credit"])
	}
	if c, ok := r.usage["credit"].(float64); !ok || c != 1.25 {
		t.Fatalf("client usage credit=%v want 1.25", r.usage["credit"])
	}
}

// TestStreamTopLevelCreditEndToEnd 端到端：流式请求顶层 credit 进用量记录。
func TestStreamTopLevelCreditEndToEnd(t *testing.T) {
	const credit = 2.5
	sse := "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"created\":1753600000,\"model\":\"glm-5.2\"," +
		"\"credit\":2.5,\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"hi\"}}]}\n\n" +
		"data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"created\":1753600000,\"model\":\"glm-5.2\"," +
		"\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2}}\n\n" +
		"data: [DONE]\n\n"
	for _, stream := range []bool{true, false} {
		rec := usage.New("")
		up := newFakeUpstream(t, func(string) (int, string, bool) { return 200, sse, true })
		h := NewHandler(Config{
			Pool:     testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999}),
			Upstream: up,
			Usage:    rec,
		})
		req := httptest.NewRequest("POST", "/v1/chat/completions",
			strings.NewReader(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}],"stream":`+boolLit(stream)+`}`))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("stream=%v code=%d body=%s", stream, w.Code, w.Body.String())
		}
		if st := rec.Snapshot(24, nil); st.Totals.Credits != credit {
			t.Errorf("stream=%v credits=%v want %v（顶层 credit 没进用量桶）", stream, st.Totals.Credits, credit)
		}
	}
}
