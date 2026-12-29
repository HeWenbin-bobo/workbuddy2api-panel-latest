package panel

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestAppJSModelTestPickerFloatingLayer 「模型与档位」页行内「测」按钮弹出的账号选择浮层
// 挂在 document.body（position:fixed 贴着按钮），不插进 td/按钮父容器：
//
//  1. 彻底避开 issue #334「btn 包在 div 里、cell.insertBefore 抛 NotFoundError」；
//  2. 不被模型表横向滚动挤出视口（上游 PR #444 c19e3f8）；
//  3. 再点同一模型的「测」收起浮层；「发」走原有 models/test 并移除浮层。
func TestAppJSModelTestPickerFloatingLayer(t *testing.T) {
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
function node(tag) {
  const n = { tag, children: [], parentNode: null, style: {}, dataset: {}, listeners: {}, attrs: {}, _html: '',
    setAttribute(k, v) { this.attrs[k] = String(v); },
    getAttribute(k) { return Object.prototype.hasOwnProperty.call(this.attrs, k) ? this.attrs[k] : null; },
    addEventListener(t, fn) { (this.listeners[t] = this.listeners[t] || []).push(fn); },
    contains(el) { let cur = el; while (cur) { if (cur === this) return true; cur = cur.parentNode; } return false; },
    getBoundingClientRect() { return { left: 800, right: 860, top: 120, bottom: 148 }; },
    querySelector(sel) {
      if (sel === 'select') return n.sel;
      if (sel === '[data-cancel]') return n.cancel;
      if (sel === '[data-go]') return n.go;
      return null;
    },
    get innerHTML() { return this._html; }, set innerHTML(v) { this._html = v; },
    appendChild(c) { c.parentNode = this; this.children.push(c); return c; },
    remove() { if (this.parentNode) { const cs = this.parentNode.children; const i = cs.indexOf(this); if (i >= 0) cs.splice(i, 1); this.parentNode = null; } },
  };
  return n;
}
const td = node('td');
const wrap = node('div'); wrap.appendChild(td);
const btn = node('button'); btn.dataset.testId = 'cn:glm-5.3'; td.appendChild(btn);
const body = node('body');
let created = null;
const docListeners = {};
const doc = {
  body,
  createElement: () => { const b = node('div'); b.sel = node('select'); b.sel.selectedOptions = [{ textContent: '甲（国内版）' }]; b.sel.value = 'u1'; b.cancel = node('button'); b.go = node('button'); created = b; return b; },
  querySelector: sel => (sel === '[data-test-pick]' ? (body.children.find(c => c.getAttribute('data-test-pick') !== null) || null) : null),
  addEventListener: (t, fn) => { (docListeners[t] = docListeners[t] || []).push(fn); },
  removeEventListener: (t, fn) => { docListeners[t] = (docListeners[t] || []).filter(f => f !== fn); },
};
let posted = null;
const els = {};
const winListeners = {};
const ctx = {
  document: doc,
  window: { innerWidth: 1000, innerHeight: 800,
    addEventListener: (t, fn) => { (winListeners[t] = winListeners[t] || []).push(fn); },
    removeEventListener: (t, fn) => { winListeners[t] = (winListeners[t] || []).filter(f => f !== fn); } },
  setTimeout,
  $: id => (els[id] = els[id] || { addEventListener(t, fn) { (this.listeners = this.listeners || {})[t] = fn; } }),
  lastAccountsList: [{ uid: 'u1', nickname: '甲', realm: 'cn' }],
  esc: s => String(s), remarkText: (u, n) => n, toast: () => {},
  api: async (p, o) => { if (p === 'models/test') { posted = JSON.parse(o.body); return { ok: true, elapsed_ms: 12, detail: '' }; } throw new Error('unexpected ' + p); },
  mdTestResults: {}, renderModels: () => {}, fmtLocalDateTime: x => x,
};
vm.createContext(ctx);
vm.runInContext("'use strict';\n" + src.slice(start, end), ctx);
const handler = els.mdBody.listeners.click;
const clickBtn = () => handler({ target: { closest: sel => (sel === 'button[data-test-id]' ? btn : null) } });
// 模拟浏览器真实事件序列：pointerdown（捕获阶段）→ click。
const realClickBtn = async () => {
  for (const fn of (docListeners.pointerdown || []).slice()) fn({ target: btn });
  await clickBtn();
};
new Promise(r => setTimeout(r, 10)).then(() => realClickBtn()).then(() => {
  assert(created, 'picker box not created');
  assert.strictEqual(created.parentNode, body, 'picker box must be appended to document.body');
  assert(created.style.cssText.includes('position:fixed'), 'picker must be position:fixed');
  assert(body.children.includes(created));
  const prev = created;
  // 真实「再点同一按钮」：pointerdown 不得先关掉浮层（否则 click 会重开）。
  return new Promise(r => setTimeout(r, 10)).then(() => realClickBtn()).then(() => {
    assert.strictEqual(prev.parentNode, null, 'clicking same model 测 again should toggle off (pointerdown+click sequence)');
    assert.strictEqual(body.children.length, 0);
    assert.strictEqual((docListeners.pointerdown || []).length, 0, 'document pointerdown listener must be removed after close');
    // 再打开并点「发」
    return realClickBtn();
  });
}).then(() => {
  assert(body.children.length === 1, 'picker reopened');
  return body.children[0].go.listeners.click[0]();
}).then(() => {
  assert.deepStrictEqual(posted, { uid: 'u1', model: 'cn:glm-5.3' });
  assert.strictEqual(body.children.length, 0, 'box removed after test');
  assert.strictEqual((docListeners.pointerdown || []).length, 0, 'listener removed after go');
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

// TestAppJSModelTestPickerAsyncRace 「测」浮层异步竞态回归：
// 当 lastAccountsList 为空（用户未经账号池页直接进模型页）需要 await api('overview') 时：
//  1. 连续点两次「测」：旧实现两次回调都在 await 后才查 prevBox，会叠出 2 个浮层；
//  2. 一次慢请求点击在途时，先发生一次新的点击并已被外部点击关闭，慢请求迟到返回不得再幽灵弹出浮层。
//  3. 浮层刚创建（未等 setTimeout）立即收到外部 pointerdown 必须立刻关闭（监听器必须同步注册，不得 setTimeout 延迟）。
func TestAppJSModelTestPickerAsyncRace(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; model test picker race test skipped")
	}
	script := `const fs = require('fs');
const vm = require('vm');
const assert = require('assert');
const src = fs.readFileSync(process.argv[2], 'utf8');
const start = src.indexOf("// 行内「测」（issue #334）");
const end = src.indexOf('function resetModelFilter');
assert(start >= 0 && end > start, 'model test picker block not found');

function makeWorld() {
  function node(tag) {
    const n = { tag, children: [], parentNode: null, style: {}, dataset: {}, listeners: {}, attrs: {}, _html: '',
      setAttribute(k, v) { this.attrs[k] = String(v); },
      getAttribute(k) { return Object.prototype.hasOwnProperty.call(this.attrs, k) ? this.attrs[k] : null; },
      addEventListener(t, fn) { (this.listeners[t] = this.listeners[t] || []).push(fn); },
      contains(el) { let cur = el; while (cur) { if (cur === this) return true; cur = cur.parentNode; } return false; },
      getBoundingClientRect() { return { left: 800, right: 860, top: 120, bottom: 148 }; },
      querySelector(sel) {
        if (sel === 'select') return n.sel;
        if (sel === '[data-cancel]') return n.cancel;
        if (sel === '[data-go]') return n.go;
        return null;
      },
      get innerHTML() { return this._html; }, set innerHTML(v) { this._html = v; },
      appendChild(c) { c.parentNode = this; this.children.push(c); return c; },
      remove() { if (this.parentNode) { const cs = this.parentNode.children; const i = cs.indexOf(this); if (i >= 0) cs.splice(i, 1); this.parentNode = null; } },
    };
    return n;
  }
  const td = node('td'), wrap = node('div'); wrap.appendChild(td);
  const body = node('body');
  const docListeners = {}, winListeners = {}, els = {};
  const doc = {
    body, activeElement: null,
    createElement: () => { const b = node('div'); b.sel = node('select'); b.sel.selectedOptions = [{ textContent: '甲' }]; b.sel.value = 'u1'; b.cancel = node('button'); b.go = node('button'); return b; },
    querySelector: sel => (sel === '[data-test-pick]' ? (body.children.find(c => c.getAttribute('data-test-pick') !== null) || null) : null),
    addEventListener: (t, fn) => { (docListeners[t] = docListeners[t] || []).push(fn); },
    removeEventListener: (t, fn) => { docListeners[t] = (docListeners[t] || []).filter(f => f !== fn); },
  };
  const pendingOverview = [];
  const ctx = {
    document: doc,
    window: { innerWidth: 1000, innerHeight: 800,
      addEventListener: (t, fn) => { (winListeners[t] = winListeners[t] || []).push(fn); },
      removeEventListener: (t, fn) => { winListeners[t] = (winListeners[t] || []).filter(f => f !== fn); } },
    setTimeout, clearTimeout,
    $: id => (els[id] = els[id] || { addEventListener(t, fn) { (this.listeners = this.listeners || {})[t] = fn; } }),
    lastAccountsList: [], // 空：强制走 await api('overview')
    overviewData: null,
    esc: s => String(s), remarkText: (u, n) => n, toast: () => {},
    api: (p) => { if (p === 'overview') return new Promise(res => pendingOverview.push(() => res({ accounts: [{ uid: 'u1', nickname: '甲', realm: 'cn' }] }))); return Promise.resolve({}); },
    mdTestResults: {}, renderModels: () => {}, fmtLocalDateTime: x => x,
  };
  vm.createContext(ctx);
  vm.runInContext("'use strict';\n" + src.slice(start, end), ctx);
  const handler = els.mdBody.listeners.click;
  const click = () => handler({ target: { closest: sel => (sel === 'button[data-test-id]' ? (ctx.__btn || (ctx.__btn = { ...node('button'), dataset: { testId: 'cn:glm-5.3' }, contains: function(e) { return e === this; } })) : null) } });
  const flush = () => new Promise(r => setTimeout(r, 20));
  const countBoxes = () => body.children.filter(c => c.getAttribute('data-test-pick') !== null).length;
  return { click, pendingOverview, docListeners, countBoxes, flush };
}

(async () => {
  // 场景 1：冷启动连续点两次「测」，两个 overview 都返回后只能有 1 个浮层。
  {
    const w = makeWorld();
    w.click();
    w.click();
    assert.strictEqual(w.pendingOverview.length, 2, '两次点击应各发出一次 overview 请求');
    w.pendingOverview[1](); // 故意乱序：后发的先返回
    w.pendingOverview[0](); // 先发的后返回
    await w.flush();
    assert.strictEqual(w.countBoxes(), 1, '连续两次点击最终只能保留 1 个浮层，实得 ' + w.countBoxes());
  }
  // 场景 2：慢点击 A 在途 → 快速点击 B（已弹浮层）→ 用户点外部关闭 → 慢回调 A 迟到 resolve 不得复活浮层。
  {
    const w = makeWorld();
    w.click(); // A：慢
    const pSlow = w.pendingOverview[0];
    w.click(); // B：快
    const pFast = w.pendingOverview[1];
    pFast(); // B 先完成，浮层出现
    await w.flush();
    assert.strictEqual(w.countBoxes(), 1, 'B 完成应打开浮层');
    // 用户点外部区域关闭浮层
    for (const fn of (w.docListeners.pointerdown || []).slice()) fn({ target: { tagName: 'DIV', contains: () => false } });
    await w.flush();
    assert.strictEqual(w.countBoxes(), 0, '点外部后浮层应关闭');
    // A 迟到返回：旧代码会在这里把新浮层幽灵弹出来！
    pSlow();
    await w.flush();
    assert.strictEqual(w.countBoxes(), 0, '迟到回调不得在关闭后重新弹出浮层');
  }
  // 场景 3：浮层刚创建、尚未等任何 setTimeout 时立即收到外部 pointerdown，必须立刻关闭（不允许 setTimeout 窗口穿透）。
  {
    const w = makeWorld();
    w.click();
    // overview 立即同步回调模拟缓存命中前的最短异步路径：先让回调推进到浮层创建（ flush 仅排微任务 + 0ms 以内）
    w.pendingOverview[0]();
    await new Promise(r => setTimeout(r, 0)); // 只等 overview Promise 微任务，不用 20ms 宽等掩盖 setTimeout(0) 窗口
    assert.strictEqual(w.countBoxes(), 1, '浮层应已创建');
    // 关键：在 click 事件同步栈结束后立即派发外部 pointerdown（若监听器用 setTimeout(0) 注册，此时一定还没挂上）
    for (const fn of (w.docListeners.pointerdown || []).slice()) fn({ target: { tagName: 'DIV', contains: () => false } });
    assert.strictEqual(w.countBoxes(), 0, '打开后立即外部 pointerdown 未关闭浮层（监听器延迟注册窗口穿透）');
  }
  console.log('model test picker async race OK');
})().catch(e => { console.error(e && e.stack || e); process.exit(1); });`
	f, err := os.CreateTemp(t.TempDir(), "model-test-picker-race-*.cjs")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(script); err != nil {
		t.Fatal(err)
	}
	f.Close()
	out, err := exec.Command(node, f.Name(), "app.js").CombinedOutput()
	if err != nil {
		t.Fatalf("model test picker race test failed: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "model test picker async race OK") {
		t.Fatalf("unexpected output: %s", out)
	}
}
