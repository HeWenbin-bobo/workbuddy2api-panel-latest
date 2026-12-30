package upstream

import (
	"encoding/base64"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// 构造一个合法的 v3 令牌首段：mode=0x00 + 8 字节大端毫秒签发时刻 + 4 字节填充，后接 # 附加段。
func makeTestV3(mode byte, issued time.Time) string {
	raw := make([]byte, 16)
	raw[0] = mode
	if mode == 0x00 {
		binary.BigEndian.PutUint64(raw[1:9], uint64(issued.UnixMilli()))
	}
	return "v3:" + base64.StdEncoding.EncodeToString(raw) + "#0#c2ln"
}

func TestParseDeviceTokenHeaderV3(t *testing.T) {
	now := time.Now()
	ts := now.Add(-90 * time.Second).Truncate(time.Millisecond)
	issued, down := ParseDeviceTokenHeader(makeTestV3(0x00, ts))
	if down || !issued.Equal(ts) {
		t.Fatalf("0x00 在线 v3 解析失败: issued=%v down=%v want %v", issued, down, ts)
	}
	// # 后内容不得混入 base64 解码。
	if _, down := ParseDeviceTokenHeader(makeTestV3(0x00, ts) + "###not-base64!!!"); down {
		t.Fatal("0x00 票不应报 downgraded")
	}
	// 0x01 离线降级票：总长 >=273 才算降级。
	downRaw := make([]byte, 279)
	downRaw[0] = 0x01
	dt := "v3:" + base64.StdEncoding.EncodeToString(downRaw)
	if _, d := ParseDeviceTokenHeader(dt); !d {
		t.Fatal("0x01 且 len>=273 应判为离线降级票")
	}
	shortRaw := make([]byte, 16)
	shortRaw[0] = 0x01
	if _, d := ParseDeviceTokenHeader("v3:" + base64.StdEncoding.EncodeToString(shortRaw)); d {
		t.Fatal("0x01 短测试串不应误判离线降级")
	}
	// 垃圾小时间戳（1970 年附近）必须在合法区间外被拒绝。
	junk := make([]byte, 16)
	binary.BigEndian.PutUint64(junk[1:9], 1000)
	if i2, _ := ParseDeviceTokenHeader("v3:" + base64.StdEncoding.EncodeToString(junk)); !i2.IsZero() {
		t.Fatalf("1970 年垃圾时间戳不应被当成有效 issuedAt: %v", i2)
	}
	if i3, _ := ParseDeviceTokenHeader("plain-token"); !i3.IsZero() {
		t.Fatal("非 v3 不应有 issuedAt")
	}
}

func TestParseDeviceTokenContentJSONForms(t *testing.T) {
	// 纯文本与 JSON 包装都合法。
	if got, err := ParseDeviceTokenContent("v3:plain\n", 131072); err != nil || got != "v3:plain" {
		t.Fatalf("纯文本解析失败: %q %v", got, err)
	}
	if got, err := ParseDeviceTokenContent(`{"token":"v3:json-token"}`, 131072); err != nil || got != "v3:json-token" {
		t.Fatalf("JSON token 解析失败: %q %v", got, err)
	}
	// 严格失败：空 token、错键名、非法 JSON 一律返回 error，绝不回传原始 JSON 字符串！
	for _, bad := range []string{`{"token":""}`, `{"foo":"bar"}`, `{broken`, `{"device_token":"v3:abc"}`} {
		got, err := ParseDeviceTokenContent(bad, 131072)
		if err == nil || got != "" {
			t.Fatalf("非法 JSON 内容 %q 必须报错且不返回内容，实得 (%q, %v)", bad, got, err)
		}
	}
}

func TestDeviceTokenMaxAgeHardStopAndNoFallback(t *testing.T) {
	c := New()
	c.SetDeviceTokenMaxLen(DefaultDeviceTokenMaxLen)
	now := time.Now()
	// 静态票 8 分钟前签发：默认 maxAge=0 照发（零回归）；开启 5m 后停发；改回 0 恢复。
	oldV3 := makeTestV3(0x00, now.Add(-8*time.Minute))
	c.SetDeviceTokenConfig(oldV3, "", false)
	if got := c.resolveDeviceToken(nil); got != oldV3 {
		t.Fatalf("默认 maxAge=0 不应拦截静态票，got %q", got)
	}
	c.SetDeviceTokenMaxAge(5 * time.Minute)
	if got, src, reason := c.resolveDeviceTokenDetail(nil); got != "" || src != "expired" || !strings.Contains(reason, "device_token_max_age") {
		t.Fatalf("超龄静态 v3 票应停发且 source=expired，实得 (%q, %q, %q)", got, src, reason)
	}

	// 按号推送一张 8 分钟前的旧票：超龄时必须停发，绝不回退到新鲜的 account.DeviceToken / 全局静态！
	c.SetDeviceTokenConfig("v3:fresh-static-token", "", false)
	freshAcc := &auth.Auth{UID: "u-age-1", AccessToken: "at", DeviceToken: "v3:fresh-acc-token"}
	if err := c.putPushedDeviceToken("u-age-1", oldV3, 0, false); err != nil {
		t.Fatal(err)
	}
	tok, _, _ := c.resolveDeviceTokenDetail(freshAcc)
	if tok != "" {
		t.Fatalf("按号推送已超龄时不得回退其它来源的旧/新令牌，实得 %q", tok)
	}
	// 推一张 1 分钟前的新 v3 票：maxAge=5m 内正常发。
	freshV3 := makeTestV3(0x00, now.Add(-time.Minute))
	_ = c.putPushedDeviceToken("u-age-1", freshV3, 0, false)
	if got := c.resolveDeviceToken(freshAcc); got != freshV3 {
		t.Fatalf("新鲜按号推送应正常发出，实得 %q", got)
	}
	// ExplainDeviceToken 与出站同源：超龄时 Ready=false、Expired=true；新鲜时 Ready=true 且 IssuedAt 非空。
	_ = c.putPushedDeviceToken("u-age-1", oldV3, 0, false)
	info := c.ExplainDeviceToken(freshAcc)
	if info.Ready || !info.Expired || info.Source != "expired" {
		t.Fatalf("面板诊断与超龄出站不同源: %+v", info)
	}
	_ = c.putPushedDeviceToken("u-age-1", freshV3, 0, false)
	info2 := c.ExplainDeviceToken(freshAcc)
	if !info2.Ready || info2.IssuedAt == "" || info2.Expired {
		t.Fatalf("新鲜票面板诊断应 Ready 且带 IssuedAt: %+v", info2)
	}

	// 离线降级票在 maxAge>0 时停发。
	downRaw := make([]byte, 280)
	downRaw[0] = 0x01
	downTok := "v3:" + base64.StdEncoding.EncodeToString(downRaw)
	_ = c.putPushedDeviceToken("u-age-1", downTok, 0, false)
	if got := c.resolveDeviceToken(freshAcc); got != "" {
		t.Fatalf("maxAge>0 时离线降级票应停发，实发 %q", got)
	}
}

func TestDeviceTokenFileJSONAndMtimeMaxAge(t *testing.T) {
	c := New()
	c.SetDeviceTokenMaxLen(DefaultDeviceTokenMaxLen)
	dir := t.TempDir()
	fp := filepath.Join(dir, "dt.txt")
	tok := "v3:plain-file-token-xyz"
	if err := os.WriteFile(fp, []byte(`{"token":"`+tok+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	invalidateDeviceTokenFileCache()
	c.SetDeviceTokenConfig("", fp, false)
	c.SetDeviceTokenMaxAge(5 * time.Minute)
	if got := c.resolveDeviceToken(nil); got != tok {
		t.Fatalf("JSON 文件刚写入 5 分钟内应正常返回解析出的纯 token，实得 %q", got)
	}
	// 把文件 mtime 改到 10 分钟前：清缓存后非 v3（无内嵌签发时刻）退回 mtime 判超龄。
	old := time.Now().Add(-10 * time.Minute)
	if err := os.Chtimes(fp, old, old); err != nil {
		t.Fatal(err)
	}
	invalidateDeviceTokenFileCache()
	if got := c.resolveDeviceToken(nil); got != "" {
		t.Fatalf("mtime 超龄且非 v3 的文件票应停发，实得 %q", got)
	}
	// 文件内容是畸形 JSON：不应把 JSON 原文发出去。
	badFp := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badFp, []byte(`{"foo":"bar"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readDeviceTokenFile(badFp, 131072); got != "" {
		t.Fatalf("畸形 JSON 文件不得作为 token 返回: %q", got)
	}
}
