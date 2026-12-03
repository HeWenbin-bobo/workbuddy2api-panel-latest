// security_test.go 2026-12-03 安全审查的两条修复：
//  1. 配置回显脱敏（M2）：秘密字段不原样吐给面板，且「保存时回传占位符」不丢原值；
//  2. 弱密钥 + 非回环监听拒绝启动（H2）：示例配置 test_key 叠加 0.0.0.0 不再只是 WARN。
package main

import (
	"testing"
)

// 脱敏只动秘密字段，api_key 保持可编辑（面板要用它改 key）。
func TestRedactConfigSecrets(t *testing.T) {
	c := Default()
	c.Upstash.Token = "redis-secret"
	c.Alerting.Secret = "webhook-secret"
	c.Upstream.DeviceToken = "device-secret"
	c.Features.ThreeDTempTokens = map[string]string{"u1": "ck_secret", "u2": ""}
	c.APIKey = "sk-keepme"

	redactConfigSecrets(c)

	if c.Upstash.Token != redactedPlaceholder {
		t.Errorf("upstash.token 未脱敏: %q", c.Upstash.Token)
	}
	if c.Alerting.Secret != redactedPlaceholder {
		t.Errorf("alerting.secret 未脱敏: %q", c.Alerting.Secret)
	}
	if c.Upstream.DeviceToken != redactedPlaceholder {
		t.Errorf("device_token 未脱敏: %q", c.Upstream.DeviceToken)
	}
	if c.Features.ThreeDTempTokens["u1"] != redactedPlaceholder {
		t.Errorf("three_d_temp_tokens[u1] 未脱敏: %q", c.Features.ThreeDTempTokens["u1"])
	}
	// 空值保持空（不把「没配」变成「配了个占位符」）。
	if c.Features.ThreeDTempTokens["u2"] != "" {
		t.Errorf("空凭证不该被填成占位符: %q", c.Features.ThreeDTempTokens["u2"])
	}
	if c.APIKey != "sk-keepme" {
		t.Errorf("api_key 必须保持原值（面板要能编辑）: %q", c.APIKey)
	}
}

// 回传占位符 = 没改 → 保留磁盘原值；填新值 → 用新值；清空 → 尊重清空。
func TestRestoreRedactedSecrets(t *testing.T) {
	onDisk := Default()
	onDisk.Upstash.Token = "real-redis"
	onDisk.Alerting.Secret = "real-secret"
	onDisk.Upstream.DeviceToken = "real-device"

	in := Default()
	in.Upstash.Token = redactedPlaceholder // 没改
	in.Alerting.Secret = "new-secret"      // 改了
	in.Upstream.DeviceToken = ""           // 显式清空
	restoreRedactedSecrets(in, onDisk)

	if in.Upstash.Token != "real-redis" {
		t.Errorf("回传占位符应保留原值，得到 %q", in.Upstash.Token)
	}
	if in.Alerting.Secret != "new-secret" {
		t.Errorf("填了新值应保留新值，得到 %q", in.Alerting.Secret)
	}
	if in.Upstream.DeviceToken != "" {
		t.Errorf("显式清空应保持空，得到 %q", in.Upstream.DeviceToken)
	}
}

// 落盘 map 也要还原：只在结构体上还原会让文件里留下占位符，重启即真丢秘密。
func TestRestoreRedactedInMap(t *testing.T) {
	merged := map[string]any{
		"upstash":  map[string]any{"token": redactedPlaceholder},
		"alerting": map[string]any{"secret": "typed-by-user"},
		"features": map[string]any{
			"three_d_temp_tokens": map[string]any{"u1": redactedPlaceholder, "u2": "kept"},
		},
	}
	cfg := Default()
	cfg.Upstash.Token = "real-redis"
	cfg.Alerting.Secret = "ignored"
	cfg.Features.ThreeDTempTokens = map[string]string{"u1": "ck_real", "u2": "ignored"}

	restoreRedactedInMap(merged, cfg)

	if got := merged["upstash"].(map[string]any)["token"]; got != "real-redis" {
		t.Errorf("map 里占位符未还原: %v", got)
	}
	if got := merged["alerting"].(map[string]any)["secret"]; got != "typed-by-user" {
		t.Errorf("用户填的值不该被覆盖: %v", got)
	}
	toks := merged["features"].(map[string]any)["three_d_temp_tokens"].(map[string]any)
	if toks["u1"] != "ck_real" {
		t.Errorf("3D 凭证占位符未还原: %v", toks["u1"])
	}
	if toks["u2"] != "kept" {
		t.Errorf("非占位符不该被改: %v", toks["u2"])
	}
}

// 弱密钥/空密钥 + 非回环监听必须被判为不安全（H2 的判据本身）。
func TestInsecureKeyWarningBlocksStartup(t *testing.T) {
	cases := []struct {
		listen, key string
		wantWarn    bool
	}{
		{"127.0.0.1:7863", "test_key", false}, // 只听回环：不打扰
		{"127.0.0.1:7863", "", false},
		{"0.0.0.0:7863", "test_key", true}, // 示例配置 + compose 默认 = 该拦
		{"0.0.0.0:7863", "", true},         // 完全不鉴权
		{"0.0.0.0:7863", "sk-random-real", false},
		{":7863", "test_key", true}, // 空 host = 所有网卡
	}
	for _, c := range cases {
		got := insecureKeyWarning(c.listen, c.key) != ""
		if got != c.wantWarn {
			t.Errorf("insecureKeyWarning(%q,%q)=%v want %v", c.listen, c.key, got, c.wantWarn)
		}
	}
}
