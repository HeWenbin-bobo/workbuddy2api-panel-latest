package upstream

import (
	"encoding/json"
	"strings"
	"testing"
)

// 借鉴 1（hub 9ac1ad8 补充上游 payload_extras）：
// 显式 thinking.type=disabled 或未知模型未删的 none/off 档位不应索要 reasoning_summary。
func TestClientExtrasReasoningSummaryDisabledThinkingWins(t *testing.T) {
	// thinking.type=disabled 是明确的关思考指令，即便 reasoning_effort 字符串残留也不补 summary。
	got := extrasOf(t, `{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}],"thinking":{"type":"disabled"},"reasoning_effort":"high"}`, "2.185.0", "conv-1", "")
	if v, has := got["reasoning_summary"]; has {
		t.Errorf("thinking.type=disabled 仍补了 reasoning_summary: %v", v)
	}
	// 直接测归一函数对显式 off/disabled/disable 的短路（"none" 保留官方抓包口径，见 TestClientExtras）。
	for _, v := range []string{"off", "disabled", "disable"} {
		if reasoningRequested(map[string]any{"reasoning_effort": v}) {
			t.Errorf("reasoning_effort=%q（关思考）不应触发 reasoning_summary", v)
		}
	}
	// 端到端管线：带 efforts 的模型发 reasoning_effort="off" + thinking.disabled 出站无 summary。
	raw := `{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}],"thinking":{"type":"disabled"},"reasoning_effort":"off"}`
	out, _, _ := prepareBodyOpt([]byte(raw), false, true, map[string][]string{"glm-5.2": {"high"}}, nil, nil, "cn", nil, "", "", false, 0, "", "", "2.185.0")
	if strings.Contains(string(out), `"reasoning_summary"`) {
		t.Errorf("完整管线关思考仍带 reasoning_summary: %s", out)
	}
}

// 借鉴 2（CLIProxyAPI f0e334a 子集）：Protobuf/Gemini 风格大写 type 归一为 JSON Schema 小写。
func TestNormalizeSchemaTreeUppercaseTypes(t *testing.T) {
	obj := map[string]any{
		"tools": []any{map[string]any{"type": "function", "function": map[string]any{
			"name": "f",
			"parameters": map[string]any{
				"type": "OBJECT",
				"properties": map[string]any{
					"a": map[string]any{"type": "STRING"},
					"b": map[string]any{"type": "INTEGER"},
					"c": map[string]any{"type": "BOOLEAN"},
					"d": map[string]any{"type": "ARRAY", "items": map[string]any{"type": "OBJECT"}},
					"e": map[string]any{"type": "NUMBER"},
				},
			},
		}}},
	}
	normalizeToolPatterns(obj)
	b, _ := json.Marshal(obj)
	s := string(b)
	for _, bad := range []string{`"OBJECT"`, `"STRING"`, `"INTEGER"`, `"BOOLEAN"`, `"ARRAY"`, `"NUMBER"`} {
		if strings.Contains(s, `"type":`+bad) {
			t.Errorf("type 未归一为小写 %s:\n%s", bad, s)
		}
	}
	for _, good := range []string{`"type":"object"`, `"type":"string"`, `"type":"integer"`, `"type":"boolean"`, `"type":"array"`, `"type":"number"`} {
		if !strings.Contains(s, good) {
			t.Errorf("缺少 %s:\n%s", good, s)
		}
	}
}

// 借鉴 3（yreidev fd352dc）：出站 chat body 不转义 HTML（对齐官方 JSON.stringify，省 ~30% 字节膨胀）。
func TestPrepareBodyOptNoHTMLEscape(t *testing.T) {
	raw := `{"model":"glm-5.2","messages":[{"role":"user","content":"a < b && c > d → 中文"}]}`
	out, _, _ := prepareBodyOpt([]byte(raw), false, true, nil, nil, nil, "cn", nil, "u1", "conv-1", true, 0, "turn-1", "trace-1", "2.185.0")
	s := string(out)
	if strings.Contains(s, `\u003c`) || strings.Contains(s, `\u003e`) || strings.Contains(s, `\u0026`) {
		t.Errorf("出站 body 仍含 HTML 转义（< > & 被转成 \\uXXXX）: %s", s)
	}
	if !strings.Contains(s, `a < b && c > d → 中文`) {
		t.Errorf("原文符号应原样保留: %s", s)
	}
	// 语义等价：解码后内容一字不差。
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("输出非合法 JSON: %v", err)
	}
}
