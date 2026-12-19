// A-3：cch= 计费头清洗（hub 6ed5eed，deep_protocol_sanitize 同源）。
// 客户端历史/系统提示里的 cch=... 计费头 kv 必须被剥离（大小写不敏感），
// 残留会触发 11-128 渠道校验；空值 cch=; 也要认；正文里普通 cch= 非计费形态不误伤。
package upstream

import (
	"strings"
	"testing"
)

func TestCCHBillingHeaderStripped(t *testing.T) {
	cases := []struct {
		name string
		in   string
	}{
		{"小写带值", "x-anthropic-billing-hdr: cch=abc123; cc_version=1.0"},
		{"大写", "CCH=abc123; hello"},
		{"混合大小写", "Cch=abc123; hello"},
		{"空值分号", "cch=;\nHello"},
		{"空值后跟正文", "cch=;You are Claude"},
	}
	for _, tc := range cases {
		out := sanitizeText(tc.in)
		low := strings.ToLower(out)
		if strings.Contains(low, "cch=") {
			t.Errorf("%s: cch= 未剥离: %q -> %q", tc.name, tc.in, out)
		}
	}
	// 正文里的普通 cch= 非计费形态不误伤：不紧贴词边界的词（如 "cchx="）不应匹配。
	in := "the word cchx=1 is not a billing header"
	if out := sanitizeText(in); out != in {
		t.Errorf("非计费形态不应改写: %q -> %q", in, out)
	}
	// 正常正文不被改：没有 cch= 时原样返回（不 TrimSpace）。
	in2 := "please explain what a billing header is"
	if out := sanitizeText(in2); out != in2 {
		t.Errorf("无关正文不应改写: %q -> %q", in2, out)
	}
}

// TestCCHHasFingerprintFastPath 预检（hasFingerprint）必须能命中 cch=（大小写不敏感），
// 否则 sanitizeText 的快路径会直接原样返回、正则永远不跑。
func TestCCHHasFingerprintFastPath(t *testing.T) {
	for _, in := range []string{"cch=abc", "CCH=abc", "Cch=;", "hello cch=; world"} {
		if !hasFingerprint(in) {
			t.Errorf("hasFingerprint(%q)=false want true", in)
		}
	}
	if hasFingerprint("nothing to see here") {
		t.Error("普通文本不应命中指纹")
	}
}

// TestCCHStrippedInOutboundBody 走完整 prepareBody：system 里的 cch= 在出站 body 里被剥掉。
func TestCCHStrippedInOutboundBody(t *testing.T) {
	body := []byte(`{"model":"glm-5.2","messages":[{"role":"system","content":"billing CCH=abc123; keep this text"}]}`)
	out := PrepareBodyOpt(body, true)
	if strings.Contains(strings.ToLower(string(out)), "cch=") {
		t.Fatalf("出站 body 仍残留 cch=: %s", out)
	}
	if !strings.Contains(string(out), "keep this text") {
		t.Fatalf("正文不应被一起删掉: %s", out)
	}
}
