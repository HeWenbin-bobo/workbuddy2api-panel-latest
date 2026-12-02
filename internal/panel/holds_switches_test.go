// holds_switches_test.go 两道域级连坐闸的开关与时长必须真的接进配置表单：
// 表单控件存在、CFG_MAP 映射到 upstream.* 键、回填与收集走同一条通路。
//
// 为什么值得一测：面板配置是「控件 → CFG_MAP → 提交 JSON → 后端消费」四段链路，
// 少任何一段都表现为「保存了但没反应」——Go 侧测试全绿而功能在界面上不存在
// （本仓踩过同类静默回归，见踩坑 1/2）。
package panel

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigFormHasHoldSwitches(t *testing.T) {
	html, err := os.ReadFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	body := string(html)
	for _, want := range []string{
		`name="auth_hold_enabled"`,
		`name="restriction_hold_enabled"`,
		`name="restriction_hold_seconds"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("index.html 缺少配置控件 %s（面板无法改这两个开关）", want)
		}
	}
	// 开关必须是 checkbox（与其余布尔配置同形），时长必须是 number。
	if !strings.Contains(body, `type="checkbox" name="auth_hold_enabled"`) {
		t.Error("auth_hold_enabled 应为 checkbox")
	}
	if !strings.Contains(body, `type="checkbox" name="restriction_hold_enabled"`) {
		t.Error("restriction_hold_enabled 应为 checkbox")
	}
	if !strings.Contains(body, `type="number" min="0" placeholder="1800"`) {
		t.Error("restriction_hold_seconds 应为 number（0 = 只停手不暂停）")
	}
}

func TestAppJSHoldConfigMapping(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; hold config mapping test skipped")
	}
	script := `const fs = require('fs');
const vm = require('vm');
const assert = require('assert');
const src = fs.readFileSync(process.argv[2], 'utf8');
const start = src.indexOf('const CFG_MAP = {');
const end = src.indexOf('function dig(');
assert.ok(start >= 0 && end > start, 'CFG_MAP not found');
const ctx = { Object, Set };
vm.createContext(ctx);
vm.runInContext(src.slice(start, end) + '\nthis.CFG_MAP = CFG_MAP; this.CLEARABLE = CLEARABLE_CFG;', ctx);
const m = ctx.CFG_MAP;
assert.deepEqual(m.auth_hold_enabled, ['upstream', 'auth_hold_enabled'], 'auth_hold_enabled 映射错误');
assert.deepEqual(m.restriction_hold_enabled, ['upstream', 'restriction_hold_enabled'], 'restriction_hold_enabled 映射错误');
assert.deepEqual(m.restriction_hold_seconds, ['upstream', 'restriction_hold_seconds'], 'restriction_hold_seconds 映射错误');
console.log('hold config mapping passed');`
	path := filepath.Join(t.TempDir(), "holdcfg.cjs")
	if err := os.WriteFile(path, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, path, "app.js").CombinedOutput(); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
}
