package panel

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestAppJSAddModalCloseTimerRace 连续添加账号时，上一号登录成功排下的 1.6s 延时 closeAdd
// 不得把用户刚重新打开的新弹窗关掉并 stopPoll / 清空 loginState。
// 用 node vm 执行真实 openAdd / closeAdd / stopPoll / pollLogin 代码块模拟 timer 到点验证。
func TestAppJSAddModalCloseTimerRace(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; add modal timer race test skipped")
	}
	appPath, _ := filepath.Abs("app.js")
	script := `const fs = require('fs');
const vm = require('vm');
const src = fs.readFileSync(process.argv[2], 'utf8');
const openAddSrc = src.slice(src.indexOf('function openAdd()'), src.indexOf('function switchAddTab'));
const pollSrc = src.slice(src.indexOf('function stopPoll()'), src.indexOf('function closeAdd()'));
const closeSrc = src.slice(src.indexOf('function closeAdd()'), src.indexOf("$('btnCloseAdd').onclick"));

const els = {};
function el(id) {
  if (!els[id]) els[id] = { hidden: false, textContent: '', innerHTML: '', value: '', disabled: false, _cls: new Set(),
    classList: {
      add(c){ els[id]._cls.add(c); },
      remove(c){ els[id]._cls.delete(c); },
      contains(c){ return els[id]._cls.has(c); },
      toggle(c, on){ if (on) els[id]._cls.add(c); else els[id]._cls.delete(c); },
    }, addEventListener(){},
  };
  return els[id];
}
const timers = [];
const sandbox = {
  console, Math, Number, String, JSON, encodeURIComponent, Promise, Object, Array, Set,
  setTimeout: (fn, ms) => { const id = 'tm' + (timers.length + 1); timers.push({ id, fn, ms, cleared: false }); return id; },
  clearTimeout: (id) => { for (const t of timers) if (t.id === id) t.cleared = true; },
  setInterval: () => 'iv1', clearInterval: () => {},
  $: el,
  esc: s => String(s == null ? '' : s),
  remarkText: (u, n) => n,
  loadOverview: () => {}, invalidatePackages: () => {}, fillAddProxyOptions: () => {},
  proxyData: null, importPending: null,
  switchAddTab: () => {},
  api: async (p) => {
    if (String(p).startsWith('login/poll')) return { done: true, uid: 'u1', nickname: 'N1', realm: 'cn', credits: 100, credits_total: 200 };
    return { accounts: [] };
  },
  document: { querySelectorAll: () => [] },
};
vm.createContext(sandbox);
vm.runInContext('let loginState = "st-1", loginTimer = "iv1", loginStartAt = Date.now();\n' + pollSrc + '\n' + openAddSrc + '\n' + closeSrc, sandbox);

(async () => {
  el('addVeil')._cls.add('on');
  await vm.runInContext('pollLogin()', sandbox);
  if (!vm.runInContext('$("addVeil")._closeTimer', sandbox)) throw new Error('成功后未排 closeTimer');
  // 用户在 1.6s 内重新点「+」打开新弹窗，开始第二次 OAuth
  vm.runInContext('openAdd(); loginState = "st-2";', sandbox);
  el('addVeil')._cls.add('on');
  // 模拟时钟推进：触发所有「未被 clear 的」到点 timer（若 openAdd 漏 clear 就会触发旧 closeAdd）
  for (const t of timers) { if (!t.cleared) t.fn(); }
  const out = vm.runInContext('({ open: $("addVeil").classList.contains("on"), ls: loginState })', sandbox);
  console.log(JSON.stringify(out));
})().catch(e => { console.error(e.stack || e.message); process.exit(2); });
`
	tmp := filepath.Join(t.TempDir(), "timer_race.js")
	if err := os.WriteFile(tmp, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, tmp, appPath).CombinedOutput()
	if err != nil {
		t.Fatalf("node vm 执行失败: %v\n%s", err, out)
	}
	s := string(out)
	if !strings.Contains(s, `"open":true`) || !strings.Contains(s, `"ls":"st-2"`) {
		t.Fatalf("重开弹窗后旧 closeTimer 关掉新弹窗或清掉新 loginState（应 open=true 且 ls=st-2）：%s", s)
	}
}
