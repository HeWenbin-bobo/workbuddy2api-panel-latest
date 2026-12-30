package panel

import (
	"encoding/json"
	"io"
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

func probeBanTestPanel(t *testing.T, chatStatus int, chatBody string, chatHdr http.Header) (*Panel, *pool.Pool, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	var chatCalls, billingCalls atomic.Int32
	up := &upstream.Client{
		HTTP: &http.Client{Transport: roundTripFunc2(func(r *http.Request) (*http.Response, error) {
			if strings.Contains(r.URL.Path, "chat") || strings.Contains(r.URL.Path, "completion") {
				chatCalls.Add(1)
				h := http.Header{"Content-Type": []string{"text/event-stream"}}
				if chatStatus >= 400 {
					h = http.Header{"Content-Type": []string{"application/json"}}
				}
				for k, vs := range chatHdr {
					for _, v := range vs {
						h.Add(k, v)
					}
				}
				return &http.Response{StatusCode: chatStatus, Header: h, Body: io.NopCloser(strings.NewReader(chatBody))}, nil
			}
			billingCalls.Add(1)
			return &http.Response{
				StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"code":0,"msg":"OK","data":{"Response":{"Data":{"Accounts":[{"CycleCapacitySize":1000,"CycleCapacityRemain":500}]}}}}`)),
			}, nil
		})},
		ChatBaseCN:    "https://cn.example",
		BillingBaseCN: "https://cn.example",
	}
	p := pool.New("")
	p.Add(&auth.Auth{UID: "ban-u1", AccessToken: "at-ban", RefreshToken: "rt-ban", ExpiresAt: time.Now().Add(time.Hour).Unix(), Domain: "www.codebuddy.cn"})
	p.Disable("ban-u1", "11140 test")
	pn := New(Config{Version: "test", Pool: p, Upstream: up})
	return pn, p, &chatCalls, &billingCalls
}

func callProbeBan(t *testing.T, pn *Panel, suffix string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/panel/api/accounts/ban-u1/probe_ban"+suffix, nil)
	pn.ServeHTTP(rec, req)
	var m map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	return rec.Code, m
}

func TestProbeBanBillingOKIsNotLifted(t *testing.T) {
	pn, p, _, bCalls := probeBanTestPanel(t, 200, "", nil)
	code, m := callProbeBan(t, pn, "")
	if code != 200 {
		t.Fatalf("status=%d want 200: %v", code, m)
	}
	if m["verdict"] == "lifted" {
		t.Fatalf("余额接口 200 不得报 lifted（已解封假绿），实际 %v", m["verdict"])
	}
	if m["verdict"] != "billing_ok" {
		t.Fatalf("verdict=%v want billing_ok", m["verdict"])
	}
	if adv, _ := m["advice"].(string); !strings.Contains(adv, "不代表已解封") && !strings.Contains(adv, "不等于") {
		t.Fatalf("advice 应明确说明余额正常不代表已解封，实际 %q", adv)
	}
	if bCalls.Load() != 1 {
		t.Fatalf("默认轻量探测只查余额，billingCalls=%d want 1", bCalls.Load())
	}
	if st, _ := p.Status("ban-u1"); !st.Disabled {
		t.Fatal("只读探测不得改动账号禁用状态")
	}
}

func TestProbeBanDeepBusinessVerdicts(t *testing.T) {
	const sseOK = "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"glm-5.2\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"pong\"}}]}\n\n" +
		"data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"created\":1,\"model\":\"glm-5.2\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2}}\n\n" +
		"data: [DONE]\n\n"

	t.Run("deep_still_11140_when_billing_200", func(t *testing.T) {
		pn, _, chatCalls, _ := probeBanTestPanel(t, 403, `{"code":11140,"msg":"request illegal","displayMsg":{"zh":"账号存在异常行为，已被限制使用"}}`, nil)
		code, m := callProbeBan(t, pn, "?deep=1")
		if code != 200 || m["verdict"] != "still_banned" {
			t.Fatalf("业务探活仍 11140 应判 still_banned，实际 code=%d verdict=%v body=%v", code, m["verdict"], m)
		}
		if chatCalls.Load() < 1 {
			t.Fatal("deep=1 应真实发一次最小 chat 业务探活")
		}
		if m["probe_scope"] != "chat" {
			t.Fatalf("probe_scope=%v want chat", m["probe_scope"])
		}
	})

	t.Run("deep_lifted_when_chat_streams_ok", func(t *testing.T) {
		pn, _, _, _ := probeBanTestPanel(t, 200, sseOK, nil)
		_, m := callProbeBan(t, pn, "?deep=1")
		if m["verdict"] != "lifted" {
			t.Fatalf("业务探活流正常应判 lifted，实际 %v (detail=%v)", m["verdict"], m["detail"])
		}
	})

	t.Run("deep_429_is_inconclusive_not_lifted", func(t *testing.T) {
		pn, _, _, _ := probeBanTestPanel(t, 429, `{"code":6004,"msg":"rate limit"}`, nil)
		_, m := callProbeBan(t, pn, "?deep=1")
		if m["verdict"] != "inconclusive" {
			t.Fatalf("业务探活遇 429 限流不能报解封，应判 inconclusive，实际 %v", m["verdict"])
		}
	})
}
