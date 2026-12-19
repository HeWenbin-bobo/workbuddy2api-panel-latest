// A-2：/v1/messages 顶层 effort（effort beta，hub 6ed5eed PR #193）：
// 新版 Claude Code 在 thinking.type=adaptive 时与顶层 effort 同发；优先级
// output_config.effort → 顶层 effort → thinking.budget_tokens；非字符串/空白 400。
package server

import (
	"encoding/json"
	"testing"
)

func effortOfMessages(t *testing.T, body string) (string, error) {
	t.Helper()
	got, _, err := messagesToChat([]byte(body))
	if err != nil {
		return "", err
	}
	var obj map[string]any
	if err := json.Unmarshal(got, &obj); err != nil {
		t.Fatal(err)
	}
	e, _ := obj["reasoning_effort"].(string)
	return e, nil
}

func TestTopLevelEffortFromMessages(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"顶层 effort 单独", `{"model":"m","effort":"high","messages":[]}`, "high"},
		{"顶层 effort 与 thinking adaptive 同发", `{"model":"m","effort":"max","thinking":{"type":"adaptive","future_key":true},"messages":[]}`, "max"},
		{"顶层 effort 大小写与空白归一", `{"model":"m","effort":"  MAX ","messages":[]}`, "max"},
		{"output_config 优先于顶层", `{"model":"m","effort":"high","output_config":{"effort":"low"},"messages":[]}`, "low"},
		{"顶层优先于 thinking budget", `{"model":"m","effort":"low","thinking":{"type":"enabled","budget_tokens":32000},"messages":[]}`, "low"},
		{"thinking budget 仍兜底", `{"model":"m","thinking":{"type":"enabled","budget_tokens":16000},"messages":[]}`, "high"},
		{"thinking disabled 仍 none", `{"model":"m","thinking":{"type":"disabled"},"messages":[]}`, "none"},
		{"缺 effort 不出字段", `{"model":"m","messages":[]}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := effortOfMessages(t, tc.body)
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got != tc.want {
				t.Fatalf("reasoning_effort=%q want %q", got, tc.want)
			}
		})
	}
}

func TestTopLevelEffortInvalidRejected(t *testing.T) {
	for _, body := range []string{
		`{"model":"m","effort":123,"messages":[]}`,
		`{"model":"m","effort":true,"messages":[]}`,
		`{"model":"m","effort":{"level":"high"},"messages":[]}`,
		`{"model":"m","effort":["high"],"messages":[]}`,
		`{"model":"m","effort":"","messages":[]}`,
		`{"model":"m","effort":"   ","messages":[]}`,
	} {
		if _, _, err := messagesToChat([]byte(body)); err == nil {
			t.Errorf("应拒绝非法 effort: %s", body)
		}
	}
	// null / 缺键合法（没传）。
	for _, body := range []string{
		`{"model":"m","effort":null,"messages":[]}`,
		`{"model":"m","messages":[]}`,
	} {
		if _, _, err := messagesToChat([]byte(body)); err != nil {
			t.Errorf("null/缺键不应报错: %s (%v)", body, err)
		}
	}
}
