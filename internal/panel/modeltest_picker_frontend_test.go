package panel

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestAppJSModelTestPickerInsertsIntoParent 「模型与档位」页行内「测」按钮弹出的
// 账号选择框必须插在按钮所在的容器里（btn.parentNode），不能直接 cell.insertBefore
// 到 td：btn 包在 <div style="margin-top:4px"> 里，不是 td 的直接子节点，旧写法
// 抛 NotFoundError，点「测」没反应（issue #334 回归，2026-12-21 浏览器冒烟抓到）。
// 用最小 DOM 桩复现「btn 不是 cell 子节点」的真实结构：insertBefore 只接受直接子节点。
func TestAppJSModelTestPickerInsertsIntoParent(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; model test picker test skipped")
	}
	script := `const fs = require('fs');
const vm = require('vm');
const assert = require('assert');
const src = fs.readFileSync(process.argv[2], 'utf8');
const start = src.indexOf("// 行内「测」（issue #334）");
const end = src.indexOf('function resetModelFilter');
assert(start >= 0 && end > start, 'model test picker block not found');
// 最小 DOM：每个节点记录 children/parentNode；insertBefore 要求 ref 是直接子节点（与真实 DOM 同）。
function node(tag) {
  const n = { tag, children: [], parentNode: null, style: {}, dataset: {}, listeners: {}, _html: '',
    setAttribute(k, v) { this['attr:' + k] = v; }, addEventListener(t, fn) { (this.listeners[t] = this.listeners[t] || []).push(fn); },
    querySelector(sel) {
      if (sel === 'select') return n.sel;
      if (sel === '[data-cancel]') return n.cancel;
      if (sel === '[data-go]') return n.go;
      return null;
    },
    get innerHTML() { return this._html; }, set innerHTML(v) { this._html = v; },
    appendChild(c) { c.parentNode = this; this.children.push(c); return c; },
    insertBefore(c, ref) {
      if (ref.parentNode !== this) { const e = new Error('NotFoundError: insertBefore ref is not a child'); e.name = 'NotFoundError'; throw e; }
      c.parentNode = this; this.children.splice(this.children.indexOf(ref), 0, c); return c;
    },
    remove() { if (this.parentNode && this.parentNode.children) { const i = this.parentNode.children.indexOf(this); if (i >= 0) this.parentNode.children.splice(i, 1); } this.parentNode = null; },
  };
  return n;
}
const td = node('td'); td.className = 'vis';
const wrap = node('div'); wrap.parentNode = td; td.children.push(wrap); // <div style="margin-top:4px">（td 的直接子节点，btn 不是）
const btn = node('button'); btn.dataset.testId = 'cn:glm-5.3'; wrap.appendChild(btn); // 按钮不是 td 的直接子节点
btn.closest = sel => (sel === 'td.vis' ? td : null);
td.querySelector = sel => (sel === '[data-test-pick]' ? (td.children.find(c => c['attr:data-test-pick']) || null) : null);
let created = null;
const doc = { createElement: () => { const b = node('div'); b.sel = node('select'); b.sel.selectedOptions = [{ textContent: '甲（国内版）' }]; b.sel.value = 'u1'; b.cancel = node('button'); b.go = node('button');
  Object.defineProperty(b, 'innerHTML', { get() { return b._html; }, set(v) { b._html = v; } }); created = b; return b; } };
let posted = null;
const els = {};
const ctx = {
  document: doc,
  $: id => (els[id] = els[id] || { addEventListener(t, fn) { (this.listeners = this.listeners || {})[t] = fn; } }),
  lastAccountsList: [{ uid: 'u1', nickname: '甲', realm: 'cn' }],
  esc: s => String(s), remarkText: (u, n) => n, toast: () => {},
  api: async (p, o) => { if (p === 'models/test') { posted = JSON.parse(o.body); return { ok: true, elapsed_ms: 12, detail: '' }; } throw new Error('unexpected ' + p); },
  mdTestResults: {}, renderModels: () => {}, fmtLocalDateTime: x => x,
  sel: { selectedOptions: [{ textContent: '甲（国内版）' }], value: 'u1' },
};
vm.createContext(ctx);
vm.runInContext("'use strict';\n" + src.slice(start, end), ctx);
const handler = els.mdBody.listeners.click;
Promise.resolve(handler({ target: { closest: sel => (sel === 'button[data-test-id]' ? btn : null) } })).then(() => {
  assert(created, 'picker box not created');
  assert.strictEqual(created.parentNode, wrap, 'picker box must be inserted into btn.parentNode (the wrapper div), not td');
  assert.strictEqual(wrap.children[0], created);
  // 再点一次不应重复插（cell.querySelector('[data-test-pick]') 命中）
  td.querySelector = sel => (sel === '[data-test-pick]' ? created : null);
  return handler({ target: { closest: sel => (sel === 'button[data-test-id]' ? btn : null) } });
}).then(() => {
  const goFn = created.go.listeners.click[0];
  return goFn();
}).then(() => {
  assert.deepStrictEqual(posted, { uid: 'u1', model: 'cn:glm-5.3' });
  assert(created.parentNode === null, 'box should be removed after test');
  assert(/✓/.test(ctx.mdTestResults['cn:glm-5.3']), 'result rendered: ' + ctx.mdTestResults['cn:glm-5.3']);
  console.log('model test picker OK');
}).catch(e => { console.error(e && e.stack || e); process.exit(1); });`
	f, err := os.CreateTemp(t.TempDir(), "model-test-picker-*.cjs")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(script); err != nil {
		t.Fatal(err)
	}
	f.Close()
	out, err := exec.Command(node, f.Name(), "app.js").CombinedOutput()
	if err != nil {
		t.Fatalf("model test picker node test failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "model test picker OK") {
		t.Fatalf("unexpected output: %s", out)
	}
}
