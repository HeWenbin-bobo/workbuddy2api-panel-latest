package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// TestChatProjectedCostBlocksLargeRequest 保留积分按「余额 − 本次预估扣费」判：
// 余额 120、保留线 115、实测单价 1 分/1k token 时，小请求（默认输出 4096 → 约 4.1 分）
// 放行；带 2000 字中文的大请求（预估约 6.1 分）扣完跌破保留线 → 503 且不打上游。
func TestChatProjectedCostBlocksLargeRequest(t *testing.T) {
	calls := 0
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		calls++
		return 200, sseOK, true
	})
	p := testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999})
	p.NoteModelCost("u1", "glm-5.2", 1.0, 1000) // 实测 1 分/1k token
	p.SetCredits("u1", 120, 1000)
	p.SetReserveCredits(115)
	h := NewHandler(Config{Pool: p, Upstream: up})

	post := func(content string) *httptest.ResponseRecorder {
		body := `{"model":"glm-5.2","stream":true,"messages":[{"role":"user","content":"` + content + `"}]}`
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
		return rec
	}

	if rec := post("hi"); rec.Code != http.StatusOK {
		t.Fatalf("小请求应放行：code=%d body=%s", rec.Code, rec.Body)
	}
	before := calls
	if rec := post(strings.Repeat("长", 2000)); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("预估扣完跌破保留线应 503：code=%d body=%s", rec.Code, rec.Body)
	}
	if calls != before {
		t.Fatalf("被保留积分拦下的请求不该打上游：calls=%d want %d", calls, before)
	}
}

// TestChatHoldBlocksConcurrentRequest 并发请求的在途预估占用互相可见：
// 第一笔请求停在上游时占住约 4.1 分，第二笔同量请求 120−4.1−4.1=111.8 < 113 被拦；
// 第一笔结束后占用退回，下一笔恢复放行。
func TestChatHoldBlocksConcurrentRequest(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	calls := 0
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		calls++
		if calls == 1 {
			started <- struct{}{}
			<-release
		}
		return 200, sseOK, true
	})
	p := testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at1", ExpiresAt: 9999999999})
	p.NoteModelCost("u1", "glm-5.2", 1.0, 1000)
	p.SetCredits("u1", 120, 1000)
	p.SetReserveCredits(113)
	h := NewHandler(Config{Pool: p, Upstream: up})
	body := `{"model":"glm-5.2","stream":true,"messages":[{"role":"user","content":"hi"}]}`

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
		done <- rec
	}()
	<-started

	// 第一笔在途：占用约 4.1 分；第二笔同样预估 4.1 分 → 120−8.2 < 113 → 拦。
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("在途占用期间第二笔并发请求应被拦：code=%d body=%s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "reserve=1") {
		t.Fatalf("归因应落在 reserve：%s", rec.Body)
	}

	close(release)
	if first := <-done; first.Code != http.StatusOK {
		t.Fatalf("第一笔应成功：code=%d body=%s", first.Code, first.Body)
	}
	if st, _ := p.Status("u1"); st.CreditsHeld != 0 {
		t.Fatalf("请求结束后在途占用应退回：credits_held=%v", st.CreditsHeld)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("占用退回后应恢复放行：code=%d body=%s", rec.Code, rec.Body)
	}
}

// TestChatMediaHoldReleasedAfterCall 出图请求结束后在途占用清零（成功/失败都不残留）。
func TestChatMediaHoldReleasedAfterCall(t *testing.T) {
	f := &imageFake{status: 200, body: imageOK}
	p := imagePool()
	p.SetCredits("c1", 150, 1000)
	p.SetReserveCredits(100)
	h := NewHandler(Config{Pool: p, Upstream: f.client()})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(`{"model":"cn:hunyuan-image-alpha","prompt":"一只猫"}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("code=%d body=%s", rec.Code, rec.Body)
	}
	if st, _ := p.Status("c1"); st.CreditsHeld != 0 {
		t.Fatalf("出图结束后在途占用应清零：credits_held=%v", st.CreditsHeld)
	}
}

// TestVideosHoldReleasedOnTerminalState 视频提交时占住的预估积分在出片完成（终态）后
// 退回，不在台账里永久残留。
func TestVideosHoldReleasedOnTerminalState(t *testing.T) {
	fastVideoPoll(t)
	f := &videoFake{on: func(c videoCall) (int, string) {
		switch c.Path {
		case "/v2/videos/generations":
			return 200, videoSubmitOK
		case "/v2/videos/tasks":
			return 200, videoTaskDone
		}
		return 404, `{"code":404,"msg":"unexpected"}`
	}}
	p := imagePool()
	p.SetCredits("c1", 500, 1000)
	h := NewHandler(Config{Pool: p, Upstream: f.client()})

	rec := postVideo(t, h, `{"prompt":"一只猫","seconds":4,"wait":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("submit code=%d body=%s", rec.Code, rec.Body)
	}
	// 提交后任务未终态：占用保留在台账里（防止同时提交的多个视频都按旧余额放行）。
	if st, _ := p.Status("c1"); st.CreditsHeld <= 0 {
		t.Fatalf("视频提交后应占住预估积分：credits_held=%v", st.CreditsHeld)
	}
	// 轮询到 completed：终态释放占用（记账后扣余额）。
	rec = getVideo(t, h, videoTestTaskID)
	if rec.Code != http.StatusOK {
		t.Fatalf("poll code=%d body=%s", rec.Code, rec.Body)
	}
	if st, _ := p.Status("c1"); st.CreditsHeld != 0 {
		t.Fatalf("出片终态后占用应退回：credits_held=%v", st.CreditsHeld)
	}
}
