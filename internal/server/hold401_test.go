// hold401_test.go 网关 401 失效潮的分域连坐暂停（hold401.go）。
//
// 钉住四条：
//  1. 首个「refresh 求证为死」的 401 即暂停该域 1h；同号反复不翻倍；
//  2. 暂停到期后、平静窗口内另一个号 401 → 翻倍（1h→2h→4h 封顶）；
//  3. 平静窗口过后重新从 1h 起；手动恢复后同样从 1h 重新起算；
//  4. 本域可用号 ≤1 不触发（没有「其余账号」要保护）。
package server

import (
	"testing"
	"time"
)

func TestHold401FirstHitPausesRealm(t *testing.T) {
	var g hold401Gate
	if d := g.note("cn", "u1", 5); d != hold401Base {
		t.Fatalf("首个死号应暂停 %v，得到 %v", hold401Base, d)
	}
	if d := g.remaining("cn"); d <= 0 || d > hold401Base {
		t.Fatalf("cn remaining=%v want (0, 1h]", d)
	}
	// 另一个域不受牵连。
	if d := g.remaining("global"); d != 0 {
		t.Fatalf("cn 的暂停不该波及 global, remaining=%v", d)
	}
	// 同一个号反复 401：不翻倍、不续期。
	before := g.remaining("cn")
	if d := g.note("cn", "u1", 5); d != 0 {
		t.Fatalf("同一 uid 重复命中不该再触发，得到 %v", d)
	}
	if after := g.remaining("cn"); after > before {
		t.Fatalf("重复命中不该续期: before=%v after=%v", before, after)
	}
}

// 暂停期内另一个号命中：记入本波、不翻倍（未受闸的端点仍可能打到上游）。
func TestHold401NewAccountDuringHoldDoesNotEscalate(t *testing.T) {
	var g hold401Gate
	g.note("cn", "u1", 5)
	if d := g.note("cn", "u2", 5); d != 0 {
		t.Fatalf("暂停期内新号命中不该翻倍，得到 %v", d)
	}
}

// 核心口径：到期后平静窗口内另一个号也 401 → 失效潮仍在继续，暂停翻倍，封顶 4h。
func TestHold401EscalatesOnNewAccountAfterExpiry(t *testing.T) {
	var g hold401Gate
	want := []time.Duration{hold401Base, 2 * hold401Base, hold401Max, hold401Max}
	for i, w := range want {
		if d := g.note("cn", "u"+string(rune('a'+i)), 5); d != w {
			t.Fatalf("第 %d 次触发 = %v want %v", i+1, d, w)
		}
		// 模拟暂停到期（把 until 推到过去，lastEnd 保持在到期时刻）。
		g.mu.Lock()
		st := g.m["cn"]
		st.until = time.Now().Add(-time.Second)
		st.lastEnd = st.until
		g.mu.Unlock()
	}
}

// 平静窗口过后（上次暂停结束已超过 hold401Calm）：重新从 1h 起算。
func TestHold401ResetsAfterCalm(t *testing.T) {
	var g hold401Gate
	g.note("cn", "u1", 5)
	g.mu.Lock()
	st := g.m["cn"]
	st.until = time.Time{}
	st.lastEnd = time.Now().Add(-hold401Calm - time.Minute)
	g.mu.Unlock()
	if d := g.note("cn", "u2", 5); d != hold401Base {
		t.Fatalf("平静期后应重新从 %v 起，得到 %v", hold401Base, d)
	}
}

// 本域只有一个可用号：没有「其余账号」可保护，不触发。
func TestHold401SkippedForSingleAccountRealm(t *testing.T) {
	var g hold401Gate
	for _, healthy := range []int{0, 1} {
		if d := g.note("cn", "u1", healthy); d != 0 {
			t.Fatalf("healthy=%d 时不该暂停，得到 %v", healthy, d)
		}
	}
}

// 手动恢复：清暂停与连续计数，下一个 401 从 1h 重新起算；重复恢复返回 false。
func TestHold401ReleaseResetsStreak(t *testing.T) {
	var g hold401Gate
	g.note("cn", "u1", 5) // streak=1
	g.mu.Lock()
	g.m["cn"].until = time.Time{}
	g.m["cn"].lastEnd = time.Now().Add(-time.Second) // 平静窗口内：不重置 streak
	g.mu.Unlock()
	if d := g.note("cn", "u2", 5); d != 2*hold401Base {
		t.Fatalf("平静窗口内第二次应翻倍到 %v，得到 %v", 2*hold401Base, d)
	}
	if !g.release("cn") {
		t.Fatal("release 应报告解除了生效中的暂停")
	}
	if d := g.remaining("cn"); d != 0 {
		t.Fatalf("恢复后 remaining=%v want 0", d)
	}
	if g.release("cn") {
		t.Fatal("没有生效中的暂停时 release 应返回 false")
	}
	if d := g.note("cn", "u3", 5); d != hold401Base {
		t.Fatalf("手动恢复后应重新从 %v 起算，得到 %v", hold401Base, d)
	}
}

// 快照：只列生效中的暂停，带剩余时长与连续计数。
func TestHold401Snapshot(t *testing.T) {
	var g hold401Gate
	if got := g.snapshot(time.Now()); len(got) != 0 {
		t.Fatalf("无暂停时快照应为空，得到 %+v", got)
	}
	g.note("global", "u1", 5)
	snap := g.snapshot(time.Now())
	if len(snap) != 1 || snap[0].Realm != "global" || snap[0].Kind != "gateway401" {
		t.Fatalf("快照 = %+v want 一行 global/gateway401", snap)
	}
	if snap[0].RemainingSec <= 0 || snap[0].Streak != 1 {
		t.Fatalf("快照字段不对: %+v", snap[0])
	}
}
