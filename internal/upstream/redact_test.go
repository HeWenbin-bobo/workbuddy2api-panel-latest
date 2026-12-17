package upstream

import (
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// resetRedact 关闭出站脱敏配置，供每个用例收尾（占位符表是请求级会话，无需清理）。
func resetRedact() {
	SetRedact(false, nil, nil)
}

func sseChunk(t *testing.T, delta map[string]any, finish any) string {
	t.Helper()
	frame := map[string]any{
		"id": "chatcmpl-t", "object": "chat.completion.chunk", "model": "m",
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}},
	}
	b, err := json.Marshal(frame)
	if err != nil {
		t.Fatal(err)
	}
	return "data: " + string(b) + "\n\n"
}

// streamDeltas 汇总 StreamHint 写出的帧（content / reasoning / tool_call 参数）。
func streamDeltas(t *testing.T, body string) (content, reasoning string, args []string) {
	t.Helper()
	var cb, rb strings.Builder
	for _, line := range strings.Split(body, "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		if payload == "[DONE]" {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(payload), &obj); err != nil {
			continue
		}
		chs, _ := obj["choices"].([]any)
		for _, ci := range chs {
			c, _ := ci.(map[string]any)
			if c == nil {
				continue
			}
			d, _ := c["delta"].(map[string]any)
			if s, ok := d["content"].(string); ok {
				cb.WriteString(s)
			}
			if s, ok := d["reasoning_content"].(string); ok {
				rb.WriteString(s)
			}
			if tcs, ok := d["tool_calls"].([]any); ok {
				for _, tci := range tcs {
					tc, _ := tci.(map[string]any)
					fn, _ := tc["function"].(map[string]any)
					if s, ok := fn["arguments"].(string); ok {
						args = append(args, s)
					}
				}
			}
		}
	}
	return cb.String(), rb.String(), args
}

// prepareWithSession 走完整管线 + 指定脱敏会话（生产路径 ChatStreamContext 的同口径）。
func prepareWithSession(t *testing.T, body []byte, sess *RedactSession) []byte {
	t.Helper()
	out, _, _ := prepareBodyOptSess(body, false, false, nil, nil, nil, "cn", nil, "", "", false, 0, "", "", sess)
	return out
}

func TestRedactOutboundMasksAndAllows(t *testing.T) {
	defer resetRedact()
	secret := "sk-test1234567890abcdef123456"
	SetRedact(true, []string{"张三"}, []string{"support@acme.com"})
	body, err := json.Marshal(map[string]any{
		"model": "deepseek-v4.1-flash",
		"messages": []any{
			map[string]any{"role": "user", "content": "key " + secret + " mail support@acme.com 张三"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	sess := NewRedactSession()
	out := prepareWithSession(t, body, sess)
	s := string(out)
	if strings.Contains(s, secret) {
		t.Fatalf("出站仍含明文 key: %s", s)
	}
	if !strings.Contains(s, "{{API_KEY_") {
		t.Fatalf("未看到 API_KEY 占位符: %s", s)
	}
	if !strings.Contains(s, "{{TERM_") {
		t.Fatalf("自定义脱敏词未替换: %s", s)
	}
	if !strings.Contains(s, "support@acme.com") {
		t.Fatalf("从不脱敏值被改掉: %s", s)
	}
	tok := redactTokenRe.FindString(s)
	if tok == "" {
		t.Fatalf("找不到合法占位符: %s", s)
	}
	// 占位符必须是 128 位哈希（32 位小写十六进制），不是旧的 32 位（4 字节）。
	if m := regexp.MustCompile(`^\{\{API_KEY_([0-9a-f]+)\}\}$`).FindStringSubmatch(tok); m == nil || len(m[1]) != 32 {
		t.Fatalf("占位符熵不足（应为 32 位十六进制）: %q", tok)
	}
	// 幂等：对已脱敏文本再脱敏不再变化
	if again := maskPromptText(redactCfg.Load(), "key "+tok, sess); strings.Count(again, "{{") != 1 {
		t.Fatalf("占位符被二次改写: %s", again)
	}
}

func TestRedactDisabledIsNoop(t *testing.T) {
	defer resetRedact()
	resetRedact()
	secret := "sk-test1234567890abcdef123456"
	body, _ := json.Marshal(map[string]any{
		"model":    "deepseek-v4.1-flash",
		"messages": []any{map[string]any{"role": "user", "content": "key " + secret}},
	})
	out := prepareWithSession(t, body, NewRedactSession())
	if !strings.Contains(string(out), secret) {
		t.Fatalf("关闭脱敏时被改写: %s", out)
	}
	if strings.Contains(string(out), "{{") {
		t.Fatalf("关闭脱敏时出现占位符: %s", out)
	}
}

func TestRedactStreamRestoresSplitPlaceholders(t *testing.T) {
	defer resetRedact()
	secret := "sk-test1234567890abcdef123456"
	SetRedact(true, nil, nil)
	body, _ := json.Marshal(map[string]any{
		"model":    "deepseek-v4.1-flash",
		"messages": []any{map[string]any{"role": "user", "content": "key " + secret}},
	})
	sess := NewRedactSession()
	out := prepareWithSession(t, body, sess)
	tok := redactTokenRe.FindString(string(out))
	if tok == "" {
		t.Fatalf("出站未生成占位符: %s", out)
	}
	// 占位符被切成 3 段（模拟按 token 分片），外加推理字段也带同一占位符
	stream := sseChunk(t, map[string]any{"role": "assistant"}, nil) +
		sseChunk(t, map[string]any{"content": "值=" + tok[:6]}, nil) +
		sseChunk(t, map[string]any{"content": tok[6:12]}, nil) +
		sseChunk(t, map[string]any{"content": tok[12:] + "!"}, nil) +
		sseChunk(t, map[string]any{"reasoning_content": "想 " + tok}, nil) +
		sseChunk(t, map[string]any{}, "stop") +
		"data: [DONE]\n\n"
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(stream), nil, WithRedactSession(sess)); err != nil {
		t.Fatal(err)
	}
	content, reasoning, _ := streamDeltas(t, rec.Body.String())
	if content != "值="+secret+"!" {
		t.Fatalf("content=%q want 还原原值", content)
	}
	if reasoning != "想 "+secret {
		t.Fatalf("reasoning=%q want 还原原值", reasoning)
	}
	if strings.Contains(rec.Body.String(), tok) {
		t.Fatalf("响应仍泄漏占位符: %s", rec.Body.String())
	}
}

// TestRedactSessionIsolationAcrossRequests 安全修复（跨请求泄露）：
// A 请求登记的占位符在 B 请求的回复里出现时，B 不得把它还原成 A 的原值。
func TestRedactSessionIsolationAcrossRequests(t *testing.T) {
	defer resetRedact()
	secretA := "sk-testAAAA1111111111111111111111"
	SetRedact(true, nil, nil)
	bodyA, _ := json.Marshal(map[string]any{
		"model":    "deepseek-v4.1-flash",
		"messages": []any{map[string]any{"role": "user", "content": "key " + secretA}},
	})
	sessA := NewRedactSession()
	outA := prepareWithSession(t, bodyA, sessA)
	tokA := redactTokenRe.FindString(string(outA))
	if tokA == "" {
		t.Fatalf("A 请求未生成占位符: %s", outA)
	}

	// B 请求：全新会话，但 B 自己也有脱敏值（会话已 active，会真的走查找路径）；
	// 回复里出现 A 的占位符（模型复述 / 提示注入 / 回放 A 的占位符）不得被还原。
	secretB := "sk-testBBBB2222222222222222222222"
	bodyB, _ := json.Marshal(map[string]any{
		"model":    "deepseek-v4.1-flash",
		"messages": []any{map[string]any{"role": "user", "content": "key " + secretB}},
	})
	sessB := NewRedactSession()
	_ = prepareWithSession(t, bodyB, sessB)
	stream := sseChunk(t, map[string]any{"content": "echo " + tokA}, nil) +
		sseChunk(t, map[string]any{}, "stop") + "data: [DONE]\n\n"
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(stream), nil, WithRedactSession(sessB)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rec.Body.String(), secretA) {
		t.Fatalf("跨请求泄露：B 的流把 A 的占位符还原成了原值: %s", rec.Body.String())
	}
	content, _, _ := streamDeltas(t, rec.Body.String())
	if content != "echo "+tokA {
		t.Fatalf("B 应原样保留占位符，content=%q", content)
	}

	// 非流式聚合同理
	resp, err := AggregateWithSession(strings.NewReader(stream), sessB)
	if err != nil {
		t.Fatal(err)
	}
	msg := resp["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
	if msg["content"] != "echo "+tokA {
		t.Fatalf("B 聚合应原样保留占位符，got %q", msg["content"])
	}
	// 同一会话（A）自己仍能还原
	recA := httptest.NewRecorder()
	if err := StreamHint(recA, strings.NewReader(stream), nil, WithRedactSession(sessA)); err != nil {
		t.Fatal(err)
	}
	if c, _, _ := streamDeltas(t, recA.Body.String()); c != "echo "+secretA {
		t.Fatalf("A 自己的占位符应还原，got %q", c)
	}
}

// TestRedactTemplateRefPrecision 安全修复（脱敏绕过）：只有整值明确的模板/代码引用才豁免，
// 凭据中间带 $ ( ) < > 不得再跳过。
func TestRedactTemplateRefPrecision(t *testing.T) {
	cases := []struct {
		val  string
		kind string
		want bool // redactWorthy
	}{
		{"Sup3r$ecret", "SECRET", true},
		{"p@ss(w0rd)", "SECRET", true},
		{"abc<def>ghi", "SECRET", true},
		{"$ecret$", "SECRET", true}, // $ 开头但不是合法 shell 变量名
		{"hunter2", "SECRET", true}, // 裸小写字面量不再是变量豁免
		{"$TOKEN", "SECRET", false},
		{"${DB_PASSWORD}", "SECRET", false},
		{"<your-key>", "SECRET", false},
		{"cfg.Password", "SECRET", false},
		{"os.Getenv(", "SECRET", false},
		{"DB_PASSWORD", "SECRET", false},
		{"cfg.Password", "API_KEY", true}, // 非 SECRET 规则不按代码标识符豁免
		{"<not-a-placeholder with space>", "SECRET", true},
	}
	for _, c := range cases {
		if got := redactWorthy(c.val, nil, c.kind); got != c.want {
			t.Errorf("redactWorthy(%q, %s) = %v, want %v", c.val, c.kind, got, c.want)
		}
	}

	// 端到端：中间带 $ 的密码必须被脱敏
	defer resetRedact()
	SetRedact(true, nil, nil)
	body, _ := json.Marshal(map[string]any{
		"model":    "deepseek-v4.1-flash",
		"messages": []any{map[string]any{"role": "user", "content": "password=Sup3r$ecret(1) and password=cfg.Password and token=$TOKEN"}},
	})
	out := string(prepareWithSession(t, body, NewRedactSession()))
	if strings.Contains(out, "Sup3r$ecret") {
		t.Fatalf("中间带 $ ( ) 的密码未被脱敏（绕过）: %s", out)
	}
	if !strings.Contains(out, "{{SECRET_") {
		t.Fatalf("未看到 SECRET 占位符: %s", out)
	}
	if !strings.Contains(out, "cfg.Password") || !strings.Contains(out, "$TOKEN") {
		t.Fatalf("代码引用 / shell 变量被误脱敏: %s", out)
	}
}

func TestRedactAggregateRestoresContentAndArgs(t *testing.T) {
	defer resetRedact()
	secret := "sk-test1234567890abcdef123456"
	SetRedact(true, []string{`pa"ss`}, nil)
	argsIn := `{"cmd":"curl -H 'Authorization: Bearer ` + secret + `' --data 'pa\"ss'"}`
	body, _ := json.Marshal(map[string]any{
		"model": "deepseek-v4.1-flash",
		"messages": []any{
			map[string]any{"role": "user", "content": "key " + secret},
			map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{
				"id": "c1", "type": "function",
				"function": map[string]any{"name": "sh", "arguments": argsIn},
			}}},
			map[string]any{"role": "tool", "tool_call_id": "c1", "content": "ok"},
		},
	})
	sess := NewRedactSession()
	out := prepareWithSession(t, body, sess)
	var outObj struct {
		Messages []struct {
			ToolCalls []struct {
				Function struct {
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(out, &outObj); err != nil {
		t.Fatal(err)
	}
	maskedArgs := outObj.Messages[1].ToolCalls[0].Function.Arguments
	if strings.Contains(maskedArgs, secret) || !strings.Contains(maskedArgs, "{{") {
		t.Fatalf("args 未被脱敏: %s", maskedArgs)
	}
	tok := redactTokenRe.FindString(maskedArgs)
	contentTok := redactTokenRe.FindString(string(out))
	if tok == "" || contentTok == "" {
		t.Fatalf("没找到占位符: args=%q out=%q", tok, contentTok)
	}
	// 流式：args 占位符跨帧切开
	a := maskArgsSplit(maskedArgs, tok)
	stream := sseChunk(t, map[string]any{"role": "assistant"}, nil) +
		sseChunk(t, map[string]any{"content": "key " + contentTok}, nil) +
		sseChunk(t, map[string]any{"tool_calls": []any{map[string]any{"index": 0, "function": map[string]any{"name": "sh", "arguments": a[0]}}}}, nil) +
		sseChunk(t, map[string]any{"tool_calls": []any{map[string]any{"index": 0, "function": map[string]any{"arguments": a[1]}}}}, nil) +
		sseChunk(t, map[string]any{}, "tool_calls") +
		"data: [DONE]\n\n"
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(stream), nil, WithRedactSession(sess)); err != nil {
		t.Fatal(err)
	}
	content, _, argsParts := streamDeltas(t, rec.Body.String())
	if content != "key "+secret {
		t.Fatalf("stream content=%q", content)
	}
	gotArgs := strings.Join(argsParts, "")
	if gotArgs != argsIn {
		t.Fatalf("stream args=%q want %q", gotArgs, argsIn)
	}

	// 非流式聚合：content 与 args 都要还原且 args 仍是合法 JSON
	resp, err := AggregateWithSession(strings.NewReader(stream), sess)
	if err != nil {
		t.Fatal(err)
	}
	msg := resp["choices"].([]any)[0].(map[string]any)["message"].(map[string]any)
	if msg["content"] != "key "+secret {
		t.Fatalf("aggregate content=%q", msg["content"])
	}
	tcs := msg["tool_calls"].([]map[string]any)
	if a := tcs[0]["function"].(map[string]any)["arguments"].(string); a != argsIn {
		t.Fatalf("aggregate args=%q want %q", a, argsIn)
	}
}

// maskArgsSplit 把 args 里第一次出现的占位符从中间切成两段。
func maskArgsSplit(args, tok string) [2]string {
	i := strings.Index(args, tok)
	if i < 0 {
		return [2]string{args, ""}
	}
	mid := i + len(tok)/2
	return [2]string{args[:mid], args[mid:]}
}

func TestRedactStreamFlushesPartialTailOnFinish(t *testing.T) {
	defer resetRedact()
	SetRedact(true, nil, nil)
	sess := NewRedactSession()
	// 让会话处于 active 状态（登记过一个值），才会走碎片还原路径
	sess.placeholder("API_KEY", "sk-test1234567890abcdef123456")
	// 占位符格式但未登记的碎片：不得吞字节，finish 帧前原样吐出
	stream := sseChunk(t, map[string]any{"role": "assistant", "content": "hi {{API_KEY_ab"}, "stop") +
		"data: [DONE]\n\n"
	rec := httptest.NewRecorder()
	if err := StreamHint(rec, strings.NewReader(stream), nil, WithRedactSession(sess)); err != nil {
		t.Fatal(err)
	}
	content, _, _ := streamDeltas(t, rec.Body.String())
	if content != "hi {{API_KEY_ab" {
		t.Fatalf("content=%q 丢了残留尾巴", content)
	}
}
