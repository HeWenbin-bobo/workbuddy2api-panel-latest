// B-2 调度侧：keepalive 刷新失败后只有「可安全重试」的错误才排 5 分钟重试
// （429 软限流 / 发包前失败）；请求已写出后的 5xx/超时/12153 不重放旧 RT。
package scheduler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

func keepaliveFake(t *testing.T, refreshStatus int, refreshBody string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var refreshCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/v2/plugin/auth/token/refresh") {
			refreshCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(refreshStatus)
			_, _ = w.Write([]byte(refreshBody))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	return srv, &refreshCalls
}

func TestKeepaliveSafeRefreshRetryGate(t *testing.T) {
	oldDelay := refreshRetryDelay
	refreshRetryDelay = 5 * time.Millisecond
	t.Cleanup(func() { refreshRetryDelay = oldDelay })

	cases := []struct {
		name      string
		status    int
		body      string
		wantRetry bool
	}{
		{"429 软限流可重试", http.StatusTooManyRequests, `{"code":429,"msg":"too many requests"}`, true},
		// 429 但文案不含频控词：IsRefreshThrottled 不命中，只能靠 IsSafeRefreshRetry 的 ErrSoftRate 放行。
		{"429 无频控文案也可安全重试", http.StatusTooManyRequests, `{"code":429,"msg":"slow down"}`, true},
		{"503 已写出不重试", http.StatusServiceUnavailable, `{"code":503,"msg":"service unavailable"}`, false},
		{"500 已写出不重试", http.StatusInternalServerError, `{"code":500,"msg":"boom"}`, false},
		{"12153 会话失效不重试", http.StatusUnauthorized, `{"code":12153,"msg":"invalid_grant: refresh token revoked"}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, calls := keepaliveFake(t, tc.status, tc.body)
			up := &upstream.Client{HTTP: &http.Client{}, ChatBaseCN: srv.URL, BillingBaseCN: srv.URL, WebBaseCN: srv.URL}
			p := pool.New("")
			p.Add(&auth.Auth{UID: "u1", AccessToken: "at", RefreshToken: "rt", ExpiresAt: 1})
			sch := New(Config{Pool: p, Upstream: up})
			sch.RunKeepaliveNow()
			// 初始一轮已打 1 次；可重试的会在 5ms 后再打 1 次（重试本身也可能失败，所以看次数 ≥2）。
			if tc.wantRetry {
				deadline := time.Now().Add(2 * time.Second)
				for time.Now().Before(deadline) {
					if int(calls.Load()) >= 2 {
						break
					}
					time.Sleep(5 * time.Millisecond)
				}
			} else {
				// 等过重试延迟（5ms）再判：确认不会出现第二次调用。
				time.Sleep(100 * time.Millisecond)
			}
			got := int(calls.Load())
			if tc.wantRetry && got < 2 {
				t.Fatalf("可安全重试的错误应排一次重试: refresh calls=%d want >=2", got)
			}
			if !tc.wantRetry && got != 1 {
				t.Fatalf("不可安全重试的错误不得重放旧 RT: refresh calls=%d want 1", got)
			}
		})
	}
}
