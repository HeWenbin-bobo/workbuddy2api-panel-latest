package pool

import (
	"path/filepath"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// TestRulesRecomputedOnRealmCredentialChange 钉住上游 PR #452 / issue #451：
// 规则快查表按 e.a.Realm() 过滤展开；state.json 恢复的 placeholder 一律按 cn 域展开，
// 换入真实凭证（SyncToDir / Add / Reconcile）若域为 global 必须重算，否则 global 号
// 重启后沿用 cn 的 allow/deny 结果，global:beta 被误拦、alpha 反而放行。
func TestRulesRecomputedOnRealmCredentialChange(t *testing.T) {
	newGlobal := func(uid string, exp int64) *auth.Auth {
		a := &auth.Auth{UID: uid, AccessToken: "at-" + uid, Domain: "www.workbuddy.ai", ExpiresAt: exp}
		if _, err := auth.BackfillRealmFor(a, "global"); err != nil {
			t.Fatalf("BackfillRealmFor: %v", err)
		}
		return a
	}
	check := func(t *testing.T, p *Pool, mode string) {
		t.Helper()
		alpha, total := p.RulesBlockedForRealm("alpha", "global")
		beta, totalB := p.RulesBlockedForRealm("beta", "global")
		if total != 1 || totalB != 1 {
			t.Fatalf("total=%d/%d want 1/1（global 号必须在参与域内）", total, totalB)
		}
		// allow：只放行 global:beta → alpha 被拦、beta 放行；deny 相反。
		wantAlphaBlocked := mode == "allow"
		if (alpha == 1) != wantAlphaBlocked || (beta == 1) == wantAlphaBlocked {
			t.Fatalf("mode=%s: blocked alpha=%d beta=%d（期望 %v/%v）", mode, alpha, beta, wantAlphaBlocked, !wantAlphaBlocked)
		}
	}

	for _, mode := range []string{"allow", "deny"} {
		t.Run("restart_sync_"+mode, func(t *testing.T) {
			fp := filepath.Join(t.TempDir(), "state.json")
			p := New(fp)
			p.Add(newGlobal("u-g", 100))
			r, err := p.UpsertRule(ModelRule{Name: "mixed", Mode: mode, Models: []string{"cn:alpha", "global:beta"}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.AssignRules("u-g", []string{r.ID}); err != nil {
				t.Fatal(err)
			}
			check(t, p, mode)
			p.Close()

			for i := 0; i < 2; i++ {
				p = New(fp)
				p.SyncToDir([]*auth.Auth{newGlobal("u-g", 100)})
				check(t, p, mode)
				p.Close()
			}
		})

		t.Run("reconcile_domain_change_"+mode, func(t *testing.T) {
			p := New("")
			p.Add(&auth.Auth{UID: "u1", AccessToken: "at1", Domain: "copilot.tencent.com", ExpiresAt: 100})
			r, err := p.UpsertRule(ModelRule{Name: "mixed", Mode: mode, Models: []string{"cn:alpha", "global:beta"}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := p.AssignRules("u1", []string{r.ID}); err != nil {
				t.Fatal(err)
			}
			// 初始 cn 域：alpha 在 cn 下匹配，beta 被域过滤忽略。
			if ab, _ := p.RulesBlockedForRealm("alpha", "cn"); (ab == 1) != (mode == "deny") {
				t.Fatalf("初始 cn 域判定不符: alpha blocked=%d", ab)
			}
			if p.Reconcile(newGlobal("u1", 200)) != ReconcileUpdated {
				t.Fatal("Reconcile 应原地更新令牌")
			}
			check(t, p, mode)
			p.Close()
		})
	}
}
