// reasoning_echo.go 剥离 DeepSeek 系上游把整段 reasoning_content 逐字回显到 content 开头的重复文本。
//
// 行为契约参考（MIT，独立 Go 实现）：magpie-community/plugins PR #2798（手动合入 05537deef，
// packages/workbuddy/index.mjs echoText）。实测背景：WorkBuddy DeepSeek 系（CN deepseek-v4.1-flash
// 约 19.9%、GL deepseek-v4.1-flash-sg 约 27.5% 轮次）在长多轮工具会话里会把本轮思考逐字重复一遍
// （甚至两遍）粘在 content 开头且常无分隔符，completion_tokens ≥ 2×reasoning 证明是上游重复生成。
//
// 安全不变量（零误伤正常回答、零字节丢失）：
//   - 只认整段思考 TrimSpace 后 ≥16 个字符的精确前缀重复；短思考、无思考、或思考缓冲超 64 KiB 直接 pass；
//   - hold 只在「当前 content 前缀仍是 target 前缀」期间累积（长度天然有界），首字分叉立即转 pass 并吐出全部缓冲
//     （未剥到过一次时连前导空白一并原样吐出；已剥过一次后前导空白属回显间隔不重复输出）；
//   - 一旦转 pass 后续所有帧原样直通，后续交错思考轮不再参与判定；
//   - 终态 finish_reason / tool_calls / 流尾统一调 end() flush 剩余缓冲，绝不吞任何未证伪字节。
package upstream

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	reasoningEchoMinRunes = 16
	reasoningEchoMaxBytes = 65536
)

type reasoningEchoStripper struct {
	reasoning string
	capped    bool
	target    string
	state     string // "" / "init"（起始）| "hold" | "pass"
	buf       string
	stripped  int
}

func (s *reasoningEchoStripper) stateOrInit() string {
	if s.state == "" {
		return "init"
	}
	return s.state
}

func (s *reasoningEchoStripper) reason(piece string) {
	if s.stateOrInit() != "init" || s.capped || piece == "" {
		return
	}
	if len(s.reasoning)+len(piece) > reasoningEchoMaxBytes {
		s.capped = true
		return
	}
	s.reasoning += piece
}

func (s *reasoningEchoStripper) push(text string) string {
	if text == "" {
		return ""
	}
	switch s.stateOrInit() {
	case "pass":
		return text
	case "init":
		target := strings.TrimSpace(s.reasoning)
		s.reasoning = ""
		if s.capped || utf8.RuneCountInString(target) < reasoningEchoMinRunes {
			s.state = "pass"
			return text
		}
		s.target = target
		s.state = "hold"
	}
	s.buf += text
	for {
		rest := strings.TrimLeftFunc(s.buf, unicode.IsSpace)
		if rest == "" {
			return ""
		}
		if strings.HasPrefix(rest, s.target) {
			s.stripped++
			s.buf = rest[len(s.target):]
			continue
		}
		if strings.HasPrefix(s.target, rest) {
			return "" // 仍是 target 前缀但未收满：继续等后续分片
		}
		// 分叉：立即转 pass 原样吐出剩余缓冲（若已剥过回显，前导分隔空白不输出）
		s.state = "pass"
		out := s.buf
		if s.stripped > 0 {
			out = rest
		}
		s.buf = ""
		return out
	}
}

func (s *reasoningEchoStripper) end() string {
	if s.stateOrInit() != "hold" {
		return ""
	}
	s.state = "pass"
	out := s.buf
	if s.stripped > 0 {
		out = strings.TrimLeftFunc(out, unicode.IsSpace)
	}
	s.buf = ""
	return out
}

// EffectiveBodyText 返回剥离思考回显后的有效正文（供 continueReader 判「正文是否真为空」：
// 纯回显响应在 StreamHint 上游层剥后是空正文，应与 nonStreamStarvedReasoningOnly 同口径触发饥饿救援）。
func EffectiveBodyText(content, reasoning string) string {
	out, _ := stripReasoningEchoContent(content, reasoning)
	return out
}

// reasoningOf 统一读取思考段字段：上游（Kimi/GLM/MiniMax/MiMo 系与部分中转，见
// reasoning_mirror.go）既可能写 reasoning_content，也可能只写 reasoning。
// 规则：**非空** reasoning_content 优先；为空串或缺失时回落非空 reasoning。
// 两个键同时存在且 reasoning_content 为空串时必须回落 reasoning（否则 Aggregate、
// messageDeltaState、continueReader 会丢思考段，而 normalizeFrame 又承认 alias，
// 造成「判有产出但实际输出为空」的分裂）。都缺失才返回 false。
// 只读不改写原 map，供 Aggregate / StreamHint / messageDeltaState 同源调用。
func reasoningOf(m map[string]any) (string, bool) {
	if s, ok := m["reasoning_content"].(string); ok && s != "" {
		return s, true
	}
	if s, ok := m["reasoning"].(string); ok && s != "" {
		return s, true
	}
	// 两个键都为空/缺失：保留「键存在但为空」的可区分语义（调用方用于判空）。
	if _, ok := m["reasoning_content"].(string); ok {
		return "", true
	}
	s, ok := m["reasoning"].(string)
	return s, ok
}

// ReasoningOf 是 reasoningOf 的导出版本：server 侧续写/饥饿判据与上游聚合、流式出口
// 必须用同一字段优先级（reasoning_content 优先，空则 reasoning），避免两处漂移。
func ReasoningOf(m map[string]any) (string, bool) { return reasoningOf(m) }

// stripReasoningEchoContent 非流式聚合使用：未实际剥到任何回显时逐字节返回原 content（保留首尾空白）。
func stripReasoningEchoContent(content, reasoning string) (string, bool) {
	if content == "" || strings.TrimSpace(reasoning) == "" {
		return content, false
	}
	es := &reasoningEchoStripper{}
	es.reason(reasoning)
	said := es.push(content) + es.end()
	if es.stripped == 0 {
		return content, false
	}
	return said, true
}

// applyReasoningEchoFrame 流式逐帧入口：只改写当前帧的 delta.content（不新增、不删除整帧，
// 空 content 键省略交由 normalizeFrame / StreamHint 首帧窗口处理）。
func applyReasoningEchoFrame(es *reasoningEchoStripper, obj map[string]any) {
	chs, ok := obj["choices"].([]any)
	if !ok || len(chs) != 1 {
		return
	}
	c, ok := chs[0].(map[string]any)
	if c == nil {
		return
	}
	d, _ := c["delta"].(map[string]any)
	fr, _ := c["finish_reason"].(string)
	namedFinish := fr != ""
	hasTools := false
	if d != nil {
		if tcs, ok := d["tool_calls"].([]any); ok && len(tcs) > 0 {
			hasTools = true
		}
	}
	if namedFinish || hasTools {
		// 终态/工具分片帧：先收本帧正文增量，再把仍扣着的缓冲 flush 拼进本帧正文（先于终态到达客户端）
		if d == nil {
			d = map[string]any{}
			c["delta"] = d
		}
		said := ""
		if txt, ok := d["content"].(string); ok && txt != "" {
			said = es.push(txt)
		}
		said += es.end()
		if said != "" {
			d["content"] = said
		} else {
			delete(d, "content")
		}
		return
	}
	if d == nil {
		return
	}
	if rc, ok := d["reasoning_content"].(string); ok && rc != "" {
		es.reason(rc)
	} else if rr, ok := d["reasoning"].(string); ok && rr != "" {
		es.reason(rr)
	}
	if txt, ok := d["content"].(string); ok && txt != "" {
		if said := es.push(txt); said != "" {
			d["content"] = said
		} else {
			delete(d, "content")
		}
	}
}
