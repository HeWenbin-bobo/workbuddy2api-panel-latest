package panel

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestAppJSEffortDowngradeNote 配置页「默认网关档位」降级提示必须在**保存前**就按
// 下拉当前选中的档位算出来。此前它拿后端按「已保存策略」算的 gateway_effort_wanted
// 与新选的档位对比：下拉改成 max/low 但还没保存时永远对不上 → 提示为空（看不到
// 影响面），而默认 high 时又拿旧值误报。现在改为用模型条目的 supported_efforts +
// 已保存的 thinking.model_defaults 在本地按 Go 侧 ResolveGatewayEffort 同一套规则
// 重算。这里同时钉住 JS 镜像与 Go 侧解析结果一致（改一边必须同步另一边）。
func TestAppJSEffortDowngradeNote(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; effort downgrade note test skipped")
	}
	script := `const fs = require('fs');
const vm = require('vm');
const assert = require('assert');
const src = fs.readFileSync(process.argv[2], 'utf8');
const start = src.indexOf('const EFFORT_RANK_JS');
const end = src.indexOf('// thinkingModeOf');
assert(start >= 0 && end > start, 'effort downgrade note block not found');
const els = {};
const el = () => ({ textContent: '', value: '', elements: {} });
els.effortDowngradeNote = el();
els.cfgForm = { elements: { thinking_default_effort: { value: 'high' } } };
const ctx = {
  $: k => (els[k] = els[k] || el()),
  mdAll: [],
  cfgLoaded: null,
};
vm.createContext(ctx);
vm.runInContext("'use strict';\n" + src.slice(start, end) + '\nthis.refreshEffortDowngradeNote=refreshEffortDowngradeNote; this.resolveGatewayEffortJS=resolveGatewayEffortJS;', ctx);
const models = [
  { id: 'cn:a', supported_efforts: ['high'] },
  { id: 'global:b', supported_efforts: ['medium'] },
  { id: 'cn:img', supported_efforts: [] },
  { id: 'global:c', supported_efforts: ['off', 'high', 'xhigh'] },
  { id: 'cn:d', supported_efforts: ['low', 'high'] },
];
ctx.mdAll = models;
ctx.cfgLoaded = { thinking: { model_defaults: {} } };
const note = v => { els.cfgForm.elements.thinking_default_effort.value = v; ctx.refreshEffortDowngradeNote(); return els.effortDowngradeNote.textContent; };
const out = {};
out.high = note('high');
out.max = note('max');
ctx.cfgLoaded = { thinking: { model_defaults: { 'cn:d': 'max' } } };
out.lowOverride = note('low');
out.off = note('off');
ctx.mdAll = [];
out.emptyCatalog = note('high');
ctx.mdAll = models;
// 镜像与 Go 侧同口径：max/空 → 最高支持档；不支持取 ≤ 目标最高正档；没有更低取最低正档；off 不参与降级。
out.resolve = [
  ctx.resolveGatewayEffortJS('max', ['low', 'high']),
  ctx.resolveGatewayEffortJS('', ['medium']),
  ctx.resolveGatewayEffortJS('low', ['off', 'high', 'xhigh']),
  ctx.resolveGatewayEffortJS('high', ['low', 'high', 'max']),
  ctx.resolveGatewayEffortJS('low', ['off']),
  ctx.resolveGatewayEffortJS('off', ['low', 'high']),
  ctx.resolveGatewayEffortJS('bogus', ['low', 'high']),
  ctx.resolveGatewayEffortJS('max', ['medium']),
].join('|');
process.stdout.write(JSON.stringify(out));`
	f, err := os.CreateTemp(t.TempDir(), "effort-note-*.cjs")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(script); err != nil {
		t.Fatal(err)
	}
	f.Close()
	out, err := exec.Command(node, f.Name(), "app.js").CombinedOutput()
	if err != nil {
		t.Fatalf("effort note node test failed: %v\n%s", err, out)
	}
	got := strings.TrimSpace(string(out))
	want := `{"high":"⚠ 当前有 1 个模型不支持 high：1 个降到 medium（逐个模型可在「模型与档位」页的「网关档位」列单独指定）",` +
		`"max":"⚠ 当前有 4 个模型不支持 max：2 个降到 high、1 个降到 medium、1 个降到 xhigh（逐个模型可在「模型与档位」页的「网关档位」列单独指定）",` +
		`"lowOverride":"⚠ 当前有 3 个模型不支持 low：2 个降到 high、1 个降到 medium（逐个模型可在「模型与档位」页的「网关档位」列单独指定）",` +
		`"off":"","emptyCatalog":"",` +
		`"resolve":"high|medium|high|high||off||medium"}`
	if got != want {
		t.Fatalf("effort note =\n%s\nwant\n%s", got, want)
	}
}
