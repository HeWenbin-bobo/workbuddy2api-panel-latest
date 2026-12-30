// no_think_translate.go 两类「上游模型对关闭思考 / 空 content 的特定协议口径」出站前归一。
package upstream

import (
	"regexp"
	"strings"
)

// noThinkModelDefault 默认只认 snake_case reasoning_effort="no_think" 关思考的模型。
var noThinkModelDefault = []string{"hy4flash", "hy4flash-free"}

// isNoThinkModel 按出站模型裸名（去 cn:/global: 前缀与小写）判断是否属于 no_think 清单。
func isNoThinkModel(model string, list []string) bool {
	bare := strings.ToLower(strings.TrimSpace(model))
	if i := strings.LastIndex(bare, ":"); i >= 0 {
		bare = bare[i+1:]
	}
	for _, m := range list {
		if strings.ToLower(strings.TrimSpace(m)) == bare && bare != "" {
			return true
		}
	}
	return false
}

// translateThinkingOff 把「关闭思考」意图按目标模型协议正确落地（独立于 effort policy.Enabled，
// 因为它是协议参数翻译，不是档位策略；override_scope=all 已把 off 改写成正档时本函数不动）：
//   - no_think 清单内模型（hy4flash/hy4flash-free 实测只认 reasoning_effort="no_think"）：
//     客户端发 off/none/disabled/no_think 或 thinking.type=disabled → 写 snake reasoning_effort="no_think"，
//     清掉 thinking/reasoningEffort/顶层 no_think（reasoning_effort="off" 在 hy4flash 上实测仍思考，
//     thinking.type=disabled 同样无效——不关是「界面显示关了、实际没关」的假绿）；
//   - 清单外模型收到 reasoning_effort="no_think"：改回 "off" 走标准关闭管线（deepseek 收到 no_think 会 400 model_param_invalid）。
func translateThinkingOff(obj map[string]any, modelName string, pol *EffortPolicy) {
	var list []string
	if pol == nil {
		list = noThinkModelDefault
	} else {
		list = pol.NoThinkModels
		if len(list) == 0 {
			list = noThinkModelDefault
		}
	}
	if isNoThinkModel(modelName, list) {
		wantOff := noThinkIntentPresent(obj)
		if wantOff {
			delete(obj, "reasoningEffort")
			delete(obj, "thinking")
			delete(obj, "no_think")
			obj["reasoning_effort"] = "no_think"
		}
		return
	}
	for _, k := range []string{"reasoning_effort", "reasoningEffort"} {
		if v, ok := obj[k].(string); ok && strings.EqualFold(strings.TrimSpace(v), "no_think") {
			obj[k] = "off"
		}
	}
}

func noThinkIntentPresent(obj map[string]any) bool {
	if effortValueOff(obj) {
		return true
	}
	for _, k := range []string{"reasoning_effort", "reasoningEffort"} {
		if v, ok := obj[k].(string); ok && strings.EqualFold(strings.TrimSpace(v), "no_think") {
			return true
		}
	}
	if th, ok := obj["thinking"].(map[string]any); ok {
		if t, ok := th["type"].(string); ok && strings.EqualFold(strings.TrimSpace(t), "disabled") {
			return true
		}
	}
	if b, ok := obj["no_think"].(bool); ok && b {
		return true
	}
	return false
}

// kimiK31ProModelRE 严格匹配 kimi-k3.1-pro 与 kimi-k3.1-pro-*（如 -highspeed）：
// 不匹配 kimi-k3 / kimi-k3-1（实测它们接受 content:null 与空字符串）。
var kimiK31ProModelRE = regexp.MustCompile(`(?i)^kimi-k3\.1-pro(?:-|$)`)

// fixKimiK31ProToolContent kimi-k3.1-pro / -highspeed 上游硬约束（magpie-community/plugins kimi-call-text 实测）：
// assistant 带 tool_calls 时 content 为 null / 缺省 / "" / 空数组 / 全空 text 片段必回 400（11133），补单个空格后 200。
// 非空文本、无 tool_calls 的回合、其它模型一律零改动。
func fixKimiK31ProToolContent(obj map[string]any, modelName string) {
	bare := strings.ToLower(strings.TrimSpace(modelName))
	if i := strings.LastIndex(bare, ":"); i >= 0 {
		bare = bare[i+1:]
	}
	if !kimiK31ProModelRE.MatchString(bare) {
		return
	}
	msgs, ok := obj["messages"].([]any)
	if !ok {
		return
	}
	for _, raw := range msgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		role, _ := m["role"].(string)
		if role != "assistant" {
			continue
		}
		tcs, hasTC := m["tool_calls"].([]any)
		if !hasTC || len(tcs) == 0 {
			continue
		}
		if contentEffectivelyEmpty(m["content"]) {
			m["content"] = " "
		}
	}
}

func contentEffectivelyEmpty(c any) bool {
	if c == nil {
		return true
	}
	switch v := c.(type) {
	case string:
		return v == ""
	case []any:
		if len(v) == 0 {
			return true
		}
		for _, p := range v {
			if pm, ok := p.(map[string]any); ok {
				t, _ := pm["type"].(string)
				txt, _ := pm["text"].(string)
				if (t == "" || t == "text") && txt == "" {
					continue
				}
			}
			return false // 非空 text 或非文本片段（如 image）不算空
		}
		return true
	}
	return false
}
