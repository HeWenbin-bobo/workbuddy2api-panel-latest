// cost_estimate.go 一次 chat 请求的计费 token 预估（供 pool 在选号前预估本次扣费）。
//
// 保留积分 / 积分保底此前只看「当前余额」：余额 120、保留线 50、保底 100 的号，
// 单笔 100+ 积分的请求（如 x1.62 的 kimi 长上下文）会被放行，一笔就把余额打到 0；
// 并发请求更是都看到同一份旧余额同时放行。选号据此预估「本次会扣多少」，按
// 「扣完预估后余额仍高于保留线/保底」才放行，并在上游调用期间占住同一份预估
// （pool.PickExcludingForRealmTokensHold 在锁内占住）。口径对照 hub wb_credit_cost.estimate：
// 输入估算 + 输出预算（显式 max_tokens，缺省 DefaultCostOutputTokens）。
package upstream

import (
	"encoding/json"
	"strings"
)

// DefaultCostOutputTokens 请求未显式给输出额度时的预估输出 token（对照 hub
// wb_credit_cost.estimate 的 `output or 4096`）。取 4096 而不是目录 maxOutputTokens：
// 目录上限是「模型最多能写多少」，拿它做预扣会把余额尚有余量的号大面积误拦。
const DefaultCostOutputTokens = 4096

// EstimateCostTokens 估算一次 chat 请求的计费 token 上界 = 输入估算 + 输出预算。
// 输入与 EstimatePromptTokens 同口径（messages / tools / system），但图片按每张
// 1600 token 计（data URL 或 image_url.data），不把 base64 正文按字符折算成几十万
// token——否则带图请求会被高估到永远被保留积分/保底拦住。输出取显式
// max_tokens / max_completion_tokens / max_output_tokens（1..1e9），缺省 4096。
// 非 JSON 返回 0（调用方据此不做预估，退回旧判据）。
func EstimateCostTokens(body []byte) int {
	var obj map[string]any
	if json.Unmarshal(body, &obj) != nil {
		return 0
	}
	in := costTokens(obj["messages"]) + costTokens(obj["tools"])
	if s, ok := obj["system"].(string); ok {
		in += TextTokens(s)
	}
	out := 0
	for _, k := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens"} {
		switch v := obj[k].(type) {
		case float64:
			if v > 0 && v <= 1e9 {
				if n := int(v); n > out {
					out = n
				}
			}
		case int64:
			if v > 0 && v <= 1e9 && int(v) > out {
				out = int(v)
			}
		case int:
			if v > 0 && v <= 1e9 && v > out {
				out = v
			}
		}
	}
	if out <= 0 {
		out = DefaultCostOutputTokens
	}
	return in + out
}

// costTokens 同 EstimateTokens，但 data URL 字符串按单张图片 1600 token 计。
func costTokens(v any) int {
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, "data:") && len(x) > 256 {
			return 1600
		}
		return TextTokens(x)
	case []any:
		n := 0
		for _, it := range x {
			n += costTokens(it)
		}
		return n
	case map[string]any:
		n := 0
		for k, it := range x {
			if k == "data" {
				n += 1600 // 图片 base64（source.data / image_url.data）
				continue
			}
			n += costTokens(it)
		}
		return n
	}
	return 0
}
