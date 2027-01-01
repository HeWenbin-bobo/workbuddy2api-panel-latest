package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/livecfg"
	"github.com/misakano7545/workbuddy2api-panel/internal/ratelimit"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

func TestChatBadImageStripsExactPartAndRetriesSameAccount(t *testing.T) {
	var mu sync.Mutex
	var bodies, authz []string
	up := &upstream.Client{HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		bodies = append(bodies, decodeUpstreamBody(b))
		authz = append(authz, r.Header.Get("Authorization"))
		status, payload, ct := 200, sseOK, "text/event-stream"
		if len(bodies) == 1 {
			status, payload, ct = 400, `{"code":11101,"msg":"Unmarshal chat params failed: unsupported_image_format at messages[1].content[1]"}`, "application/json"
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{ct}}, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})}, ChatBaseCN: "https://fake.example", BillingBaseCN: "https://fake.example"}
	policy := (&upstream.EffortPolicy{Enabled: true, DefaultEffort: "high", ClientPriority: true}).Normalized()
	up.SetEffortPolicy(&policy)
	p := testPoolWith(&auth.Auth{UID: "a", AccessToken: "at-a", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up, PromptMode: "passthrough"})
	body := `{"model":"deepseek-v4.1-flash","stream":false,"messages":[{"role":"system","content":"help"},{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}},{"type":"image_url","image_url":{"url":"data:image/png;base64,BBBB"}}]}]}`
	rec := httptest.NewRecorder()
	var logBuf bytes.Buffer
	oldOut := chatLogOut
	chatLogOut = &logBuf
	withChatLog(t)
	defer func() { chatLogOut = oldOut }()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	if rec.Code != 200 || len(bodies) != 2 || len(authz) != 2 || authz[0] != authz[1] {
		t.Fatalf("want one same-account repair retry: code=%d calls=%d auth=%v body=%s", rec.Code, len(bodies), authz, rec.Body)
	}
	var repaired map[string]any
	if err := json.Unmarshal([]byte(bodies[1]), &repaired); err != nil {
		t.Fatal(err)
	}
	parts := repaired["messages"].([]any)[1].(map[string]any)["content"].([]any)
	if len(parts) != 2 || strings.Contains(bodies[1], "AAAA") || !strings.Contains(bodies[1], "BBBB") {
		t.Fatalf("only the indexed image should be removed: %s", bodies[1])
	}
	if st, _ := p.Status("a"); st.Cooling || st.Disabled || st.ConsecutiveFails != 0 {
		t.Fatalf("request-level image error must not penalize the account: %+v", st)
	}
	if line := logBuf.String(); strings.Contains(line, "effort=high") || !strings.Contains(line, "effort=- ->high") {
		t.Fatalf("retry must preserve omitted client effort while allowing gateway default, log=%q", line)
	}
}

func TestChatBadImageGlobalUsesFinalOutboundIndexes(t *testing.T) {
	oldGlobal := auth.GlobalEnabled()
	auth.SetGlobalEnabled(true)
	t.Cleanup(func() { auth.SetGlobalEnabled(oldGlobal) })
	var bodies []string
	up := &upstream.Client{GlobalEnabled: true, HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, decodeUpstreamBody(b))
		if len(bodies) == 1 {
			return &http.Response{StatusCode: 400, Header: jsonHdr(), Body: io.NopCloser(strings.NewReader(`{"code":11101,"msg":"Unmarshal chat params failed: unsupported_image_format at messages[2].content[1]"}`))}, nil
		}
		return &http.Response{StatusCode: 200, Header: sseHdr(), Body: io.NopCloser(strings.NewReader(sseOK))}, nil
	})}, ChatBaseCN: "https://fake.example", BillingBaseCN: "https://fake.example"}
	p := testPoolWith(&auth.Auth{UID: "g", AccessToken: "at-g", ExpiresAt: 9999999999, Domain: "www.workbuddy.ai"})
	h := NewHandler(Config{Pool: p, Upstream: up, GlobalEnabled: true, PromptMode: "passthrough"})
	body := `{"model":"global:glm-5.2","stream":false,"messages":[{"role":"user","content":[{"type":"text","text":"first"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]},{"role":"user","content":[{"type":"text","text":"second"},{"type":"image_url","image_url":{"url":"data:image/png;base64,BBBB"}}]}]}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	if rec.Code != 200 || len(bodies) != 2 {
		t.Fatalf("global exact repair should retry once: code=%d calls=%d body=%s", rec.Code, len(bodies), rec.Body)
	}
	var repaired map[string]any
	_ = json.Unmarshal([]byte(bodies[1]), &repaired)
	msgs := repaired["messages"].([]any)
	first := msgs[1].(map[string]any)["content"].([]any)
	second := msgs[2].(map[string]any)["content"].([]any)
	if len(first) != 2 || len(second) != 1 || !strings.Contains(bodies[1], "AAAA") || strings.Contains(bodies[1], "BBBB") {
		t.Fatalf("must delete only the image at the final global index: %s", bodies[1])
	}
}

func TestChatBadImageWithoutUsableIndexKeepsOriginalError(t *testing.T) {
	calls := 0
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		calls++
		return 400, `{"code":11101,"msg":"unsupported_image_format at messages[0].content[0]"}`, false
	})
	p := testPoolWith(&auth.Auth{UID: "a", AccessToken: "at-a", ExpiresAt: 9999999999})
	h := NewHandler(Config{Pool: p, Upstream: up, PromptMode: "passthrough"})
	body := `{"model":"glm-5.2","messages":[{"role":"user","content":[{"type":"text","text":"keep this text"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]}]}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	if rec.Code != 400 || calls != 1 {
		t.Fatalf("index pointing at text must not trigger a delete/retry: code=%d calls=%d", rec.Code, calls)
	}
}

func TestInboundChatLimitDisabledByDefault(t *testing.T) {
	h := &Handler{}
	w := httptest.NewRecorder()
	release, ok := h.admitInboundChat(w)
	if !ok || w.Body.Len() != 0 {
		t.Fatalf("disabled limiter must be a no-op: ok=%v body=%s", ok, w.Body)
	}
	release()
}

func TestInboundChatLimitConcurrencyReleaseAndHotDisable(t *testing.T) {
	h := &Handler{}
	h.SetInboundChatLimit(InboundChatLimitConfig{MaxConcurrent: 1})
	rel, ok := h.admitInboundChat(httptest.NewRecorder())
	if !ok {
		t.Fatal("first request should pass")
	}
	w := httptest.NewRecorder()
	if release, ok := h.admitInboundChat(w); ok || release != nil || w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("second concurrent request should be rejected with retry guidance: %d", w.Code)
	}
	rel()
	rel() // release is idempotent
	rel, ok = h.admitInboundChat(httptest.NewRecorder())
	if !ok {
		t.Fatal("released slot should be reusable")
	}
	rel()
	h.SetInboundChatLimit(InboundChatLimitConfig{})
	rel, ok = h.admitInboundChat(httptest.NewRecorder())
	if !ok {
		t.Fatal("hot disable should immediately admit")
	}
	rel()
}

func TestInboundChatLimitPreservesStateAcrossConfigSaves(t *testing.T) {
	h := &Handler{}
	h.SetInboundChatLimit(InboundChatLimitConfig{PerMin: 60, Burst: 1, MaxConcurrent: 2})
	rel, ok := h.admitInboundChat(httptest.NewRecorder())
	if !ok {
		t.Fatal("initial token should pass")
	}
	h.SetInboundChatLimit(InboundChatLimitConfig{PerMin: 60, Burst: 1, MaxConcurrent: 2})
	if w := httptest.NewRecorder(); func() bool { _, ok := h.admitInboundChat(w); return ok }() {
		t.Fatal("saving identical config must not refill the exhausted bucket")
	}
	h2 := &Handler{}
	h2.SetInboundChatLimit(InboundChatLimitConfig{MaxConcurrent: 2})
	rel, ok = h2.admitInboundChat(httptest.NewRecorder())
	if !ok {
		t.Fatal("first concurrency slot should pass")
	}
	rel2, ok := h2.admitInboundChat(httptest.NewRecorder())
	if !ok {
		t.Fatal("second concurrency slot should pass before shrinking")
	}
	h2.SetInboundChatLimit(InboundChatLimitConfig{MaxConcurrent: 1})
	if _, ok := h2.admitInboundChat(httptest.NewRecorder()); ok {
		t.Fatal("in-flight accounting must survive the config change")
	}
	rel()
	rel2()
}

func TestInboundChatLimitHotReloadKeepsSharedAccounting(t *testing.T) {
	h := &Handler{}
	h.SetInboundChatLimit(InboundChatLimitConfig{MaxConcurrent: 2})
	rel1, ok := h.admitInboundChat(httptest.NewRecorder())
	if !ok {
		t.Fatal("first slot")
	}
	rel2, ok := h.admitInboundChat(httptest.NewRecorder())
	if !ok {
		t.Fatal("second slot")
	}
	h.SetInboundChatLimit(InboundChatLimitConfig{MaxConcurrent: 1})
	if _, ok := h.admitInboundChat(httptest.NewRecorder()); ok {
		t.Fatal("existing in-flight count must survive hot reload")
	}
	rel1()
	rel2()
	rel3, ok := h.admitInboundChat(httptest.NewRecorder())
	if !ok {
		t.Fatal("after all old admissions drain a slot should be available")
	}
	rel3()
}

func TestImageToolPolicyRejectsBeforeProbe(t *testing.T) {
	f := &searchToolFake{}
	h := NewHandler(Config{Pool: testPoolWith(&auth.Auth{UID: "c", AccessToken: "at", ExpiresAt: 9999999999}), Upstream: f.client(), ModelsAllowed: []string{"other-model"}})
	body := []byte(`{"model":"glm-5.2","messages":[{"role":"user","content":"draw"}]}`)
	out, _, err := h.imageAugment(t.Context(), body)
	if !errors.Is(err, errModelNotAllowed) || out != nil || f.chatCalls != 0 {
		t.Fatalf("image tool must not call a prohibited model: err=%v calls=%d", err, f.chatCalls)
	}
}

func TestHostedAliasDoesNotReapplyBareRealm(t *testing.T) {
	h := NewHandler(Config{ModelsAliases: []string{"alias=cn:real"}, Live: livecfg.New(livecfg.Snapshot{BareRealm: "global", ModelAliases: livecfg.NormalizeModelAliases([]string{"alias=cn:real"})})})
	obj := map[string]any{"model": "alias"}
	realm, bare, ok := h.resolveHostedModel(obj)
	if !ok || realm != "cn" || bare != "real" {
		t.Fatalf("alias target must win over bare realm preference: realm=%s bare=%s", realm, bare)
	}
}

func TestHostedModelLimitHoldPreflight(t *testing.T) {
	h, _ := newModelLimitHandler(t, ratelimit.Policy{Overrides: []ratelimit.ModelLimit{manLimit("cn", "model-a", 1, ratelimit.OnHitHold)}})
	obj := map[string]any{"model": "model-a"}
	if _, _, ok := h.resolveHostedModel(obj); ok {
		t.Fatal("locally held model must not enter hosted probing")
	}
}

func TestHostedModelLimitDegradeUsesFallbackForAuxiliaryCalls(t *testing.T) {
	h, _ := newModelLimitHandler(t, ratelimit.Policy{Overrides: []ratelimit.ModelLimit{manLimit("cn", "model-a", 1, ratelimit.OnHitDegrade, "model-b")}})
	obj := map[string]any{"model": "model-a"}
	realm, bare, ok := h.resolveHostedModel(obj)
	if !ok || realm != "cn" || bare != "model-b" {
		t.Fatalf("hosted auxiliary calls must use the allowed degrade target, got realm=%q bare=%q ok=%v", realm, bare, ok)
	}
}

func TestSearchAugmentPreservesClientModelAfterDegrade(t *testing.T) {
	up := &modelAwareUpstream{reply: []struct {
		status int
		body   string
	}{{200, okChatSSE}}}
	h, _ := newModelLimitHandler(t, ratelimit.Policy{Overrides: []ratelimit.ModelLimit{manLimit("cn", "model-a", 1, ratelimit.OnHitDegrade, "model-b")}})
	h.cfg.Upstream = up.client()
	obj := map[string]any{"model": "model-a", "messages": []any{map[string]any{"role": "user", "content": "hi"}}}
	if _, _, ok := h.resolveHostedModel(obj); !ok {
		t.Fatal("degrade preflight should resolve")
	}
	if obj["model"] != "cn:model-b" {
		t.Fatalf("later rounds should reuse degraded target: %v", obj["model"])
	}
}

func TestHostedBlankModelKeepsAutoFallback(t *testing.T) {
	h := NewHandler(Config{})
	obj := map[string]any{"messages": []any{}}
	_, bare, ok := h.resolveHostedModel(obj)
	if !ok || bare != "auto" {
		t.Fatalf("missing model must keep the ordinary auto fallback: bare=%q ok=%v", bare, ok)
	}
}

func TestSearchAugmentRestoresClientModelForAliasEcho(t *testing.T) {
	f := &searchToolFake{}
	h := NewHandler(Config{Pool: testPoolWith(&auth.Auth{UID: "c", AccessToken: "at", ExpiresAt: 9999999999}), Upstream: f.client(), ModelsAliases: []string{"alias=glm-5.2"}})
	body := []byte(`{"model":"alias","stream":false,"messages":[{"role":"user","content":"search"}]}`)
	out, _, err := h.searchAugment(t.Context(), body, serverSearchTool{Name: webSearchToolName, MaxUses: 1})
	if err != nil || out == nil {
		t.Fatalf("augment should succeed: err=%v", err)
	}
	var obj map[string]any
	_ = json.Unmarshal(out, &obj)
	if obj["model"] != "alias" {
		t.Fatalf("client model must be preserved for response echo: %v", obj["model"])
	}
}

func TestMessagesEarlyErrorsUseAnthropicEnvelope(t *testing.T) {
	h := NewHandler(Config{InboundChatLimit: InboundChatLimitConfig{MaxConcurrent: 1}})
	rel, ok := h.admitInboundChat(httptest.NewRecorder())
	if !ok {
		t.Fatal("test setup must occupy slot")
	}
	defer rel()
	rec := httptest.NewRecorder()
	h.messages(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"glm-5.2","messages":[]}`)))
	if rec.Code != 429 || !strings.Contains(rec.Body.String(), `"type":"error"`) || strings.Contains(rec.Body.String(), `"code":"rate_limit_exceeded"`) {
		t.Fatalf("early Messages error must use Anthropic envelope: code=%d body=%s", rec.Code, rec.Body)
	}
}

func TestInboundChatLimitRejectsMessagesAndResponsesBeforeBodyRead(t *testing.T) {
	for _, tc := range []struct {
		name string
		call func(*Handler, http.ResponseWriter, *http.Request)
		path string
	}{
		{"messages", (*Handler).messages, "/v1/messages"},
		{"responses", (*Handler).responses, "/v1/responses"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := NewHandler(Config{InboundChatLimit: InboundChatLimitConfig{MaxConcurrent: 1}})
			rel, ok := h.admitInboundChat(httptest.NewRecorder())
			if !ok {
				t.Fatal("test setup must acquire the slot")
			}
			defer rel()
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", tc.path, io.NopCloser(errorReader{}))
			tc.call(h, rec, req)
			if rec.Code != 429 {
				t.Fatalf("admission must precede body reading and hosted work: %d %s", rec.Code, rec.Body)
			}
		})
	}
}
func TestInboundChatLimitTokenBucket(t *testing.T) {
	h := &Handler{}
	h.SetInboundChatLimit(InboundChatLimitConfig{PerMin: 60, Burst: 1})
	rel, ok := h.admitInboundChat(httptest.NewRecorder())
	if !ok {
		t.Fatal("initial token should pass")
	}
	w := httptest.NewRecorder()
	if _, ok := h.admitInboundChat(w); ok || w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("empty bucket should be 429 with Retry-After: %d %q", w.Code, w.Header().Get("Retry-After"))
	}
	rel()
}

func TestInboundChatLimitRejectsWithoutReadingLargeBody(t *testing.T) {
	h := NewHandler(Config{InboundChatLimit: InboundChatLimitConfig{MaxConcurrent: 1}})
	rel, ok := h.admitInboundChat(httptest.NewRecorder())
	if !ok {
		t.Fatal("test setup must acquire the only slot")
	}
	defer rel()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions", io.NopCloser(errorReader{}))
	h.chatCompletions(rec, req)
	if rec.Code != 429 {
		t.Fatalf("concurrency rejection should precede request-body reading: %d %s", rec.Code, rec.Body)
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestHostedProbeUsesGlobalOnlyDeploymentAndSameSearchRealm(t *testing.T) {
	oldGlobal := auth.GlobalEnabled()
	auth.SetGlobalEnabled(true)
	t.Cleanup(func() { auth.SetGlobalEnabled(oldGlobal) })
	f := &searchToolFake{}
	up := f.client()
	up.GlobalEnabled = true
	up.ChatBaseGlobal = "https://fake.example"
	up.BillingBaseGlobal = "https://fake.example"
	up.SeedGlobalModelsSnapshot([]string{"glm-5.2"})
	p := testPoolWith(&auth.Auth{UID: "g", AccessToken: "at-g", ExpiresAt: 9999999999, Domain: "www.workbuddy.ai"})
	h := NewHandler(Config{Pool: p, Upstream: up, GlobalEnabled: true})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(
		messagesBodyWithTools(`{"type":"web_search_20250305","name":"web_search"}`))))
	if rec.Code != 200 || f.chatCalls != 3 || len(f.searchQ) != 1 {
		t.Fatalf("global-only hosted search should complete: code=%d chat=%d search=%v body=%s", rec.Code, f.chatCalls, f.searchQ, rec.Body)
	}
	for _, host := range f.chatHosts {
		if host != "fake.example" {
			t.Fatalf("probe and final answer must use the real global upstream host: %v", f.chatHosts)
		}
	}
}

func TestHostedToolPolicyRejectsBeforeAnyUpstreamCall(t *testing.T) {
	for _, tc := range []struct {
		name    string
		hidden  []string
		allowed []string
	}{
		{"hidden-cn", []string{"cn:glm-5.2"}, nil},
		{"not-allowed-cn", nil, []string{"deepseek-v4.1-flash"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &searchToolFake{}
			h := NewHandler(Config{Pool: testPoolWith(&auth.Auth{UID: "c", AccessToken: "at", ExpiresAt: 9999999999}), Upstream: f.client(), ModelsHidden: tc.hidden, ModelsAllowed: tc.allowed})
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(messagesBodyWithTools(`{"type":"web_search_20250305","name":"web_search"}`))))
			if rec.Code != 400 || f.chatCalls != 0 || len(f.searchQ) != 0 {
				t.Fatalf("policy rejection must precede all hosted upstream work: code=%d calls=%d searches=%v", rec.Code, f.chatCalls, f.searchQ)
			}
		})
	}
}
func TestBareRealmAvailabilityFallbackKeepsExplicitAndUnknownModels(t *testing.T) {
	oldGlobal := auth.GlobalEnabled()
	auth.SetGlobalEnabled(true)
	t.Cleanup(func() { auth.SetGlobalEnabled(oldGlobal) })
	up := &upstream.Client{}
	up.SeedGlobalModelsSnapshot([]string{"glm-5.2"})
	p := testPoolWith(&auth.Auth{UID: "g", AccessToken: "at-g", ExpiresAt: 9999999999, Domain: "www.workbuddy.ai"})
	h := NewHandler(Config{Pool: p, Upstream: up, GlobalEnabled: true})
	if got := h.bareRealmRoute("glm-5.2"); got != "global" {
		t.Fatalf("known model with no CN capacity should use global: %s", got)
	}
	if got := h.bareRealmRoute("unknown-model"); got != "cn" {
		t.Fatalf("unknown model must not be redirected by guessing: %s", got)
	}
	if got, _ := resolveModel("cn:glm-5.2"); got != "cn" {
		t.Fatalf("explicit CN prefix must stay CN: %s", got)
	}
	up.SeedGlobalModelsSnapshot([]string{"glm-5.2"})
	body, _ := json.Marshal(map[string]any{"model": "cn:glm-5.2", "stream": false, "messages": []any{map[string]any{"role": "user", "content": "hi"}}})
	f := &searchToolFake{}
	h2 := NewHandler(Config{Pool: p, Upstream: f.client(), GlobalEnabled: true, PromptMode: "passthrough"})
	rec := httptest.NewRecorder()
	h2.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(string(body))))
	up.SeedGlobalModelsSnapshot([]string{"glm-5.2"})
	hHidden := NewHandler(Config{Pool: p, Upstream: up, GlobalEnabled: true, ModelsHidden: []string{"cn:glm-5.2"}})
	if got := hHidden.bareRealmRoute("glm-5.2"); got != "cn" {
		t.Fatalf("CN-hidden model must not bypass policy through global: %s", got)
	}
	hGlobalHidden := NewHandler(Config{Pool: p, Upstream: up, GlobalEnabled: true, ModelsHidden: []string{"global:glm-5.2"}})
	if got := hGlobalHidden.bareRealmRoute("glm-5.2"); got != "cn" {
		t.Fatalf("global target must pass its own hidden-model policy: %s", got)
	}
	p.Add(&auth.Auth{UID: "cn-busy", AccessToken: "at-cn", ExpiresAt: 9999999999, Domain: "www.workbuddy.cn"})
	up.SeedGlobalModelsSnapshot([]string{"paid-model"})
	p.SetCredits("g", 10, 100)
	p.SetReserveCredits(50)
	if got := h.bareRealmRoute("paid-model"); got != "cn" {
		t.Fatalf("reserve-blocked global account is not a valid fallback: %s", got)
	}
	p.SetCredits("g", 100, 100)
	up.SeedGlobalModelsSnapshot([]string{"glm-5.2"})
	if got := h.bareRealmRoute("glm-5.2"); got != "cn" {
		t.Fatalf("mixed pool with a CN account must stay CN even when global is selectable: %s", got)
	}
}

func TestProbeOnceDoesNotDuplicateAttemptsAcrossRealms(t *testing.T) {
	oldGlobal := auth.GlobalEnabled()
	auth.SetGlobalEnabled(true)
	t.Cleanup(func() { auth.SetGlobalEnabled(oldGlobal) })
	calls := 0
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		calls++
		return 500, `{"code":500,"msg":"boom"}`, false
	})
	p := testPoolWith(
		&auth.Auth{UID: "cn1", AccessToken: "cn1", ExpiresAt: 9999999999},
		&auth.Auth{UID: "cn2", AccessToken: "cn2", ExpiresAt: 9999999999},
		&auth.Auth{UID: "cn3", AccessToken: "cn3", ExpiresAt: 9999999999},
		&auth.Auth{UID: "cn4", AccessToken: "cn4", ExpiresAt: 9999999999},
		&auth.Auth{UID: "g1", AccessToken: "g1", ExpiresAt: 9999999999, Domain: "www.workbuddy.ai"},
	)
	h := NewHandler(Config{Pool: p, Upstream: up, GlobalEnabled: true})
	_, _, err := h.probeOnce(t.Context(), []string{"cn", "global"}, "glm-5.2", []byte(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`))
	if err == nil || calls != webSearchPickTries {
		t.Fatalf("total attempts must not double when both realms fail: calls=%d err=%v", calls, err)
	}
}

func TestSearchTextUsesSuccessfulRealmAfterProbe(t *testing.T) {
	oldGlobal := auth.GlobalEnabled()
	auth.SetGlobalEnabled(true)
	t.Cleanup(func() { auth.SetGlobalEnabled(oldGlobal) })
	var searchTokens []string
	up := &upstream.Client{GlobalEnabled: true, HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		token := r.Header.Get("Authorization")
		if strings.HasPrefix(r.URL.Path, "/agenttool/v1/search") {
			searchTokens = append(searchTokens, token)
			if token == "Bearer cn" {
				return &http.Response{StatusCode: 500, Header: jsonHdr(), Body: io.NopCloser(strings.NewReader(`{"code":500,"msg":"cn unavailable"}`))}, nil
			}
			return &http.Response{StatusCode: 200, Header: jsonHdr(), Body: io.NopCloser(strings.NewReader(`{"results":[{"title":"global ok","url":"https://example.test","snippet":"ok"}]}`))}, nil
		}
		if token == "Bearer cn" {
			return &http.Response{StatusCode: 500, Header: jsonHdr(), Body: io.NopCloser(strings.NewReader(`{"code":500,"msg":"cn unavailable"}`))}, nil
		}
		return &http.Response{StatusCode: 200, Header: sseHdr(), Body: io.NopCloser(strings.NewReader(sseOK))}, nil
	})}, ChatBaseCN: "https://fake.example", BillingBaseCN: "https://fake.example", ChatBaseGlobal: "https://fake.example", BillingBaseGlobal: "https://fake.example"}
	p := testPoolWith(&auth.Auth{UID: "cn", AccessToken: "cn", ExpiresAt: 9999999999}, &auth.Auth{UID: "g", AccessToken: "g", ExpiresAt: 9999999999, Domain: "www.workbuddy.ai"})
	h := NewHandler(Config{Pool: p, Upstream: up, GlobalEnabled: true})
	_, realm, err := h.probeOnce(t.Context(), []string{"cn", "global"}, "glm-5.2", []byte(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}]}`))
	if err != nil || realm != "global" {
		t.Fatalf("probe should fall back to global: realm=%s err=%v", realm, err)
	}
	_, _, ok := h.searchText(t.Context(), realm, "glm-5.2", "query")
	if !ok || len(searchTokens) != 1 || searchTokens[0] != "Bearer g" {
		t.Fatalf("search must stay on successful realm, not restart at failed CN: tokens=%v ok=%v", searchTokens, ok)
	}
}
