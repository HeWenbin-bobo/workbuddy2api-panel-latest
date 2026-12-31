package upstream

import (
	"testing"
)

// TestClassify14003PlainRateLimit 纯 14003（无「too many requests」文案、无 choices 输出）
// 必须归 ErrSoftRate（模型级限流），不能落 ErrClient 喂连败。
// 对照 ithtelab/workbuddy-manager issue #617 + PR #631（0116 补丁）。
func TestClassify14003PlainRateLimit(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   ErrKind
	}{
		{"400_嵌套error.code_无文案", 400, `{"error":{"code":"14003","retry_policy":{"retry_after":"90"}}}`, ErrSoftRate},
		{"200_纯code_无choices", 200, `{"code":14003}`, ErrSoftRate},
		{"429_纯code_无choices", 429, `{"code":14003}`, ErrSoftRate},
		{"200_有choices输出_不误判限流", 200, `{"code":14003,"choices":[{"delta":{"content":"hello"}}]}`, ErrNone},
		{"200_errCode12153优先", 200, `{"code":14003,"errCode":12153}`, ErrSessionDead},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Classify(tc.status, tc.body)
			if got != tc.want {
				t.Errorf("Classify(%d, %s) = %v, want %v", tc.status, tc.body, got, tc.want)
			}
		})
	}
}

// TestClassify14003RetryPolicyAfter 14003 自带的 retry_policy.retry_after 必须被解析为
// RetryAfter（供 handler 用 CooldownSoftForModel 而非 CooldownModelBusy 的固定短档）。
func TestClassify14003RetryPolicyAfter(t *testing.T) {
	body := `{"error":{"code":"14003","retry_policy":{"retry_after":"90"}}}`
	d, ok := parseQueueRetryAfter([]byte(body))
	if !ok {
		t.Fatal("retry_policy.retry_after 未被解析")
	}
	if d.Seconds() != 90 {
		t.Fatalf("RetryAfter=%v want 90s", d)
	}
}
