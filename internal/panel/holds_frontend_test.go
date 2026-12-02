// holds_frontend_test.go 面板「派发暂停」卡片的渲染与接线：
// renderHolds 在无暂停时隐藏整卡、有暂停时渲染域/类型/剩余时间/恢复按钮；
// loadOverview 必须把 overview 的 holds 交给 renderHolds（少这一行卡片永远是空的）。
package panel

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAppJSRenderHolds(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; holds render test skipped")
	}
	script := `const fs = require('fs');
const vm = require('vm');
const assert = require('assert');
const src = fs.readFileSync(process.argv[2], 'utf8');
const start = src.indexOf('function renderHolds(');
const end = src.indexOf('function displayVersion(');
assert.ok(start >= 0 && end > start, 'renderHolds not found');
const host = { holdsBox: { hidden: true }, holdsNote: { textContent: '' }, holdsBody: { innerHTML: '' } };
const ctx = {
  Object, Array, String, RegExp, Number,
  $: id => host[id],
  setHTML: (el, html) => { el.innerHTML = html; },
  esc: s => String(s == null ? '' : s),
  dur: sec => sec + 's',
  fmtLocalDateTime: ms => 'T(' + ms + ')',
};
vm.createContext(ctx);
vm.runInContext(src.slice(start, end) + '\nthis.renderHolds = renderHolds;', ctx);

// ① 无暂停（null）→ 整卡隐藏，不留空表
ctx.renderHolds(null);
assert.equal(host.holdsBox.hidden, true, '无暂停时卡片应隐藏');
assert.equal(host.holdsNote.textContent, '');

// ② 两类闸各一行：类型标签、连续次数、解除时间、剩余时长、恢复按钮（带 realm/kind）
ctx.renderHolds([
  { realm: 'cn', kind: 'gateway401', label: '401 连坐', until: '2026-12-02T12:00:00+08:00', remaining_sec: 3599, streak: 2 },
  { realm: 'global', kind: 'restriction', label: '11140 风控连坐', until: '2026-12-02T11:00:00+08:00', remaining_sec: 60, streak: 1 },
]);
assert.equal(host.holdsBox.hidden, false, '有暂停时卡片应显示');
const html = host.holdsBody.innerHTML;
assert.ok(html.includes('401 连坐') && html.includes('11140 风控连坐'), html);
assert.ok(html.includes('国内版') && html.includes('国际版'), html);
assert.ok(html.includes('2 次') && html.includes('1 次'), html);
assert.ok(html.includes('3599s'), '剩余时长应经 dur() 渲染: ' + html);
assert.ok(html.includes('data-hrealm="cn"') && html.includes('data-hkind="gateway401"'), html);
assert.ok(html.includes('data-hrealm="global"') && html.includes('data-hkind="restriction"'), html);
assert.ok(html.includes('恢复派发'), html);
assert.equal(host.holdsNote.textContent, '2 个域暂停派发');

// ③ 零值/缺 until → 破折号，不显示 0001-01-01
ctx.renderHolds([{ realm: 'cn', kind: 'gateway401', until: '0001-01-01T00:00:00Z', remaining_sec: 5 }]);
assert.ok(!host.holdsBody.innerHTML.includes('0001'), '零值时间不得直接显示');
console.log('holds render passed');`
	path := filepath.Join(t.TempDir(), "holdsrender.cjs")
	if err := os.WriteFile(path, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, path, "app.js").CombinedOutput(); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
}

func TestAppJSOverviewWiresHolds(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; overview holds wiring test skipped")
	}
	script := `const fs = require('fs');
const vm = require('vm');
const assert = require('assert');
const src = fs.readFileSync(process.argv[2], 'utf8');
const start = src.indexOf("let overviewSig = ''");
const end = src.indexOf("$('accBody').addEventListener");
assert.ok(start >= 0 && end > start, 'overviewSig declaration not found');
assert.ok(src.slice(start, end).includes('async function loadOverview('), 'slice missed loadOverview');
const inert = new Proxy(function () {}, {
  get(t, k) { if (k === Symbol.toPrimitive) return () => ''; return inert; },
  set() { return true; }, apply() { return inert; },
});
let painted = null;
const fake = { version: 'v-test', total: 2, healthy: 2, cooling: 0, disabled: 0, sticky_sessions: 0,
  redis_mode: 'memory', in_flight_full: 0, uptime_sec: 60, accounts: [], model_locks: [],
  holds: [{ realm: 'cn', kind: 'gateway401', label: '401 连坐', remaining_sec: 60, streak: 1 }] };
const ctx = { Math, Object, Array, JSON, Number, String,
  api: async () => fake, $: () => inert, toast: () => {},
  renderAccounts: () => {}, renderModelLocks: () => {},
  renderExpirySnapshot: () => {},
  renderHolds: v => { painted = v; } };
vm.createContext(ctx);
vm.runInContext(src.slice(start, end) + '\nthis.loadOverview = loadOverview;', ctx);
(async () => {
  await ctx.loadOverview(true);
  assert.ok(Array.isArray(painted) && painted[0].kind === 'gateway401',
    'overview 的 holds 必须交给 renderHolds，得到 ' + JSON.stringify(painted));
  process.stdout.write('overview holds wiring passed\n');
})().catch(e => { console.error(e); process.exit(1); });`
	path := filepath.Join(t.TempDir(), "holdswire.cjs")
	if err := os.WriteFile(path, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, path, "app.js").CombinedOutput(); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
}
