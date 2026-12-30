package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/ratelimit"
)

func assertModelLimitHold429(t *testing.T, code int, body string) {
	t.Helper()
	if code != http.StatusTooManyRequests {
		t.Fatalf("应回 429 model_limit_hold，实际 status=%d body=%s", code, body)
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(body), &obj); err != nil {
		t.Fatalf("429 body 非 JSON: %v (%s)", err, body)
	}
	e, _ := obj["error"].(map[string]any)
	if e == nil || e["code"] != "model_limit_hold" {
		t.Fatalf("错误码应为 model_limit_hold，实际 %v", e)
	}
}

// 降级链目标被白名单拒绝时绝不能穿透去发已超配额的原模型（链写 cn: 前缀也不能拼成 cn:cn: 误拒）。
func TestModelLimitsDegradeBlockedTargetNeverFallsThrough(t *testing.T) {
	up := &modelAwareUpstream{reply: []struct {
		status int
		body   string
	}{{200, okChatSSE}}}
	h, _ := newModelLimitHandler(t, ratelimit.Policy{
		Overrides: []ratelimit.ModelLimit{manLimit("cn", "model-a", 1, ratelimit.OnHitDegrade, "cn:model-blocked")},
	})
	h.cfg.Upstream = up.client()
	h.cfg.ModelsAllowed = []string{"cn:model-a"} // 链首 cn:model-blocked 不在白名单
	rec := doModelLimitChat(h, "model-a")
	assertModelLimitHold429(t, rec.Code, rec.Body.String())
	if got := up.seen(); len(got) != 0 {
		t.Fatalf("降级走不通时超额模型绝不能发给上游，上游却收到 %v", got)
	}
}

// ActionDegrade 链首为显式跨域目标时按 H-5 拒绝降级并回 429 model_limit_hold，不把目标裸名发给原域。
func TestModelLimitsDegradeCrossRealmTargetStopsWith429(t *testing.T) {
	up := &modelAwareUpstream{reply: []struct {
		status int
		body   string
	}{{200, okChatSSE}}}
	h, _ := newModelLimitHandler(t, ratelimit.Policy{
		Overrides: []ratelimit.ModelLimit{manLimit("cn", "model-a", 1, ratelimit.OnHitDegrade, "global:model-g-cross")},
	})
	h.cfg.Upstream = up.client()
	rec := doModelLimitChat(h, "model-a")
	assertModelLimitHold429(t, rec.Code, rec.Body.String())
	if got := up.seen(); len(got) != 0 {
		t.Fatalf("跨域降级目标绝不该发给 CN 上游，实际收到 %v", got)
	}
}

// 链上写 "cn:model-b" 前缀目标时，白名单判据必须按裸名 model-b 查（不能拼成 cn:cn:model-b 误拒）。
func TestModelLimitsDegradeRealmPrefixedChainTargetAllowed(t *testing.T) {
	up := &modelAwareUpstream{reply: []struct {
		status int
		body   string
	}{{200, okChatSSE}}}
	h, _ := newModelLimitHandler(t, ratelimit.Policy{
		Overrides: []ratelimit.ModelLimit{manLimit("cn", "model-a", 1, ratelimit.OnHitDegrade, "cn:model-b")},
	})
	h.cfg.Upstream = up.client()
	h.cfg.ModelsAllowed = []string{"cn:model-a", "cn:model-b"}
	rec := doModelLimitChat(h, "model-a")
	if rec.Code != 200 {
		t.Fatalf("cn: 前缀链目标在白名单内应正常降级成功，实际 %d body=%s", rec.Code, rec.Body)
	}
	if got := up.seen(); len(got) != 1 || got[0] != "model-b" {
		t.Fatalf("上游应只收到裸名 model-b，实际 %v", got)
	}
}

// 降级落到目标 B 后若 B 本身是 on_hit=hold 且超额，必须按 B 的 hold 回 429，不能发 B 给上游。
func TestModelLimitsDegradeIntoHoldTargetStopsWith429(t *testing.T) {
	up := &modelAwareUpstream{reply: []struct {
		status int
		body   string
	}{{200, okChatSSE}}}
	h, _ := newModelLimitHandler(t, ratelimit.Policy{
		Overrides: []ratelimit.ModelLimit{
			manLimit("cn", "model-a", 1, ratelimit.OnHitDegrade, "model-b"),
			manLimit("cn", "model-b", 1, ratelimit.OnHitHold),
		},
	})
	h.cfg.Upstream = up.client()
	rec := doModelLimitChat(h, "model-a")
	assertModelLimitHold429(t, rec.Code, rec.Body.String())
	if rec.Header().Get("Retry-After") == "" {
		t.Fatal("降级后触发 hold 的 429 同样应带 Retry-After")
	}
	if got := up.seen(); len(got) != 0 {
		t.Fatalf("on_hit=hold 的目标 B 绝不该发给上游，实际收到 %v", got)
	}
}

// pool.model_fallback 配显式跨域目标（global:... / cn:...）时按 H-5 不降级：
// 不得把前缀剥掉后拿裸模型名打原域账号。同域 cn: 前缀目标仍正常降级。
func TestModelFallbackCrossRealmValueRejectedByH5(t *testing.T) {
	up := &modelAwareUpstream{reply: []struct {
		status int
		body   string
	}{
		{429, rateLimit6004Body},
		{200, okChatSSE},
	}}
	h := newFallbackHandler(map[string]string{
		"deepseek-v4.1-flash": "global:glm-5.3",
	}, up.client())
	h.cfg.Pool = testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at-u1", ExpiresAt: 9999999999})
	rec := doFallbackChat(h, "deepseek-v4.1-flash")
	for _, m := range up.seen() {
		if m == "glm-5.3" {
			t.Fatalf("跨域 global:glm-5.3 被剥前缀后打到了 CN 账号（H-5 失效）：up seen=%v status=%d", up.seen(), rec.Code)
		}
	}

	// 对照：同域 cn: 前缀目标仍正常降级（不受 H-5 跨域拦截影响）。
	up2 := &modelAwareUpstream{reply: []struct {
		status int
		body   string
	}{
		{429, rateLimit6004Body},
		{200, okChatSSE},
	}}
	h2 := newFallbackHandler(map[string]string{
		"deepseek-v4.1-flash": "cn:model-b-same-realm",
	}, up2.client())
	rec2 := doFallbackChat(h2, "deepseek-v4.1-flash")
	if rec2.Code != 200 || len(up2.seen()) != 2 || up2.seen()[1] != "model-b-same-realm" {
		t.Fatalf("同域 cn: 前缀 fallback 目标应正常降级到裸名，实际 status=%d seen=%v", rec2.Code, up2.seen())
	}
}

// 6004 策略链里跨域环被跳过、继续试后续同域环，且 cn: 前缀环按裸名出站与去重。
func TestModelFallbackChainSkipsCrossRealmHopAndStripsSameRealmPrefix(t *testing.T) {
	up := &modelAwareUpstream{reply: []struct {
		status int
		body   string
	}{
		{429, rateLimit6004Body},
		{200, okChatSSE},
	}}
	h, _ := newModelLimitHandler(t, ratelimit.Policy{
		Overrides: []ratelimit.ModelLimit{
			// 配额给大（不触发本地限流），只借用其显式策略链驱动 6004 fallback。
			manLimit("cn", "deepseek-v4.1-flash", 1000000, ratelimit.OnHitDegrade, "global:glm-cross-only", "cn:model-chain-b"),
		},
	})
	h.cfg.Upstream = up.client()
	rec := doModelLimitChat(h, "deepseek-v4.1-flash")
	got := up.seen()
	for _, m := range got {
		if m == "glm-cross-only" {
			t.Fatalf("6004 策略链中的跨域环不应发给 CN 账号：%v", got)
		}
	}
	if len(got) < 2 || got[len(got)-1] != "model-chain-b" {
		t.Fatalf("应跳过跨域环降级到同域 cn:model-chain-b（出站裸名），实际 %v (status=%d)", got, rec.Code)
	}
}
