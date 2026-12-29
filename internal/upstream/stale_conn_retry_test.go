// 借鉴 yreidev/workbuddy2api-panel 2d2190e（#44：国际版边缘 10~15s 关空闲连接，
// 复用半闭空闲连接的大 POST 间歇报 use of closed network connection）。
// 本测试用触发 httptrace 回调的 RoundTripper 钉住「仅在复用连接且未收响应首字节时
// 清池重拨一次」的边界，附带真实 keep-alive TCP 服务器端到端验证。
package upstream

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/proxypool"
)

type stubStaleTimeoutErr struct{}

func (stubStaleTimeoutErr) Error() string   { return "i/o timeout" }
func (stubStaleTimeoutErr) Timeout() bool   { return true }
func (stubStaleTimeoutErr) Temporary() bool { return true }

func TestShouldRetryStaleReusedConn(t *testing.T) {
	writeClosed := &net.OpError{Op: "write", Net: "tcp", Err: net.ErrClosed}
	writeReset := &net.OpError{Op: "write", Net: "tcp", Err: syscall.ECONNRESET}
	readReset := &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}
	cases := []struct {
		name                          string
		err                           error
		reused, wroteOK, gotFirstByte bool
		elapsed                       time.Duration
		want                          bool
	}{
		{"复用连接写阶段已关闭（不限耗时）", writeClosed, true, false, false, 5 * time.Second, true},
		{"复用连接写阶段 ECONNRESET", writeReset, true, false, false, 3 * time.Second, true},
		{"复用连接未写完即 EPIPE", syscall.EPIPE, true, false, false, 100 * time.Millisecond, true},
		{"复用连接未写出即 EOF", io.EOF, true, false, false, 100 * time.Millisecond, true},
		{"小正文写出后毫秒级 EOF", io.EOF, true, true, false, 50 * time.Millisecond, true},
		{"小正文写出后毫秒级 server closed idle", errors.New("http: server closed idle connection"), true, true, false, 50 * time.Millisecond, true},
		{"小正文写出后毫秒级读 reset", readReset, true, true, false, 50 * time.Millisecond, true},
		{"已写出且满 2s 后 EOF 不重试（防重复扣费）", io.EOF, true, true, false, 2 * time.Second, false},
		{"已写出且超 2s 后读 reset 不重试", readReset, true, true, false, 3 * time.Second, false},
		{"新建连接写失败绝不重试", writeClosed, false, false, false, 10 * time.Millisecond, false},
		{"已收到响应首字节绝不重试", writeClosed, true, false, true, 10 * time.Millisecond, false},
		{"调用方取消绝不重试", context.Canceled, true, false, false, 10 * time.Millisecond, false},
		{"超时错误绝不重试", stubStaleTimeoutErr{}, true, false, false, 10 * time.Millisecond, false},
		{"代理路由错误绝不重试", &proxypool.Error{ProxyID: "p1", Reason: "proxy route failed"}, true, false, false, 10 * time.Millisecond, false},
		{"普通未知错误不重试", errors.New("unexpected protocol error"), true, false, false, 10 * time.Millisecond, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldRetryStaleReusedConn(tc.err, tc.reused, tc.wroteOK, tc.gotFirstByte, tc.elapsed); got != tc.want {
				t.Errorf("shouldRetryStaleReusedConn = %v, want %v", got, tc.want)
			}
		})
	}
}

type staleConnMockRT struct {
	mu     sync.Mutex
	calls  int
	closed int
	bodies []string
	fn     func(call int, req *http.Request) (*http.Response, error)
}

func (r *staleConnMockRT) RoundTrip(req *http.Request) (*http.Response, error) {
	var b string
	if req.Body != nil {
		raw, _ := io.ReadAll(req.Body)
		b = string(raw)
	}
	r.mu.Lock()
	r.calls++
	n := r.calls
	r.bodies = append(r.bodies, b)
	r.mu.Unlock()
	return r.fn(n, req)
}

func (r *staleConnMockRT) CloseIdleConnections() {
	r.mu.Lock()
	r.closed++
	r.mu.Unlock()
}

func fireTrace(t *testing.T, req *http.Request, reused, firstByte bool) {
	t.Helper()
	tr := httptrace.ContextClientTrace(req.Context())
	if tr == nil {
		t.Fatal("出站请求未挂 httptrace（陈旧连接重拨判据无法工作）")
	}
	if tr.GotConn != nil {
		tr.GotConn(httptrace.GotConnInfo{Reused: reused})
	}
	if tr.WroteRequest != nil {
		tr.WroteRequest(httptrace.WroteRequestInfo{})
	}
	if firstByte && tr.GotFirstResponseByte != nil {
		tr.GotFirstResponseByte()
	}
}

func TestChatStreamStaleReusedConnRetry(t *testing.T) {
	newC := func(rt http.RoundTripper) *Client {
		// connPools=nil + 直接指定 ChatHTTP，保证 c.do 使用我们的 mock RT。
		c := &Client{HTTP: &http.Client{Transport: rt}, ChatHTTP: &http.Client{Transport: rt}}
		c.ChatBaseCN = "https://cn.example.test"
		c.ChatBaseGlobal = "https://global.example.test"
		return c
	}
	a := &auth.Auth{UID: "u-stale", AccessToken: "at", Domain: "www.workbuddy.cn", ExpiresAt: 9999999999}
	body := []byte(`{"model":"glm-5.2","messages":[{"role":"user","content":"hello"}]}`)

	t.Run("复用连接写失败清池重拨一次成功且请求体一致", func(t *testing.T) {
		rt := &staleConnMockRT{fn: func(call int, req *http.Request) (*http.Response, error) {
			if call == 1 {
				fireTrace(t, req, true, false)
				return nil, &net.OpError{Op: "write", Net: "tcp", Err: syscall.EPIPE}
			}
			fireTrace(t, req, false, false)
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}},
				Body: io.NopCloser(strings.NewReader("data: [DONE]\n\n"))}, nil
		}}
		c := newC(rt)
		rc, status, _, err := c.ChatStreamContext(context.Background(), a, body, "", ChatMeta{}, nil)
		if err != nil || status != 200 {
			t.Fatalf("stale conn retry should succeed: status=%d err=%v", status, err)
		}
		_ = rc.Close()
		if rt.calls != 2 {
			t.Fatalf("calls=%d want 2", rt.calls)
		}
		if rt.closed != 1 {
			t.Errorf("CloseIdleConnections 调用次数=%d want 1", rt.closed)
		}
		if rt.bodies[0] != rt.bodies[1] || !strings.Contains(rt.bodies[1], "hello") {
			t.Errorf("重拨请求体必须完整一致：%q vs %q", rt.bodies[0], rt.bodies[1])
		}
	})

	t.Run("新建连接失败绝不重试", func(t *testing.T) {
		rt := &staleConnMockRT{fn: func(call int, req *http.Request) (*http.Response, error) {
			fireTrace(t, req, false, false)
			return nil, &net.OpError{Op: "write", Net: "tcp", Err: net.ErrClosed}
		}}
		_, _, _, err := newC(rt).ChatStreamContext(context.Background(), a, body, "", ChatMeta{}, nil)
		if err == nil || rt.calls != 1 {
			t.Fatalf("new conn failure must not retry: err=%v calls=%d", err, rt.calls)
		}
	})

	t.Run("已收首字节后断开绝不重试", func(t *testing.T) {
		rt := &staleConnMockRT{fn: func(call int, req *http.Request) (*http.Response, error) {
			fireTrace(t, req, true, true)
			return nil, &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}
		}}
		_, _, _, err := newC(rt).ChatStreamContext(context.Background(), a, body, "", ChatMeta{}, nil)
		if err == nil || rt.calls != 1 {
			t.Fatalf("failure after first byte must not retry: err=%v calls=%d", err, rt.calls)
		}
	})

	t.Run("重拨一次仍失败则返回错误不再放大", func(t *testing.T) {
		rt := &staleConnMockRT{fn: func(call int, req *http.Request) (*http.Response, error) {
			fireTrace(t, req, true, false)
			return nil, &net.OpError{Op: "write", Net: "tcp", Err: syscall.EPIPE}
		}}
		_, _, _, err := newC(rt).ChatStreamContext(context.Background(), a, body, "", ChatMeta{}, nil)
		if err == nil || rt.calls != 2 {
			t.Fatalf("stale retry should stop at 2 attempts: err=%v calls=%d", err, rt.calls)
		}
	})

	t.Run("正常 keep-alive 复用不受重拨循环影响", func(t *testing.T) {
		srv := newStaleRealServer(t)
		tr := &http.Transport{MaxIdleConnsPerHost: 4}
		defer tr.CloseIdleConnections()
		hc := &http.Client{Transport: tr}
		c := &Client{HTTP: hc, ChatHTTP: hc, ChatBaseCN: srv}
		a2 := &auth.Auth{UID: "u-real", AccessToken: "at", Domain: "www.workbuddy.cn", ExpiresAt: 9999999999}
		for i := 0; i < 3; i++ {
			rc, st, raw, err := c.ChatStreamContext(context.Background(), a2, body, "", ChatMeta{Model: "glm-5.2"}, nil)
			if err != nil || st != 200 {
				t.Fatalf("real server round %d: st=%d err=%v raw=%s", i, st, err, string(raw))
			}
			_, _ = io.Copy(io.Discard, rc)
			rc.Close()
		}
	})
}

// newStaleRealServer 起真实 HTTP/1.1 keep-alive 回环服务器，返回 base URL。
func newStaleRealServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return "http://" + ln.Addr().String()
}
