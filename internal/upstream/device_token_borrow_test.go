package upstream

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// TestDeviceTokenDefaultLimitAcrossSources 默认上限与 hub v2.9.2（PR #268）对齐为 128 KiB（131072），
// 且支持实例级 SetDeviceTokenMaxLen 覆盖与恢复默认；文件、目录、推送三条路径同口径。
func TestDeviceTokenDefaultLimitAcrossSources(t *testing.T) {
	if DefaultDeviceTokenMaxLen != 128*1024 || DeviceTokenMaxLen != DefaultDeviceTokenMaxLen {
		t.Fatalf("DefaultDeviceTokenMaxLen = %d, want 131072 (128 KiB)", DefaultDeviceTokenMaxLen)
	}
	maxTok := "v3:" + strings.Repeat("a", DefaultDeviceTokenMaxLen-3)
	overTok := "v3:" + strings.Repeat("a", DefaultDeviceTokenMaxLen-2)

	dir := t.TempDir()
	fp := filepath.Join(dir, "device_token")
	if err := os.WriteFile(fp, []byte(maxTok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := &Client{DeviceTokenFile: fp}
	resetDeviceTokenFileCache(fp)
	a := &auth.Auth{UID: "u64", AccessToken: "at"}
	if got := c.resolveDeviceToken(a); got != maxTok {
		t.Fatalf("128 KiB file token not accepted, got len=%d", len(got))
	}
	if err := os.WriteFile(fp, []byte(overTok+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	invalidateDeviceTokenFileCache()
	if got := c.resolveDeviceToken(a); got != "" {
		t.Fatalf("oversized file token should be rejected, got len=%d", len(got))
	}

	// 目录模式同口径
	dtokDir := filepath.Join(dir, "byuid")
	if err := os.Mkdir(dtokDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dtokDir, "u64.txt"), []byte(maxTok), 0o600); err != nil {
		t.Fatal(err)
	}
	c2 := &Client{DeviceTokenFile: dtokDir}
	if got := c2.resolveDeviceToken(a); got != maxTok {
		t.Fatalf("128 KiB dir token not accepted, got len=%d", len(got))
	}

	// 内存推送路径（按号与全局）
	c3 := &Client{}
	if _, err := c3.SetPushedDeviceToken("u64", maxTok, 0); err != nil {
		t.Fatalf("128 KiB push rejected: %v", err)
	}
	if _, err := c3.SetPushedDeviceToken("", maxTok, 0); err != nil {
		t.Fatalf("64 KiB global push rejected: %v", err)
	}
	if _, err := c3.SetPushedDeviceToken("u65", overTok, 0); err == nil {
		t.Fatal("oversized push token should be rejected")
	}
}

// TestIsChannelBlockedBodyNumeric11128 对照 hub is_channel_rejection 与本仓 advisory.go：
// 11-128 的数字形态 11128（JSON code 数字或字符串）也应识别，且不得误匹配 111280。
func TestIsChannelBlockedBodyNumeric11128(t *testing.T) {
	cases := []struct {
		body string
		want bool
	}{
		{`{"code":"11-128","msg":"unapproved channel"}`, true},
		{`{"code":11128,"msg":"blocked by security policy"}`, true},
		{`{"code": 11128, "msg": "unapproved channel"}`, true},
		{`{"code":"11128","msg":"channel check"}`, true},
		{`{"code":111280,"msg":"unrelated"}`, false},
		{`{"code":11140,"msg":"request illegal"}`, false},
		{`{"code":0,"msg":"ok"}`, false},
	}
	for _, tc := range cases {
		if got := IsChannelBlockedBody(tc.body); got != tc.want {
			t.Errorf("IsChannelBlockedBody(%s) = %v, want %v", tc.body, got, tc.want)
		}
	}
}

// TestExplainDeviceTokenMatchesResolvePriority 按号来源说明必须与真实解析判据同源：
// 任意场景下 explain.Ready == (resolveDeviceToken(a) != "")，ready 时长度与前缀一致，
// 且对外结构绝不泄露完整令牌。source 标注命中层级。
func TestExplainDeviceTokenMatchesResolvePriority(t *testing.T) {
	dir := t.TempDir()
	uidDir := filepath.Join(dir, "pool")
	if err := os.Mkdir(uidDir, 0o700); err != nil {
		t.Fatal(err)
	}
	singleFile := filepath.Join(dir, "global.txt")
	if err := os.WriteFile(singleFile, []byte("v3:from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	c := &Client{}
	c.SetDeviceTokenConfig("v3:from-config", "", false)
	cn := &auth.Auth{UID: "u1", DeviceToken: "v3:from-auth"}
	gl := &auth.Auth{UID: "g1", Domain: "www.workbuddy.ai", DeviceToken: "v3:gl-auth"}

	check := func(label string, a *auth.Auth, wantSrc string) {
		t.Helper()
		gotTok := c.resolveDeviceToken(a)
		info := c.ExplainDeviceToken(a)
		raw, _ := json.Marshal(info)
		if info.Ready != (gotTok != "") {
			t.Fatalf("%s: Ready=%v inconsistent with resolveDeviceToken=%q", label, info.Ready, gotTok)
		}
		if wantSrc != "" && info.Source != wantSrc {
			t.Fatalf("%s: Source=%q want %q (info=%+v)", label, info.Source, wantSrc, info)
		}
		if gotTok == "" {
			if info.TokenLen != 0 || info.TokenPrefix != "" {
				t.Fatalf("%s: empty token but info has len/prefix: %+v", label, info)
			}
		} else {
			if info.TokenLen != len(gotTok) {
				t.Fatalf("%s: TokenLen=%d want %d", label, info.TokenLen, len(gotTok))
			}
			if strings.Contains(string(raw), gotTok) || strings.Contains(info.TokenPrefix, gotTok) {
				t.Fatalf("%s: full token leaked in info: %s", label, raw)
			}
		}
		if info.Reason == "" {
			t.Fatalf("%s: Reason must be non-empty (判据同源说明)", label)
		}
	}

	// 1. 账号凭证兜底（无推送、无文件）
	check("account fallback", cn, "account")

	// 2. 全局静态兜底（无账号令牌时）
	check("config fallback", &auth.Auth{UID: "u-none"}, "config")

	// 3. 单文件优先于账号与静态
	c.SetDeviceTokenConfig("v3:from-config", singleFile, false)
	check("single file", cn, "file")

	// 4. 目录模式：存在该号 → dir_uid；缺该号 → dir_missing_uid 且严格不回退（即使全局推送/静态存在）
	c.SetDeviceTokenConfig("v3:from-config", uidDir, false)
	if _, err := c.SetPushedDeviceToken("", "v3:global-push", 0); err != nil {
		t.Fatal(err)
	}
	check("dir missing uid strict no-fallback", cn, "dir_missing_uid")
	if err := os.WriteFile(filepath.Join(uidDir, "u1.txt"), []byte("v3:dir-u1"), 0o600); err != nil {
		t.Fatal(err)
	}
	invalidateDeviceTokenFileCache()
	check("dir uid file", cn, "dir_uid")

	// 切回非目录（清空文件路径）→ 全局推送
	c.SetDeviceTokenConfig("v3:from-config", "", false)
	check("global push", cn, "push_global")

	// 5. 按号推送最高优先
	if _, err := c.SetPushedDeviceToken("u1", "v3:uid-push-token", 0); err != nil {
		t.Fatal(err)
	}
	check("per-uid push", cn, "push_uid")

	// 6. perUIDOnly：其它号有按号推送且全局推送被清除后，未推送号不回退账号/静态
	c.ClearPushedDeviceToken("")
	check("per-uid only skip for other uid", &auth.Auth{UID: "u2", DeviceToken: "v3:other-auth"}, "per_uid_only_skip")

	// 7. GL 默认不发（intl=false）；清掉其它号按号推送后再开 intl，按正常链落到账号凭证
	check("global realm disabled by default", gl, "intl_disabled")
	c.SetDeviceTokenConfig("v3:from-config", "", true)
	check("global realm intl enabled still per_uid_only_skip", gl, "per_uid_only_skip")
	c.ClearAllPushedDeviceTokens()
	check("global realm intl enabled clean pool", gl, "account")
}
