package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestGenerateDeviceTokenScriptArgsAndPumpFallback 独立脚本 scripts/device-token/generate.cjs
// 的行为测试（对照内置供给器 device_token_feeder.go 与 justinhub 428b4fa6）：
//   - configure 必须带第 4 参 false（关闭系统钥匙串写入，不改写桌面端凭据）；
//   - fetchDeviceToken 的 includesOutdatedMessage=true（与内置供给器一致），timeoutMs 提前 2s；
//   - 无 C 编译器的平台（如本容器 Linux）自动回落无泵直连 SDK，不报错；
//   - 令牌绝不打印到 stdout/stderr，只写文件/推送并输出长度；
//   - 幂等与边界：SDK 永不回调时看门狗在期限内以非零码退出。
func TestGenerateDeviceTokenScriptArgsAndPumpFallback(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	work := t.TempDir()
	sdkDir := filepath.Join(work, "turing-sdk")
	if err := os.MkdirAll(sdkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const token = "v3:unit-test-token-ABCDEFGH"
	shim := `const fs = require('node:fs');
let cfgArgs = null;
module.exports = {
  isSupported() { return true; },
  configure(...args) { cfgArgs = args; },
  async fetchDeviceToken(opts) {
    fs.writeFileSync(process.env.FAKE_DT_REC, JSON.stringify({
      cfgArgs, opts, platform: process.platform,
    }));
    return ` + "'" + token + "'" + `;
  },
};
`
	if err := os.WriteFile(filepath.Join(sdkDir, "index.cjs"), []byte(shim), 0o644); err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "device-token", "generate.cjs"))
	if err != nil {
		t.Fatal(err)
	}

	outFile := filepath.Join(work, "sub", "token.txt")
	recFile := filepath.Join(work, "rec.json")
	run := func(extra ...string) (string, string, error) {
		args := append([]string{script, "--sdk", sdkDir, "--out", outFile}, extra...)
		cmd := exec.Command(nodeBin, args...)
		cmd.Env = append(os.Environ(), "FAKE_DT_REC="+recFile)
		var stdout, stderr strings.Builder
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}

	stdout, stderr, err := run("--timeout-ms", "8000")
	if err != nil {
		t.Fatalf("generate.cjs failed: %v stdout=%s stderr=%s", err, stdout, stderr)
	}
	if strings.Contains(stdout, token) || strings.Contains(stderr, token) {
		t.Fatalf("令牌正文泄露到输出: stdout=%q stderr=%q", stdout, stderr)
	}
	if !strings.Contains(stdout, "device token ok:") {
		t.Fatalf("stdout 缺少成功提示: %q", stdout)
	}
	b, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(b)); got != token {
		t.Fatalf("落盘令牌 = %q, want %q", got, token)
	}

	var rec struct {
		CfgArgs []any `json:"cfgArgs"`
		Opts    struct {
			UsingCachedMessage      bool `json:"usingCachedMessage"`
			IncludesOutdatedMessage bool `json:"includesOutdatedMessage"`
			IncludesDeviceInfo      bool `json:"includesDeviceInfo"`
			TimeoutMs               int  `json:"timeoutMs"`
		} `json:"opts"`
	}
	raw, err := os.ReadFile(recFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}
	if len(rec.CfgArgs) != 4 || rec.CfgArgs[3] != false {
		t.Fatalf("configure 第 4 参必须为 false 关闭钥匙串，实际 args=%v", rec.CfgArgs)
	}
	if rec.CfgArgs[0] != float64(109144) || rec.CfgArgs[1] != "WorkBuddy" {
		t.Fatalf("默认 channel/product 错误: %v", rec.CfgArgs)
	}
	if !rec.Opts.IncludesOutdatedMessage || !rec.Opts.UsingCachedMessage || !rec.Opts.IncludesDeviceInfo {
		t.Fatalf("fetchDeviceToken 选项与内置供给器不一致: %+v", rec.Opts)
	}
	if rec.Opts.TimeoutMs != 6000 {
		t.Fatalf("SDK 内部 timeoutMs 应为外层 8000-2000=6000，实际 %d", rec.Opts.TimeoutMs)
	}
	if _, err := os.Stat(recFile); err != nil {
		t.Fatal(err)
	}
	// 临时泵目录在 fetchToken finally 里已清理（fs.rmSync recursive force）。

	// 看门狗测试：SDK 永不回调时脚本必须在 ~1.5s 左右退出非零，而不是永久挂起。
	hangShim := `module.exports = {
  configure() {},
  fetchDeviceToken() { return new Promise(() => {}); },
};
`
	if err := os.WriteFile(filepath.Join(sdkDir, "index.cjs"), []byte(hangShim), 0o644); err != nil {
		t.Fatal(err)
	}
	_, stderr, err = run("--timeout-ms", "2500")
	if err == nil {
		t.Fatal("SDK 悬挂时脚本应被看门狗非零终止")
	}
	if !strings.Contains(stderr, "超时") {
		t.Fatalf("看门狗应输出超时原因（不含令牌），实际 stderr=%q", stderr)
	}
}
