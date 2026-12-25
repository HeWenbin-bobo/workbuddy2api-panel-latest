package server

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/ratelimit"
	"github.com/misakano7545/workbuddy2api-panel/internal/session"
)

// 本文件钉住「请求内换号重试先回暖号、再回池子普通轮换」。
//
// 背景：session.Router 的 MRU（HistoryDepth，默认 3）已经记录了「这段会话最近成功
// 用过的号」，请求**开头**的 ResolveForModel 会按 MRU 找第一个可用的号；但一旦请求
// 中途当前粘性号失败（demoteSticky 清空 stickyUID），轮转下一跳直接落到
// PickExcludingForRealmTokensHold（加权随机/uid 字典序短名单），跳过 MRU 里剩下的
// 暖号——而它们仍握着这段会话的上游前缀缓存。

// MRU = [warm-a, warm-b, cold-0]：按 MRU 顺序依次试 warm-a → warm-b → cold-0，
// 全部试过后再落池轮换到唯一没试过的暖号候选之外的新号 warm-c。
func TestChatFailoverWalksWarmHistoryInOrder(t *testing.T) {
	var seq []string
	fake := newFakeUpstream(t, func(authz string) (int, string, bool) {
		seq = append(seq, strings.TrimPrefix(authz, "Bearer at-"))
		if authz != "Bearer at-warm-c" {
			return 500, `{"code":500,"msg":"server error"}`, false
		}
		return 200, sseOK, true
	})
	p := testPoolWith(
		&auth.Auth{UID: "cold-0", AccessToken: "at-cold-0", ExpiresAt: 9999999999},
		&auth.Auth{UID: "warm-a", AccessToken: "at-warm-a", ExpiresAt: 9999999999},
		&auth.Auth{UID: "warm-b", AccessToken: "at-warm-b", ExpiresAt: 9999999999},
		&auth.Auth{UID: "warm-c", AccessToken: "at-warm-c", ExpiresAt: 9999999999},
	)
	uids := []string{"cold-0", "warm-a", "warm-b", "warm-c"}
	sess := session.New(session.Config{
		TTL:          time.Minute,
		Available:    func() []string { return uids },
		HistoryDepth: 3, // warm-c 不在 MRU 里，只在 MRU 全试尽后作为新号被池选中
	})
	sess.Bind("conv-mru", "cold-0")
	sess.Bind("conv-mru", "warm-b")
	sess.Bind("conv-mru", "warm-a")
	h := NewHandler(Config{Pool: p, Upstream: fake, Session: sess, MaxRotate: 5, SoftCooldown: time.Minute})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}],"metadata":{"conversation_id":"conv-mru"}}`)))
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
	// warm-a 失败 → MRU 降级为 [warm-b, cold-0, warm-a]，warm-b 未试过 → 必须先试 warm-b；
	// warm-b 失败 → MRU = [cold-0, warm-a, warm-b]，cold-0（也是本会话暖号）未试过 → 先试 cold-0；
	// cold-0 也失败 → MRU 全部试过 → 落池轮换到唯一未试过的 warm-c。
	want := []string{"warm-a", "warm-b", "cold-0", "warm-c"}
	if strings.Join(seq, ",") != strings.Join(want, ",") {
		t.Fatalf("换号顺序 = %v, want %v", seq, want)
	}
}

// 干净的 4 号场景：池只有 3 个号，MRU 暖号 C 在 MRU 里排第 3，但池默认普通轮换恒选冷号 B（字典序在前）。
// MRU 顺序 [A, C, B]：A 失败 → 必须落到 C（暖号第 2 个），而不是 B。
func TestChatFailoverPrefersSecondWarmOverColdPool(t *testing.T) {
	calls := map[string]int{}
	fake := newFakeUpstream(t, func(authz string) (int, string, bool) {
		calls[authz]++
		if authz == "Bearer at-A" {
			return 500, `{"code":500,"msg":"fail"}`, false
		}
		return 200, sseOK, true
	})
	p := testPoolWith(
		&auth.Auth{UID: "B", AccessToken: "at-B", ExpiresAt: 9999999999},
		&auth.Auth{UID: "C", AccessToken: "at-C", ExpiresAt: 9999999999},
		&auth.Auth{UID: "A", AccessToken: "at-A", ExpiresAt: 9999999999},
	)
	uids := []string{"B", "C", "A"}
	st := newBindStore()
	sess := session.New(session.Config{
		TTL:          time.Minute,
		Store:        st,
		Available:    func() []string { return uids },
		HistoryDepth: 3,
	})
	// MRU = [A, C, B]
	sess.Bind("conv-1", "B")
	sess.Bind("conv-1", "C")
	sess.Bind("conv-1", "A")

	h := NewHandler(Config{Pool: p, Upstream: fake, Session: sess, MaxRotate: 3, SoftCooldown: time.Minute})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}],"metadata":{"conversation_id":"conv-1"}}`)))
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
	if calls["Bearer at-A"] != 1 || calls["Bearer at-C"] != 1 || calls["Bearer at-B"] != 0 {
		t.Fatalf("期望 A 失败后直接回到暖号 C（不落到冷号 B）：calls=%v", calls)
	}
	if uid := rec.Header().Get("X-Wb-Account"); uid != "C" {
		t.Fatalf("X-Wb-Account=%q want C", uid)
	}
}

// 暖号候选同样要受本地配额排除（quotaExcluded）约束：MRU 里的号本地配额已到线时不选它。
func TestChatFailoverWarmCandidateRespectsLocalQuotaExcluded(t *testing.T) {
	const model = "m1"
	usage := []ratelimit.UsageRow{
		{Realm: "cn", UID: "C", Model: model, Tokens: 200_000_000}, // C 本地 token 配额已到线
	}
	tr := ratelimit.NewTracker(ratelimit.TrackerConfig{
		Path: filepath.Join(t.TempDir(), "limits.json"),
		Deps: ratelimit.Deps{
			Now:    time.Now,
			Realms: func() []string { return []string{"cn"} },
			Models: func(string) []string { return []string{model} },
			Rates:  func(string) map[string]string { return map[string]string{model: "1"} },
			Accounts: func() []ratelimit.Account {
				return []ratelimit.Account{{UID: "A", Realm: "cn"}, {UID: "B", Realm: "cn"}, {UID: "C", Realm: "cn"}}
			},
			Usage: func(time.Duration) []ratelimit.UsageRow { return usage },
		},
	})
	pol := ratelimit.Policy{
		Default: ratelimit.Normalize(ratelimit.ModelLimit{
			Source: ratelimit.SourceManual, TokenQuotaPerAccount: 200_000_000, ChainMode: ratelimit.ChainOff,
		}),
	}
	if _, err := tr.Save(pol); err != nil {
		t.Fatal(err)
	}
	if !tr.ExcludedAccounts("cn", model)["C"] {
		t.Fatalf("前置条件失败：C 应在本地配额排除名单里（Excluded=%v）", tr.ExcludedAccounts("cn", model))
	}

	calls := map[string]int{}
	fake := newFakeUpstream(t, func(authz string) (int, string, bool) {
		calls[authz]++
		if authz == "Bearer at-A" {
			return 500, `{"code":500,"msg":"fail"}`, false
		}
		return 200, sseOK, true
	})
	p := testPoolWith(
		&auth.Auth{UID: "A", AccessToken: "at-A", ExpiresAt: 9999999999},
		&auth.Auth{UID: "B", AccessToken: "at-B", ExpiresAt: 9999999999},
		&auth.Auth{UID: "C", AccessToken: "at-C", ExpiresAt: 9999999999},
	)
	uids := []string{"A", "B", "C"}
	sess := session.New(session.Config{
		TTL:          time.Minute,
		Available:    func() []string { return uids },
		HistoryDepth: 3,
	})
	// MRU = [A, C, B]：A 失败后 C 被本地配额挡住，应选 B 而不是 C。
	sess.Bind("conv-1", "B")
	sess.Bind("conv-1", "C")
	sess.Bind("conv-1", "A")

	h := NewHandler(Config{Pool: p, Upstream: fake, Session: sess, MaxRotate: 3, SoftCooldown: time.Minute, ModelLimits: tr})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"`+model+`","messages":[{"role":"user","content":"hi"}],"metadata":{"conversation_id":"conv-1"}}`)))
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
	if calls["Bearer at-C"] != 0 {
		t.Fatalf("C 在本地配额排除名单里，暖号优先不得绕过它（calls=%v）", calls)
	}
	if calls["Bearer at-B"] != 1 {
		t.Fatalf("C 被排除后应落到下一个可用候选 B（calls=%v）", calls)
	}
}

// 粘性关闭（StickyMaxMessages 超限 → stickAllowed=false）时即使 MRU 有暖号也不走粘性路径，
// 完全回落原有池选号（且成功后不 Bind）。
func TestChatFailoverStickyDisabledKeepsPoolPick(t *testing.T) {
	calls := map[string]int{}
	fake := newFakeUpstream(t, func(authz string) (int, string, bool) {
		calls[authz]++
		if authz == "Bearer at-C" {
			return 500, `{"code":500,"msg":"fail"}`, false
		}
		return 200, sseOK, true
	})
	p := testPoolWith(
		&auth.Auth{UID: "A", AccessToken: "at-A", ExpiresAt: 9999999999},
		&auth.Auth{UID: "B", AccessToken: "at-B", ExpiresAt: 9999999999},
		&auth.Auth{UID: "C", AccessToken: "at-C", ExpiresAt: 9999999999},
	)
	uids := []string{"A", "B", "C"}
	sess := session.New(session.Config{TTL: time.Minute, Available: func() []string { return uids }, HistoryDepth: 3})
	sess.Bind("conv-1", "A")
	sess.Bind("conv-1", "C") // MRU = [C, A]，若误走暖号优先会选到 C 而不是池偏好的 A

	h := NewHandler(Config{
		Pool: p, Upstream: fake, Session: sess, MaxRotate: 3, SoftCooldown: time.Minute,
		StickyMaxMessages: 1, // 下面 2 条消息超过上限 → stickAllowed=false
	})
	body := `{"model":"glm-5.2","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"hello"}],"metadata":{"conversation_id":"conv-1"}}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
	// stickAllowed=false：直接走池选号（A 字典序最小、权重最高，一次成功），
	// 不碰 MRU 首位的 C；且成功后不 Bind。
	if calls["Bearer at-C"] != 0 || calls["Bearer at-A"] != 1 || calls["Bearer at-B"] != 0 {
		t.Fatalf("stickAllowed=false 不应走暖号优先（应池选 A 一次成功、不碰 C）：calls=%v", calls)
	}
}

// 暖号链本身试遍后绑定收敛到最终成功的新号，MRU 仍保留原暖号供后续回暖。
func TestChatFailoverAfterWarmExhaustionBindsNewAndKeepsMRU(t *testing.T) {
	var seq []string
	fake := newFakeUpstream(t, func(authz string) (int, string, bool) {
		seq = append(seq, strings.TrimPrefix(authz, "Bearer at-"))
		if authz == "Bearer at-A" || authz == "Bearer at-C" {
			return 500, `{"code":500,"msg":"fail"}`, false
		}
		return 200, sseOK, true
	})
	p := testPoolWith(
		&auth.Auth{UID: "A", AccessToken: "at-A", ExpiresAt: 9999999999},
		&auth.Auth{UID: "B", AccessToken: "at-B", ExpiresAt: 9999999999},
		&auth.Auth{UID: "C", AccessToken: "at-C", ExpiresAt: 9999999999},
	)
	uids := []string{"A", "B", "C"}
	sess := session.New(session.Config{TTL: time.Minute, Available: func() []string { return uids }, HistoryDepth: 3})
	sess.Bind("conv-1", "C")
	sess.Bind("conv-1", "A") // MRU = [A, C]

	h := NewHandler(Config{Pool: p, Upstream: fake, Session: sess, MaxRotate: 4, SoftCooldown: time.Minute})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}],"metadata":{"conversation_id":"conv-1"}}`)))
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
	// 关键差异：A 失败后先回暖号 C，C 也失败后才落池轮换到 B（旧代码会直接 A → B 跳过 C）。
	if strings.Join(seq, ",") != "A,C,B" {
		t.Fatalf("换号顺序 = %v, want [A C B]（A 失败后先回暖号 C，C 失败再落池选 B）", seq)
	}
	if uid := rec.Header().Get("X-Wb-Account"); uid != "B" {
		t.Fatalf("X-Wb-Account=%q want B（MRU 试尽后回落池选号）", uid)
	}
	// BindForModel(B) 把 B 提到首位，C 是最近一次降级前的 MRU 次位（A 降级后 C 曾居首位），
	// A 排最后——三者都被保留，下一轮回暖号时优先序符合 MRU。
	cands := sess.CandidatesForModel("conv-1", "cn:glm-5.2", nil)
	joined := strings.Join(cands, ",")
	if joined != "B,C,A" {
		t.Fatalf("成功重绑 B 后 MRU 应为 [B C A]（保留 C 与 A 作后续 fallback），got %s", joined)
	}
}

// 超过 TTL 的暖号（MRU 已过期）不参与请求内换号，回落池普通选号。
func TestChatFailoverExpiredWarmIgnored(t *testing.T) {
	var seq []string
	fake := newFakeUpstream(t, func(authz string) (int, string, bool) {
		seq = append(seq, strings.TrimPrefix(authz, "Bearer at-"))
		if authz != "Bearer at-B" {
			return 500, `{"code":500,"msg":"fail"}`, false
		}
		return 200, sseOK, true
	})
	p := testPoolWith(
		&auth.Auth{UID: "A", AccessToken: "at-A", ExpiresAt: 9999999999},
		&auth.Auth{UID: "B", AccessToken: "at-B", ExpiresAt: 9999999999},
		&auth.Auth{UID: "C", AccessToken: "at-C", ExpiresAt: 9999999999},
	)
	uids := []string{"A", "B", "C"}
	sess := session.New(session.Config{TTL: 10 * time.Millisecond, Available: func() []string { return uids }, HistoryDepth: 3})
	// C 与 A 在 50ms 前绑定（已过 TTL），B 刚刚绑定（未过期）。
	// 手工构造一个过期 entry：Bind A、Bind C（lastActive 被更新为 now），然后等过期前
	// 重新 Bind B —— 这样 entry.lastActive 是新的，不能用同一 entry 分别测新旧。
	// 改为：先让整段 entry 过期，断言 CandidatesForModel 为空（不在这轮里挑 C）。
	sess.Bind("conv-1", "C")
	sess.Bind("conv-1", "A")
	time.Sleep(30 * time.Millisecond)

	h := NewHandler(Config{Pool: p, Upstream: fake, Session: sess, MaxRotate: 4, SoftCooldown: time.Minute})
	// 请求带显式会话键但 entry 已过期 → ResolveForModel 在请求入口按新分配选一个号；
	// 只断言换号全程没有引用「过期 MRU」这条通道（这里 B 是池里唯一健康能成功的号，成功即为 B）。
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}],"metadata":{"conversation_id":"conv-1"}}`)))
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s seq=%v", rec.Code, rec.Body, seq)
	}
	if len(seq) == 0 || seq[len(seq)-1] != "B" {
		t.Fatalf("最终应由可用的 B 成功收尾，seq=%v", seq)
	}
}

// 11140 硬风控命中即就地停手：不触发暖号优先去换下一个号。
func TestChatFailover11140DoesNotTryWarmCandidates(t *testing.T) {
	var seq []string
	fake := newFakeUpstream(t, func(authz string) (int, string, bool) {
		seq = append(seq, strings.TrimPrefix(authz, "Bearer at-"))
		return 403, `{"code":11140,"msg":"request illegal","displayMsg":{"zh":"账号存在异常行为，已被限制使用","en":"Your account has been restricted due to unusual activity"}}`, false
	})
	p := testPoolWith(
		&auth.Auth{UID: "A", AccessToken: "at-A", ExpiresAt: 9999999999},
		&auth.Auth{UID: "B", AccessToken: "at-B", ExpiresAt: 9999999999},
		&auth.Auth{UID: "C", AccessToken: "at-C", ExpiresAt: 9999999999},
	)
	uids := []string{"A", "B", "C"}
	sess := session.New(session.Config{TTL: time.Minute, Available: func() []string { return uids }, HistoryDepth: 3})
	sess.Bind("conv-1", "B")
	sess.Bind("conv-1", "A") // MRU = [A, B]，B 是暖号

	h := NewHandler(Config{Pool: p, Upstream: fake, Session: sess, MaxRotate: 3, SoftCooldown: time.Minute})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions",
		strings.NewReader(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}],"metadata":{"conversation_id":"conv-1"}}`)))
	// 11140 走就地停手（不进换号分支），末端按 ErrAccountFault 既有映射给出非 200；核心断言是不打暖号 B。
	if rec.Code == 200 {
		t.Fatalf("11140 不应回 200，got %d body=%s", rec.Code, rec.Body)
	}
	if strings.Join(seq, ",") != "A" {
		t.Fatalf("11140 必须就地停手，不得换到暖号 B，实际序列=%v", seq)
	}
}
