package panel

import (
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/loginsite"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// TestLinuxDeviceTokenNotSentOnLoginLeg client_platform=linux 时登录链路（deviceTokenFor）
// 必须返回空串（不发 X-Device-Token），且 HeadersForState 补 X-Device-Token-Error——
// 与运行期 resolveDeviceTokenDetail 同源（R1 报告 P1-1）。
func TestLinuxDeviceTokenNotSentOnLoginLeg(t *testing.T) {
	linux := New(Config{Upstream: &upstream.Client{ClientPlatform: "linux", DeviceToken: "v3:must-not-be-sent"}})
	if got := linux.deviceTokenFor(linux.loginSite(loginsite.SiteCN)); got != "" {
		t.Fatalf("linux 下登录链路 deviceTokenFor=%q want 空串（不发 X-Device-Token）", got)
	}
	// 非 linux 仍正常返回令牌。
	plain := New(Config{Upstream: &upstream.Client{DeviceToken: "v3:token"}})
	if got := plain.deviceTokenFor(plain.loginSite(loginsite.SiteCN)); got != "v3:token" {
		t.Fatalf("非 linux deviceTokenFor=%q want v3:token", got)
	}
}

// TestHeadersForStateLinuxCarriesDeviceTokenError HeadersForState 在 linux 站点下必须
// 带 X-Device-Token-Error 且不带 X-Device-Token。
func TestHeadersForStateLinuxCarriesDeviceTokenError(t *testing.T) {
	linuxSite := loginsite.ForRealm(loginsite.RealmCN).AsLinuxClient()
	h := linuxSite.HeadersForState("v3:must-not-be-sent")
	if _, has := h["X-Device-Token"]; has {
		t.Fatalf("linux HeadersForState 不应带 X-Device-Token: %v", h)
	}
	if got := h["X-Device-Token-Error"]; got != loginsite.LinuxDeviceTokenError {
		t.Fatalf("linux HeadersForState X-Device-Token-Error=%q want %q", got, loginsite.LinuxDeviceTokenError)
	}
	// 非 linux 站点不补 X-Device-Token-Error，且正常带 X-Device-Token。
	cnSite := loginsite.ForRealm(loginsite.RealmCN)
	h2 := cnSite.HeadersForState("v3:token")
	if _, has := h2["X-Device-Token-Error"]; has {
		t.Fatalf("非 linux HeadersForState 不应带 X-Device-Token-Error: %v", h2)
	}
	if got := h2["X-Device-Token"]; got != "v3:token" {
		t.Fatalf("非 linux HeadersForState X-Device-Token=%q want v3:token", got)
	}
	_ = strings.Contains
}

func TestLinuxLoginTokenAndAccountCarrySameDeviceTokenError(t *testing.T) {
	s := loginsite.ForRealm(loginsite.RealmCN).AsLinuxClient()
	for name, h := range map[string]map[string]string{
		"auth/token":    s.HeadersForToken(),
		"login/account": s.HeadersForAccount("access-token"),
	} {
		if _, has := h["X-Device-Token"]; has {
			t.Fatalf("%s linux 不应发 X-Device-Token", name)
		}
		if got := h["X-Device-Token-Error"]; got != loginsite.LinuxDeviceTokenError {
			t.Fatalf("%s X-Device-Token-Error=%q want %q", name, got, loginsite.LinuxDeviceTokenError)
		}
	}
	plain := loginsite.ForRealm(loginsite.RealmCN)
	if _, has := plain.HeadersForToken()["X-Device-Token-Error"]; has {
		t.Fatal("非 linux auth/token 不应新增 X-Device-Token-Error")
	}
	if _, has := plain.HeadersForAccount("access-token")["X-Device-Token-Error"]; has {
		t.Fatal("非 linux login/account 不应新增 X-Device-Token-Error")
	}
}
