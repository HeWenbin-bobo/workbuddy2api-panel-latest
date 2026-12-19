// A-1 面板接线：prompt.token_budget 控件存在、CFG_MAP 映射到 prompt.token_budget、
// 收集（number 字段空 = 不下发；非空 = 数字）。
package panel

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigFormHasTokenBudget(t *testing.T) {
	html, err := os.ReadFile("index.html")
	if err != nil {
		t.Fatal(err)
	}
	body := string(html)
	if !strings.Contains(body, `name="token_budget"`) {
		t.Fatal("index.html 缺少 prompt.token_budget 控件 name=\"token_budget\"")
	}
	if !strings.Contains(body, `name="token_budget" type="number" min="0"`) {
		t.Error("token_budget 应为 number 输入（min=0）")
	}
}

func TestAppJSTokenBudgetMapping(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; token_budget mapping test skipped")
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
vm.runInContext(src.slice(start, end) + '\nthis.CFG_MAP = CFG_MAP;', ctx);
assert.deepEqual(ctx.CFG_MAP.token_budget, ['prompt', 'token_budget'], 'token_budget 映射错误');
console.log('token_budget mapping passed');`
	path := filepath.Join(t.TempDir(), "tokenbudgetcfg.cjs")
	if err := os.WriteFile(path, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, path, "app.js").CombinedOutput(); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
}

// TestAppJSCollectConfigTokenBudget collectConfig：number 字段空 = 不下发；填 50000 = 数字。
func TestAppJSCollectConfigTokenBudget(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; collectConfig token_budget test skipped")
	}
	script := `const fs = require('fs');
const vm = require('vm');
const assert = require('assert');
const src = fs.readFileSync(process.argv[2], 'utf8');
const start = src.indexOf('const CFG_MAP');
const end = src.indexOf('/* Go 时长字段即时校验');
if (start < 0 || end < 0 || end < start) throw new Error('collectConfig region not found');
const mk = v => ({ type: 'number', value: v });
const cfgForm = { elements: { token_budget: mk('50000'), keep_recent_rounds: mk('') } };
const ctx = {
  Date, Number, String, Math, Map, Array, Object, isNaN, URLSearchParams, Set,
  document: { getElementById: id => (id === 'cfgForm' ? cfgForm : null) },
  $: id => (id === 'cfgForm' ? cfgForm : null),
};
vm.createContext(ctx);
vm.runInContext("'use strict';\n" + src.slice(start, end) + '\nthis.collectConfig = collectConfig;', ctx);
const out = ctx.collectConfig();
assert.strictEqual(out.prompt.token_budget, 50000, 'token_budget 应收集为数字 50000');
assert.ok(!Object.prototype.hasOwnProperty.call(out.prompt, 'keep_recent_rounds'), '空 number 不应下发');
cfgForm.elements.token_budget.value = '';
const out2 = ctx.collectConfig();
assert.ok(!out2.prompt || !Object.prototype.hasOwnProperty.call(out2.prompt, 'token_budget'), '空 token_budget 不应下发');
console.log('collectConfig token_budget passed');`
	path := filepath.Join(t.TempDir(), "tokenbudgetcollect.cjs")
	if err := os.WriteFile(path, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, path, "app.js").CombinedOutput(); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
}
