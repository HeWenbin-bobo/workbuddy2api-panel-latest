package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/session"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// 端到端验证：上游拒绝 gzip 请求体时，网关在 ChatStream 内部自动去压缩同号重发，
// handler 看到的是一次 200 —— 不触发 handler 的 11-128 退避、不换号、不罚号、不丢粘性。
func TestChatHandlerGzipRejectionRecoversInvisibly(t *testing.T) {
	var mu sync.Mutex
	var seq []string // 按时间顺序记 "uid:enc"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if r.Header.Get("Content-Encoding") == "gzip" {
			if zr, err := gzip.NewReader(bytes.NewReader(raw)); err == nil {
				_, _ = io.Copy(io.Discard, zr)
				zr.Close()
			}
		}
		acct := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		enc := "plain"
		if r.Header.Get("Content-Encoding") == "gzip" {
			enc = "gzip"
		}
		mu.Lock()
		seq = append(seq, acct+":"+enc)
		mu.Unlock()

		if enc == "gzip" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"code":"11-128","msg":"Illegal API invocation from an unapproved channel","displayMsg":{"zh":"请求被拦截，请重新发送","en":"request blocked, please send it again"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, sseOK)
	}))
	defer srv.Close()

	p := testPoolWith(
		&auth.Auth{UID: "a1", AccessToken: "at-a1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "b1", AccessToken: "at-b1", ExpiresAt: 9999999999},
	)
	up := &upstream.Client{
		HTTP:          &http.Client{},
		ChatHTTP:      &http.Client{},
		ChatBaseCN:    srv.URL,
		BillingBaseCN: srv.URL,
	}
	sess := session.New(session.Config{
		TTL:       time.Minute,
		Available: func() []string { return []string{"a1", "b1"} },
	})
	h := NewHandler(Config{
		Pool:              p,
		Upstream:          up,
		Session:           sess,
		MaxRotate:         3,
		BlockedRetryDelay: 3 * time.Second, // 若漏到 handler 层会白等 3s：用耗时上界反证在 upstream 内部救回
	})

	bigMsg := strings.Repeat("gzip fallback e2e payload 中文测试文本 ", 120) // > 1 KiB
	body := `{"model":"glm-5.2","stream":true,"messages":[{"role":"user","content":"` + bigMsg + `"}],"metadata":{"conversation_id":"conv-gz-e2e"}}`

	start := time.Now()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	elapsed := time.Since(start)

	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"content":"你好"`) {
		t.Fatalf("端到端应返回 200 正文：code=%d body=%s", rec.Code, rec.Body)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("去压缩兜底应即时完成、不走 handler 的 3s 退避，实际耗时 %s", elapsed)
	}
	mu.Lock()
	got := strings.Join(seq, ",")
	mu.Unlock()
	// 同一账号 a1 先 gzip 后明文；去压缩成功后写入了 gzipSkip，后续请求也应直接明文。
	// 只断言第一跳的两次调用：首笔必须是 a1:gzip，第二笔必须是 a1:plain（不换号）。
	parts := strings.Split(got, ",")
	if len(parts) != 2 || !strings.HasSuffix(parts[0], ":gzip") || !strings.HasSuffix(parts[1], ":plain") ||
		strings.TrimSuffix(parts[0], ":gzip") != strings.TrimSuffix(parts[1], ":plain") {
		t.Fatalf("期望同一账号先 gzip 后 plain 各一次（不换号、不重试第 3 次），实际序列=%s", got)
	}
	// 两个账号都不应因这次救回而记任何错误/冷却。
	for _, uid := range []string{"a1", "b1"} {
		if st, ok := p.Status(uid); !ok || st.ErrTotal != 0 || st.SoftStreak != 0 {
			t.Fatalf("去压缩重发救回后不得罚号（uid=%s）：ok=%v errTotal=%d", uid, ok, st.ErrTotal)
		}
	}
}
