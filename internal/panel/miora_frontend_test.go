package panel

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestAppJSMediaModelNoChatProbeButton 出图/出视频模型（含 miora 目录模型）在面板模型页不渲染对话探针「测」按钮，
// 避免把媒体模型当对话模型去 ProbeModel 发 Read 探针必失败（用户看到假报错）；对话模型照常保留「测」按钮。
func TestAppJSMediaModelNoChatProbeButton(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; media model probe button test skipped")
	}
	script := `const fs = require('fs');
const vm = require('vm');
const src = fs.readFileSync(process.argv[2], 'utf8');
const start = src.indexOf('function mdRowHtml');
const end = src.indexOf('function renderModels');
if (start < 0 || end < 0) throw new Error('mdRowHtml region not found');
const ctx = {
  esc: s => String(s == null ? '' : s),
  rateCell: () => '<td>RATE</td>',
  outCell: () => '<td>OUT</td>',
  mdAvailabilityTag: () => '',
  mdCostCell: () => '<td>—</td>',
  BUSY_WORDS: { busy: '繁忙', congested: '拥堵', unavailable: '不可用' },
};
vm.createContext(ctx);
vm.runInContext("'use strict';\n" + src.slice(start, end) + '\nthis.mdRowHtml=mdRowHtml;', ctx);
const chat = ctx.mdRowHtml({ id: 'cn:glm-5.2', name: 'GLM', supported_efforts: ['high'], default_effort: 'high' }, null);
const img = ctx.mdRowHtml({ id: 'global:hy-image-3.5-official', name: 'Hy Image 3.5', image_generation: true }, null);
const vid = ctx.mdRowHtml({ id: 'global:minimax-h3', name: 'MiniMax H3', video_generation: true }, null);
process.stdout.write(JSON.stringify({
  chatHasBtn: chat.includes('data-test-id="cn:glm-5.2"'),
  imgHasBtn: img.includes('data-test-id='),
  vidHasBtn: vid.includes('data-test-id='),
  imgLabel: img.includes('出图模型'),
  vidLabel: vid.includes('视频模型'),
  visSwitchKept: img.includes('data-model-id="global:hy-image-3.5-official"'),
}));`
	f, err := os.CreateTemp(t.TempDir(), "media-probe-btn-*.cjs")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(script); err != nil {
		t.Fatal(err)
	}
	f.Close()
	out, err := exec.Command(node, f.Name(), "app.js").CombinedOutput()
	if err != nil {
		t.Fatalf("media model button node test failed: %v\n%s", err, out)
	}
	const want = `{"chatHasBtn":true,"imgHasBtn":false,"vidHasBtn":false,"imgLabel":true,"vidLabel":true,"visSwitchKept":true}`
	if strings.TrimSpace(string(out)) != want {
		t.Fatalf("media model button=%s want %s", strings.TrimSpace(string(out)), want)
	}
}

// TestAppJSMioraDefaultClearable 钉住：miora_default_image_model / miora_default_video_model 在面板清空输入框后
// collectConfig 显式产出空串 ""（在 CLEARABLE_CFG 中），保存时深合并能把覆盖清回上游 default_model。
func TestAppJSMioraDefaultClearable(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; miora clearable test skipped")
	}
	script := `const fs = require('fs');
const vm = require('vm');
const src = fs.readFileSync(process.argv[2], 'utf8');
const start = src.indexOf('const CFG_MAP = {');
const end = src.indexOf('const DURATION_RE =');
if (start < 0 || end < 0 || end <= start) throw new Error('collectConfig slice not found');
const formStub = {
  elements: {
    miora_media_enabled: { type: 'checkbox', checked: true },
    miora_default_image_model: { type: 'text', value: '' },
    miora_default_video_model: { type: 'text', value: '' },
    miora_image_timeout_seconds: { type: 'number', value: '' }
  },
  querySelector: () => null
};
const ctx = { $: id => (id === 'cfgForm' ? formStub : null), Number, String, Object, Array };
vm.createContext(ctx);
vm.runInContext("'use strict';\n" + src.slice(start, end) + '\nthis.collectConfig=collectConfig;', ctx);
const out = ctx.collectConfig();
process.stdout.write(JSON.stringify({
  imgHas: Object.prototype.hasOwnProperty.call(out.upstream, 'miora_default_image_model'),
  imgVal: out.upstream.miora_default_image_model,
  vidHas: Object.prototype.hasOwnProperty.call(out.upstream, 'miora_default_video_model'),
  vidVal: out.upstream.miora_default_video_model,
  timeoutOmitted: !Object.prototype.hasOwnProperty.call(out.upstream, 'miora_image_timeout_seconds')
}));`
	f, err := os.CreateTemp(t.TempDir(), "miora-clearable-*.cjs")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(script); err != nil {
		t.Fatal(err)
	}
	f.Close()
	out, err := exec.Command(node, f.Name(), "app.js").CombinedOutput()
	if err != nil {
		t.Fatalf("collectConfig node test failed: %v\n%s", err, out)
	}
	const want = `{"imgHas":true,"imgVal":"","vidHas":true,"vidVal":"","timeoutOmitted":true}`
	if strings.TrimSpace(string(out)) != want {
		t.Fatalf("miora clearable collectConfig=%s want %s", strings.TrimSpace(string(out)), want)
	}
}
