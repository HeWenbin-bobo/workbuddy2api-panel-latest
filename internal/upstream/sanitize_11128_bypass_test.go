// sanitize_11128_bypass_test.go 11128 指纹脱敏在空白变体（双空格/Tab/换行）与大小写变体下的绕过回归。
//
// 上游实测依据（XDTrees/dsh-xdpool PR #380，MIT，2026-12-29 真号 CN kimi-k3.2-flash 实测）：
// 上游对词间空白（单/双空格、Tab、换行）与大小写均归一后匹配，以下变体原样出站全部 11128。
package upstream

import (
	"strings"
	"testing"
)

func TestSanitize11128WhitespaceAndCaseBypasses(t *testing.T) {
	relVariants := []string{
		"Relative paths resolve from the workspace root",
		"Relative paths  resolve from the workspace root",
		"Relative paths\tresolve\tfrom\tthe\tworkspace\troot",
		"Relative paths resolve\nfrom the workspace root",
		"Relative paths RESOLVE FROM THE WORKSPACE ROOT",
	}
	for _, v := range relVariants {
		// 在 DSH 指纹段上下文中出现（上游按连续段落匹配）：子句空白/大小写变体也必须一并改写。
		dshCtx := "Tokens prefixed with @ are paths the user explicitly referenced. " + v + "; paths ending in / are directories."
		out := sanitizeText(dshCtx)
		compact := strings.ToLower(strings.Join(strings.Fields(out), " "))
		if strings.Contains(compact, "tokens prefixed with") || strings.Contains(compact, "relative paths resolve from") {
			t.Fatalf("DSH 段内 Relative paths 变体未被改写，可能仍触发 11128：in=%q out=%q", v, out)
		}
	}
	// 脱离 DSH 段落的裸句属正常技术散文，尊重既有 TestDshPathsUnrelatedAtTextUntouched 契约不改写。
	bareRel := "Relative paths resolve from the workspace root, but this is not the paragraph."
	if got := sanitizeText(bareRel); got != bareRel {
		t.Fatalf("裸 Relative paths 句子不应被误改：%q", got)
	}

	// 无尾句短段（xdpool 测试对形状）：Tokens prefixed...; absolute paths...（没有 quotes a path containing spaces.）
	shortDsh := "Tokens prefixed with @ are paths the user explicitly referenced. <Relative paths resolve from the workspace root>; absolute paths identify files or directories on the host."
	outDsh := sanitizeText(shortDsh)
	lowDsh := strings.ToLower(outDsh)
	if strings.Contains(lowDsh, "tokens prefixed with @") || strings.Contains(lowDsh, "relative paths resolve from") {
		t.Fatalf("无尾句 DSH 短段残留指纹原文：%q", outDsh)
	}
	// 双空格 DSH 整段同样不得残留指纹句。
	fullDS := "Tokens prefixed  with\t@ are paths the user explicitly referenced. Relative paths resolve from the workspace root; paths ending in / are directories."
	outFDS := sanitizeText(fullDS)
	if strings.Contains(strings.ToLower(strings.Join(strings.Fields(outFDS), " ")), "tokens prefixed with") {
		t.Fatalf("双空格/Tab DSH 段未被脱敏：%q", outFDS)
	}

	// Codex 首句：双空格 / 逗号后换行 / 全大写。
	codexVars := []string{
		"You are a  coding  agent running in the Codex CLI, a terminal-based coding agent.",
		"You are a coding agent running in the Codex CLI,\na terminal-based coding agent.",
		"YOU ARE A CODING AGENT RUNNING IN THE CODEX CLI, A TERMINAL-BASED CODING AGENT.",
	}
	for _, cv := range codexVars {
		out := sanitizeText(cv)
		if containsFoldASCII(out, "running in the codex cli") {
			t.Fatalf("Codex 首句变体脱敏失败：in=%q out=%q", cv, out)
		}
	}

	// 品牌词双空格/换行（身份角色 brand=true）。
	brandVars := []string{"powered  by\tDeepSeek\nHarness", "DeepSeek  Harness Web GUI", "deepseek harness"}
	for _, bv := range brandVars {
		out := sanitizeTextIdentity(bv)
		compact := strings.ToLower(strings.Join(strings.Fields(out), " "))
		if strings.Contains(compact, "deepseek harness") {
			t.Fatalf("DeepSeek Harness 空白/大小写变体未改写：in=%q out=%q", bv, out)
		}
	}

	// 非品牌散文不误改 + 二次运行幂等。
	prose := "  普通中文散文，里面提到 relative 与 paths 两个单独英文词   以及普通双空格排版。  "
	outP := sanitizeText(prose)
	outP2 := sanitizeText(outP)
	if outP != outP2 {
		t.Fatalf("净化应幂等：第一次 %q 第二次 %q", outP, outP2)
	}
}
