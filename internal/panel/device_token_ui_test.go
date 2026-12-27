package panel

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDeviceTokenSettingsUIWiring 上游只提供了设备令牌 REST API 未接前端：
// 面板「上游与高级」须有 4 个非密钥配置控件、CFG_MAP 映射、状态卡与按号来源查询入口。
func TestDeviceTokenSettingsUIWiring(t *testing.T) {
	html, err := os.ReadFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	h := string(html)
	for _, name := range []string{"device_token_file", "device_token_intl", "device_token_sdk_dir", "device_token_node"} {
		if !strings.Contains(h, `name="`+name+`"`) {
			t.Errorf("index.html 缺少控件 name=%q", name)
		}
	}
	for _, id := range []string{"dtStatusBox", "btnDtRefreshCache", "btnDtReload", "dtPushToken", "btnDtPush", "btnDtClearPush", "dtCheckUID", "btnDtCheckUID", "dtCheckResult"} {
		if !strings.Contains(h, `id="`+id+`"`) {
			t.Errorf("index.html 缺少状态卡元素 id=%q", id)
		}
	}
}

func TestAppJSDeviceTokenConfigMapping(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; device_token mapping test skipped")
	}
	script := `const fs = require('fs');
const vm = require('vm');
const assert = require('assert');
const src = fs.readFileSync(process.argv[2], 'utf8');
const start = src.indexOf('const CFG_MAP');
const end = src.indexOf('/* Go 时长字段即时校验');
if (start < 0 || end < 0 || end < start) throw new Error('collectConfig region not found');
const mk = v => ({ type: 'text', value: v });
const cfgForm = { elements: {
  device_token_file: mk('  /data/dt-pool  '),
  device_token_sdk_dir: mk(''),
  device_token_node: mk('/usr/bin/node'),
  device_token_intl: { type: 'checkbox', checked: true },
} };
const ctx = {
  Date, Number, String, Math, Map, Array, Object, isNaN, URLSearchParams, Set,
  document: { getElementById: id => (id === 'cfgForm' ? cfgForm : null) },
  $: id => (id === 'cfgForm' ? cfgForm : null),
};
vm.createContext(ctx);
vm.runInContext("'use strict';\n" + src.slice(start, end) + '\nthis.collectConfig = collectConfig;', ctx);
const out = ctx.collectConfig();
assert.strictEqual(out.upstream.device_token_file, '/data/dt-pool', 'device_token_file 应 trim 收集');
assert.strictEqual(out.upstream.device_token_sdk_dir, '', 'device_token_sdk_dir 在 CLEARABLE_CFG 中空串应显式下发以关闭供给器');
assert.strictEqual(out.upstream.device_token_node, '/usr/bin/node');
assert.strictEqual(out.upstream.device_token_intl, true);
console.log('device_token mapping passed');`
	p := filepath.Join(t.TempDir(), "dtcfg.cjs")
	if err := os.WriteFile(p, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, p, "app.js").CombinedOutput(); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
}
