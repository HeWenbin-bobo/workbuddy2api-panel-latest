package upstream

import (
	"strconv"
	"testing"
	"time"
)

// TestParseRateResetStructuredAndZones 对照 ithtelab/workbuddy-manager PR #647（0120 补丁）：
// 上游部分版本的限流答复不再走固定文案，而是只给结构化 resetAt / reset_at / resetAtMs /
// reset_at_ms（epoch 秒/毫秒，含 errorCode 别名嵌套），或英文 reset at 文案带裸 UTC /
// (UTC+8) / UTC-5 / UTC+08:30 / GMT 时区后缀。这些此前一律解析失败 → 6004 只能落到
// 有界退避的模型冷却（600s 起翻倍），在上游真正恢复前反复撞 429 或冷却过久。
func TestParseRateResetStructuredAndZones(t *testing.T) {
	base := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	epochSec := base.Unix()
	epochMs := base.UnixMilli()
	epochSecStr, epochMsStr := strconv.FormatInt(epochSec, 10), strconv.FormatInt(epochMs, 10)

	cases := []struct {
		name string
		body string
		want time.Time
	}{
		{"resetAt_秒", `{"code":6004,"msg":"rate limited","resetAt":` + epochSecStr + `}`, base},
		{"reset_at_字符串秒", `{"code":6004,"msg":"rate limited","reset_at":"` + epochSecStr + `"}`, base},
		{"resetAtMs_毫秒", `{"code":6004,"resetAtMs":` + epochMsStr + `}`, base},
		{"reset_at_ms_毫秒字符串", `{"code":6004,"reset_at_ms":"` + epochMsStr + `"}`, base},
		{"嵌套_error_内_resetAt", `{"code":6004,"error":{"code":6004,"resetAt":` + epochSecStr + `}}`, base},
		{"errorCode_别名_嵌套_reset_at", `{"errorCode":6004,"data":{"reset_at":` + epochSecStr + `}}`, base},
		{"英文_裸UTC后缀", `{"code":6004,"msg":"Your rate limit will reset at 2026-06-01 12:00:00 UTC"}`, base},
		{"英文_括号UTC加8", `{"code":6004,"msg":"will reset at 2026-06-01 20:00:00 (UTC+8)"}`, base},
		{"英文_UTC负5", `{"code":6004,"msg":"will reset at 2026-06-01 07:00:00 UTC-5"}`, base},
		{"英文_UTC加半时区", `{"code":6004,"msg":"will reset at 2026-06-01 17:30:00 UTC+5:30"}`, base},
		{"英文_GMT", `{"code":6004,"msg":"will reset at 2026-06-01 12:00:00 GMT"}`, base},
		{"中文_带括号UTC8", `{"code":6004,"msg":"使用量已超出频率限制，将在 2026-06-01 20:00:00 (UTC+8) 重置"}`, base},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseRateReset(tc.body)
			if !ok {
				t.Fatalf("ParseRateReset 解析失败 body=%s", tc.body)
			}
			if !got.Equal(tc.want) {
				t.Fatalf("ParseRateReset=%v want %v（body=%s）", got.UTC().Format(time.RFC3339), tc.want.Format(time.RFC3339), tc.body)
			}
		})
	}
}

// TestParseRateResetRejectsInvalidStructured resetAt 的非法值（0、负数、过短数字、超 24h
// 的脏值）绝不能当成有效恢复时刻，否则会把账号模型锁到荒谬未来或干脆当 0 冷却。
func TestParseRateResetRejectsInvalidStructured(t *testing.T) {
	for _, body := range []string{
		`{"code":6004,"resetAt":0}`,
		`{"code":6004,"resetAt":-1}`,
		`{"code":6004,"resetAt":"123"}`,
		`{"code":6004,"resetAt":12}`,
		`{"code":6004,"resetAt":""}`,
		`{"code":6004,"resetAt":null}`,
		`{"code":6004,"resetAt":{}}`,
		`{"code":6004,"resetAt":4102444800000}`,   // 2100 年：脏值不能当恢复时刻
		`{"code":6004,"msg":"too many requests"}`, // 无 reset 信息
	} {
		if got, ok := ParseRateReset(body); ok {
			t.Errorf("非法/缺失 resetAt 应返回 false，却返回 %v（body=%s）", got, body)
		}
	}
}
