// A-4：Responses textParts 裸字符串元素（对照 3304711297/workbuddy2api f9bce79）。
// 部分 Responses 客户端的 reasoning.summary / content 数组直接放字符串元素，
// 回放时不能丢；空串跳过；非文本项跳过；顺序保持。
package server

import (
	"reflect"
	"testing"
)

func TestTextPartsBareStrings(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want []string
	}{
		{
			"混合 map + 裸 string + 空 string",
			[]any{
				map[string]any{"type": "summary_text", "text": "第一段"},
				"裸字符串段",
				"",
				map[string]any{"type": "summary_text", "text": ""},
				42,
				nil,
				map[string]any{"text": "最后一段"},
			},
			[]string{"第一段", "裸字符串段", "最后一段"},
		},
		{"只有裸字符串", []any{"a", "b"}, []string{"a", "b"}},
		{"非数组返回 nil", "plain", nil},
		{"空数组", []any{}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := textParts(tc.in)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("textParts=%v want %v", got, tc.want)
			}
		})
	}
}

// TestReasoningItemTextBareStrings 端到端：reasoning 项的 summary/content 数组含裸字符串时，
// reasoningItemText 必须把内容取全。
func TestReasoningItemTextBareStrings(t *testing.T) {
	m := map[string]any{
		"summary": []any{"裸思考一", map[string]any{"type": "summary_text", "text": "思考二"}},
	}
	if got := reasoningItemText(m); got != "裸思考一\n思考二" {
		t.Fatalf("reasoningItemText=%q", got)
	}
	m2 := map[string]any{"content": []any{"裸内容"}}
	if got := reasoningItemText(m2); got != "裸内容" {
		t.Fatalf("content bare string=%q", got)
	}
}
