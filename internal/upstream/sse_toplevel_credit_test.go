// B-1：upstream.Aggregate 采集 SSE chunk 顶层 credit（不在 usage 内，hub 6ed5eed）。
package upstream

import (
	"strings"
	"testing"
)

func TestAggregateTopLevelCredit(t *testing.T) {
	t.Run("无 usage 时补建 usage.credit", func(t *testing.T) {
		sse := "data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"}}],\"credit\":1.25}\n\n" +
			"data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n" +
			"data: [DONE]\n\n"
		resp, err := Aggregate(strings.NewReader(sse))
		if err != nil {
			t.Fatal(err)
		}
		u, ok := resp["usage"].(map[string]any)
		if !ok {
			t.Fatalf("usage 应补建: %v", resp["usage"])
		}
		if u["credit"] != 1.25 {
			t.Fatalf("usage.credit=%v want 1.25", u["credit"])
		}
	})
	t.Run("与 usage.credit 共存取大值", func(t *testing.T) {
		sse := "data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"}}],\"credit\":1.5}\n\n" +
			"data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":1,\"total_tokens\":2,\"credit\":1.0}}\n\n" +
			"data: [DONE]\n\n"
		resp, err := Aggregate(strings.NewReader(sse))
		if err != nil {
			t.Fatal(err)
		}
		u := resp["usage"].(map[string]any)
		if u["credit"] != 1.5 {
			t.Fatalf("usage.credit=%v want 1.5", u["credit"])
		}
		if u["total_tokens"] != float64(2) {
			t.Fatalf("total_tokens=%v want 2", u["total_tokens"])
		}
	})
	t.Run("非法顶层 credit 覆盖先前值", func(t *testing.T) {
		sse := "data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"hi\"}}],\"credit\":1.5}\n\n" +
			"data: {\"id\":\"c1\",\"choices\":[{\"index\":0,\"delta\":{}}],\"credit\":-0.1}\n\n" +
			"data: [DONE]\n\n"
		resp, err := Aggregate(strings.NewReader(sse))
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := resp["usage"]; ok {
			t.Fatalf("非法 credit 应覆盖为未知、不产出 usage.credit: %v", resp["usage"])
		}
	})
}
