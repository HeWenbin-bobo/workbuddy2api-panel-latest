package upstream

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// H1：流式首帧否决窗口必须把非空 refusal 视为可见产出（与 Aggregate 判据一致），
// 否则拒答帧被扣进 pending 后，迟到 error 帧触发 HeadVetoError → 拒答被丢、换号重发被拒提示词。
func TestStreamHintRefusalIsVisibleOutputNoHeadVeto(t *testing.T) {
	s := sseChunkHelper(`{"id":"r","model":"glm-5.2","choices":[{"index":0,"delta":{"refusal":"I cannot help"}}]}`) +
		"data: {\"error\":{\"code\":6004,\"message\":\"rate limit\"}}\n\n" +
		"data: [DONE]\n\n"
	rec := httptest.NewRecorder()
	err := StreamHint(rec, strings.NewReader(s), nil)
	var hv *HeadVetoError
	if errors.As(err, &hv) {
		t.Fatalf("已发 refusal 可见产出后不得返回 HeadVetoError 触发换号重发：err=%v", err)
	}
	if !strings.Contains(rec.Body.String(), "I cannot help") {
		t.Fatalf("拒答内容未下发给客户端：%s", rec.Body.String())
	}
}

func sseChunkHelper(obj string) string { return "data: " + obj + "\n\n" }

// L1：非流式聚合的 message.refusal 也要还原会话脱敏占位符（与流式 rst 一致）。
func TestAggregateRefusalRestoresRedactPlaceholder(t *testing.T) {
	defer resetRedact()
	SetRedact(true, nil, nil)
	sess := NewRedactSession()
	const secret = "13800138000"
	ph := sess.placeholder("PHONE", secret)
	frame := map[string]any{
		"id": "r", "model": "glm-5.2",
		"choices": []any{map[string]any{
			"index": 0,
			"delta": map[string]any{"refusal": "cannot process " + ph},
		}},
	}
	b, _ := json.Marshal(frame)
	s := sseChunkHelper(string(b)) + `data: {"id":"r","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
	resp, err := AggregateWithSession(strings.NewReader(s), sess)
	if err != nil {
		t.Fatalf("AggregateWithSession err=%v", err)
	}
	msg := resp["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
	if got := msg["refusal"]; got != "cannot process "+secret {
		t.Fatalf("message.refusal 未还原占位符：got %q want %q", got, "cannot process "+secret)
	}
}

// L2：message.refusal 快照连续递增时按前缀差分，客户端拼接不得翻倍（den + denied → denied）。
func TestMessageSnapshotRefusalDiffsAcrossSnapshots(t *testing.T) {
	s := `data: {"id":"m","model":"glm-5.2","choices":[{"index":0,"message":{"role":"assistant","refusal":"den"}}]}` + "\n\n" +
		`data: {"id":"m","model":"glm-5.2","choices":[{"index":0,"message":{"role":"assistant","refusal":"denied"},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(s), nil); err != nil {
		t.Fatalf("StreamHint err=%v", err)
	}
	got := ""
	for _, l := range strings.Split(rec.Body.String(), "\n") {
		if !strings.HasPrefix(l, "data: ") || strings.Contains(l, "[DONE]") {
			continue
		}
		var m map[string]any
		if json.Unmarshal([]byte(l[6:]), &m) == nil {
			if chs, ok := m["choices"].([]any); ok && len(chs) > 0 {
				if c, ok := chs[0].(map[string]any); ok {
					if d, ok := c["delta"].(map[string]any); ok {
						if rf, ok := d["refusal"].(string); ok {
							got += rf
						}
					}
				}
			}
		}
	}
	if got != "denied" {
		t.Fatalf("message.refusal 连续快照未差分导致拼接翻倍：got %q want denied", got)
	}
}

// L6：error 帧是流内最后的数据事件；若 echoStrip 扣留了未证伪前缀，必须在 error 帧写出之前 flush，
// 绝不能先写 error 再在流尾 flush 正文。
func TestStreamHintNoContentFlushAfterErrorFrame(t *testing.T) {
	const R = echoReasoningR
	part := string([]rune(R)[:12])
	s := sseChunkHelper(`{"id":"e","model":"deepseek-v4.1-flash","choices":[{"index":0,"delta":{"reasoning_content":"`+R+`"}}]}`) +
		sseChunkHelper(`{"id":"e","model":"deepseek-v4.1-flash","choices":[{"index":0,"delta":{"content":"`+part+`"}}]}`) +
		"data: {\"error\":{\"code\":6004,\"message\":\"rate limit\"}}\n\n"
	rec := httptest.NewRecorder()
	_ = StreamHint(rec, strings.NewReader(s), nil)
	seenError := false
	afterErrorContent := false
	errLastData := true
	var dataEvents []string
	for _, l := range strings.Split(rec.Body.String(), "\n") {
		if strings.HasPrefix(l, "data: ") && l != "data: [DONE]" {
			dataEvents = append(dataEvents, l[6:])
		}
	}
	for i, d := range dataEvents {
		var m map[string]any
		if json.Unmarshal([]byte(d), &m) != nil {
			continue
		}
		if _, has := m["error"]; has {
			seenError = true
			if i != len(dataEvents)-1 {
				errLastData = false
			}
			continue
		}
		if seenError {
			if chs, ok := m["choices"].([]any); ok && len(chs) > 0 {
				if c, ok := chs[0].(map[string]any); ok {
					if dd, ok := c["delta"].(map[string]any); ok {
						if s, ok := dd["content"].(string); ok && s != "" {
							afterErrorContent = true
						}
					}
				}
			}
		}
	}
	if !seenError || !errLastData || afterErrorContent {
		t.Fatalf("error 帧必须为最后一个数据事件且其后不得有正文 delta：seenError=%v errLast=%v afterContent=%v body=%s",
			seenError, errLastData, afterErrorContent, rec.Body.String())
	}
}

// L5：含公共前缀 x-anthropic-billing-h 但非完整 -header/-hdr 键名的普通文本，预检不得误命中导致 TrimSpace 裁掉首尾空白。
func TestSanitizeNearMissBillingPrefixKeepsWhitespace(t *testing.T) {
	in := "  请解释 x-anthropic-billing-h 这个词的命名来历  "
	if got := sanitizeText(in); got != in {
		t.Fatalf("近似前缀误命中把用户文本首尾空白 TrimSpace 掉了：got %q want %q", got, in)
	}
	// L4：code:true 等非数字非 0 code 不得判为裸排队
	if got := Classify(http.StatusTooManyRequests, `{"code":true,"msg":"queue.waiting.title"}`); got == ErrUpstreamBusy {
		t.Fatalf("code:true 非空非零不应判为裸排队 ErrUpstreamBusy：got %v", got)
	}
}

// M4：HTTP 400 包装的限流/排队（RATE_LIMITED / UPSTREAM_BUSY / code:6021）属于瞬时容量信号，
// 必须走有界 failCount 退避重查，而不是第 1 次就当成非瞬时 4xx 放弃轮询。
func TestMioraPollHTTP400SoftRateAndBusyRetry(t *testing.T) {
	noSleepMiora(t)
	calls := 0
	c := testClient(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/miora/v1/tasks/batch-get" {
			calls++
			if calls == 1 {
				return jsonResp(http.StatusBadRequest, `{"code":6021,"error_code":"UPSTREAM_BUSY","message":"queue full"}`), nil
			}
			return jsonResp(200, `{"code":0,"data":{"tasks":[{"task_id":"t-m4","status":"succeeded","artifacts":[{"url":"https://cos.tj-global.qq.com/a.png"}]}]}}`), nil
		}
		return jsonResp(200, `{"code":0,"data":{}}`), nil
	})
	a := &auth.Auth{UID: "m-u4", AccessToken: "at", RefreshToken: "rt", ExpiresAt: time.Now().Add(time.Hour).Unix(), Domain: "www.codebuddy.cn"}
	task, err := c.MioraPollTask(t.Context(), a, "t-m4", nil, 10*time.Second)
	if err != nil || !task.Succeeded() {
		t.Fatalf("HTTP 400 包装的 UPSTREAM_BUSY 应继续轮询直到成功，实际 task=%+v err=%v (batch calls=%d)", task, err, calls)
	}
}

// L3：签到 error 字段的等价零值/空白形态（"0"、" "、{"code":0}）不应误判拒绝；非零错误仍拒。
func TestCheckinErrorFieldZeroVariantsAllowed(t *testing.T) {
	shortBillingRetry(t)
	for _, b := range []string{
		`{"code":0,"error":"0"}`,
		`{"code":0,"error":" "}`,
		`{"code":0,"error":{"code":0}}`,
		`{"code":0,"error":{"code":0,"message":""}}`,
	} {
		c := testClient(func(r *http.Request) (*http.Response, error) { return jsonResp(200, b), nil })
		rec, err := c.CheckinReceipt(&auth.Auth{AccessToken: "at"})
		if rec.State != CheckinChecked || err != nil {
			t.Errorf("等价零值/空 error %s 被误杀：state=%q err=%v", b, rec.State, err)
		}
	}
}
