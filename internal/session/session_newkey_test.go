package session

import (
	"strings"
	"testing"
)

// issue #474：Claude Code（经 Anthropic metadata.user_id）把会话 UUID 编码在 _session_ 后缀里，
// 应作为显式会话键提取（会话级粒度，不触发用户级 anti-monopoly），纯 user_id 仍按 anti-monopoly 不粘死。
func TestExtractKeyUserIDSessionSuffixAndNewFields(t *testing.T) {
	const sessUUID = "9c0dca10-1110-4bd0-9bc0-9dc9f3440631"
	const otherUUID = "11111111-2222-4333-8444-555555555555"

	u1 := `{"metadata":{"user_id":"user_aaaa_account_bbbb_session_` + sessUUID + `"}}`
	u2 := `{"metadata":{"user_id":"user_zzzz_account_bbbb_session_` + sessUUID + `"}}`
	u3 := `{"metadata":{"user_id":"user_aaaa_account_bbbb_session_` + otherUUID + `"}}`

	k1 := ExtractKey([]byte(u1))
	if k1 == "" {
		t.Fatalf("带 _session_ 后缀的 metadata.user_id 应提取出会话键，得到空串")
	}
	if k2 := ExtractKey([]byte(u2)); k2 != k1 {
		t.Fatalf("同 _session_ UUID 不同 user 前缀应得同一会话键：%q vs %q", k1, k2)
	}
	if k3 := ExtractKey([]byte(u3)); k3 == "" || k3 == k1 {
		t.Fatalf("不同 _session_ UUID 必须得到不同会话键：%q vs %q", k3, k1)
	}
	// 同会话跨压缩/跨轮正文不同，键仍稳定不变（不依赖内容哈希）
	withBody1 := `{"metadata":{"user_id":"user_a_account_b_session_` + sessUUID + `"},"messages":[{"role":"system","content":"sys-v1"},{"role":"user","content":"第一句"}]}`
	withBody2 := `{"metadata":{"user_id":"user_a_account_b_session_` + sessUUID + `"},"messages":[{"role":"system","content":"sys-v2"},{"role":"user","content":"完全不同的新内容"}]}`
	if ExtractKey([]byte(withBody1)) != ExtractKey([]byte(withBody2)) || ExtractKey([]byte(withBody1)) == "" {
		t.Fatalf("同 _session_ 会话键不应随 system/正文变化漂移")
	}

	// 顶层 user_id 与 OpenAI user 字段（Anthropic 转换写入处）同样识别 _session_ 段
	if got := ExtractKey([]byte(`{"user_id":"user_a_session_` + sessUUID + `"}`)); got == "" {
		t.Fatalf("顶层 user_id 的 _session_ 段应被识别")
	}
	if got := ExtractKey([]byte(`{"user":"user_a_session_` + sessUUID + `"}`)); got == "" {
		t.Fatalf("OpenAI user 字段里的 _session_ 段（/v1/messages 转换产物）应被识别")
	}

	// 纯 user_id / 纯 user（无 _session_ 段）仍走原 anti-monopoly 契约：返回空串不粘死
	for _, raw := range []string{
		`{"metadata":{"user_id":"u1"}}`,
		`{"user_id":"user_plain_hash_only"}`,
		`{"user":"user_plain_hash_only"}`,
	} {
		if got := ExtractKey([]byte(raw)); got != "" {
			t.Fatalf("纯用户维度标识 %s 不应产生粘性键，实际 %q", raw, got)
		}
	}

	// session_id / thread_id 显式字段（含 metadata 内层）识别，且 conversation_id 优先于 session_id
	if got := ExtractKey([]byte(`{"session_id":"s-top-1"}`)); got != "s-top-1" {
		t.Fatalf("顶层 session_id 未识别：%q", got)
	}
	if got := ExtractKey([]byte(`{"metadata":{"session_id":"s-meta-1"}}`)); got != "s-meta-1" {
		t.Fatalf("metadata.session_id 未识别：%q", got)
	}
	// 关键组合：metadata 里同时有纯 user_id（触发 hasUser 提前返回闸）与 session_id/thread_id 时，
	// 会话字段必须优先于 anti-monopoly 闸胜出（也钉住快路径 NestedKeys 必须覆盖它们）。
	if got := ExtractKey([]byte(`{"metadata":{"user_id":"u1","session_id":"s-meta-1"}}`)); got != "s-meta-1" {
		t.Fatalf("metadata.user_id + metadata.session_id 时应返回 session_id，实际 %q", got)
	}
	if got := ExtractKey([]byte(`{"metadata":{"user_id":"u1","thread_id":"t-meta-1"}}`)); got != "t-meta-1" {
		t.Fatalf("metadata.user_id + metadata.thread_id 时应返回 thread_id，实际 %q", got)
	}
	// 直接测 map 判据内部顺序（不经快路径）：session_id > prompt_cache_key。
	if got := extractKeyExplicitFromMap(map[string]any{"session_id": "s-mid", "prompt_cache_key": "p-low"}); got != "s-mid" {
		t.Fatalf("extractKeyExplicitFromMap 优先级应为 session_id > prompt_cache_key，实际 %q", got)
	}
	if got := ExtractKey([]byte(`{"thread_id":"t-top-1"}`)); got != "t-top-1" {
		t.Fatalf("thread_id 未识别：%q", got)
	}
	if got := ExtractKey([]byte(`{"conversation_id":"c-win","session_id":"s-lose","prompt_cache_key":"p-last"}`)); got != "c-win" {
		t.Fatalf("优先级应为 conversation_id > session_id：%q", got)
	}
	// session_id 优先于 prompt_cache_key（把 prompt_cache_key 提到 session_id 前的变异应被抓）
	if got := ExtractKey([]byte(`{"session_id":"s-mid","prompt_cache_key":"p-low"}`)); got != "s-mid" {
		t.Fatalf("优先级应为 session_id > prompt_cache_key：%q", got)
	}

	// 命名空间前缀固定 us-（与显式键、h- 头键、d- 派生键隔离）
	if k1 != "us-"+sessUUID {
		t.Fatalf("_session_ 会话键应为 us-<seg>，实际 %q", k1)
	}

	// 多段 _session_ 取最后一段（LastIndex），不是第一段
	lastIdxBody := `{"user_id":"user_a_session_mid_session_` + sessUUID + `"}`
	if got := ExtractKey([]byte(lastIdxBody)); got != "us-"+sessUUID {
		t.Fatalf("含多个 _session_ 时应取最后一段会话 ID，实际 %q", got)
	}

	// 边界：长度恰好 128 接受、129 拒绝；含空格/特殊字符的尾部不当会话 ID
	s128 := strings.Repeat("a", 128)
	if got := ExtractKey([]byte(`{"user_id":"u_session_` + s128 + `"}`)); got != "us-"+s128 {
		t.Fatalf("128 字符会话段应被接受，实际 %q", got)
	}
	s129 := strings.Repeat("a", 129)
	if got := ExtractKey([]byte(`{"user_id":"u_session_` + s129 + `"}`)); got != "" {
		t.Fatalf("129 字符超长会话段不应被当作会话 ID（且纯 user_id 走 anti-monopoly 返回空），实际 %q", got)
	}
	if got := ExtractKey([]byte(`{"user_id":"u_session_bad space here"}`)); got != "" {
		t.Fatalf("含空格的尾部不是合法会话段，应回退 anti-monopoly 空键，实际 %q", got)
	}
}
