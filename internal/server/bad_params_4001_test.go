package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// TestChatUpstream4001FailsFastWithoutPenalty 上游 400 + code 4001「param is invalid」
// （生态同型缺陷 TraeWorkAssistant#299 / #38-2 T5：空 messages、content 形态不符等）
// 是请求级参数拒绝：同一 body 换任何账号都是同一处拒绝。必须一次失败即回 400
// bad_params 透传原文，不轮转全池、不罚号、不落 503 no_healthy_account。
func TestChatUpstream4001FailsFastWithoutPenalty(t *testing.T) {
	const upstreamBody = `{"code":4001,"msg":"param is invalid"}`
	calls := map[string]int{}
	up := newFakeUpstream(t, func(authz string) (int, string, bool) {
		calls[authz]++
		return 400, upstreamBody, false
	})
	p := testPoolWith(
		&auth.Auth{UID: "b1", AccessToken: "at-b1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "b2", AccessToken: "at-b2", ExpiresAt: 9999999999},
	)
	p.SetCredits("b1", 2000, 0)
	p.SetCredits("b2", 1000, 0)
	h := NewHandler(Config{Pool: p, Upstream: up})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`)))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("code=%d body=%s (want 400 bad_params)", rec.Code, rec.Body)
	}
	var got struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("bad response JSON: %v body=%s", err, rec.Body)
	}
	if got.Error.Code != "bad_params" {
		t.Errorf("error.code=%q want bad_params", got.Error.Code)
	}
	if !strings.Contains(got.Error.Message, "4001") {
		t.Errorf("error.message 应透传上游原文（含 4001）: %q", got.Error.Message)
	}
	if total := calls["Bearer at-b1"] + calls["Bearer at-b2"]; total != 1 {
		t.Errorf("上游调用 %d 次 want 1（请求级错误不轮转）: %v", total, calls)
	}
	for _, uid := range []string{"b1", "b2"} {
		st, _ := p.Status(uid)
		if st.Cooling || st.Disabled || st.ErrTotal != 0 || st.ConsecutiveFails != 0 || !st.DegradeUntil.IsZero() {
			t.Errorf("%s 不得被罚号: %+v", uid, st)
		}
	}
}
