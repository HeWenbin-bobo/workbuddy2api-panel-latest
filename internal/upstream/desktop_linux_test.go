package upstream

import (
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// TestDesktopUAForLinuxClient client_platform=linux 时桌面端 UA 必须与 chat 同源：
// WorkBuddy/5.11.8 WorkBuddy/5.11.8 CLI/2.176.0，而不是 5.13.2 / CLI 2.185.0。
// 非 linux 路径零变化（既有 TestDesktopUAPerRealm 不回归）。
func TestDesktopUAForLinuxClient(t *testing.T) {
	c := &Client{ClientPlatform: "linux"}
	a := &auth.Auth{UID: "u-linux", AccessToken: "at"}
	got := c.desktopUAFor(a)
	want := "WorkBuddy/5.11.8 WorkBuddy/5.11.8 CLI/2.176.0"
	if got != want {
		t.Fatalf("linux 桌面 UA=%q want %q", got, want)
	}
	// 非 linux（默认 Windows 桌面）保持 5.13.2 / CLI 2.185.0。
	c2 := &Client{}
	got2 := c2.desktopUAFor(a)
	want2 := "WorkBuddy/5.13.2 WorkBuddy/5.13.2 CLI/2.185.0"
	if got2 != want2 {
		t.Fatalf("非 linux 桌面 UA=%q want %q（不应被 linux 分支影响）", got2, want2)
	}
	// global 账号即使 client_platform=linux 也不走 linux（linuxClientFor 仅 CN）。
	g := globalAuth()
	got3 := c.desktopUAFor(g)
	want3 := "workbuddy-ai/5.13.4 workbuddy-ai/5.13.4 CLI/2.185.0"
	if got3 != want3 {
		t.Fatalf("global 桌面 UA=%q want %q（global 不走 linux 分支）", got3, want3)
	}
}
