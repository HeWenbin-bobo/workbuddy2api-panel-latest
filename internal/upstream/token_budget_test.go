// prompt.token_budget 接线（A-1）：
//   - Client.PromptTokenBudget 必须真的走到出站 body（只测 trimToTokenBudget 不算接线）；
//   - 整轮裁剪、system 保留、tool 配对不被切开、budget<=0 原样透传、预算过小退一半；
//   - PromptInputLimit 的输出预留换算与上限。
package upstream

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestClientPromptTokenBudgetReachesPipeline PromptTokenBudget 必须真的从 Client
// 走到出站 body：只测 TrimToTokenBudget 而不测接线，配置写了不生效也照样绿。
func TestClientPromptTokenBudgetReachesPipeline(t *testing.T) {
	c := New()
	long := strings.Repeat("旧", 400)
	body := []byte(`{"model":"deepseek-v4.1-flash","messages":[` +
		`{"role":"system","content":"s"},` +
		`{"role":"user","content":"` + long + `"},{"role":"assistant","content":"a1"},` +
		`{"role":"user","content":"` + long + `"},{"role":"assistant","content":"a2"},` +
		`{"role":"user","content":"新问题"}]}`)

	// 缺省 0 = 关闭：全量透传。
	out, _, _ := c.prepareBody(body, "cn", "uid", "conv", "", "")
	full := countMessages(t, out)
	if full != 6 {
		t.Fatalf("token_budget=0 不该裁历史，实际 %d 条", full)
	}

	c.PromptTokenBudget.Store(200)
	out, _, _ = c.prepareBody(body, "cn", "uid", "conv", "", "")
	trimmed := countMessages(t, out)
	if trimmed >= full {
		t.Fatalf("token_budget 生效后应丢掉最老整轮，实际 %d -> %d 条", full, trimmed)
	}
	roles := messageRoles(t, out)
	if roles[0] != "system" || roles[1] != "user" || roles[len(roles)-1] != "user" {
		t.Fatalf("裁完必须 system 开头、最后一轮 user 保留，实际 %v", roles)
	}
}

// TestTrimToTokenBudgetKeepsSystemAndToolPairing 预算裁剪：system 全留、只丢整轮、
// 带 tool_calls/tool 结果的一整轮要么全丢要么全留（tool 配对不被切开）。
func TestTrimToTokenBudgetKeepsSystemAndToolPairing(t *testing.T) {
	body := map[string]any{
		"messages": []any{
			msg("system", "你是助手"),
			msg("user", strings.Repeat("旧", 2000)),
			toolCallMsg("call_old"),
			toolResult("call_old"),
			msg("assistant", "回旧"),
			msg("user", "新轮"),
			toolCallMsg("call_new"),
			toolResult("call_new"),
		},
	}
	limit := EstimateTokens(body["messages"]) / 2
	if !trimToTokenBudget(body, limit) {
		t.Fatal("应裁掉最老整轮")
	}
	roles := rolesOf(body)
	if roles != "system,user,assistant,tool" {
		t.Fatalf("应保留 system + 完整一轮（含 tool 配对），实际 %s", roles)
	}
	raw, _ := json.Marshal(body["messages"])
	s := string(raw)
	if strings.Contains(s, "call_old") {
		t.Errorf("旧轮的 tool 调用/结果没清干净: %s", s)
	}
	if !strings.Contains(s, "call_new") {
		t.Errorf("新轮的 tool 调用/结果被误删: %s", s)
	}
	if !strings.Contains(s, "你是助手") {
		t.Errorf("system 不应被删: %s", s)
	}
}

// TestTrimToTokenBudgetNoOp budget<=0 或单轮无历史可裁时原样不动。
func TestTrimToTokenBudgetNoOp(t *testing.T) {
	body := map[string]any{
		"messages": []any{msg("system", "s"), msg("user", "u1"), msg("assistant", "a1"), msg("user", "u2")},
	}
	before, _ := json.Marshal(body)
	if trimToTokenBudget(body, 0) {
		t.Fatal("limit<=0 不应裁剪")
	}
	if trimToTokenBudget(body, -5) {
		t.Fatal("负 limit 不应裁剪")
	}
	after, _ := json.Marshal(body)
	if string(before) != string(after) {
		t.Fatalf("不该改动 body:\n before=%s\n after=%s", before, after)
	}
	// 单轮（只有一条 user）：永远保留最后一轮，无更早历史可丢。
	single := map[string]any{"messages": []any{msg("system", "s"), msg("user", strings.Repeat("长", 5000))}}
	if trimToTokenBudget(single, 10) {
		t.Fatal("只有最后一轮时没有可丢的整轮，不应改动")
	}
	if n := len(single["messages"].([]any)); n != 2 {
		t.Fatalf("单轮不应被裁: %d", n)
	}
}

// TestPromptInputLimit 预算换算：输出预留取请求声明的 max_tokens（钳在 1..MaxPromptOutputReserve），
// 未声明用默认；预算装不下输出预留时退一半（至少 1）；budget<=0 返回 0。
func TestPromptInputLimit(t *testing.T) {
	cases := []struct {
		name   string
		obj    map[string]any
		budget int
		want   int
	}{
		{"关闭", map[string]any{}, 0, 0},
		{"负数关闭", map[string]any{}, -1, 0},
		{"默认输出预留", map[string]any{}, 10000, 10000 - DefaultPromptOutputReserve},
		{"声明 max_tokens", map[string]any{"max_tokens": float64(4096)}, 10000, 10000 - 4096},
		{"输出预留封顶", map[string]any{"max_tokens": float64(1 << 20)}, 100000, 100000 - MaxPromptOutputReserve},
		{"预算装不下输出预留退一半", map[string]any{"max_tokens": float64(8192)}, 4000, 2000},
		{"预算极小至少 1", map[string]any{"max_tokens": float64(8192)}, 1, 1},
		{"预算超上限被钳", map[string]any{}, 10_000_000, MaxPromptTokenBudget - DefaultPromptOutputReserve},
	}
	for _, tc := range cases {
		if got := PromptInputLimit(tc.obj, tc.budget); got != tc.want {
			t.Errorf("%s: PromptInputLimit=%d want %d", tc.name, got, tc.want)
		}
	}
}

// TestTrimToTokenBudgetKeepsSystemBeforeCut system 插在中间时也要提到前面保留。
func TestTrimToTokenBudgetKeepsSystemBeforeCut(t *testing.T) {
	body := map[string]any{
		"messages": []any{
			msg("system", "旧人格"),
			msg("user", strings.Repeat("旧", 3000)),
			msg("system", "补充约束"),
			msg("assistant", "回一"),
			msg("user", "第二轮"),
		},
	}
	if !trimToTokenBudget(body, 100) {
		t.Fatal("应裁掉最老整轮")
	}
	if roles := rolesOf(body); roles != "system,system,user" {
		t.Fatalf("system 必须全留，实际 %s", roles)
	}
}
