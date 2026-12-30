package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// 内置供给器内嵌 helper 的看门狗绝不能 unref：SDK Promise 不持 ref 句柄时，事件循环必须有看门狗托底，
// 否则会提前 exit 0 无输出退出（与独立脚本 generate.cjs 同一教训；本机删 unref 前测试必红）。
func TestDeviceTokenHelperWatchdogKeepsEventLoopAlive(t *testing.T) {
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	work := t.TempDir()
	sdkDir := filepath.Join(work, "sdk")
	if err := os.MkdirAll(sdkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 假 SDK：fetchDeviceToken 返回一个永不 settle 且不挂任何 ref 句柄的纯 Promise。
	shim := `module.exports = {
  isSupported() { return true; },
  configure() {},
  fetchDeviceToken() { return new Promise(function() {}); }
};`
	if err := os.WriteFile(filepath.Join(sdkDir, "index.cjs"), []byte(shim), 0o644); err != nil {
		t.Fatal(err)
	}
	helperPath := filepath.Join(work, "helper.cjs")
	if err := os.WriteFile(helperPath, []byte(deviceTokenHelperScript), 0o600); err != nil {
		t.Fatal(err)
	}
	outFile := filepath.Join(work, "token.json")
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, nodeBin, helperPath, sdkDir, "109144", "workbuddy", "5.13.2")
	cmd.Env = append(os.Environ(), "TURING_OUT_FILE="+outFile, "TURING_TIMEOUT_MS=2000")
	start := time.Now()
	runErr := cmd.Run()
	elapsed := time.Since(start)

	b, readErr := os.ReadFile(outFile)
	if readErr != nil {
		t.Fatalf("helper 未等到超时看门狗写出结果（进程 %.2fs 退出 err=%v）：%v —— 看门狗疑似被 unref 提前 exit 0", elapsed.Seconds(), runErr, readErr)
	}
	var res map[string]any
	if err := json.Unmarshal(b, &res); err != nil {
		t.Fatalf("输出非 JSON: %s", b)
	}
	if res["ok"] != false || res["error"] != "timeout" {
		t.Fatalf("期望超时错误回执 {ok:false,error:timeout}，实际 %s", b)
	}
	if elapsed < 1800*time.Millisecond {
		t.Fatalf("看门狗 2000ms 前不应触发，实际仅过了 %.2fs", elapsed.Seconds())
	}
}

// 静态 API Key 账号（ck_/pt_）非桌面 OAuth 会话，不应注入外部设备令牌；
// 判据收敛在 resolveDeviceTokenDetail 单点，ExplainDeviceToken 自动同源。
func TestAPIKeyAccountSkipsDeviceToken(t *testing.T) {
	c := &Client{}
	c.SetDeviceTokenConfig("v3:static-pushed-device-token-abcdefgh", "", true)
	a := &auth.Auth{UID: "apikey-u1", AccessToken: "ck_test_api_key_123456", Domain: "www.codebuddy.cn"}
	tok := c.resolveDeviceToken(a)
	if tok != "" {
		t.Fatalf("静态 API Key 账号不应解析出设备令牌，实际得到 len=%d", len(tok))
	}
	info := c.ExplainDeviceToken(a)
	if info.Ready || info.Allowed || info.TokenLen != 0 || info.Source != "api_key" {
		t.Fatalf("ExplainDeviceToken 应与出站同源不发送：%+v", info)
	}
	// 对照：普通 OAuth 号仍照常注入同一枚静态令牌。
	oauthA := &auth.Auth{UID: "oauth-u1", AccessToken: "oauth-at-token", Domain: "www.codebuddy.cn"}
	if got := c.resolveDeviceToken(oauthA); got == "" {
		t.Fatal("普通 OAuth 号应正常带设备令牌")
	}
}

func TestMioraImageParamsGuardRails(t *testing.T) {
	baseSpec := func() *MioraModelSpec {
		return &MioraModelSpec{
			ID: "test-img", Capability: MioraImageCapability,
			AllowedResolutions: []string{"2K"}, DefaultResolution: "2K",
			AspectRatios: []string{"1:1"}, DefaultAspectRatio: "1:1",
			SupportsBackground: true,
			SizeConstraint:     MioraSizeConstraint{},
		}
	}
	// 1) output_format 透传与归一，非法格式本地 400 不静默丢参。
	p, err := BuildMioraImagePlan(baseSpec(), map[string]any{"prompt": "x", "output_format": "webp"})
	if err != nil || p.Params["output_format"] != "webp" {
		t.Fatalf("output_format=webp 应透传进 params，实际 params=%v err=%v", p, err)
	}
	p, err = BuildMioraImagePlan(baseSpec(), map[string]any{"prompt": "x", "output_format": "jpg"})
	if err != nil || p.Params["output_format"] != "jpeg" {
		t.Fatalf("output_format=jpg 应归一为 jpeg，实际 %v err=%v", p, err)
	}
	if _, err := BuildMioraImagePlan(baseSpec(), map[string]any{"prompt": "x", "output_format": "gif"}); err == nil {
		t.Fatal("不支持的 output_format=gif 应本地拒绝而不是静默忽略")
	}

	// 2) supportsBackground=false 时拒绝透明背景（模型未声明支持，防上游忽略或失败）。
	specNoBg := baseSpec()
	specNoBg.SupportsBackground = false
	if _, err := BuildMioraImagePlan(specNoBg, map[string]any{"prompt": "x", "background": "transparent"}); err == nil {
		t.Fatal("supportsBackground=false 模型不应接受 background=transparent")
	} else {
		var pe *MioraParamError
		if !errors.As(err, &pe) {
			t.Fatalf("应返回 MioraParamError（本地 400），实际 %T %v", err, err)
		}
	}

	// 3) footnote 长度 ≤32 与禁控制字符。
	longFn := strings.Repeat("字", 33)
	if _, err := BuildMioraImagePlan(baseSpec(), map[string]any{"prompt": "x", "footnote": longFn}); err == nil {
		t.Fatal("footnote 超 32 字符应本地拒绝")
	}
	if _, err := BuildMioraImagePlan(baseSpec(), map[string]any{"prompt": "x", "footnote": "ok\x01bad"}); err == nil {
		t.Fatal("footnote 含控制字符应本地拒绝")
	}
	if p, err := BuildMioraImagePlan(baseSpec(), map[string]any{"prompt": "x", "footnote": "我的水印"}); err != nil || p.Params["footnote"] != "我的水印" {
		t.Fatalf("合法自定义 footnote 应透传，实际 %v err=%v", p, err)
	}

	// 4) parseSizeWH 支持 * 分隔。
	if w, h, ok := parseSizeWH("1024*1024"); !ok || w != 1024 || h != 1024 {
		t.Fatalf("1024*1024 应解析为 1024x1024，实际 %d %d %v", w, h, ok)
	}
}

func TestMioraSizeConstraintSnakeCase(t *testing.T) {
	sc := mioraSizeConstraintFromMap(map[string]any{"min_pixels": 3686400, "pixel_multiple": 32})
	if sc.MinPixels != 3686400 || sc.PixelMultiple != 32 {
		t.Fatalf("sizeConstraint 蛇形键应被解析：%+v", sc)
	}
	sc2 := mioraSizeConstraintFromMap(map[string]any{"minPixels": 100, "min_pixels": 200})
	if sc2.MinPixels != 100 {
		t.Fatalf("camelCase 优先于蛇形，实际 %d", sc2.MinPixels)
	}
}
