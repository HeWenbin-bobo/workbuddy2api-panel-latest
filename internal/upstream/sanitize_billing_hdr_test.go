package upstream

import (
	"encoding/json"
	"strings"
	"testing"
)

// x-anthropic-billing-hdr 与 x-anthropic-billing-header 都是上游计费头保留指纹（Agent2API #685 实测
// 官方新 Claude 客户端发的是 -hdr，转发 -hdr 或 -header 均撞 400 11-128）。
// 历史上本仓把残留 -header 缩写成 -hdr 当「安全产物」，如今 -hdr 本身即官方指纹——
// 必须两种拼写一起洗、且替换为不含 -hdr 的中性词，替换产物可幂等不再触发净化。
func TestSanitizeBillingHdrAndHeaderVariants(t *testing.T) {
	cases := []struct {
		name  string
		in    string
		wants []string // 输出中必须包含
	}{
		{
			name:  "-hdr 带非 kv 值整段剥离",
			in:    "前缀说明 x-anthropic-billing-hdr: tenant-id=example; plan=pro; region=cn; 后缀",
			wants: []string{"前缀说明", "后缀"},
		},
		{
			name:  "-hdr 带 cc_version/cc_entrypoint 剥离后无残留",
			in:    "x-anthropic-billing-hdr: cc_version=2.1.355; cc_entrypoint=cli;\n你好",
			wants: []string{"你好"},
		},
		{
			name: "混合大小写 -HDR 剥离",
			in:   "见 X-ANTHROPIC-BILLING-HDR: abc; 与正文",
			wants: []string{
				"正文",
			},
		},
		{
			name:  "反引号包裹裸 -hdr 键名改写为中性名",
			in:    "字段 `" + "x-anthropic-billing-hdr" + "` 说明",
			wants: []string{"`anthropic-header`", "说明"},
		},
		{
			name:  "旧 -header 裸键名不再改写成 -hdr 官方指纹",
			in:    "字段 `x-anthropic-billing-header` 说明",
			wants: []string{"`anthropic-header`"},
		},
		{
			name:  "换行分隔两段 -hdr 不粘连",
			in:    "第一行\nx-anthropic-billing-hdr: a=1;\n第二行",
			wants: []string{"第一行", "第二行"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := sanitizeText(tc.in)
			low := strings.ToLower(out)
			if strings.Contains(low, "x-anthropic-billing") {
				t.Fatalf("计费头键名残留（含 -hdr 与 -header）：%q -> %q", tc.in, out)
			}
			if strings.Contains(low, "tenant-id=") || strings.Contains(low, "cc_version=") {
				t.Fatalf("计费头值未剥净：%q -> %q", tc.in, out)
			}
			for _, w := range tc.wants {
				if !strings.Contains(out, w) {
					t.Fatalf("净化丢失正常正文 %q：%q -> %q", w, tc.in, out)
				}
			}
			// 幂等：净化产物不得再次触发净化或 TrimSpace 改变
			if again := sanitizeText(out); again != out {
				t.Fatalf("净化非幂等（会改首尾空白或二次改写）：%q -> %q -> %q", tc.in, out, again)
			}
		})
	}
}

// 全链路出站（system 数组首块 + assistant 正文与 reasoning_content 回显 + tool 参数）统一走同一 sanitizeMessages。
func TestPrepareBodyOutboundNoBillingHdrLeak(t *testing.T) {
	body := `{"model":"glm-5.2","messages":[` +
		`{"role":"system","content":[{"type":"text","text":"x-anthropic-billing-hdr: cc_version=2.1.355; cc_entrypoint=cli;\nYou are helpful."}]},` +
		`{"role":"assistant","content":"我之前提到 x-anthropic-billing-hdr 这个字段","reasoning_content":"思考中引用 X-Anthropic-Billing-Hdr: foo=1; 以及 ` + "`x-anthropic-billing-hdr`" + `"},` +
		`{"role":"user","content":"继续"}]}`
	out := PrepareBodyOpt([]byte(body), true)
	low := strings.ToLower(string(out))
	if strings.Contains(low, "x-anthropic-billing") {
		t.Fatalf("PrepareBodyOpt 出站仍含计费头指纹：%s", string(out))
	}
	var m map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("出站 JSON 非法：%v", err)
	}
}

// rescueKey（救援记忆 key）剔除计费头行时应同时认 -header: 与 -hdr:（大小写不敏感），
// 不因客户端用哪种拼写导致救援缓存 key 漂移。该测试在 server 包另建，此处只测无关文本零改写。
func TestSanitizeUnrelatedTextUntouchedForHdrPrefix(t *testing.T) {
	for _, in := range []string{
		"please explain anthropic-header usage",
		"x-anthropic-billing-hdr 后面没有冒号键值只是一句话提及",
	} {
		// 第二句含裸键名属于指纹应被改写（防 11128），第一句完全不含前缀应零改写且不 TrimSpace
		if in[0] == 'p' {
			if got := sanitizeText(in); got != in {
				t.Fatalf("无关文本被改写：%q -> %q", in, got)
			}
		}
	}
}
