package pool

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// TestNoteMediaChargeNoTokenCostPollution 钉住：miora 按次计费（tokens 无口径）扣费只扣余额与记日预算，
// 绝不往 modelCost 写 CostPer1k=0 的「实测免费」条目（否则付费模型被当成 tier 0 免费模型垄断选号并绕过保底）。
func TestNoteMediaChargeNoTokenCostPollution(t *testing.T) {
	p := New(filepath.Join(t.TempDir(), "state.json"))
	defer p.Close()
	p.Add(&auth.Auth{UID: "m1"})
	p.SetCredits("m1", 500, 500)

	p.NoteMediaCharge("m1", 40.64)
	now := time.Now()
	if mc, ok := p.byUID["m1"].modelCostOf("minimax-h3", now); ok {
		t.Fatalf("NoteMediaCharge 不应写 modelCost 单价表，实得 %+v", mc)
	}
	// 余额确实被扣减（积分保底 reserve_credits / creditFloor 按余额判仍生效）
	rem := exactCreditsForTest(p, "m1")
	if rem < 459 || rem > 460 {
		t.Fatalf("余额内插扣减未生效：剩余 %.2f want ~459.36", rem)
	}
	// 0 积分观测合法且不报错、不扣余额；负数忽略
	p.NoteMediaCharge("m1", 0)
	p.NoteMediaCharge("m1", -1)
	if rem2 := exactCreditsForTest(p, "m1"); rem2 != rem {
		t.Fatalf("0 积分不应扣余额：%.2f -> %.2f", rem, rem2)
	}
}

// TestNoteMediaChargeDoesNotMonopolizePick 3 个健康账号中只给其中一个记过 miora 扣费，
// 后续选号仍按正常权重分布（不会像 modelCost CostPer1k=0 那样把该号标成 tier 0 独占候选）。
func TestNoteMediaChargeDoesNotMonopolizePick(t *testing.T) {
	p := New(filepath.Join(t.TempDir(), "state.json"))
	defer p.Close()
	for _, uid := range []string{"m1", "m2", "m3"} {
		p.Add(&auth.Auth{UID: uid})
		p.SetCredits(uid, 500, 500)
	}
	p.NoteMediaCharge("m1", 40.64)
	seen := map[string]int{}
	for i := 0; i < 60; i++ {
		a, _ := p.PickExcludingForRealmCostHold(map[string]bool{}, "minimax-h3", "", 1)
		if a == nil {
			t.Fatal("不应选不出号")
		}
		seen[a.UID]++
	}
	if len(seen) < 2 {
		t.Fatalf("单账号记过 miora 费用后选号被垄断在 1 个账号：%v", seen)
	}
}

// TestRealmHoldPerAccountWhenRealmEmpty 根修回归：跨域选号（realm=""）时，
// SetRealmHold 按候选账号自身所属域逐个过滤——暂停 cn 域绝不把 cn 账号发出去，
// 只从未暂停的 global 域选；两域都暂停则返回 nil。
func TestRealmHoldPerAccountWhenRealmEmpty(t *testing.T) {
	p := New(filepath.Join(t.TempDir(), "state.json"))
	defer p.Close()
	p.Add(&auth.Auth{UID: "cn1", Domain: "www.codebuddy.cn", AccessToken: "at1", ExpiresAt: 1999999999})
	p.Add(&auth.Auth{UID: "cn2", Domain: "www.codebuddy.cn", AccessToken: "at2", ExpiresAt: 1999999999})
	p.Add(&auth.Auth{UID: "gl1", Domain: "www.workbuddy.ai", AccessToken: "at3", ExpiresAt: 1999999999})
	p.SetCredits("cn1", 500, 500)
	p.SetCredits("cn2", 500, 500)
	p.SetCredits("gl1", 500, 500)
	held := map[string]bool{"cn": true}
	p.SetRealmHold(func(r string) bool { return held[r] })

	for i := 0; i < 20; i++ {
		a, _ := p.PickExcludingForRealmCostHold(map[string]bool{}, "", "", 5)
		if a == nil || a.UID != "gl1" {
			t.Fatalf("cn 暂停期间跨域选号应只选到 gl1，实得 %+v", a)
		}
	}
	// 两域都暂停 → 无号可选返回 nil
	held["global"] = true
	if a, _ := p.PickExcludingForRealmCostHold(map[string]bool{}, "", "", 5); a != nil {
		t.Fatalf("两域都暂停时选号必须返回 nil，实得 %+v", a)
	}
}
