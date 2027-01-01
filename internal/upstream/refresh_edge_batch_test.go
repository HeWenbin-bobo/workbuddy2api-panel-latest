package upstream

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// 借鉴 hub PR #282 / 10dffc26（MIT）：refresh 端点专用高置信死会话措辞判死（不改 chat 的 isSessionDeadBody）。
func TestRefreshDeadPhrasesOnlyInRefreshEndpoint(t *testing.T) {
	phrases := []string{
		"refresh token is expired",
		"refresh token expired",
		"invalid refresh token",
		"session is not active",
	}
	for _, ph := range phrases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"code":10001,"msg":"` + ph + `"}`))
		}))
		c := &Client{HTTP: srv.Client(), ChatBaseCN: srv.URL}
		a := &auth.Auth{UID: "u-dp", AccessToken: "at", RefreshToken: "rt", ExpiresAt: time.Now().Add(time.Hour).Unix(), Domain: "www.codebuddy.cn"}
		err := c.RefreshToken(a)
		srv.Close()
		var ue *Error
		if !errors.As(err, &ue) || ue.Kind != ErrSessionDead {
			t.Fatalf("refresh 端点返回 %q 应判 ErrSessionDead，实际 err=%v", ph, err)
		}
		// chat 侧普通 Classify 对无 12153 的该文案不应被这条 refresh 规则污染。
		if Classify(400, `{"code":10001,"msg":"`+ph+`"}`) == ErrSessionDead {
			t.Fatalf("refresh 专用死会话措辞不应改到 chat 的 Classify（%q）", ph)
		}
	}
	// 频控 / 429 外壳不被误判为 session dead。
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(429)
		_, _ = w.Write([]byte(`{"code":6004,"msg":"rate limit, session is not active"}`))
	}))
	defer srv2.Close()
	c2 := &Client{HTTP: srv2.Client(), ChatBaseCN: srv2.URL}
	a2 := &auth.Auth{UID: "u-dp2", AccessToken: "at", RefreshToken: "rt", ExpiresAt: time.Now().Add(time.Hour).Unix(), Domain: "www.codebuddy.cn"}
	err2 := c2.RefreshToken(a2)
	var ue2 *Error
	if errors.As(err2, &ue2) && ue2.Kind == ErrSessionDead {
		t.Fatalf("429 频控外壳不得判为 ErrSessionDead")
	}
}

func TestEdgeResetErrorIncludesClosedNetworkAndRejectsCancellation(t *testing.T) {
	for _, err := range []error{net.ErrClosed, io.ErrClosedPipe, io.ErrUnexpectedEOF} {
		if !isEdgeResetTransportErr(err) {
			t.Fatalf("closed/EOF transport error must be eligible for the bounded probe: %v", err)
		}
	}
	if isEdgeResetTransportErr(context.Canceled) || isEdgeResetTransportErr(context.DeadlineExceeded) {
		t.Fatal("caller cancellation and timeout must not trigger billing probes")
	}
}

// 借鉴 yreidev 0fe04276（AGPL，仅取阈值与行为契约独立实现）：线上传输体 >2 MiB 且首字节前 TCP 重置时，
// 最多做一次轻量只读余额探测；余额也 401 则升级为标准 HTTP 401 交上层 VerifySessionByRefresh 求证闭环。
func TestLargePayloadEdgeResetSingleBillingProbe(t *testing.T) {
	// 不可压缩随机字节 base64 保证 gzip 后线上字节仍 > 2 MiB。
	rnd := make([]byte, 3*1024*1024)
	if _, err := rand.Read(rnd); err != nil {
		t.Fatal(err)
	}
	bigPrompt := base64.StdEncoding.EncodeToString(rnd)
	bigBody, _ := json.Marshal(map[string]any{
		"model": "glm-5.2", "stream": true,
		"messages": []map[string]any{{"role": "user", "content": bigPrompt}},
	})
	// 确认裸包线上压缩后仍 > 2 MiB（不依赖非压缩发送）
	t.Logf("big request raw bytes=%d (>2MiB=%v)", len(bigBody), len(bigBody) > 2<<20)

	for _, tc := range []struct {
		name        string
		billingCode int
		wantStatus  int
	}{
		{"billing_also_401_escalates_401", 401, 401},
		{"billing_200_keeps_transport_error", 200, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var billingProbes atomic.Int32
			var sawLargeBody atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "chat") {
					// 模拟 APISIX 边缘不等读完 >2MiB 请求体就 TCP RST：读到一部分直接掐断底层连接。
					buf := make([]byte, 32768)
					_, _ = r.Body.Read(buf)
					sawLargeBody.Store(r.ContentLength)
					hj, ok := w.(http.Hijacker)
					if ok {
						conn, _, _ := hj.Hijack()
						_ = conn.Close()
						return
					}
					return
				}
				// 余额探测端点
				billingProbes.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.billingCode)
				if tc.billingCode == 401 {
					_, _ = w.Write([]byte(`{"code":12153,"msg":"session expired"}`))
				} else {
					_, _ = w.Write([]byte(`{"code":0,"data":{"Packages":[]}}`))
				}
			}))
			defer srv.Close()

			c := &Client{HTTP: srv.Client(), ChatBaseCN: srv.URL, BillingBaseCN: srv.URL}
			a := &auth.Auth{UID: "u-big", AccessToken: "at-big", ExpiresAt: time.Now().Add(time.Hour).Unix(), Domain: "www.codebuddy.cn"}
			_, status, _, err := c.ChatStreamContext(t.Context(), a, bigBody, "", ChatMeta{}, nil)
			if err == nil {
				t.Fatal("大包被 TCP 重置应返回非 nil 错误")
			}
			if int(sawLargeBody.Load()) <= 2<<20 {
				// 若客户端 gzip 压缩后 ContentLength 变小，要求原始线上字节仍 > 2MiB（本例随机字节压不动）
				t.Fatalf("测试前提：到达服务端的请求线上字节需 > 2 MiB，实测 ContentLength=%d", sawLargeBody.Load())
			}
			if got := billingProbes.Load(); got != 1 {
				t.Fatalf("大包重置后应恰好做 1 次只读余额探测，实际探测 %d 次", got)
			}
			if tc.wantStatus == 401 {
				if status != http.StatusUnauthorized {
					t.Fatalf("余额也 401 时应升级为标准 401 状态，实际 status=%d err=%v", status, err)
				}
			} else if status == http.StatusUnauthorized {
				t.Fatalf("余额 200 正常时不应误报 401")
			}
		})
	}
}
