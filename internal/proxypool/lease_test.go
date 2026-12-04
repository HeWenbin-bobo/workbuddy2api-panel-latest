package proxypool

import (
	"os"
	"testing"
	"time"
)

// TestRandomLeaseIsSticky 「随机」绑定在租约期内必须固定走同一条节点：这是本次
// 修复的核心承诺——原来每个请求重抽，同一个号的出口一直在漂。
func TestRandomLeaseIsSticky(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	b := addProxy(t, m, "http://127.0.0.1:1081")
	healthyNode(m, a)
	healthyNode(m, b)
	first, ok, err := m.selectLocked("u1", "cn")
	if err != nil || !ok {
		t.Fatalf("select: ok=%v err=%v", ok, err)
	}
	for i := 0; i < 50; i++ {
		n, ok, err := m.selectLocked("u1", "cn")
		if err != nil || !ok {
			t.Fatalf("第 %d 次 select 失败: %v", i, err)
		}
		if n.ID != first.ID {
			t.Fatalf("租约期内出口变了：%s → %s（第 %d 次）", first.ID, n.ID, i+1)
		}
	}
}

// TestRandomLeaseRotatesAfterExpiry 租约到期后要换一条，且**尽量**不是原来那条。
func TestRandomLeaseRotatesAfterExpiry(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	b := addProxy(t, m, "http://127.0.0.1:1081")
	healthyNode(m, a)
	healthyNode(m, b)
	first, _, _ := m.selectLocked("u1", "cn")
	// 手工把租约推到过期
	m.mu.Lock()
	l := m.leases["u1"]
	l.expires = time.Now().Add(-time.Second)
	m.leases["u1"] = l
	m.mu.Unlock()
	second, ok, err := m.selectLocked("u1", "cn")
	if err != nil || !ok {
		t.Fatalf("到期后 select: ok=%v err=%v", ok, err)
	}
	if second.ID == first.ID {
		t.Fatalf("到期后应尽量换一条，仍挑到 %s", first.ID)
	}
}

// TestLeaseSingleNodeStaysOnIt 只有一条可用节点时到期也只能是它——不能因为
// 「尽量换一条」就报错或直连。
func TestLeaseSingleNodeStaysOnIt(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	healthyNode(m, a)
	for i := 0; i < 5; i++ {
		n, ok, err := m.selectLocked("u1", "cn")
		if err != nil || !ok || n.ID != a {
			t.Fatalf("单节点应始终走它：%v %v %v", n.ID, ok, err)
		}
		m.mu.Lock()
		l := m.leases["u1"]
		l.expires = time.Now().Add(-time.Second)
		m.leases["u1"] = l
		m.mu.Unlock()
	}
}

// TestLeaseSpreadsAcrossAccounts 号少节点多时，不同账号应落在不同节点上
// （租约按「已被租用的账号数最少」挑）。
func TestLeaseSpreadsAcrossAccounts(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	b := addProxy(t, m, "http://127.0.0.1:1081")
	c := addProxy(t, m, "http://127.0.0.1:1082")
	for _, id := range []string{a, b, c} {
		healthyNode(m, id)
	}
	seen := map[string]string{}
	for _, uid := range []string{"u1", "u2", "u3"} {
		n, ok, err := m.selectLocked(uid, "cn")
		if err != nil || !ok {
			t.Fatalf("%s: %v", uid, err)
		}
		seen[uid] = n.ID
	}
	if len(seen) != 3 || seen["u1"] == seen["u2"] || seen["u2"] == seen["u3"] || seen["u1"] == seen["u3"] {
		t.Fatalf("3 个号 3 条节点应各占一条，实际 %v", seen)
	}
}

// TestLeaseDroppedWhenNodeDisabled 节点被停用时租约必须立刻失效，否则「停用」
// 对已租出去的号不生效（请求还在往停掉的节点上打）。
func TestLeaseDroppedWhenNodeDisabled(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	b := addProxy(t, m, "http://127.0.0.1:1081")
	healthyNode(m, a)
	healthyNode(m, b)
	// 先把 u1 钉到 a 上（手工登记租约，避免随机挑到 b）
	m.mu.Lock()
	m.leases["u1"] = lease{proxyID: a, realm: "cn", expires: time.Now().Add(time.Hour)}
	m.mu.Unlock()
	off := false
	if err := m.Update(a, Input{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	n, ok, err := m.selectLocked("u1", "cn")
	if err != nil || !ok {
		t.Fatalf("select: ok=%v err=%v", ok, err)
	}
	if n.ID != b {
		t.Fatalf("停用 a 后 u1 应改走 b，实际 %s", n.ID)
	}
}

// TestLeaseDroppedWhenNodeDeleted 节点被删同理。
func TestLeaseDroppedWhenNodeDeleted(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	b := addProxy(t, m, "http://127.0.0.1:1081")
	healthyNode(m, a)
	healthyNode(m, b)
	m.mu.Lock()
	m.leases["u1"] = lease{proxyID: a, realm: "cn", expires: time.Now().Add(time.Hour)}
	m.mu.Unlock()
	if err := m.Delete(a); err != nil {
		t.Fatal(err)
	}
	n, ok, err := m.selectLocked("u1", "cn")
	if err != nil || !ok || n.ID != b {
		t.Fatalf("删掉 a 后应改走 b：%v %v %v", n.ID, ok, err)
	}
}

// TestLeaseRespectsRealmChange 分区默认出口改了，该域已租出去的号必须重挑——
// 否则「刚改的默认出口」对它们静默不生效。
func TestLeaseRespectsRealmChange(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	healthyNode(m, a)
	m.mu.Lock()
	m.leases["u1"] = lease{proxyID: a, realm: "cn", expires: time.Now().Add(time.Hour)}
	m.mu.Unlock()
	if err := m.BindRealm("cn", Binding{Mode: "direct"}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := m.selectLocked("u1", "cn"); err != nil || ok {
		t.Fatalf("分区改成直连后不该再走代理：ok=%v err=%v", ok, err)
	}
}

// TestLeaseOffWhenSettingsZero 显式把租约设成 0 是允许的回滚路径（虽然面板
// 最小值是 1）；validate 只拒负数和过大值。
func TestLeaseValidateRange(t *testing.T) {
	base := DefaultSettings()
	zero := 0
	base.LeaseMinutes = &zero
	if err := base.validate(); err != nil {
		t.Fatalf("lease_minutes=0 应合法（回滚路径）：%v", err)
	}
	neg := -1
	base.LeaseMinutes = &neg
	if err := base.validate(); err == nil {
		t.Fatal("负数应被拒绝")
	}
	big := 20000
	base.LeaseMinutes = &big
	if err := base.validate(); err == nil {
		t.Fatal("超过 10080 应被拒绝")
	}
}

// TestSettingsLeaseDefaultsWhenMissing 老配置没有 lease_minutes 键时必须按
// 默认 30 分钟工作，而不是 0（0 = 每个请求重抽，正是本次要修的毛病）。
func TestSettingsLeaseDefaultsWhenMissing(t *testing.T) {
	var s Settings
	if got := s.leaseMinutes(); got != DefaultLeaseMinutes {
		t.Fatalf("缺键应回落默认 %d，实际 %d", DefaultLeaseMinutes, got)
	}
}

// TestAutoRepairMovesOrphans 订阅更新把旧节点换掉后，绑在已删节点上的号要自动迁走。
func TestAutoRepairMovesOrphans(t *testing.T) {
	m := testManager(t, "")
	old := addProxy(t, m, "http://127.0.0.1:1080")
	keep := addProxy(t, m, "http://127.0.0.1:1081")
	healthyNode(m, keep)
	if err := m.Bind("u1", Binding{Mode: "fixed", ProxyID: old}); err != nil {
		t.Fatal(err)
	}
	if err := m.Bind("u2", Binding{Mode: "fixed", ProxyID: keep}); err != nil {
		t.Fatal(err)
	}
	// 订阅更新会把旧节点整条换掉——现实里是 Import 之后旧节点不再出现，
	// 这里用 Unbind + Delete 模拟（Delete 对已绑节点返回 ErrBound 是刻意的保护）。
	if err := m.Unbind("u1"); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(old); err != nil {
		t.Fatal(err)
	}
	// 恢复成「孤儿绑定」：直接写盘模拟订阅更新前就存在的绑定指向已删节点。
	m.mu.Lock()
	m.data.Bindings["u1"] = Binding{Mode: "fixed", ProxyID: old}
	m.mu.Unlock()
	n, err := m.AutoRepair()
	if err != nil || n != 1 {
		t.Fatalf("应迁走 1 个号，实际 %d err=%v", n, err)
	}
	if got := m.Snapshot().Bindings["u1"].ProxyID; got != keep {
		t.Fatalf("u1 应迁到 %s，实际 %s", keep, got)
	}
	// u2 本来就绑在现有节点上，不该被动
	if got := m.Snapshot().Bindings["u2"].ProxyID; got != keep {
		t.Fatalf("u2 不该被动，实际 %s", got)
	}
}

// TestAutoRepairLeavesDisabledNodesAlone 停用 ≠ 删除：停用是运维的临时决定，
// 自动迁走等于把决定抹掉（过一会儿可能又启用）。
func TestAutoRepairLeavesDisabledNodesAlone(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	b := addProxy(t, m, "http://127.0.0.1:1081")
	healthyNode(m, a)
	healthyNode(m, b)
	if err := m.Bind("u1", Binding{Mode: "fixed", ProxyID: a}); err != nil {
		t.Fatal(err)
	}
	off := false
	if err := m.Update(a, Input{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if n, err := m.AutoRepair(); err != nil || n != 0 {
		t.Fatalf("停用的节点不该被自动迁走：n=%d err=%v", n, err)
	}
	if got := m.Snapshot().Bindings["u1"].ProxyID; got != a {
		t.Fatalf("u1 绑定被改动：%s", got)
	}
}

// TestAutoRepairThrottled 节流：连续调用不会每轮都扫/迁。
func TestAutoRepairThrottled(t *testing.T) {
	m := testManager(t, "")
	old := addProxy(t, m, "http://127.0.0.1:1080")
	keep := addProxy(t, m, "http://127.0.0.1:1081")
	healthyNode(m, keep)
	if err := m.Bind("u1", Binding{Mode: "fixed", ProxyID: old}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.AutoRepair(); err != nil { // 第一次：无孤儿，记下时刻
		t.Fatal(err)
	}
	if err := m.Unbind("u1"); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(old); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.data.Bindings["u1"] = Binding{Mode: "fixed", ProxyID: old}
	m.mu.Unlock()
	if n, err := m.AutoRepair(); err != nil || n != 0 {
		t.Fatalf("节流期内不该再迁：n=%d err=%v", n, err)
	}
	// 把上次时刻推到节流窗外，应当立刻生效
	m.mu.Lock()
	m.lastAutoRepair = time.Now().Add(-autoRepairMinGap - time.Second)
	m.mu.Unlock()
	if n, err := m.AutoRepair(); err != nil || n != 1 {
		t.Fatalf("节流窗外应迁走 1 个：n=%d err=%v", n, err)
	}
}

// TestLoadToleratesOrphanBinding 订阅更新把节点整条换掉后，落盘的绑定会指向
// 已不存在的节点。这在运营里是常态（URL 变了就是新 ID），**不是配置损坏**：
// 原来 New() 在这里直接返回错误，整个进程起不来——AutoRepair 根本没机会跑。
// 2026-12-04 端到端实测命中（容器重启后 "proxy pool: proxy not found" 退出）。
func TestLoadToleratesOrphanBinding(t *testing.T) {
	path := t.TempDir() + "/proxy-pool.json"
	raw := `{"proxies":[{"id":"keep","name":"k","url":"http://127.0.0.1:1080","enabled":true}],
		"bindings":{"u1":{"mode":"fixed","proxy_id":"gone"},"u2":{"mode":"fixed","proxy_id":"keep"}},
		"health":{"url":"https://www.workbuddy.cn/","interval_seconds":60,"timeout_seconds":10,"failure_threshold":3,"success_threshold":2}}`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := New(path, nil, nil)
	if err != nil {
		t.Fatalf("指向已删节点的绑定不该让启动失败：%v", err)
	}
	defer m.Close()
	if got := m.Snapshot().Bindings["u1"].ProxyID; got != "gone" {
		t.Fatalf("悬空绑定应原样保留待修复，实际 %q", got)
	}
	// AutoRepair 应把它迁到现有节点
	if n, err := m.AutoRepair(); err != nil || n != 1 {
		t.Fatalf("应迁走 1 个悬空绑定：n=%d err=%v", n, err)
	}
	if got := m.Snapshot().Bindings["u1"].ProxyID; got != "keep" {
		t.Fatalf("u1 应迁到 keep，实际 %q", got)
	}
}

// TestLoadRejectsCorruptBinding 但「配置本身写坏了」仍要拒绝：fixed 没有
// proxy_id、random 带了 proxy_id、mode 拼错。
func TestLoadRejectsCorruptBinding(t *testing.T) {
	for _, bindings := range []string{
		`{"u1":{"mode":"fixed"}}`,
		`{"u1":{"mode":"random","proxy_id":"x"}}`,
		`{"u1":{"mode":"bogus"}}`,
	} {
		path := t.TempDir() + "/proxy-pool.json"
		raw := `{"proxies":[],"bindings":` + bindings + `,
			"health":{"url":"https://www.workbuddy.cn/","interval_seconds":60,"timeout_seconds":10,"failure_threshold":3,"success_threshold":2}}`
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if m, err := New(path, nil, nil); err == nil {
			m.Close()
			t.Fatalf("损坏的绑定应被拒绝：%s", bindings)
		}
	}
}

// TestConfigureSameSettingsKeepsLeases 面板每次保存都会 PUT 一遍完整设置；
// Settings 含 *int 后 == 比的是指针，同一份值也会判成「变了」→ 清空全部租约
// → 所有账号重挑出口。那正是「出口漂移」要避免的（2026-12-04 自查命中）。
func TestConfigureSameSettingsKeepsLeases(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	healthyNode(m, a)
	if _, ok, err := m.selectLocked("u1", "cn"); err != nil || !ok {
		t.Fatal(err)
	}
	snap := m.Snapshot().Health
	// 面板传来的是「同值的新对象」（新分配的 *int），不是同一个指针。
	v := snap.leaseMinutes()
	snap.LeaseMinutes = &v
	if err := m.Configure(snap); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	_, stillThere := m.leases["u1"]
	m.mu.Unlock()
	if !stillThere {
		t.Fatal("同值设置不该清空租约（会让所有账号重挑出口）")
	}
}

// TestConfigureChangedSettingsClearsLeases 真改了设置才该清空。
func TestConfigureChangedSettingsClearsLeases(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	healthyNode(m, a)
	if _, ok, err := m.selectLocked("u1", "cn"); err != nil || !ok {
		t.Fatal(err)
	}
	snap := m.Snapshot().Health
	v := 5
	snap.LeaseMinutes = &v
	if err := m.Configure(snap); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	_, stillThere := m.leases["u1"]
	m.mu.Unlock()
	if stillThere {
		t.Fatal("改了租约时长应清空旧租约（旧时长不再成立）")
	}
}

// TestBindClearsLease 改绑定后旧租约必须作废：留着会让 used 计数把一条其实
// 没人用的节点当成「被租着」，其它账号轮换时避开它，最长一个租约期分布偏斜。
func TestBindClearsLease(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	b := addProxy(t, m, "http://127.0.0.1:1081")
	healthyNode(m, a)
	healthyNode(m, b)
	if _, ok, err := m.selectLocked("u1", "cn"); err != nil || !ok {
		t.Fatal(err)
	}
	m.mu.Lock()
	_, had := m.leases["u1"]
	m.mu.Unlock()
	if !had {
		t.Fatal("前提：u1 应有租约")
	}
	if err := m.Bind("u1", Binding{Mode: "fixed", ProxyID: b}); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	_, still := m.leases["u1"]
	m.mu.Unlock()
	if still {
		t.Fatal("改绑定后旧租约应作废")
	}
}

// TestDistributeClearsLease 批量分配同样要让旧租约作废。
func TestDistributeClearsLease(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	healthyNode(m, a)
	if _, ok, err := m.selectLocked("u1", "cn"); err != nil || !ok {
		t.Fatal(err)
	}
	if _, err := m.Distribute([]Target{{UID: "u1", Realm: "cn"}}, "", false); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	_, still := m.leases["u1"]
	m.mu.Unlock()
	if still {
		t.Fatal("分配后旧租约应作废")
	}
}

// TestPickForLoginCountsLeases 登录按负载挑节点时租约也要算：默认模式就是
// 「随机 + 租约」，只看固定绑定会得到全 0，新号有 1/3 概率被永久钉在已满载的节点上。
func TestPickForLoginCountsLeases(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	b := addProxy(t, m, "http://127.0.0.1:1081")
	healthyNode(m, a)
	healthyNode(m, b)
	// a 上压 5 条有效租约，b 空载；30 次挑节点一次都不该挑 a。
	m.mu.Lock()
	for i := 0; i < 5; i++ {
		m.leases[string(rune('x'+i))] = lease{proxyID: a, realm: "cn", expires: time.Now().Add(time.Hour)}
	}
	m.mu.Unlock()
	for i := 0; i < 30; i++ {
		if got := m.PickForLogin(); got == a {
			t.Fatalf("a 已承载 5 条租约、b 空载，第 %d 次仍挑到 a", i+1)
		}
	}
}

// TestAutoRepairReportsOrphansWithoutCandidates 有孤儿但池里没有启用节点时
// 必须返回可记录的信号，不能静默返回 0——运维只会看到 503，看不到原因。
func TestAutoRepairReportsOrphansWithoutCandidates(t *testing.T) {
	m := testManager(t, "")
	old := addProxy(t, m, "http://127.0.0.1:1080")
	other := addProxy(t, m, "http://127.0.0.1:1081")
	off := false
	if err := m.Update(other, Input{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.data.Bindings["u1"] = Binding{Mode: "fixed", ProxyID: old}
	m.mu.Unlock()
	if err := m.Unbind("u1"); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(old); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.data.Bindings["u1"] = Binding{Mode: "fixed", ProxyID: old}
	m.mu.Unlock()
	n, err := m.AutoRepair()
	if err == nil {
		t.Fatalf("有孤儿但无启用节点时应报错让调用侧记日志，实际 n=%d err=nil", n)
	}
}
