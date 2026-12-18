package panel

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestAppJSUsageSpeedChart 吐字速率图必须：无观测桶断线、不把 0 画成 0 tok/s、
// 有样本时输出图例/均值/峰值，并在切到浅色主题时仍用已定义的设计变量。
func TestAppJSUsageSpeedChart(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; usage speed chart test skipped")
	}
	script := `const fs = require('fs'), vm = require('vm');
const src = fs.readFileSync(process.argv[2], 'utf8');
const s = src.indexOf('function parsePointTime'), e = src.indexOf('function fmtTokTip');
const escS = src.indexOf('function esc('), escE = src.indexOf('function ago(');
const fmtS = src.indexOf('function fmtRate('), fmtE = src.indexOf('function trimFixed(');
if ([s, e, escS, escE, fmtS, fmtE].some(v => v < 0)) throw new Error('speed chart helpers not found');
const els = {};
const $ = id => (els[id] || (els[id] = { innerHTML: '', textContent: '' }));
const ctx = { Date, Number, String, Math, RegExp, isNaN, Set, Array, Object, Infinity, $ };
vm.createContext(ctx);
vm.runInContext(src.slice(escS, escE) + src.slice(fmtS, fmtE) + src.slice(s, e) +
  '\nthis.renderUsageSpeedChart=renderUsageSpeedChart;', ctx);
const series = [
  { t: '2026-12-18T09', scope: 'hour', requests: 1, avg_tokens_per_second: 0 },
  { t: '2026-12-18T10', scope: 'hour', requests: 2, avg_tokens_per_second: 40 },
  { t: '2026-12-18T11', scope: 'hour', requests: 1, avg_tokens_per_second: 0 },
  { t: '2026-12-18T12', scope: 'hour', requests: 2, avg_tokens_per_second: 60 },
];
ctx.renderUsageSpeedChart(series);
const html = els.usSpeedChart.innerHTML;
const note = els.usSpeedNote.textContent;
ctx.renderUsageSpeedChart([]);
process.stdout.write(JSON.stringify({
  hasSvg: html.includes('<svg'),
  hasSpeedDots: (html.match(/class="speeddot"/g) || []).length,
  hasZeroAsGap: (html.match(/class="speeddot"/g) || []).length === 2 && note.includes('2 个样本点'),
  hasPeak: note.includes('峰值 60.0 tok/s'),
  hasAvg: note.includes('均值 50.0 tok/s'),
  empty: els.usSpeedChart.innerHTML.includes('us-empty'),
}));`
	f, err := os.CreateTemp(t.TempDir(), "usage-speed-*.cjs")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(script); err != nil {
		t.Fatal(err)
	}
	f.Close()
	out, err := exec.Command(node, f.Name(), "app.js").CombinedOutput()
	if err != nil {
		t.Fatalf("usage speed chart node test failed: %v\n%s", err, out)
	}
	got := strings.TrimSpace(string(out))
	for _, want := range []string{`"hasSvg":true`, `"hasSpeedDots":2`, `"hasZeroAsGap":true`, `"hasPeak":true`, `"hasAvg":true`, `"empty":true`} {
		if !strings.Contains(got, want) {
			t.Fatalf("速率图断言失败，缺 %s；输出 %s", want, got)
		}
	}
}
