package upstream

import (
	"errors"
	"testing"
)

// 借鉴 justin0406/workbuddy2api-hub f256e9f 与 Ka9e12/workbuddy-api-proxy 4968542：
// 签到接口安全风控拦截（"This check-in was blocked for security reasons" 等，常包在
// HTTP 500/503 + code 10000/10001 或 code 11140 里）不是瞬时抖动，内联 2s/4s 重试与
// 10m/40m 补签只会反复撞风控枪口；本仓三处重试/补签判据统一收敛到 IsTransientBilling。
func TestCheckinSecurityBlockedNotTransient(t *testing.T) {
	blocked := []error{
		&Error{Kind: ErrServer, Status: 500, Msg: `{"code":10000,"msg":"This check-in was blocked for security reasons"}`},
		&Error{Kind: ErrServer, Status: 503, Msg: `{"code":10001,"msg":"check-in blocked for security reasons (requestId abc)"}`},
		&Error{Kind: ErrClient, Status: 400, Msg: `code=11140 msg=This check-in was blocked for security reasons`},
		errors.New("upstream code=10001: 因安全原因被拦截，本次签到未通过"),
	}
	for i, err := range blocked {
		if !IsCheckinSecurityBlocked(err) {
			t.Errorf("case %d: IsCheckinSecurityBlocked(%v) = false, want true", i, err)
		}
		if IsTransientBilling(err) {
			t.Errorf("case %d: IsTransientBilling(%v) = true, want false（不得按瞬时抖动重试/补签）", i, err)
		}
	}
	// 反例：真正的 5xx / code 10000 瞬时抖动照常允许重试（防误关补签链路）。
	transient := []error{
		&Error{Kind: ErrServer, Status: 500, Msg: `{"code":10000,"msg":"API request failed with status code: 500"}`},
		&Error{Kind: ErrServer, Status: 503, Msg: `{"code":10001,"msg":"签到失败，请稍后重试"}`},
	}
	for i, err := range transient {
		if IsCheckinSecurityBlocked(err) {
			t.Errorf("transient case %d misjudged as security blocked", i)
		}
		if !IsTransientBilling(err) {
			t.Errorf("transient case %d should remain transient-retryable", i)
		}
	}
}
