package main

import (
	"slices"
	"testing"
)

// TestDeviceTokenFieldsHotReloadNotRestartRequired 设备令牌 5 个配置键均在 saveConfig 热生效
// （SetDeviceTokenConfig / ConfigureDeviceTokenFeeder / InvalidateDeviceTokenCaches），
// 不得在 restartRequiredFields 里要求重启，否则界面提示与实际行为不一致。
func TestDeviceTokenFieldsHotReloadNotRestartRequired(t *testing.T) {
	cur := Default()
	next := Default()
	next.Upstream.DeviceToken = "v3:changed-static"
	next.Upstream.DeviceTokenFile = "/tmp/dt-dir"
	next.Upstream.DeviceTokenIntl = !cur.Upstream.DeviceTokenIntl
	next.Upstream.DeviceTokenSDKDir = "/tmp/sdk"
	next.Upstream.DeviceTokenNode = "node"

	fields := restartRequiredFields(cur, next)
	for _, f := range []string{
		"upstream.device_token",
		"upstream.device_token_file",
		"upstream.device_token_intl",
		"upstream.device_token_sdk_dir",
		"upstream.device_token_node",
	} {
		if slices.Contains(fields, f) {
			t.Errorf("%s 已热生效（saveConfig 调 SetDeviceTokenConfig/ConfigureDeviceTokenFeeder），不应列入 restartRequiredFields: %v", f, fields)
		}
	}
}
