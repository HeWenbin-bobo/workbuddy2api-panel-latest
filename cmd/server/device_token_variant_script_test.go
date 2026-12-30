package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 借鉴 3304711297/workbuddy2api 1b18834d（MIT）与 hub #271 真实事故：独立脚本 generate.cjs 必须校验
// turing-sdk-variant.json 为国内变体，并拒绝国内 SDK 搭配海外渠道号（如 400111）生成错误渠道令牌。
func TestGenerateCJSSDKVariantGuard(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "device-token", "generate.cjs"))
	if err != nil {
		t.Fatal(err)
	}

	runWith := func(t *testing.T, variantJSON string, extraArgs ...string) (string, error) {
		work := t.TempDir()
		sdkDir := filepath.Join(work, "turing-sdk")
		if err := os.MkdirAll(filepath.Join(sdkDir, "build", "Release"), 0o755); err != nil {
			t.Fatal(err)
		}
		shim := `module.exports = {
  isSupported() { return true; },
  configure() {},
  async fetchDeviceToken() { return "v3:variant-guard-fake-token-123"; }
};`
		if err := os.WriteFile(filepath.Join(sdkDir, "index.cjs"), []byte(shim), 0o644); err != nil {
			t.Fatal(err)
		}
		if variantJSON != "" {
			if err := os.WriteFile(filepath.Join(sdkDir, "turing-sdk-variant.json"), []byte(variantJSON), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		args := append([]string{script, "--sdk", sdkDir, "--out", filepath.Join(work, "out.txt"), "--timeout-ms", "3000"}, extraArgs...)
		cmd := exec.Command(nodeBin, args...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	// 1) SDK variant 文件明确为海外变体 → 必须拒绝执行（即便没有传 channel 也拒，防误拿海外 SDK 生成给 CN）。
	out1, err1 := runWith(t, `{"variant":"overseas"}`)
	if err1 == nil {
		t.Fatalf("variant=overseas 的 SDK 目录应被拒绝，实际成功 out=%s", out1)
	}

	// 2) 国内 variant SDK + 海外渠道号 400111 → 必须拒绝（防 hub #271 渠道号错配吊销）。
	out2, err2 := runWith(t, `{"variant":"domestic"}`, "--channel", "400111")
	if err2 == nil {
		t.Fatalf("domestic SDK 配海外渠道 400111 应被拒绝，实际成功 out=%s", out2)
	}

	// 3) 国内 variant SDK + 默认国内渠道 → 正常通过变体门（假 SDK 顺利返回假令牌）。
	out3, err3 := runWith(t, `{"variant":"domestic"}`)
	if err3 != nil {
		t.Fatalf("正常 domestic + 默认渠道不应被拦截，实际 err=%v out=%s", err3, out3)
	}
	if !strings.Contains(out3, "device token ok") {
		t.Fatalf("正常分支应输出成功提示，实际 %s", out3)
	}
}
