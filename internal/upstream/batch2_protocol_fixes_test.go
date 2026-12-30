// batch2_protocol_fixes_test.go 本轮参考仓/新 fork 吸收项回归：
//   - kimi-k3.1-pro(-highspeed) 纯工具 assistant 空 content 补单空格（防 11133，MIT: magpie-community/plugins kimi-call-text）
//   - 预刷新（RefreshTokenIfNeeded）已判死 RT 30min 退避；force=true 求证不读写退避缓存（MIT: XIN-123 思路收窄）
//   - refresh 新 AT 的 JWT sub 与账号 UID 一致性守卫（防串号污染本号并误触 hold401；普通 error 非 ErrSessionDead）
//   - 11166 + "is offline since" 模型下线归 ErrModelMissing（MIT: magpie-community/plugins OFFLINE_CODE）
//   - hy4flash(-free) 的 reasoning_effort=no_think 关思考映射、清单外模型 no_think 回写 off（MIT: lihongjing-2023 fork）
//   - 11159 / thinking_signature_invalid 推理签名拒绝归请求级 ErrBadParams（fail-fast 不喂连败不换号）
package upstream

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

func prepareOutboundMap(t *testing.T, c *Client, model string, extra map[string]any, msgs []any) map[string]any {
	t.Helper()
	if msgs == nil {
		msgs = []any{map[string]any{"role": "user", "content": "hi"}}
	}
	req := map[string]any{"model": model, "messages": msgs, "stream": true}
	for k, v := range extra {
		req[k] = v
	}
	raw, _ := json.Marshal(req)
	prepared, _, _ := c.prepareBodySess(raw, "cn", "u-b2", "", "", "", nil)
	var out map[string]any
	if err := json.Unmarshal(prepared, &out); err != nil {
		t.Fatalf("prepared body 非合法 JSON: %v", err)
	}
	return out
}

func TestKimiK31ProToolContentSpace(t *testing.T) {
	c := &Client{}
	for _, model := range []string{"kimi-k3.1-pro", "kimi-k3.1-pro-highspeed", "Kimi-K3.1-Pro"} {
		toolMsg := func(id string) map[string]any {
			return map[string]any{"role": "tool", "tool_call_id": id, "content": "ok"}
		}
		msgs := []any{
			map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{"id": "t1", "type": "function", "function": map[string]any{"name": "f", "arguments": "{}"}}}},
			toolMsg("t1"),
			map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"id": "t2", "type": "function", "function": map[string]any{"name": "f", "arguments": "{}"}}}},
			toolMsg("t2"),
			map[string]any{"role": "assistant", "content": "", "tool_calls": []any{map[string]any{"id": "t3", "type": "function", "function": map[string]any{"name": "f", "arguments": "{}"}}}},
			toolMsg("t3"),
			map[string]any{"role": "assistant", "content": "   带文本保留  ", "tool_calls": []any{map[string]any{"id": "t4", "type": "function", "function": map[string]any{"name": "f", "arguments": "{}"}}}},
			toolMsg("t4"),
			map[string]any{"role": "assistant", "content": ""},
		}
		toolsDecl := []any{
			map[string]any{"type": "function", "function": map[string]any{"name": "f", "parameters": map[string]any{"type": "object"}}},
			map[string]any{"type": "function", "function": map[string]any{"name": "g", "parameters": map[string]any{"type": "object"}}},
		}
		out := prepareOutboundMap(t, c, model, map[string]any{"tools": toolsDecl}, msgs)
		byID := map[string]string{}
		emptyNoTC := false
		for _, m := range out["messages"].([]any) {
			mm := m.(map[string]any)
			if mm["role"] != "assistant" {
				continue
			}
			if tcs, ok := mm["tool_calls"].([]any); ok && len(tcs) > 0 {
				tid := tcs[0].(map[string]any)["id"].(string)
				cs, _ := mm["content"].(string)
				byID[tid] = cs
			} else if mm["content"] == "" || mm["content"] == nil {
				emptyNoTC = true
			}
		}
		for _, id := range []string{"t1", "t2", "t3"} {
			if byID[id] != " " {
				t.Fatalf("model=%s 工具调用 %s 空 content 应补 \" \"，实际 %#v", model, id, byID[id])
			}
		}
		if byID["t4"] != "   带文本保留  " {
			t.Fatalf("非空 content 不应改动，实际 %q", byID["t4"])
		}
		if !emptyNoTC {
			t.Fatalf("无 tool_calls 的空 content 消息不应被改动或丢弃")
		}
	}
	// 误伤守卫：kimi-k3 / kimi-k3-1 / deepseek 不补空格（它们接受 content:null）
	for _, model := range []string{"kimi-k3", "kimi-k3-1", "deepseek-v4.1-flash"} {
		msgs := []any{map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{"id": "t1", "type": "function", "function": map[string]any{"name": "f", "arguments": "{}"}}}}, map[string]any{"role": "tool", "tool_call_id": "t1", "content": "ok"}}
		toolsDecl := []any{
			map[string]any{"type": "function", "function": map[string]any{"name": "f", "parameters": map[string]any{"type": "object"}}},
			map[string]any{"type": "function", "function": map[string]any{"name": "g", "parameters": map[string]any{"type": "object"}}},
		}
		out := prepareOutboundMap(t, c, model, map[string]any{"tools": toolsDecl}, msgs)
		if got := out["messages"].([]any)[0].(map[string]any)["content"]; got == " " {
			t.Fatalf("模型 %s 不应被补空格，content=%#v", model, got)
		}
	}
}

func TestPreRefreshSessionDeadBackoff(t *testing.T) {
	var refreshCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "refresh") {
			refreshCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"code":12153,"msg":"refresh token revoked"}`))
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), ChatBaseCN: srv.URL}
	// AT 未过期但已进入预刷新窗口（10 分钟后到期，within=30min）：RT 死、AT 仍可用场景。
	a := &auth.Auth{UID: "u-rf", AccessToken: "at-alive", RefreshToken: "rt-dead", ExpiresAt: time.Now().Add(10 * time.Minute).Unix(), Domain: "www.codebuddy.cn"}

	for i := 0; i < 5; i++ {
		err := c.RefreshTokenIfNeeded(a, 30*time.Minute)
		if err == nil {
			t.Fatalf("第 %d 次预刷新应返回 session dead 错误（AT 仍可用由上层判），实际 nil", i+1)
		}
	}
	if got := refreshCalls.Load(); got != 1 {
		t.Fatalf("已判死 RT 在退避窗内不应重复打上游 refresh：上游调用=%d，期望 1", got)
	}
	// force=true（RefreshToken / VerifySessionByRefresh 求证）绝不读退避缓存：必须真打上游。
	_ = c.RefreshToken(a)
	if got := refreshCalls.Load(); got != 2 {
		t.Fatalf("force=true 求证不得吃预刷新失败缓存，上游调用=%d，期望 2", got)
	}
	// RT 轮换后新键不命中旧失败缓存，自动恢复尝试。
	a.Lock()
	a.RefreshToken = "rt-new"
	a.Unlock()
	_ = c.RefreshTokenIfNeeded(a, 30*time.Minute)
	if got := refreshCalls.Load(); got != 3 {
		t.Fatalf("RT 轮换后应恢复真实预刷新，上游调用=%d，期望 3", got)
	}
}

func makeJWTWithSub(sub string) string {
	h := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	p := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"` + sub + `","exp":1999999999}`))
	return h + "." + p + ".sig"
}

func TestRefreshIdentityMismatchGuard(t *testing.T) {
	// 场景 1：refresh 返回的 AT sub 属于别的账号 → 拒绝写入内存与共享账号、返回普通 error（非 ErrSessionDead）。
	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, _ := json.Marshal(map[string]any{"code": 0, "data": map[string]any{
			"accessToken": makeJWTWithSub("other-uid"), "refreshToken": "rt-other", "expiresIn": 3600,
		}})
		_, _ = w.Write(body)
	}))
	defer srv1.Close()
	c := &Client{HTTP: srv1.Client(), ChatBaseCN: srv1.URL}
	a := &auth.Auth{UID: "uid-self", AccessToken: "at-self", RefreshToken: "rt-self", ExpiresAt: time.Now().Add(10 * time.Minute).Unix(), Domain: "www.codebuddy.cn"}
	err := c.RefreshToken(a)
	if err == nil {
		t.Fatal("refresh 返回他人 AT sub 必须拒绝并返回错误")
	}
	var ue *Error
	if errors.As(err, &ue) && ue.Kind == ErrSessionDead {
		t.Fatalf("身份串号守卫错误绝不能判为 ErrSessionDead（防误喂 hold401 连坐），实际 err=%v", err)
	}
	if a.AccessToken != "at-self" || a.RefreshToken != "rt-self" {
		t.Fatalf("串号 refresh 不得污染原账号凭证：at=%s rt=%s", a.AccessToken, a.RefreshToken)
	}

	// 场景 2：sub 与本号一致 → 正常写入。
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, _ := json.Marshal(map[string]any{"code": 0, "data": map[string]any{
			"accessToken": makeJWTWithSub("uid-self"), "refreshToken": "rt-self-2", "expiresIn": 3600,
		}})
		_, _ = w.Write(body)
	}))
	defer srv2.Close()
	c2 := &Client{HTTP: srv2.Client(), ChatBaseCN: srv2.URL}
	err = c2.RefreshToken(a)
	if err != nil {
		t.Fatalf("sub 匹配时应正常刷新，实际 err=%v", err)
	}
	if a.RefreshToken != "rt-self-2" {
		t.Fatalf("正常刷新后 RT 未更新：%s", a.RefreshToken)
	}
}

func TestClassify11166OfflineModel(t *testing.T) {
	b := `{"code":11166,"msg":"model [gemini-4-hydrogen] is offline since 2026-12-03 (replacement: gemini-3.5-flash)"}`
	if got := Classify(400, b); got != ErrModelMissing {
		t.Fatalf("11166 + is offline since 应归 ErrModelMissing，实际 %v", got)
	}
	if got := Classify(400, `{"code":11166,"msg":"some other error"}`); got == ErrModelMissing {
		t.Fatalf("11166 缺 offline 文案不应仅凭数字码误判模型下线")
	}
}

func TestNoThinkModelsTranslation(t *testing.T) {
	c := &Client{}
	p := (&EffortPolicy{Enabled: true, DefaultEffort: "high", ClientPriority: true}).Normalized()
	c.SetEffortPolicy(&p)
	// 必须注入非空模型档位表：空 efforts 会让 normalizeReasoningEffort 首行直接 return，
	// 掩盖掉后续档位归一化把 no_think 覆盖成 high 的真实线上缺陷（对照上游 PR #473 风险）。
	c.storeEfforts("cn", map[string][]string{
		"hy4flash":             {"low", "high"},
		"hy4flash-free":        {"low", "high"},
		"deepseek-v4.1-flash":  {"low", "high", "max"},
	}, map[string]string{
		"hy4flash":            "high",
		"hy4flash-free":       "high",
		"deepseek-v4.1-flash": "high",
	})

	// 清单内 hy4flash：客户端 off → 出站 reasoning_effort=no_think（不能被删成空或只写 thinking.disabled）。
	for _, offVal := range []string{"off", "none", "no_think"} {
		out := prepareOutboundMap(t, c, "hy4flash", map[string]any{"reasoning_effort": offVal}, nil)
		if got := out["reasoning_effort"]; got != "no_think" {
			t.Fatalf("hy4flash 关思考(%s) 出站 reasoning_effort=%#v want \"no_think\"", offVal, got)
		}
		if _, has := out["thinking"]; has {
			t.Fatalf("hy4flash no_think 模式下不应残留 thinking 字段：%v", out["thinking"])
		}
	}
	out := prepareOutboundMap(t, c, "hy4flash-free", map[string]any{"thinking": map[string]any{"type": "disabled"}}, nil)
	if got := out["reasoning_effort"]; got != "no_think" {
		t.Fatalf("hy4flash-free thinking.type=disabled 应翻译为 no_think，实际 %#v", got)
	}
	// 清单外 deepseek 收到客户端 no_think → 不能原样发 no_think 撞 400，应走标准关闭（off → thinking.disabled）。
	ds := prepareOutboundMap(t, c, "deepseek-v4.1-flash", map[string]any{"reasoning_effort": "no_think"}, nil)
	if ds["reasoning_effort"] == "no_think" {
		t.Fatalf("deepseek 不识别 no_think，绝不可原样出站：%v", ds)
	}
	if th, ok := ds["thinking"].(map[string]any); !ok || th["type"] != "disabled" {
		t.Fatalf("deepseek 收到 no_think 应转为关闭 thinking.type=disabled，实际 thinking=%v", ds["thinking"])
	}
}

func TestBadSignatureClassifiedBadParams(t *testing.T) {
	cases := []string{
		`{"code":11159,"msg":"Invalid ` + "`" + `signature` + "`" + ` in ` + "`" + `thinking` + "`" + ` block. The block is bound to a different conversation"}`,
		`{"code":11133,"msg":"thinking_signature_invalid: replay the original thinking block and signature unchanged"}`,
		`{"error":{"code":"400001","internal_code":"11159","message":"signature rejected"}}`,
	}
	for _, b := range cases {
		if got := Classify(400, b); got != ErrBadParams {
			t.Fatalf("签名拒绝应归请求级 ErrBadParams（不喂连败不换号），实际 %v for %s", got, b)
		}
	}
}

func TestExtraFieldsPassthroughStreamAndAggregate(t *testing.T) {
	sig := `{"reasoning_detail":{"content_signature":"sig-xyz","text":"r"},"_meta":{"k":1}}`
	s := "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"r\",\"extra_fields\":" + sig + "}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n"
	resp, err := Aggregate(strings.NewReader(s))
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	msg := resp["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
	ef, _ := msg["extra_fields"].(map[string]any)
	if ef == nil || ef["reasoning_detail"] == nil {
		t.Fatalf("Aggregate 应保留非空 extra_fields，实际 %v", msg["extra_fields"])
	}

	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(s), nil); err != nil {
		t.Fatalf("StreamHint: %v", err)
	}
	if !strings.Contains(rec.Body.String(), `"content_signature":"sig-xyz"`) {
		t.Fatalf("StreamHint 应透传非空 delta.extra_fields，实际 %s", rec.Body.String())
	}
}

// TestExtraFieldsNestedShallowMergeAggregate 对齐官方 mergeExtraFields：
// 非流式/伪流式聚合跨 chunk 时，reasoning_detail / _meta 这类普通对象子值要再浅合并一层，
// 不能让尾块只带 text 的 reasoning_detail 抹掉先到的 content_signature；数组/null 仍整体替换。
// 同时确认流式 StreamHint 保持逐帧原样透传（不替客户端合并帧）。
func TestExtraFieldsNestedShallowMergeAggregate(t *testing.T) {
	f1 := `{"reasoning_detail":{"content_signature":"sig-1","text":"p1"},"_meta":{"a":1,"b":2},"tags":["x"],"replace_me":{"old":1}}`
	f2 := `{"reasoning_detail":{"text":"p2"},"_meta":{"b":3,"c":4},"tags":["y"],"replace_me":null}`
	s := "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"p1\",\"extra_fields\":" + f1 + "}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"content\":\"ok\",\"extra_fields\":" + f2 + "}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"

	resp, err := Aggregate(strings.NewReader(s))
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	msg := resp["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
	ef, _ := msg["extra_fields"].(map[string]any)
	if ef == nil {
		t.Fatalf("聚合结果应含 extra_fields：%v", msg)
	}
	rd, _ := ef["reasoning_detail"].(map[string]any)
	if rd == nil || rd["content_signature"] != "sig-1" || rd["text"] != "p2" {
		t.Fatalf("reasoning_detail 应保留 content_signature=sig-1 且 text 更新为 p2，实际 %v", ef["reasoning_detail"])
	}
	meta, _ := ef["_meta"].(map[string]any)
	if meta == nil || fmt.Sprint(meta["a"]) != "1" || fmt.Sprint(meta["b"]) != "3" || fmt.Sprint(meta["c"]) != "4" || len(meta) != 3 {
		t.Fatalf("_meta 应浅合并为 {a:1,b:3,c:4}，实际 %v", ef["_meta"])
	}
	if tags, ok := ef["tags"].([]any); !ok || len(tags) != 1 || tags[0] != "y" {
		t.Fatalf("数组 tags 应整体替换为 [y]，实际 %v", ef["tags"])
	}
	if v, present := ef["replace_me"]; !present || v != nil {
		t.Fatalf("null 子值应整体替换（replace_me 存在且为 nil），实际 present=%v v=%v", present, v)
	}

	// 流式逐帧透传不应被聚合合并污染：第二帧仍只含本帧的 reasoning_detail 子键。
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(s), nil); err != nil {
		t.Fatalf("StreamHint: %v", err)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"content_signature":"sig-1"`) || strings.Count(body, `"content_signature"`) != 1 {
		t.Fatalf("StreamHint 应逐帧原样透传 extra_fields（content_signature 仅出现在第 1 帧），实际 %s", body)
	}
}
