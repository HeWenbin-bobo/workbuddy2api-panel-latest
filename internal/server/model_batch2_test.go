package server

import (
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// 11166 模型已下线（/v3/config 仍列出）：chat 归请求级模型不可用，不轮转喂连败，并临时标记模型隐藏（30m 自愈）。
func TestChat11166OfflineModelFailsFastAndHides(t *testing.T) {
	calls := 0
	up := newFakeUpstream(t, func(string) (int, string, bool) {
		calls++
		return 400, `{"code":11166,"msg":"model [glm-5.2] is offline since 2026-12-03 (replacement: glm-5.3)"}`, false
	})
	p := testPoolWith(
		&auth.Auth{UID: "m66a", AccessToken: "at", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"},
		&auth.Auth{UID: "m66b", AccessToken: "at", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"},
		&auth.Auth{UID: "m66c", AccessToken: "at", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"},
	)
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 3})
	rec := postChatModel(h, "glm-5.2")
	if calls != 1 {
		t.Fatalf("11166 模型下线不应换号连打上游：calls=%d want 1", calls)
	}
	if rec.Code != 400 {
		t.Fatalf("11166 应透传 400 让客户端看到替代模型提示，实际 %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "replacement") {
		t.Fatalf("应透传上游 replacement 提示文案，实际 %s", rec.Body.String())
	}
	if !up.ModelGone("cn", "glm-5.2") {
		t.Fatalf("11166 下线模型应调用 MarkModelGone 暂时移出 /v1/models（30m TTL 自愈）")
	}
}

func TestModelsListContextLengthAliases(t *testing.T) {
	e := map[string]any{"context_length": 200000, "max_output_tokens": 32768}
	applyModelContextAliases(e)
	if e["context_length"] != 200000 || e["maxInputTokens"] != 200000 || e["max_input_tokens"] != 200000 {
		t.Fatalf("上下文窗口 camelCase/snake_case 别名缺失或与原值不一致：%v", e)
	}
	if e["max_output_tokens"] != 32768 || e["maxOutputTokens"] != 32768 {
		t.Fatalf("max_output_tokens / maxOutputTokens 别名缺失：%v", e)
	}
	e0 := map[string]any{}
	applyModelContextAliases(e0)
	if len(e0) != 0 {
		t.Fatalf("无 context_length 时不应写入别名键：%v", e0)
	}
}
