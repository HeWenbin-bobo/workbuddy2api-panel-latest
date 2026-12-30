package pool

import (
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// 跨域（realm=""）选号时积分保底与预估必须按候选账号自身域查倍率，而不是落进 CN 倍率桶。
// miora 裸模型名/缺省模型大量以 realm="" 跨域选号：CN 免费(global 收费) 或反之都会判错。
func TestCreditFloorCrossRealmUsesAccountRealmRate(t *testing.T) {
	// 场景 1：global 模型收费（global 倍率 2.0），CN 免费（cn 倍率 0）；global 号余额 50 < 保底 100。
	// 跨域 realm="" 选 global 号时必须按 global 倍率判「收费模型」→ 被保底拦住（返回 nil）。
	p := New("")
	g := &auth.Auth{UID: "g-floor", AccessToken: "at", ExpiresAt: 9999999999, Domain: "www.workbuddy.ai"}
	p.Add(g)
	p.SetCredits("g-floor", 50, 100)
	p.SetCreditFloor(100)
	p.SetModelRateOf(func(realm, model string) string {
		if realm == "" || realm == "cn" {
			return "0"
		}
		return "2.0"
	})
	if got := p.PickExcludingForModel(nil, "shared-fee-model"); got != nil {
		t.Fatalf("global 号在收费模型上余额 50 低于保底 100，跨域选号应被 creditFloor 拦截，实际选中 %s", got.UID)
	}

	// 场景 2：global 模型免费（倍率 0），CN 收费（2.0）；global 号余额 50 应放行（免费模型不吃保底）。
	p2 := New("")
	g2 := &auth.Auth{UID: "g-free", AccessToken: "at", ExpiresAt: 9999999999, Domain: "www.workbuddy.ai"}
	p2.Add(g2)
	p2.SetCredits("g-free", 50, 100)
	p2.SetCreditFloor(100)
	p2.SetModelRateOf(func(realm, model string) string {
		if realm == "" || realm == "cn" {
			return "2.0"
		}
		return "0"
	})
	if got := p2.PickExcludingForModel(nil, "shared-free-model"); got == nil || got.UID != "g-free" {
		t.Fatalf("global 号在免费模型上不应被保底误拦，实际 got=%v", got)
	}
}
