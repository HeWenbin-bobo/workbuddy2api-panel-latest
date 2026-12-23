package upstream

import (
	"strings"
	"testing"
)

func TestEstimateCostTokens(t *testing.T) {
	// 未给输出额度：输入 + DefaultCostOutputTokens(4096)。
	plain := []byte(`{"model":"glm-5.2","messages":[{"role":"user","content":"hello"}]}`)
	if got := EstimateCostTokens(plain); got < 4096 || got > 4100 {
		t.Fatalf("无输出额度应按默认 4096 计，got %d", got)
	}
	// 显式 max_tokens 生效。
	withMax := []byte(`{"model":"glm-5.2","max_tokens":100,"messages":[{"role":"user","content":"hello"}]}`)
	if got := EstimateCostTokens(withMax); got < 100 || got > 110 {
		t.Fatalf("max_tokens=100 应生效，got %d", got)
	}
	// 别名 max_completion_tokens / max_output_tokens 同样认，取最大值。
	withAlias := []byte(`{"model":"glm-5.2","max_completion_tokens":200,"max_output_tokens":300,"messages":[]}`)
	if got := EstimateCostTokens(withAlias); got != 300 {
		t.Fatalf("别名输出额度取最大 300，got %d", got)
	}
	// 图片 data URL 按每张 1600 token 计，不按 base64 字符长度（否则几十万 token 必被误拦）。
	img := []byte(`{"model":"glm-5.2","max_tokens":10,"messages":[{"role":"user","content":[` +
		`{"type":"image_url","image_url":{"url":"data:image/png;base64,` + strings.Repeat("A", 200000) + `"}}]}]}`)
	if got := EstimateCostTokens(img); got < 1600 || got > 1700 {
		t.Fatalf("一张图片应按 1600 token 计，got %d", got)
	}
	// 非 JSON → 0（调用方退回旧判据）。
	if got := EstimateCostTokens([]byte("not json")); got != 0 {
		t.Fatalf("非 JSON 应返回 0，got %d", got)
	}
}
