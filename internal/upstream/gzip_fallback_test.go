package upstream

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// 本文件钉住「chat 出站 gzip 被上游拒绝时，当次自动去压缩重发一次」。
//
// 背景：ChatStreamContext 对 ≥1 KB 的出站 body 默认发 gzip（对齐 5.9.3 真机），
// 但个别路径/网关层可能拒绝压缩请求体（对照 workbuddy-manager #303：压缩请求体被
// 渠道校验 11-128 拦下，去掉 Content-Encoding 后同路径重发即通过）。现状只按
// 11-128 在 handler 侧同号重发，而重发出去的还是 gzip，两次撞同一堵墙。

func decodeIfGzip(t *testing.T, r *http.Request) ([]byte, bool) {
	t.Helper()
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read req body: %v", err)
	}
	if r.Header.Get("Content-Encoding") != "gzip" {
		return raw, false
	}
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("gzip.NewReader: %v", err)
	}
	defer zr.Close()
	plain, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("gunzip: %v", err)
	}
	return plain, true
}

func bigUserBody(n int) []byte {
	obj := map[string]any{
		"model":    "glm-5.2",
		"messages": []any{map[string]any{"role": "user", "content": strings.Repeat("hello world 上下文 ", n)}},
	}
	raw, _ := json.Marshal(obj)
	return raw
}

func sseResp(status int, body string) *http.Response {
	ct := "application/json"
	if strings.HasPrefix(body, "data: ") {
		ct = "text/event-stream"
	}
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{ct}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestChatStreamGzipRejectedFallsBackToPlainOnce(t *testing.T) {
	body := bigUserBody(80) // ≥ 1 KiB，触发 gzip
	var mu sync.Mutex
	var encs []string
	var plainBodies [][]byte
	c := testClient(func(r *http.Request) (*http.Response, error) {
		plain, gz := decodeIfGzip(t, r)
		mu.Lock()
		if gz {
			encs = append(encs, "gzip")
		} else {
			encs = append(encs, "plain")
			plainBodies = append(plainBodies, plain)
		}
		mu.Unlock()
		if gz {
			return sseResp(400, `{"code":"11-128","msg":"Illegal API invocation from an unapproved channel","displayMsg":{"zh":"请求被拦截，请重新发送","en":"request blocked, please send it again"}}`), nil
		}
		return sseResp(200, "data: [DONE]\n\n"), nil
	})
	a := &auth.Auth{AccessToken: "at", UID: "u1"}

	rc, status, _, err := c.ChatStream(a, body, "", ChatMeta{})
	if err != nil || status != 200 {
		t.Fatalf("去压缩重发应成功：status=%d err=%v", status, err)
	}
	if rc != nil {
		rc.Close()
	}
	mu.Lock()
	gotEncs := strings.Join(encs, ",")
	mu.Unlock()
	if gotEncs != "gzip,plain" {
		t.Fatalf("发送序列 = %s, want gzip,plain", gotEncs)
	}
	if len(plainBodies) != 1 || !json.Valid(plainBodies[0]) || !bytes.Contains(plainBodies[0], []byte(`"stream":true`)) {
		t.Fatalf("去压缩重发的 body 应为合法 JSON 且含 stream:true，got %d bytes", len(plainBodies))
	}

	// 已确认「gzip 被拒、去压缩成功」：30 分钟内同一 endpoint 下一请求应直接发明文，不再先白撞一次 gzip。
	encs = nil
	rc2, status2, _, err := c.ChatStream(a, body, "", ChatMeta{})
	if err != nil || status2 != 200 {
		t.Fatalf("第二次请求：status=%d err=%v", status2, err)
	}
	if rc2 != nil {
		rc2.Close()
	}
	mu.Lock()
	gotEncs2 := strings.Join(encs, ",")
	mu.Unlock()
	if gotEncs2 != "plain" {
		t.Fatalf("去压缩成功后应有短期记忆直接发明文，got %s", gotEncs2)
	}
}

func TestChatStreamGzipRetryAlsoFailsNoMemoryWritten(t *testing.T) {
	body := bigUserBody(80)
	var mu sync.Mutex
	var encs []string
	c := testClient(func(r *http.Request) (*http.Response, error) {
		_, gz := decodeIfGzip(t, r)
		mu.Lock()
		if gz {
			encs = append(encs, "gzip")
		} else {
			encs = append(encs, "plain")
		}
		mu.Unlock()
		// 提示词指纹触发的 11-128：与 gzip 无关，去压缩照样被拦。
		return sseResp(400, `{"code":"11-128","msg":"blocked by security policy"}`), nil
	})
	a := &auth.Auth{AccessToken: "at", UID: "u1"}

	_, status, raw, _ := c.ChatStream(a, body, "", ChatMeta{})
	if status != 400 || !strings.Contains(string(raw), "11-128") {
		t.Fatalf("两次都失败应把第二次（去压缩）的 400 原样返回：status=%d raw=%s", status, raw)
	}
	// 第三个请求（另一次 ChatStream 调用）：没有确认「是 gzip 的锅」，不应写记忆跳过 gzip。
	mu.Lock()
	encs = nil
	mu.Unlock()
	_, _, _, _ = c.ChatStream(a, body, "", ChatMeta{})
	mu.Lock()
	got := strings.Join(encs, ",")
	mu.Unlock()
	if got != "gzip,plain" {
		t.Fatalf("去压缩也失败时不应写记忆（下一请求仍应先试 gzip）：got %s", got)
	}
}

func TestChatStreamNonCompressibleStatusDoesNotFallback(t *testing.T) {
	body := bigUserBody(80)
	for _, tc := range []struct {
		name string
		code int
		body string
	}{
		{"401 session_dead", 401, `{"code":12153,"msg":"session dead"}`},
		{"429 rate limit", 429, `{"code":6004,"msg":"rate limit"}`},
		{"403 waf", 403, `{"code":"11-128","msg":"waf"}`}, // 403 归 WAF/账号风控，不换编码重发
		{"400 account_fault", 400, `{"code":11140,"msg":"request illegal"}`},
		{"500 server", 500, `{"code":500,"msg":"internal"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var n int
			var sawGzip bool
			c := testClient(func(r *http.Request) (*http.Response, error) {
				n++
				_, gz := decodeIfGzip(t, r)
				if n == 1 {
					sawGzip = gz
				}
				return sseResp(tc.code, tc.body), nil
			})
			a := &auth.Auth{AccessToken: "at", UID: "u1"}
			_, status, _, _ := c.ChatStream(a, body, "", ChatMeta{})
			if status != tc.code || n != 1 || !sawGzip {
				t.Fatalf("%s: status=%d calls=%d firstGzip=%v, 应只打一次 gzip 请求", tc.name, status, n, sawGzip)
			}
		})
	}
}

func TestChatStreamSmallBodyUncompressedNoFallback(t *testing.T) {
	var n int
	c := testClient(func(r *http.Request) (*http.Response, error) {
		n++
		_, gz := decodeIfGzip(t, r)
		if gz {
			t.Fatalf("小 body 不应压缩")
		}
		return sseResp(400, `{"code":"11-128","msg":"blocked"}`), nil
	})
	a := &auth.Auth{AccessToken: "at", UID: "u1"}
	_, status, _, _ := c.ChatStream(a, []byte(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`), "", ChatMeta{})
	if status != 400 || n != 1 {
		t.Fatalf("小 body 本来就没压 gzip，失败不应重发：status=%d calls=%d", status, n)
	}
}

func TestChatStream415AndExplicitEncodingErrorFallback(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
	}{
		{"415 unsupported media type", 415, `{"msg":"Unsupported Media Type"}`},
		{"406 not acceptable", 406, `{"msg":"Not Acceptable"}`},
		{"400 mentions gzip", 400, `{"code":"10000","msg":"invalid gzip body"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var encs []string
			c := testClient(func(r *http.Request) (*http.Response, error) {
				_, gz := decodeIfGzip(t, r)
				if gz {
					encs = append(encs, "gzip")
					return sseResp(tc.code, tc.body), nil
				}
				encs = append(encs, "plain")
				return sseResp(200, "data: [DONE]\n\n"), nil
			})
			rc, status, _, err := c.ChatStream(&auth.Auth{AccessToken: "at", UID: "u1"}, bigUserBody(80), "", ChatMeta{})
			if rc != nil {
				rc.Close()
			}
			if err != nil || status != 200 || strings.Join(encs, ",") != "gzip,plain" {
				t.Fatalf("%s: status=%d err=%v encs=%v", tc.name, status, err, encs)
			}
		})
	}
}
