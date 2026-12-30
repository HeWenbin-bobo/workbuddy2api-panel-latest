package ratelimit

import (
	"path/filepath"
	"testing"
	"time"
)

// manualChain 去重：同一目标的 "cn:m2" 与裸名 "m2" 不应重复占 maxChainSteps=4 槽位把 m5 挤掉。
func TestManualChainDeduplicatesRealmAliases(t *testing.T) {
	l := Normalize(ModelLimit{Chain: []string{"m2", "cn:m2", "m3", "m4", "m5"}})
	steps, src := Chain(l, "cn", "m1", nil, nil, nil)
	if src != ChainSourceManual || len(steps) != 4 {
		t.Fatalf("去重后应有 4 个不同目标，实际 src=%s steps=%+v", src, steps)
	}
	want := []string{"m2", "m3", "m4", "m5"}
	for i, w := range want {
		if steps[i].Model != w {
			t.Fatalf("第 %d 步应为 %s，实际 %s（完整 %+v）", i, w, steps[i].Model, steps)
		}
	}
}

// NextChainTarget：跳过跨域环继续试后续同域环，且 tried 里的裸名能挡住带 cn: 前缀的链项。
func TestNextChainTargetSkipsCrossRealmAndMatchesBareTried(t *testing.T) {
	tr := NewTracker(TrackerConfig{
		Path: filepath.Join(t.TempDir(), "model_limits.json"),
		Deps: testDeps(time.Now()),
	})
	p := tr.Policy()
	p.Overrides = append(p.Overrides, Normalize(ModelLimit{
		Realm: "cn", Model: "m1", Source: SourceManual,
		TokenQuotaPerAccount: 1000000, OnHit: OnHitDegrade,
		Chain: []string{"global:x-cross", "cn:m2", "m3"},
	}))
	if _, err := tr.Save(p); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if got := tr.NextChainTarget("cn", "m1", map[string]bool{"m2": true}); got != "m3" {
		t.Fatalf("应跳过跨域 global:x-cross 且把 tried 裸名 m2 映射到 cn:m2 后返回 m3，实际 %q", got)
	}
	if got := tr.NextChainTarget("cn", "m1", map[string]bool{"cn:m2": true}); got != "m3" {
		t.Fatalf("tried 写 cn:m2 时同样应跳过 cn:m2 返回 m3，实际 %q", got)
	}
}
