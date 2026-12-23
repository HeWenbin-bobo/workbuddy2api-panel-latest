// 选号前的预估扣费与在途占用：保留积分/积分保底按「余额 − 在途占用 − 本次预估」判，
// 并发请求之间互相可见。旧判据只看当前余额：余额 120、保留线 50、保底 100 的号，
// 一笔 100+ 积分的请求照样放行，一笔或一波并发就把余额打到 0。
package pool

import (
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// newProjectedPool 单账号池：余额 credits、已知总额 1000，glm-5.2 实测单价 1.0/1k。
func newProjectedPool(t *testing.T, credits int64) *Pool {
	t.Helper()
	withNoPickGap(t)
	p := New("")
	p.SetCostExploreInterval(0)
	p.Add(&auth.Auth{UID: "u"})
	p.NoteModelCost("u", "glm-5.2", 1.0, 1000) // CostPer1k = 1.0（扣 1 分后重置余额）
	p.SetCredits("u", credits, 1000)
	return p
}

// TestProjectedReserveBlocksLargeRequest 余额 120、保留线 50：本次预估 100 的请求扣完
// 只剩 20 < 50 → 拦；小请求（预估 1）→ 120−1 ≥ 50 放行。
func TestProjectedReserveBlocksLargeRequest(t *testing.T) {
	p := newProjectedPool(t, 120)
	p.SetReserveCredits(50)

	if a := p.PickExcludingForRealmTokens(nil, "glm-5.2", "", 100000); a != nil {
		t.Fatalf("预估扣 100 分后跌破保留线 50，应拦，got %v", a.UID)
	}
	if a := p.PickExcludingForRealmTokens(nil, "glm-5.2", "", 1000); a == nil {
		t.Fatal("预估扣 1 分后仍高于保留线，应放行，got nil")
	}
	// 不带预估（tokens=0）保持旧判据：当前余额 120 > 50 放行。
	if a := p.PickExcludingForRealm(nil, "glm-5.2", ""); a == nil {
		t.Fatal("无预估 token 时应保持旧判据放行，got nil")
	}
}

// TestProjectedFloorBlocksLargeRequest 余额 120、保底 100：本次预估 50 的收费模型
// 扣完只剩 70 < 100 → 拦；免费模型 / 小请求放行。
func TestProjectedFloorBlocksLargeRequest(t *testing.T) {
	p := newProjectedPool(t, 120)
	p.SetCreditFloor(100)

	if a := p.PickExcludingForRealmTokens(nil, "glm-5.2", "", 50000); a != nil {
		t.Fatalf("预估扣 50 分后跌破保底 100，应拦，got %v", a.UID)
	}
	if a := p.PickExcludingForRealmTokens(nil, "glm-5.2", "", 1000); a == nil {
		t.Fatal("预估扣 1 分后仍高于保底，应放行，got nil")
	}
	// 免费模型（目录倍率 0.00）：预估为 0，不受保底影响。
	p.SetModelRateOf(rates(map[string]map[string]string{"cn": {"free-model": "0.00"}}))
	if a := p.PickExcludingForRealmTokens(nil, "free-model", "", 100000); a == nil {
		t.Fatal("免费模型应豁免保底，got nil")
	}
}

// TestProjectedFloorCatalogRateFallback 无本地实测时按目录倍率估算（x1.62 约 222 分/百万
// token）：余额 120、保底 100，40 万 token 的请求预估 ~89 分 → 扣完 31 < 100 → 拦。
func TestProjectedFloorCatalogRateFallback(t *testing.T) {
	withNoPickGap(t)
	p := New("")
	p.SetCostExploreInterval(0)
	p.SetCreditFloor(100)
	p.SetModelRateOf(rates(map[string]map[string]string{"global": {"kimi-k3-1": "1.62"}}))
	g := &auth.Auth{UID: "g"}
	auth.BackfillRealmFor(g, "global")
	p.Add(g)
	p.SetCredits("g", 120, 1000)

	if a := p.PickExcludingForRealmTokens(nil, "kimi-k3-1", "global", 400000); a != nil {
		t.Fatalf("目录倍率估算扣完跌破保底，应拦，got %v", a.UID)
	}
	if a := p.PickExcludingForRealmTokens(nil, "kimi-k3-1", "global", 1000); a == nil {
		t.Fatal("小请求按目录倍率估算仍高于保底，应放行，got nil")
	}
}

// TestHoldCreditBlocksConcurrentPick 选号即占住（PickExcludingForRealmTokensHold）让并发
// 选号看到已发出的预估：第一笔占住 50 后，第二笔预估 50 的请求 120−50−50=20 < 50 被拦；
// 退回后恢复。
func TestHoldCreditBlocksConcurrentPick(t *testing.T) {
	p := newProjectedPool(t, 120)
	p.SetReserveCredits(50)

	a, held := p.PickExcludingForRealmTokensHold(nil, "glm-5.2", "", 50000) // 预估 50
	if a == nil || a.UID != "u" {
		t.Fatalf("首笔应选中 u，got %v", a)
	}
	if held < 49 || held > 51 {
		t.Fatalf("占住的预估应约 50，got %v", held)
	}
	if st, _ := p.Status("u"); st.CreditsHeld != held {
		t.Fatalf("Status.CreditsHeld=%v want %v", st.CreditsHeld, held)
	}
	if a := p.PickExcludingForRealmTokens(nil, "glm-5.2", "", 50000); a != nil {
		t.Fatalf("在途占用 50 + 本次预估 50 跌破保留线，应拦，got %v", a.UID)
	}
	// 小请求（预估 1）仍能过：120−50−1=69 ≥ 50。
	if a := p.PickExcludingForRealmTokens(nil, "glm-5.2", "", 1000); a == nil {
		t.Fatal("在途占用下小请求仍高于保留线，应放行，got nil")
	}

	p.ReleaseCreditHold("u", held)
	if st, _ := p.Status("u"); st.CreditsHeld != 0 {
		t.Fatalf("退回后在途占用应为 0，got %v", st.CreditsHeld)
	}
	if a := p.PickExcludingForRealmTokens(nil, "glm-5.2", "", 50000); a == nil {
		t.Fatal("退回占用后应恢复放行，got nil")
	}
}

// TestHoldCreditBlocksFloorAndSticky 保底与粘性路径同样扣在途占用。
func TestHoldCreditBlocksFloorAndSticky(t *testing.T) {
	p := newProjectedPool(t, 120)
	p.SetCreditFloor(100)
	p.SetReserveCredits(0)
	p.HoldCredit("u", 50) // 120−50=70 < 100

	if a := p.PickExcludingForRealm(nil, "glm-5.2", ""); a != nil {
		t.Fatalf("在途占用后余额低于保底，普通选号应拦，got %v", a.UID)
	}
	if a := p.PickByUIDForModel("u", "glm-5.2"); a != nil {
		t.Fatalf("在途占用后余额低于保底，粘性路径应拦，got %v", a.UID)
	}
	p.ReleaseCreditHold("u", 50)
	if a := p.PickByUIDForModel("u", "glm-5.2"); a == nil {
		t.Fatal("退回占用后粘性路径应恢复，got nil")
	}
}

// TestPickByUIDForModelTokensProjectsCost 粘性路径按本次预估扣费判保留线。
func TestPickByUIDForModelTokensProjectsCost(t *testing.T) {
	p := newProjectedPool(t, 120)
	p.SetReserveCredits(50)

	if a := p.PickByUIDForModelTokens("u", "glm-5.2", 100000); a != nil {
		t.Fatalf("粘性路径预估扣完跌破保留线，应拦，got %v", a.UID)
	}
	if a := p.PickByUIDForModelTokens("u", "glm-5.2", 1000); a == nil {
		t.Fatal("粘性路径小请求应放行，got nil")
	}
}

// TestMediaHoldBlocksConcurrentMediaPick 媒体选号即占住：第一条视频占住 60 后，第二条
// 同额预估 150−60−60=30 < 50 被拦；退回后恢复；免费模型不占。
func TestMediaHoldBlocksConcurrentMediaPick(t *testing.T) {
	withNoPickGap(t)
	p := New("")
	p.SetCostExploreInterval(0)
	p.SetReserveCredits(50)
	p.SetModelRateOf(rates(map[string]map[string]string{"cn": {"minimax-video-h3": "1.0"}}))
	e := &auth.Auth{UID: "v"}
	auth.BackfillRealmFor(e, "cn")
	p.Add(e)
	p.SetCredits("v", 150, 1000)

	a, held := p.PickExcludingForRealmCostHold(nil, "minimax-video-h3", "cn", 60)
	if a == nil || held != 60 {
		t.Fatalf("首笔应选中并占住 60：a=%v held=%v", a, held)
	}
	if a := p.PickExcludingForRealmCost(nil, "minimax-video-h3", "cn", 60); a != nil {
		t.Fatalf("在途媒体占用后第二笔应被拦，got %v", a.UID)
	}
	p.ReleaseCreditHold("v", held)
	if a := p.PickExcludingForRealmCost(nil, "minimax-video-h3", "cn", 60); a == nil {
		t.Fatal("退回媒体占用后应恢复，got nil")
	}
	// 免费模型不占。
	p.SetModelRateOf(rates(map[string]map[string]string{"cn": {"free-img": "0.00"}}))
	if _, h := p.PickExcludingForRealmCostHold(nil, "free-img", "cn", 60); h != 0 {
		t.Fatalf("免费模型不应占用，got %v", h)
	}
}

// TestNoPickAttributesProjectedReserve 选不到号的归因要反映「扣完本次预估跌破保留线」。
func TestNoPickAttributesProjectedReserve(t *testing.T) {
	p := newProjectedPool(t, 120)
	p.SetReserveCredits(50)

	n := p.NoPickForRealmTokens("glm-5.2", "", nil, 100000)
	if n.Reserve != 1 || n.Healthy != 0 {
		t.Fatalf("预估扣完跌破保留线应归入 Reserve，got %+v", n)
	}
	n = p.NoPickForRealmTokens("glm-5.2", "", nil, 1000)
	if n.Healthy != 1 {
		t.Fatalf("小请求应归入 Healthy，got %+v", n)
	}
}
