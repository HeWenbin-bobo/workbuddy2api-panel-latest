package pool

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/cst"
)

// TestDeductExpirySkipsExpired 钉住上游 issue #450 问题二：
// ① deductExpiryLocked 不拿精确到期时刻已过的桶去抵当前消费，顺手剔除；
// ② statusOf 输出的桶与最早批次字段不含已精确过期的桶；
// ③ 正常扣减后 Σ remain == e.credits 仍成立（本例无永不过期包）。
func TestDeductExpirySkipsExpired(t *testing.T) {
	p := New("")
	p.Add(&auth.Auth{UID: "u1"})
	now := time.Now()
	locNow := now.In(cst.Loc)
	pastAt := time.Date(locNow.Year(), locNow.Month(), locNow.Day(), 0, 1, 0, 0, cst.Loc) // 今天 00:01（大概率已过）
	if pastAt.After(now) {
		pastAt = now.Add(-time.Minute) // 00:00 刚过时兜底：若也在未来则直接取昨日由 sanitize 过滤
	}
	// 为稳定测试「同日但精确时刻已过」，直接用固定相对时刻 now.Add(-time.Minute) 与 Date=今天：
	pastAt = now.Add(-time.Minute)
	today := cst.Day(now)
	tomorrowAt := now.Add(24 * time.Hour)
	day10At := now.Add(10 * 24 * time.Hour)

	p.SetCreditsSnapshot("u1", CreditsSnapshot{
		Remain: 130, Total: 200, Expiring: 50,
		ExpiryBuckets: []ExpiryBucket{
			{Date: tomorrowAt.Format("2006-01-02"), ExpireAt: tomorrowAt, Remain: 50},
			{Date: day10At.Format("2006-01-02"), ExpireAt: day10At, Remain: 80},
		},
	})
	// 直接注入一个「日期是今天、但精确到期时刻已过」的桶到首位，验证 deduct 与 statusOf 双清洗。
	p.mu.Lock()
	e := p.byUID["u1"]
	e.expiryBuckets = append([]ExpiryBucket{{Date: today, ExpireAt: pastAt, Remain: 20}}, e.expiryBuckets...)
	p.mu.Unlock()

	st, _ := p.Status("u1")
	for _, b := range st.CreditsExpiryBuckets {
		if !b.ExpireAt.After(now) {
			t.Fatalf("statusOf 透出了精确已过期的桶: %+v", b)
		}
	}
	if !st.CreditsEarliestExpiry.Equal(tomorrowAt) {
		t.Fatalf("statusOf earliest=%v 应指向明天 %v", st.CreditsEarliestExpiry, tomorrowAt)
	}

	// 扣 60：不得扣已过期桶（20），应扣明天桶 50 + 10 天桶 10 → 只剩 10 天桶 70，总余额 70。
	p.NoteModelCost("u1", "m", 60, 1000)
	st, _ = p.Status("u1")
	var sum int64
	for _, b := range st.CreditsExpiryBuckets {
		sum += b.Remain
		if !b.ExpireAt.After(now) {
			t.Fatalf("扣减后仍残留已过期桶: %+v", b)
		}
	}
	if len(st.CreditsExpiryBuckets) != 1 || st.CreditsExpiryBuckets[0].Remain != 70 || st.Credits != 70 || sum != st.Credits {
		t.Fatalf("扣减后桶=%+v credits=%d want 单桶 70 / credits 70", st.CreditsExpiryBuckets, st.Credits)
	}
	if !st.CreditsEarliestExpiry.Equal(day10At) || st.CreditsEarliestRemaining != 70 {
		t.Fatalf("扣减后最早批次未顺延: %+v", st)
	}
}

// TestSetExpiryBucketsFromPackagesPreservesCredits 积分构成回写只纠到期桶，不抹余额与派生一致性。
func TestSetExpiryBucketsFromPackagesPreservesCredits(t *testing.T) {
	p := New("")
	p.Add(&auth.Auth{UID: "u1"})
	d := time.Now().Add(2 * 24 * time.Hour)
	p.SetCreditsSnapshot("u1", CreditsSnapshot{
		Remain: 1967, Total: 2000,
		ExpiryBuckets: []ExpiryBucket{{Date: d.Add(-24 * time.Hour).Format("2006-01-02"), ExpireAt: d.Add(-24 * time.Hour), Remain: 13}},
	})
	p.NoteModelCost("u1", "m", 1934, 1000)
	before, _ := p.Status("u1")
	if len(before.CreditsExpiryBuckets) != 0 || before.Credits != 33 {
		t.Fatalf("前置构造失败: %+v", before)
	}
	d3 := time.Now().Add(3 * 24 * time.Hour)
	p.SetExpiryBucketsFromPackages("u1", []ExpiryBucket{
		{Date: d.Format("2006-01-02"), ExpireAt: d, Remain: 8},
		{Date: d3.Format("2006-01-02"), ExpireAt: d3, Remain: 10},
	}, 8)
	after, _ := p.Status("u1")
	if len(after.CreditsExpiryBuckets) != 2 || after.Credits != before.Credits || after.CreditsTotal != before.CreditsTotal {
		t.Fatalf("回写后桶/余额不符: %+v", after)
	}
	if after.CreditsEarliestRemaining != 8 || !after.CreditsEarliestExpiry.Equal(d) {
		t.Fatalf("最早批次未同步: %+v", after)
	}
	if after.CreditsUpdatedAt.IsZero() {
		t.Fatal("回写后 CreditsUpdatedAt 应非零")
	}
}

// TestSetExpiryBucketsFromPackagesExpiringClamp creditsExpiring 即使传入大于余额/负值，
// 也无条件夹紧到 [0, e.credits]（包括 e.credits==0 的情况）。
func TestSetExpiryBucketsFromPackagesExpiringClamp(t *testing.T) {
	p := New("")
	p.Add(&auth.Auth{UID: "u1", AccessToken: "a"})
	p.SetCreditsSnapshot("u1", CreditsSnapshot{Remain: 20, Total: 20})
	d := time.Now().Add(24 * time.Hour)
	p.SetExpiryBucketsFromPackages("u1", []ExpiryBucket{{Date: d.Format("2006-01-02"), ExpireAt: d, Remain: 510}}, 510)
	st, _ := p.Status("u1")
	if st.CreditsExpiring != 20 {
		t.Fatalf("creditsExpiring=%d want 夹紧到 20", st.CreditsExpiring)
	}
	// 池余额为 0 时不能写出非零 creditsExpiring。
	p.SetCreditsSnapshot("u1", CreditsSnapshot{Remain: 0, Total: 20})
	p.SetExpiryBucketsFromPackages("u1", []ExpiryBucket{{Date: d.Format("2006-01-02"), ExpireAt: d, Remain: 510}}, 510)
	st, _ = p.Status("u1")
	if st.CreditsExpiring != 0 {
		t.Fatalf("余额为 0 时 creditsExpiring=%d want 0", st.CreditsExpiring)
	}
}

// TestCreditsUpdatedAtPersistsAcrossRestart credits_updated_at 持久化到 state.json 并在重启后恢复。
func TestCreditsUpdatedAtPersistsAcrossRestart(t *testing.T) {
	fp := filepath.Join(t.TempDir(), "state.json")
	p := New(fp)
	p.Add(&auth.Auth{UID: "u1", AccessToken: "a"})
	d := time.Now().Add(24 * time.Hour)
	p.SetCreditsSnapshot("u1", CreditsSnapshot{Remain: 50, Total: 50,
		ExpiryBuckets: []ExpiryBucket{{Date: d.Format("2006-01-02"), ExpireAt: d, Remain: 50}}})
	before, _ := p.Status("u1")
	p.Close()

	p2 := New(fp)
	defer p2.Close()
	after, _ := p2.Status("u1")
	if after.CreditsUpdatedAt.IsZero() || after.CreditsUpdatedAt.Unix() != before.CreditsUpdatedAt.Unix() {
		t.Fatalf("重启后 CreditsUpdatedAt 未恢复: before=%v after=%v", before.CreditsUpdatedAt, after.CreditsUpdatedAt)
	}
}
