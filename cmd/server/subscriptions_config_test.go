package main

// subscriptions_config_test.go 代理订阅配置的归一化与热生效。

import (
	"strings"
	"testing"
	"time"
)

func TestNormalizeSubscriptionsDefaults(t *testing.T) {
	// 模拟老配置：整个段缺失（JSON 缺键 → 零值）。用零值 Config（不是 Default()）：
	// 字段由类型系统保证同步，新增字段无需再手写匿名 struct。
	var c Config
	if err := c.normalizeSubscriptions(); err != nil {
		t.Fatal(err)
	}
	if c.Subscriptions.RefreshHours != 6 {
		t.Errorf("refresh_hours 缺省应为 6，得到 %d", c.Subscriptions.RefreshHours)
	}
	if c.Subscriptions.SSRFMode != "strict" {
		t.Errorf("ssrf_mode 缺省应为 strict（安全优先），得到 %q", c.Subscriptions.SSRFMode)
	}
	if c.Subscriptions.MaxSwitchPerDay != 0 {
		// 零值 0 = 关闭换线。注意：Default() 里写的是 1，只有「配置里显式省略」
		// 才会走到 0——这是有意的：0 是合法值（关闭），不能钳成 1。
		t.Logf("max_switch_per_day 零值保持 0（关闭）: %d", c.Subscriptions.MaxSwitchPerDay)
	}
	// repair_retired 缺键 = 默认开启（*bool 归一，同 auth_hold_enabled）。
	if c.Subscriptions.RepairRetired == nil || !*c.Subscriptions.RepairRetired {
		t.Errorf("repair_retired 缺键应归一成 true（默认开启退役修复），得到 %v", c.Subscriptions.RepairRetired)
	}
	if c.Subscriptions.SwitchMaxAccountsPerTick != 0 || c.Subscriptions.SwitchMinHealthyNodes != 0 || c.Subscriptions.FailoverAllowOverflow {
		t.Errorf("熔断/溢出默认值应为 0/0/false: %+v", c.Subscriptions)
	}
}

func TestNormalizeSubscriptionsClamp(t *testing.T) {
	c := Default()
	c.Subscriptions.RefreshHours = 999
	c.Subscriptions.MaxSwitchPerDay = -5
	if err := c.normalizeSubscriptions(); err != nil {
		t.Fatal(err)
	}
	if c.Subscriptions.RefreshHours != 168 {
		t.Errorf("refresh_hours 上限应为 168，得到 %d", c.Subscriptions.RefreshHours)
	}
	if c.Subscriptions.MaxSwitchPerDay != 0 {
		t.Errorf("负数应归一成 0，得到 %d", c.Subscriptions.MaxSwitchPerDay)
	}
}

func TestNormalizeSubscriptionsRejectsBadMode(t *testing.T) {
	c := Default()
	c.Subscriptions.SSRFMode = "loose"
	if err := c.normalizeSubscriptions(); err == nil {
		t.Fatal("非法 ssrf_mode 应报错（不能静默回落 lenient）")
	}
}

func TestNormalizeSubscriptionsHosts(t *testing.T) {
	c := Default()
	c.Subscriptions.SSRFAllowHosts = []string{" Air.Example.COM ", "", "cdn.example.net"}
	if err := c.normalizeSubscriptions(); err != nil {
		t.Fatal(err)
	}
	if len(c.Subscriptions.SSRFAllowHosts) != 2 || c.Subscriptions.SSRFAllowHosts[0] != "air.example.com" {
		t.Fatalf("主机名应 trim + 小写并去掉空项，得到 %v", c.Subscriptions.SSRFAllowHosts)
	}
	for _, bad := range []string{"https://air.example.com", "air.example.com/api", "air.example.com:8080"} {
		c := Default()
		c.Subscriptions.SSRFAllowHosts = []string{bad}
		if err := c.normalizeSubscriptions(); err == nil {
			t.Errorf("含协议/路径/端口的主机 %q 应报错（永远匹配不上）", bad)
		}
	}
}

func TestSubscriptionConfigOf(t *testing.T) {
	c := Default()
	c.Subscriptions.RefreshHours = 12
	c.Subscriptions.SSRFMode = "lenient"
	c.Subscriptions.SSRFAllowHosts = []string{"a.example.com"}
	c.Subscriptions.MaxSwitchPerDay = 2
	c.Subscriptions.SwitchMaxAccountsPerTick = 5
	c.Subscriptions.SwitchMinHealthyNodes = 3
	c.Subscriptions.FailoverAllowOverflow = true
	off := false
	c.Subscriptions.RepairRetired = &off
	got := subscriptionConfigOf(c)
	if got.RefreshInterval.Hours() != 12 || got.SSRFMode != "lenient" ||
		len(got.AllowHosts) != 1 || got.MaxSwitchPerDay != 2 ||
		got.SwitchMaxAccountsPerTick != 5 || got.SwitchMinHealthyNodes != 3 ||
		!got.FailoverAllowOverflow || got.RepairRetired == nil || *got.RepairRetired {
		t.Fatalf("subscriptionConfigOf 映射不对: %+v", got)
	}
	if def := subscriptionConfigOf(nil); def.SSRFMode != "strict" {
		t.Fatalf("nil 配置应回落默认（strict），得到 %+v", def)
	}
	// 默认：repair_retired 缺键 = true（*bool 归一），由 Default() 填充。
	def := Default()
	if def.Subscriptions.RepairRetired == nil || !*def.Subscriptions.RepairRetired {
		t.Fatalf("Default() 的 repair_retired 应为 true，得到 %v", def.Subscriptions.RepairRetired)
	}
}

// TestNormalizeSubscriptionsFuseClamp 熔断/溢出配置的钳制：负数归零、超上限钳到 1000。
func TestNormalizeSubscriptionsFuseClamp(t *testing.T) {
	c := Default()
	c.Subscriptions.SwitchMaxAccountsPerTick = -1
	c.Subscriptions.SwitchMinHealthyNodes = 99999
	if err := c.normalizeSubscriptions(); err != nil {
		t.Fatal(err)
	}
	if c.Subscriptions.SwitchMaxAccountsPerTick != 0 {
		t.Errorf("负的单轮上限应归零，得到 %d", c.Subscriptions.SwitchMaxAccountsPerTick)
	}
	if c.Subscriptions.SwitchMinHealthyNodes != 1000 {
		t.Errorf("健康候选下限超上限应钳到 1000，得到 %d", c.Subscriptions.SwitchMinHealthyNodes)
	}
	// 显式 false 的 repair_retired 必须保留（不能被缺键归一改成 true）。
	off := false
	c2 := Default()
	c2.Subscriptions.RepairRetired = &off
	if err := c2.normalizeSubscriptions(); err != nil {
		t.Fatal(err)
	}
	if c2.Subscriptions.RepairRetired == nil || *c2.Subscriptions.RepairRetired {
		t.Errorf("显式 repair_retired=false 应保留，得到 %v", c2.Subscriptions.RepairRetired)
	}
}

// TestSubscriptionsNotRestartRequired 五个键都热生效，不该出现在重启清单里。
func TestSubscriptionsNotRestartRequired(t *testing.T) {
	a := Default()
	b := Default()
	b.Subscriptions.RefreshHours = 12
	b.Subscriptions.SSRFMode = "lenient"
	b.Subscriptions.SSRFAllowHosts = []string{"x.example.com"}
	b.Subscriptions.MaxSwitchPerDay = 3
	b.Subscriptions.SwitchUnhealthyGraceMinutes = 30
	for _, f := range restartRequiredFields(a, b) {
		if strings.HasPrefix(f, "subscriptions.") {
			t.Fatalf("subscriptions.* 应热生效，不该要求重启: %s", f)
		}
	}
}

// TestNormalizeSwitchGrace 防抖时长归一化：缺键/非正数 → 默认 10；超一天钳到 1440。
func TestNormalizeSwitchGrace(t *testing.T) {
	for _, tc := range []struct{ in, want int }{
		{0, 10},   // 缺键（零值）
		{-5, 10},  // 非正数按缺键处理（0 = 立刻换，正是要防的抖动形态）
		{30, 30},  // 正常值原样
		{99999, 1440}, // 上限一天
	} {
		c := Default()
		c.Subscriptions.SwitchUnhealthyGraceMinutes = tc.in
		if err := c.normalizeSubscriptions(); err != nil {
			t.Fatal(err)
		}
		if got := c.Subscriptions.SwitchUnhealthyGraceMinutes; got != tc.want {
			t.Errorf("输入 %d 应归一成 %d，得到 %d", tc.in, tc.want, got)
		}
	}
	// 映射到运行时策略：分钟 → Duration。
	c := Default()
	c.Subscriptions.SwitchUnhealthyGraceMinutes = 25
	if got := subscriptionConfigOf(c).SwitchUnhealthyGrace; got != 25*time.Minute {
		t.Errorf("subscriptionConfigOf 应把分钟转成 Duration，得到 %v", got)
	}
}
