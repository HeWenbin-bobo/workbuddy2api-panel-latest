package main

import "testing"

// TestDeviceTokenMaxAgeConfigSemantics 钉住 device_token_max_age 五段链路配置语义：
// 缺键/空串归 "0"（关闭）；合法 duration 保留且可解析；负值/垃圾字符串拒绝加载与保存；
// env WB2A_DEVICE_TOKEN_MAX_AGE 生效且列入 EnvironmentManagedFields；不在 restartRequiredFields 里。
func TestDeviceTokenMaxAgeConfigSemantics(t *testing.T) {
	c, err := ParseConfig([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Upstream.DeviceTokenMaxAge != "0" {
		t.Fatalf("默认 DeviceTokenMaxAge=%q want \"0\"", c.Upstream.DeviceTokenMaxAge)
	}
	for _, tc := range []struct {
		raw   string
		norm  string
		isErr bool
	}{
		{`{"upstream":{"device_token_max_age":"5m"}}`, "5m", false},
		{`{"upstream":{"device_token_max_age":""}}`, "0", false},
		{`{"upstream":{"device_token_max_age":"0s"}}`, "0", false},
		{`{"upstream":{"device_token_max_age":"-5m"}}`, "", true},
		{`{"upstream":{"device_token_max_age":"abc"}}`, "", true},
	} {
		got, err := ParseConfig([]byte(tc.raw))
		if (err != nil) != tc.isErr {
			t.Fatalf("%s: err=%v want isErr=%v", tc.raw, err, tc.isErr)
		}
		if !tc.isErr && got.Upstream.DeviceTokenMaxAge != tc.norm {
			t.Fatalf("%s: normalized=%q want %q", tc.raw, got.Upstream.DeviceTokenMaxAge, tc.norm)
		}
	}
	if deviceTokenMaxAgeDur("5m").Minutes() != 5 || deviceTokenMaxAgeDur("0") != 0 {
		t.Fatal("deviceTokenMaxAgeDur 解析错误")
	}
	t.Setenv("WB2A_DEVICE_TOKEN_MAX_AGE", "6m")
	envC := Default()
	applyEnv(envC)
	if envC.Upstream.DeviceTokenMaxAge != "6m" {
		t.Fatalf("applyEnv WB2A_DEVICE_TOKEN_MAX_AGE 未生效: %q", envC.Upstream.DeviceTokenMaxAge)
	}
	found := false
	for _, f := range envC.EnvironmentManagedFields() {
		if f == "upstream.device_token_max_age" {
			found = true
		}
	}
	if !found {
		t.Fatal("EnvironmentManagedFields 未包含 upstream.device_token_max_age（面板未标环境托管禁用）")
	}
	next := Default()
	next.Upstream.DeviceTokenMaxAge = "5m"
	for _, f := range restartRequiredFields(Default(), next) {
		if f == "upstream.device_token_max_age" {
			t.Fatal("device_token_max_age 是热生效键，不应出现在 restartRequiredFields")
		}
	}
}
