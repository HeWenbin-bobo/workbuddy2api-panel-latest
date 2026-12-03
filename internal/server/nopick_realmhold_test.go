// nopick_realmhold_test.go 域级派发闸必须出现在「选不到号」的归因里。
//
// 2026-12-03 合入上游后实测发现：闸落下时 pick 直接返回 nil，但上游新加的
// NoPickForRealm 按「账号状态」逐个归类，所有号都是「健康但选不中」→ healthy>0，
// 日志于是报「全被在途/积分保底/保留积分/冷却挡住」——把运维引向错误方向。
// 这正是 noselect.go 文件头记的 2026-11-13 事故（4,036 条 503 由连坐暂停造成、
// 日志什么都没说）的翻版，只是换了成因。
package server

import (
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

func TestNoPickReportsRealmHeld(t *testing.T) {
	p := testPoolWith(
		&auth.Auth{UID: "n1", AccessToken: "at1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "n2", AccessToken: "at2", ExpiresAt: 9999999999},
	)
	// 未上闸：两个号都应被归到 healthy。
	why := p.NoPickForRealm("glm-5.2", "cn", nil)
	if why.RealmHeld {
		t.Fatalf("未上闸时 RealmHeld 应为 false: %+v", why)
	}
	if why.Healthy != 2 {
		t.Fatalf("未上闸时 healthy=%d want 2: %+v", why.Healthy, why)
	}

	// 上闸：选号返回 nil，且归因必须标出 realm_held。
	p.SetRealmHold(func(realm string) bool { return realm == "cn" })
	if got := p.PickExcludingForRealm(nil, "glm-5.2", "cn"); got != nil {
		t.Fatalf("上闸后该域不该选出号，得到 %+v", got)
	}
	why = p.NoPickForRealm("glm-5.2", "cn", nil)
	if !why.RealmHeld {
		t.Fatalf("上闸后 RealmHeld 应为 true: %+v", why)
	}
	if !strings.Contains(why.String(), "realm_held=true") {
		t.Fatalf("String() 应含 realm_held=true: %s", why.String())
	}
	// 另一个域不受影响。
	if other := p.NoPickForRealm("glm-5.2", "global", nil); other.RealmHeld {
		t.Fatalf("cn 的闸不该影响 global: %+v", other)
	}
}

// 端到端：网关 401 失效潮触发后，503 的日志归因要指向派发闸而不是「号被冷却挡住」。
func TestNoSelectLogAttributesRealmHold(t *testing.T) {
	up := &refreshAwareUpstream{refreshOK: false}
	p := testPoolWith(
		&auth.Auth{UID: "l1", AccessToken: "at-l1", RefreshToken: "rt-l1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "l2", AccessToken: "at-l2", RefreshToken: "rt-l2", ExpiresAt: 9999999999},
	)
	h := NewHandler(Config{Pool: p, Upstream: up.client(), MaxRotate: 3})
	p.SetRealmHold(h.HoldsActive)

	doFallbackChat(h, "deepseek-v4.1-flash") // 触发暂停
	if d := h.hold401.remaining("cn"); d <= 0 {
		t.Fatal("前置：应已触发 401 连坐暂停")
	}
	// 暂停期内的选不到号归因必须是 realm_held（不是 cooling/healthy 误导）。
	why := p.NoPickForRealm("deepseek-v4.1-flash", "cn", nil)
	if !why.RealmHeld {
		t.Fatalf("暂停期的 NoPick 应标 RealmHeld: %+v", why)
	}
}
