package main

import (
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// TestDeviceTokenMaxLenConfigSemantics 钉住 device_token_max_len 五段链路中的配置语义：
// 缺键/0 → 默认 131072；合法值保留；越界报错；环境变量 WB2A_DEVICE_TOKEN_MAX_LEN 生效且列入 EnvironmentManagedFields。
func TestDeviceTokenMaxLenConfigSemantics(t *testing.T) {
	c, err := ParseConfig([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Upstream.DeviceTokenMaxLen != upstream.DefaultDeviceTokenMaxLen {
		t.Fatalf("默认 DeviceTokenMaxLen=%d want %d", c.Upstream.DeviceTokenMaxLen, upstream.DefaultDeviceTokenMaxLen)
	}
	for _, tc := range []struct {
		in      string
		want    int
		wantErr bool
	}{
		{`{"upstream":{"device_token_max_len":0}}`, upstream.DefaultDeviceTokenMaxLen, false},
		{`{"upstream":{"device_token_max_len":32768}}`, 32768, false},
		{`{"upstream":{"device_token_max_len":512}}`, 0, true},
		{`{"upstream":{"device_token_max_len":2097152}}`, 0, true},
		{`{"upstream":{"device_token_max_len":-1}}`, 0, true},
	} {
		got, err := ParseConfig([]byte(tc.in))
		if tc.wantErr {
			if err == nil {
				t.Errorf("%s 应报错", tc.in)
			}
			continue
		}
		if err != nil || got.Upstream.DeviceTokenMaxLen != tc.want {
			t.Errorf("%s got=%v err=%v want %d", tc.in, got, err, tc.want)
		}
	}

	t.Setenv("WB2A_DEVICE_TOKEN_MAX_LEN", "40960")
	envC := Default()
	applyEnv(envC)
	if envC.Upstream.DeviceTokenMaxLen != 40960 {
		t.Fatalf("applyEnv 下 WB2A_DEVICE_TOKEN_MAX_LEN 未生效: %d", envC.Upstream.DeviceTokenMaxLen)
	}
	found := false
	for _, f := range envC.EnvironmentManagedFields() {
		if f == "upstream.device_token_max_len" {
			found = true
		}
	}
	if !found {
		t.Fatal("EnvironmentManagedFields 未包含 upstream.device_token_max_len（面板未标环境托管禁用）")
	}
}
