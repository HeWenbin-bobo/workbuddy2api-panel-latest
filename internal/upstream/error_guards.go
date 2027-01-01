// error_guards.go 错误分类与传输异常的窄判据护栏（判据单一实现，供 Classify / refresh / 大包探针共用）。
package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"syscall"
)

// IsBadSignatureBody 报告是否为「推理签名不匹配 / 签名无效」拒绝（11159 家族）。
//
// 真机形态（MIT 参考 magpie-community/plugins 与 BargainProxy BP-380 交叉取证）：
//   - 裸 code 11159：Invalid `signature` in `thinking` block. The block is bound to a different conversation
//   - 11133 外壳包裹：thinking_signature_invalid: replay the original thinking block and signature unchanged
//   - error 信封：{"error":{"code":"400001","internal_code":"11159",...}}（internal_code 非 code 键）
//
// 判据严格：只认精确业务码 11159（code 或 internal_code 键）或上述精确短语，绝不裸子串匹配数字 11159。
func IsBadSignatureBody(body string) bool {
	if hasBusinessCode(body, "11159") || jsonCodeFieldEquals(body, "internal_code", "11159") {
		return true
	}
	lower := strings.ToLower(body)
	return strings.Contains(lower, "thinking_signature_invalid") ||
		strings.Contains(lower, "invalid `signature` in `thinking`") ||
		strings.Contains(lower, "block is bound to a different conversation") && strings.Contains(lower, "signature")
}

// jsonCodeFieldEquals 在 JSON 任意层级对象里查找指定键名（如 internal_code），值字符串化后精确等于 want。
func jsonCodeFieldEquals(body, key, want string) bool {
	var v any
	if json.Unmarshal([]byte(body), &v) != nil {
		return false
	}
	var walk func(x any) bool
	walk = func(x any) bool {
		switch t := x.(type) {
		case map[string]any:
			if raw, ok := t[key]; ok {
				switch rv := raw.(type) {
				case string:
					if strings.TrimSpace(rv) == want {
						return true
					}
				case float64:
					if int64(rv) == 11159 && rv == float64(int64(rv)) {
						return true
					}
				}
			}
			for _, val := range t {
				if walk(val) {
					return true
				}
			}
		case []any:
			for _, item := range t {
				if walk(item) {
					return true
				}
			}
		}
		return false
	}
	return walk(v)
}

// refreshDeadPhrases 只在 refresh 端点失败响应上认定的死会话高置信措辞（hub PR #282 / 10dffc26，MIT）。
// 刻意不含最泛的 "invalid session" / "session inactive" 短词，避免误伤带上下文措辞的普通 400。
var refreshDeadPhrases = []string{
	"refresh token expired",
	"refresh_token_expired",
	"refresh token is expired",
	"refresh token invalid",
	"invalid refresh token",
	"refresh token not found",
	"refresh token revoked",
	"refresh_token_invalid",
	"session is not active",
	"session expired",
	"offline user session not found",
}

// classifyRefreshFailure 仅在 doRefresh 出口调用：把 refresh 端点明确「刷新票据/会话已死」的业务拒绝
// 从 ErrClient 升级为 ErrSessionDead，供保活 MarkRenewDead / 预刷新 SessionDeadButUsable 走既有路径。
// 安全边界：不动 chat 的 Classify；排除频控（IsRefreshThrottled）、429、5xx 与网关 HTML 401。
func classifyRefreshFailure(err error) error {
	if err == nil {
		return nil
	}
	var ue *Error
	if !errors.As(err, &ue) {
		return err
	}
	if ue.Kind == ErrSessionDead || IsRefreshThrottled(err) {
		return err
	}
	// 业务拒绝形态：HTTP 400/401 或 HTTP 200 信封 code!=0（doJSONRaw 对 env.Code!=0 记 Status=200）。
	isBusinessRej := ue.Status == 400 || ue.Status == 401 || (ue.Status >= 200 && ue.Status < 300)
	if !isBusinessRej {
		return err
	}
	low := strings.ToLower(ue.RawBody() + "\n" + ue.Msg)
	for _, p := range refreshDeadPhrases {
		if strings.Contains(low, p) {
			return &Error{Kind: ErrSessionDead, Status: ue.Status, Code: ue.Code, Msg: ue.Msg, Raw: ue.Raw, RetryAfter: ue.RetryAfter}
		}
	}
	return err
}

// isEdgeResetTransportErr 首字节前「连接被重置 / 管道断裂 / 提前 EOF」类传输失败判定（排除超时与主动取消）。
// 用于识别 APISIX 边缘对 >2 MiB 请求不等读完直接 TCP RST（线上表现与普通网络抖动同形）。
func isEdgeResetTransportErr(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return false
	}
	if errors.Is(err, net.ErrClosed) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ECONNABORTED) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	low := strings.ToLower(err.Error())
	for _, m := range []string{"connection reset", "econnreset", "broken pipe", "epipe", "connection aborted", "unexpected eof", "eof", "use of closed network connection", "server closed idle connection"} {
		if strings.Contains(low, m) {
			return true
		}
	}
	return false
}

// isBareQueueEnvelope 识别「缺数字业务码、只有 i18n key 文案」的 HTTP 429 排队信封。
//
// 严格条件（防把正文提及 queue.waiting 的正常错误误判成排队，不罚号反而白丢真实限流信号）：
//   - 仅 HTTP 429，且 JSON 顶层非空 code 字段不存在或为 0（非零业务码交既有精确判据）；
//   - msg / message / error.message / error.msg 字段字符串精确等于枚举值（绝不子串 Contains）。
func isBareQueueEnvelope(status int, body string) bool {
	if status != 429 || len(body) == 0 || len(body) > 64<<10 {
		return false
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil || m == nil {
		return false
	}
	switch v := m["code"].(type) {
	case nil:
		// 缺 code 允许继续
	case float64:
		if v != 0 {
			return false
		}
	case string:
		if strings.TrimSpace(v) != "" && strings.TrimSpace(v) != "0" {
			return false
		}
	default:
		// code 为布尔/数组/对象等非空结构时不是「无 code 的裸排队信封」
		return false
	}
	msgs := []string{}
	for _, k := range []string{"msg", "message"} {
		if s, ok := m[k].(string); ok {
			msgs = append(msgs, strings.TrimSpace(s))
		}
	}
	if em, ok := m["error"].(map[string]any); ok {
		for _, k := range []string{"msg", "message"} {
			if s, ok := em[k].(string); ok {
				msgs = append(msgs, strings.TrimSpace(s))
			}
		}
	}
	allowed := map[string]bool{
		"queue.waiting.title":               true,
		"queue.full.title":                  true,
		"WorkBuddy: queue.waiting.title":    true,
		"WorkBuddy: queue.full.title":       true,
		"WorkBuddy AI: queue.waiting.title": true,
		"WorkBuddy AI: queue.full.title":    true,
	}
	for _, s := range msgs {
		if allowed[s] {
			return true
		}
	}
	return false
}
