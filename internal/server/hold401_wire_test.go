// hold401_wire_test.go 401 失效潮暂停的端到端接线：handler 记闸 → pool 选号被闸住
// → 本请求不再换号 → 面板可查询与手动恢复。
package server

import (
	"strings"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// 首个 refresh 判死的 401 触发域暂停后：本请求不再换号（calls==1），
// 后续请求在选号处被闸住（不打上游），手动恢复后重新放行。
func TestGateway401WavePausesRealmAndReleaseResumes(t *testing.T) {
	up := &refreshAwareUpstream{refreshOK: false}
	p := testPoolWith(
		&auth.Auth{UID: "gw1", AccessToken: "at-gw1", RefreshToken: "rt-gw1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "gw2", AccessToken: "at-gw2", RefreshToken: "rt-gw2", ExpiresAt: 9999999999},
		&auth.Auth{UID: "gw3", AccessToken: "at-gw3", RefreshToken: "rt-gw3", ExpiresAt: 9999999999},
	)
	h := NewHandler(Config{Pool: p, Upstream: up.client(), MaxRotate: 3})
	// 生产装配里 main 注入这行；裸用 handler 的测试路径必须显式接上。
	p.SetRealmHold(h.HoldsActive)

	doFallbackChat(h, "deepseek-v4.1-flash")
	chat1, _ := up.counts()
	if chat1 != 1 {
		t.Fatalf("首个死号触发暂停后本请求不该换号，chat 上游调用=%d want 1", chat1)
	}
	if d := h.hold401.remaining("cn"); d <= 0 {
		t.Fatal("首个 refresh 判死的 401 应暂停该域")
	}

	// 暂停期内：请求在选号处被闸住，不再打上游。
	doFallbackChat(h, "deepseek-v4.1-flash")
	chat2, _ := up.counts()
	if chat2 != chat1 {
		t.Fatalf("暂停期内不该打上游，chat 调用 %d → %d", chat1, chat2)
	}

	// 面板快照能看到这条暂停。
	snap := h.HoldsSnapshot()
	if len(snap) != 1 || snap[0].Kind != "gateway401" || snap[0].Realm != "cn" {
		t.Fatalf("HoldsSnapshot = %+v want 一行 cn/gateway401", snap)
	}

	// 手动恢复 → 派发重新放行（这次会打上游，直到下一个死号再次触发）。
	if !h.ReleaseHold("cn", "gateway401") {
		t.Fatal("ReleaseHold 应报告解除了生效中的暂停")
	}
	if d := h.hold401.remaining("cn"); d != 0 {
		t.Fatalf("恢复后 remaining=%v want 0", d)
	}
	doFallbackChat(h, "deepseek-v4.1-flash")
	if chat3, _ := up.counts(); chat3 != chat2+1 {
		t.Fatalf("恢复后应重新打上游，chat 调用 %d → %d", chat2, chat3)
	}
}

// 单号池：没有「其余账号」要保护，不触发暂停（死号自己的 session dead 计数照常累计）。
func TestGateway401SingleAccountRealmNoHold(t *testing.T) {
	up := &refreshAwareUpstream{refreshOK: false}
	p := testPoolWith(&auth.Auth{UID: "solo", AccessToken: "at-s", RefreshToken: "rt-s", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up.client(), MaxRotate: 1})
	p.SetRealmHold(h.HoldsActive)

	doFallbackChat(h, "deepseek-v4.1-flash")
	if d := h.hold401.remaining("cn"); d != 0 {
		t.Fatalf("单号域不该暂停，remaining=%v", d)
	}
}

// 11140 连坐暂停同样可查询、可手动恢复（前端卡片是两类闸共用一张表）。
func TestRestrictionHoldSnapshotAndRelease(t *testing.T) {
	var g restrictionGate
	g.note("cn", "a", time.Minute, 0)
	g.note("cn", "b", time.Minute, 0)
	snap := g.snapshot(time.Now())
	if len(snap) != 1 || snap[0].Kind != "restriction" || snap[0].Realm != "cn" {
		t.Fatalf("snapshot = %+v want 一行 cn/restriction", snap)
	}
	if !g.releaseRealm("cn") {
		t.Fatal("release 应报告解除了生效中的暂停")
	}
	if d := g.remaining("cn"); d != 0 {
		t.Fatalf("恢复后 remaining=%v want 0", d)
	}
	// 恢复后重新从 30 秒起算，不接着上一波的倍数。
	g.note("cn", "c", time.Minute, 0)
	g.note("cn", "d", time.Minute, 0)
	if d := g.remaining("cn"); d > restrictionHoldBase {
		t.Fatalf("恢复后应从 %v 重新起算，得到 %v", restrictionHoldBase, d)
	}
}

// 暂停期间客户端拿到的是 503 + Retry-After，而不是「池子空了」的泛化文案。
func TestGateway401HoldReturnsRetryAfter(t *testing.T) {
	up := &refreshAwareUpstream{refreshOK: false}
	p := testPoolWith(
		&auth.Auth{UID: "h1", AccessToken: "at-h1", RefreshToken: "rt-h1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "h2", AccessToken: "at-h2", RefreshToken: "rt-h2", ExpiresAt: 9999999999},
	)
	h := NewHandler(Config{Pool: p, Upstream: up.client(), MaxRotate: 3})
	p.SetRealmHold(h.HoldsActive)

	doFallbackChat(h, "deepseek-v4.1-flash") // 触发暂停
	rec := doFallbackChat(h, "deepseek-v4.1-flash")
	if rec.Code != 503 || rec.Header().Get("Retry-After") == "" ||
		!strings.Contains(rec.Body.String(), "realm_auth_hold") {
		t.Fatalf("暂停期内应 503 + Retry-After + realm_auth_hold: code=%d retry=%q body=%s",
			rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
}

// 401 连坐开关关闭：只按号累计 session dead，不暂停整域（后续请求照常打上游）。
func TestGateway401HoldDisabledBySwitch(t *testing.T) {
	up := &refreshAwareUpstream{refreshOK: false}
	p := testPoolWith(
		&auth.Auth{UID: "d1", AccessToken: "at-d1", RefreshToken: "rt-d1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "d2", AccessToken: "at-d2", RefreshToken: "rt-d2", ExpiresAt: 9999999999},
		&auth.Auth{UID: "d3", AccessToken: "at-d3", RefreshToken: "rt-d3", ExpiresAt: 9999999999},
	)
	h := NewHandler(Config{Pool: p, Upstream: up.client(), MaxRotate: 1})
	h.SetHolds(false, true, time.Minute) // 401 连坐关、11140 连坐开
	p.SetRealmHold(h.HoldsActive)

	doFallbackChat(h, "deepseek-v4.1-flash")
	if d := h.hold401.remaining("cn"); d != 0 {
		t.Fatalf("开关关闭时不该暂停，remaining=%v", d)
	}
	before, _ := up.counts()
	doFallbackChat(h, "deepseek-v4.1-flash")
	if after, _ := up.counts(); after <= before {
		t.Fatalf("开关关闭后应继续打上游，chat 调用 %d → %d", before, after)
	}
}

// 11140 连坐开关关闭：命中仍就地停手（止损），但不暂停整域。
func TestRestrictionHoldDisabledBySwitch(t *testing.T) {
	calls := 0
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		calls++
		return 403, restrictBody, false
	})
	p := testPoolWith(
		&auth.Auth{UID: "x1", AccessToken: "at-x1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "x2", AccessToken: "at-x2", ExpiresAt: 9999999999},
	)
	h := NewHandler(Config{Pool: p, Upstream: up, RestrictionHold: time.Minute, MaxRotate: 3})
	h.SetHolds(true, false, time.Minute) // 11140 连坐关
	p.SetRealmHold(h.HoldsActive)

	postChatModel(h, "glm-5.2")
	if calls != 1 {
		t.Fatalf("命中 11140 仍应就地停手（calls=%d want 1）", calls)
	}
	if d := h.restrict.remaining("cn"); d != 0 {
		t.Fatalf("开关关闭时不该暂停整域，remaining=%v", d)
	}
}

// 11140 暂停时长可热改：面板保存后新值立即生效（旧值不再沿用）。
func TestRestrictionHoldSpanHotReload(t *testing.T) {
	h := NewHandler(Config{Pool: testPoolWith(&auth.Auth{UID: "y1"}), RestrictionHold: time.Hour})
	h.SetHolds(true, true, 90*time.Second)
	if _, _, span := h.holdsEnabled(); span != 90*time.Second {
		t.Fatalf("热改后 span=%v want 90s", span)
	}
	h.SetHolds(true, true, 0) // 0 = 只停手不暂停
	if _, _, span := h.holdsEnabled(); span != 0 {
		t.Fatalf("span 应可改为 0，得到 %v", span)
	}
}

// 未装配 SetHolds 的裸用路径：默认全开 + 用 Config.RestrictionHold（零回归）。
func TestHoldsDefaultWhenNotConfigured(t *testing.T) {
	h := NewHandler(Config{Pool: testPoolWith(&auth.Auth{UID: "z1"}), RestrictionHold: 7 * time.Minute})
	a, r, span := h.holdsEnabled()
	if !a || !r || span != 7*time.Minute {
		t.Fatalf("未装配时应默认全开并沿用 Config.RestrictionHold: auth=%v restrict=%v span=%v", a, r, span)
	}
}
