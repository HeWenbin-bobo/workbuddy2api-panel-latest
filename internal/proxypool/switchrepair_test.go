package proxypool

// switchrepair_test.go 每日限次的出口迁移。

import (
	"strings"
	"testing"
	"time"
)

// setupSwitchPool 造一个池：两个同订阅节点 A/B + 一个其它订阅节点 C，
// 账号 u1 固定绑 A，并把 A 标成 unhealthy（可指定持续时长）。
func setupSwitchPool(t *testing.T) (m *Manager, nodeA, nodeB, nodeC string) {
	t.Helper()
	m = subManager(t)
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.copyLocked()
	d.Nodes = []node{
		{ID: "aaaa", Name: "A", URL: "http://a.example:8080", Enabled: true, Source: "sub1"},
		{ID: "bbbb", Name: "B", URL: "http://b.example:8080", Enabled: true, Source: "sub1"},
		{ID: "cccc", Name: "C", URL: "http://c.example:8080", Enabled: true, Source: "sub2"},
	}
	d.Bindings = map[string]Binding{"u1": {Mode: "fixed", ProxyID: "aaaa"}}
	if err := m.commitLocked(d); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"aaaa", "bbbb", "cccc"} {
		m.health[id] = health{status: "healthy"}
	}
	return m, "aaaa", "bbbb", "cccc"
}

func markUnhealthy(m *Manager, id string, since time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := m.health[id]
	h.status = "unhealthy"
	h.unhealthySince = since
	m.health[id] = h
}

// TestSwitchPrefersSameSubscription 节点退役 → 迁到同订阅的另一条，不跨订阅。
func TestSwitchPrefersSameSubscription(t *testing.T) {
	m, a, b, _ := setupSwitchPool(t)
	m.mu.Lock()
	for i := range m.data.Nodes {
		if m.data.Nodes[i].ID == a {
			m.data.Nodes[i].Retired = true
			m.data.Nodes[i].Enabled = false
		}
	}
	m.mu.Unlock()

	n, skipped, err := m.RepairSwitches()
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 || skipped != 0 {
		t.Fatalf("switched=%d skipped=%d want 1/0", n, skipped)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if got := m.data.Bindings["u1"].ProxyID; got != b {
		t.Fatalf("应迁到同订阅的 B，实际 %s", got)
	}
	rec := m.data.Switches["u1"]
	if rec.Count != 1 || rec.From != a || rec.To != b {
		t.Fatalf("换线记账不对: %+v", rec)
	}
	if rec.Day != switchDay(time.Now()) {
		t.Fatalf("记账日期应为今天: %s", rec.Day)
	}
}

// TestSwitchFallsBackToOtherSubscription 同订阅没有健康节点 → 才跨订阅。
func TestSwitchFallsBackToOtherSubscription(t *testing.T) {
	m, a, b, c := setupSwitchPool(t)
	// A 退役，B 也不可用。
	m.mu.Lock()
	for i := range m.data.Nodes {
		switch m.data.Nodes[i].ID {
		case a:
			m.data.Nodes[i].Retired = true
			m.data.Nodes[i].Enabled = false
		}
	}
	m.health[b] = health{status: "unhealthy"}
	m.mu.Unlock()

	if _, _, err := m.RepairSwitches(); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if got := m.data.Bindings["u1"].ProxyID; got != c {
		t.Fatalf("同订阅无可用节点时应跨订阅迁到 C，实际 %s", got)
	}
}

// TestSwitchDailyCap 一天换一次；第二次拒绝，且 selectLocked 报专门的文案。
//
// 注意：退役修复默认与每日额度解耦（repair_retired=true）——这里关掉它才能验证
// 旧的「退役也受额度约束」语义；新语义（退役不受额度阻塞）见 TestRepairSwitchesRetiredCapZero。
func TestSwitchDailyCap(t *testing.T) {
	m, a, b, _ := setupSwitchPool(t)
	off := false
	if err := m.ConfigureSubscriptions(SubscriptionConfig{
		RefreshInterval: time.Hour, SSRFMode: SSRFModeLenient, MaxSwitchPerDay: 1, RepairRetired: &off,
	}); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	for i := range m.data.Nodes {
		if m.data.Nodes[i].ID == a {
			m.data.Nodes[i].Retired = true
			m.data.Nodes[i].Enabled = false
		}
	}
	m.mu.Unlock()

	if n, _, _ := m.RepairSwitches(); n != 1 {
		t.Fatalf("第一次应换成功，得到 %d", n)
	}

	// 新节点 B 也退役：额度已用完，不能再换。
	m.mu.Lock()
	for i := range m.data.Nodes {
		if m.data.Nodes[i].ID == b {
			m.data.Nodes[i].Retired = true
			m.data.Nodes[i].Enabled = false
		}
	}
	m.mu.Unlock()

	n, skipped, err := m.RepairSwitches()
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 || skipped != 1 {
		t.Fatalf("额度用完后不应再换：switched=%d skipped=%d", n, skipped)
	}
	m.mu.Lock()
	bound := m.data.Bindings["u1"].ProxyID
	m.mu.Unlock()
	if bound != b {
		t.Fatalf("绑定不该变，得到 %s", bound)
	}

	// selectLocked 必须报「额度用完」而不是笼统的 no healthy proxy。
	_, _, selErr := m.selectLocked("u1", "cn")
	if selErr == nil {
		t.Fatal("应报错")
	}
	var pe *Error
	if !asError(selErr, &pe) {
		t.Fatalf("应是 *proxypool.Error，得到 %T", selErr)
	}
	if !strings.Contains(pe.Reason, "daily switch cap") {
		t.Fatalf("文案应说明额度用完，得到 %q", pe.Reason)
	}
}

// TestSwitchCounterResetsNextDay 昨天的记账不占今天的额度。
func TestSwitchCounterResetsNextDay(t *testing.T) {
	m, a, b, _ := setupSwitchPool(t)
	m.mu.Lock()
	for i := range m.data.Nodes {
		if m.data.Nodes[i].ID == a {
			m.data.Nodes[i].Retired = true
			m.data.Nodes[i].Enabled = false
		}
	}
	// 记一笔「昨天已经换过」。
	m.data.Switches["u1"] = switchRec{Day: "2000-01-01", Count: 1, From: "x", To: "y"}
	m.mu.Unlock()

	n, _, err := m.RepairSwitches()
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("跨日后应能再换，得到 %d", n)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if got := m.data.Bindings["u1"].ProxyID; got != b {
		t.Fatalf("应迁到 B，得到 %s", got)
	}
	if m.data.Switches["u1"].Count != 1 {
		t.Fatalf("跨日后计数应重置为 1，得到 %d", m.data.Switches["u1"].Count)
	}
}

// TestSwitchNeedsGracePeriod 刚判 unhealthy 不换；超过 grace 才换。
func TestSwitchNeedsGracePeriod(t *testing.T) {
	m, a, b, _ := setupSwitchPool(t)
	markUnhealthy(m, a, time.Now()) // 刚刚

	if n, _, _ := m.RepairSwitches(); n != 0 {
		t.Fatalf("未过 grace 不该换，得到 %d", n)
	}
	markUnhealthy(m, a, time.Now().Add(-DefaultSwitchUnhealthyGrace-time.Minute))

	if n, _, _ := m.RepairSwitches(); n != 1 {
		t.Fatalf("过了 grace 应换，得到 %d", n)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if got := m.data.Bindings["u1"].ProxyID; got != b {
		t.Fatalf("应迁到 B，得到 %s", got)
	}
}

// TestSwitchGraceConfigurable 防抖时长来自配置（subscriptions.switch_unhealthy_grace_minutes）：
// 设 60 分钟时，不健康 30 分钟的节点不该被迁走；设 5 分钟时，30 分钟的应被迁走。
func TestSwitchGraceConfigurable(t *testing.T) {
	for _, tc := range []struct {
		grace     time.Duration
		wantMoved int
	}{
		{grace: time.Hour, wantMoved: 0},     // 30 分钟 < 60 分钟：不换
		{grace: 5 * time.Minute, wantMoved: 1}, // 30 分钟 > 5 分钟：换
	} {
		m, a, _, _ := setupSwitchPool(t)
		if err := m.ConfigureSubscriptions(SubscriptionConfig{
			RefreshInterval: time.Hour, SSRFMode: SSRFModeLenient,
			MaxSwitchPerDay: 1, SwitchUnhealthyGrace: tc.grace,
		}); err != nil {
			t.Fatal(err)
		}
		markUnhealthy(m, a, time.Now().Add(-30*time.Minute))
		n, _, err := m.RepairSwitches()
		if err != nil {
			t.Fatal(err)
		}
		if n != tc.wantMoved {
			t.Errorf("grace=%v 时 30 分钟不健康应迁 %d 个，得到 %d", tc.grace, tc.wantMoved, n)
		}
	}
}

// TestSwitchGraceDefaultWhenUnset 未装配策略（裸用/测试路径）时回落默认 10 分钟。
func TestSwitchGraceDefaultWhenUnset(t *testing.T) {
	m, a, _, _ := setupSwitchPool(t)
	markUnhealthy(m, a, time.Now().Add(-DefaultSwitchUnhealthyGrace-time.Minute))
	if n, _, _ := m.RepairSwitches(); n != 1 {
		t.Fatalf("零值 grace 应回落默认 10 分钟（已超），得到 %d", n)
	}
}

// TestSwitchSkipsManualDisable 手工停用的节点不触发迁移（运维的决定）。
func TestSwitchSkipsManualDisable(t *testing.T) {
	m, a, _, _ := setupSwitchPool(t)
	m.mu.Lock()
	for i := range m.data.Nodes {
		if m.data.Nodes[i].ID == a {
			m.data.Nodes[i].Enabled = false // 停用但未退役
		}
	}
	m.mu.Unlock()

	n, skipped, err := m.RepairSwitches()
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("手工停用不该触发换线，得到 %d", n)
	}
	_ = skipped
	m.mu.Lock()
	defer m.mu.Unlock()
	if got := m.data.Bindings["u1"].ProxyID; got != a {
		t.Fatalf("绑定不该变，得到 %s", got)
	}
}

// TestSwitchNoCandidateSpendsNoBudget 没有候选时不扣额度。
func TestSwitchNoCandidateSpendsNoBudget(t *testing.T) {
	m, a, b, c := setupSwitchPool(t)
	m.mu.Lock()
	for i := range m.data.Nodes {
		if m.data.Nodes[i].ID == a {
			m.data.Nodes[i].Retired = true
			m.data.Nodes[i].Enabled = false
		}
	}
	m.health[b] = health{status: "unhealthy"}
	m.health[c] = health{status: "unhealthy"}
	m.mu.Unlock()

	n, skipped, err := m.RepairSwitches()
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 || skipped != 1 {
		t.Fatalf("无候选：switched=%d skipped=%d want 0/1", n, skipped)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.data.Switches["u1"]; ok {
		t.Fatal("没换成就不该扣额度（不该有记账）")
	}
}

// TestSwitchLeavesRandomAndDirect random / direct 绑定不碰。
func TestSwitchLeavesRandomAndDirect(t *testing.T) {
	m := subManager(t)
	m.mu.Lock()
	d := m.copyLocked()
	d.Nodes = []node{
		{ID: "aaaa", Name: "A", URL: "http://a.example:8080", Enabled: true, Retired: true},
		{ID: "bbbb", Name: "B", URL: "http://b.example:8080", Enabled: true},
	}
	d.Bindings = map[string]Binding{
		"r1": {Mode: "random"},
		"d1": {Mode: "direct"},
	}
	if err := m.commitLocked(d); err != nil {
		t.Fatal(err)
	}
	m.health["bbbb"] = health{status: "healthy"}
	m.mu.Unlock()

	if n, _, err := m.RepairSwitches(); err != nil || n != 0 {
		t.Fatalf("random/direct 不该被换线: n=%d err=%v", n, err)
	}
}

// TestSwitchMaxZeroDisables MaxSwitchPerDay=0 时完全退回旧行为（repair_retired=false
// 时连退役也不迁；默认 repair_retired=true 的新语义见 TestRepairSwitchesRetiredCapZero）。
func TestSwitchMaxZeroDisables(t *testing.T) {
	m, a, _, _ := setupSwitchPool(t)
	off := false
	if err := m.ConfigureSubscriptions(SubscriptionConfig{
		RefreshInterval: time.Hour, SSRFMode: SSRFModeLenient, MaxSwitchPerDay: 0, RepairRetired: &off,
	}); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	for i := range m.data.Nodes {
		if m.data.Nodes[i].ID == a {
			m.data.Nodes[i].Retired = true
			m.data.Nodes[i].Enabled = false
		}
	}
	m.mu.Unlock()

	if n, _, _ := m.RepairSwitches(); n != 0 {
		t.Fatalf("MaxSwitchPerDay=0 应关闭自动换线，得到 %d", n)
	}
	// selectLocked 也应报原来的文案（不带 cap 提示）。
	_, _, selErr := m.selectLocked("u1", "cn")
	var pe *Error
	if selErr == nil || !asError(selErr, &pe) || pe.Reason != "no healthy proxy available" {
		t.Fatalf("关闭时文案应保持原样，得到 %v", selErr)
	}
}

// TestSwitchRealmDefaultNoCap realm 默认出口不受额度约束。
func TestSwitchRealmDefaultNoCap(t *testing.T) {
	m := subManager(t)
	m.mu.Lock()
	d := m.copyLocked()
	d.Nodes = []node{
		{ID: "aaaa", Name: "A", URL: "http://a.example:8080", Enabled: true, Retired: true},
		{ID: "bbbb", Name: "B", URL: "http://b.example:8080", Enabled: true},
		{ID: "cccc", Name: "C", URL: "http://c.example:8080", Enabled: true, Retired: true},
	}
	d.Realms = map[string]Binding{"cn": {Mode: "fixed", ProxyID: "aaaa"}}
	// 让账号额度已经用满：realm 迁移仍应发生。
	d.Switches = map[string]switchRec{}
	if err := m.commitLocked(d); err != nil {
		t.Fatal(err)
	}
	m.health["bbbb"] = health{status: "healthy"}
	m.health["cccc"] = health{status: "healthy"}
	m.mu.Unlock()

	n, _, err := m.RepairSwitches()
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("realm 默认出口应迁走，得到 %d", n)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if got := m.data.Realms["cn"].ProxyID; got != "bbbb" {
		t.Fatalf("realm 默认应迁到 B，得到 %s", got)
	}
}

// asError errors.As 的薄包装（避免测试文件再引 errors 包）。
func asError(err error, target **Error) bool {
	if e, ok := err.(*Error); ok {
		*target = e
		return true
	}
	return false
}
