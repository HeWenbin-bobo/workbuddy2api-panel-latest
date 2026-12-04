package proxypool

import (
	"strings"
	"testing"
)

// healthyNode 把节点标成探测可用。
func healthyNode(m *Manager, id string) {
	m.mu.Lock()
	m.health[id] = health{status: "healthy"}
	m.mu.Unlock()
}

// TestDistributeSpreadsEvenly 钉住分配的核心承诺：号摊开、不扎堆、同输入同结果。
func TestDistributeSpreadsEvenly(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	b := addProxy(t, m, "http://127.0.0.1:1081")
	c := addProxy(t, m, "http://127.0.0.1:1082")
	for _, id := range []string{a, b, c} {
		healthyNode(m, id)
	}
	targets := []Target{{UID: "u1", Realm: "cn"}, {UID: "u2", Realm: "cn"}, {UID: "u3", Realm: "cn"},
		{UID: "u4", Realm: "cn"}, {UID: "u5", Realm: "cn"}, {UID: "u6", Realm: "cn"}}
	res, err := m.Distribute(targets, "", false)
	if err != nil {
		t.Fatalf("Distribute: %v", err)
	}
	if res.Assigned != 6 || res.Nodes != 3 {
		t.Fatalf("assigned=%d nodes=%d, want 6/3", res.Assigned, res.Nodes)
	}
	// 6 个号 3 条节点：每条恰好 2 个。数量守恒要同时查「对象数」和「每节点数」。
	for id, n := range res.PerNode {
		if n != 2 {
			t.Errorf("节点 %s 分到 %d 个号，want 2（分布=%v）", id, n, res.PerNode)
		}
	}
	bind := m.Snapshot().Bindings
	if len(bind) != 6 {
		t.Fatalf("应写入 6 条绑定，实际 %d", len(bind))
	}
	// 同输入同结果：再跑一次（overwrite=true）不该改变任何绑定。
	before := map[string]string{}
	for uid, bd := range bind {
		before[uid] = bd.ProxyID
	}
	if _, err := m.Distribute(targets, "", true); err != nil {
		t.Fatalf("second Distribute: %v", err)
	}
	for uid, want := range before {
		if got := m.Snapshot().Bindings[uid].ProxyID; got != want {
			t.Errorf("%s 的绑定被重跑打乱：%s → %s", uid, want, got)
		}
	}
}

// TestDistributeNeverOverwritesDirect 「直连」是运维的明确决定，批量分配不得抹掉。
func TestDistributeNeverOverwritesDirect(t *testing.T) {
	m := testManager(t, "")
	id := addProxy(t, m, "http://127.0.0.1:1080")
	healthyNode(m, id)
	if err := m.Bind("keep", Binding{Mode: "direct"}); err != nil {
		t.Fatal(err)
	}
	res, err := m.Distribute([]Target{{UID: "keep", Realm: "cn"}, {UID: "new", Realm: "cn"}}, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if res.Assigned != 1 || res.Skipped != 1 {
		t.Fatalf("assigned=%d skipped=%d, want 1/1", res.Assigned, res.Skipped)
	}
	if b := m.Snapshot().Bindings["keep"]; b.Mode != "direct" {
		t.Fatalf("直连绑定被覆盖成 %+v", b)
	}
}

// TestDistributeLeavesHealthyBindingAlone 已绑在可用节点上的号重跑不动——哪怕
// overwrite=true：出口频繁变动本身就是风控信号，重跑分配不该是全池换 IP。
func TestDistributeLeavesHealthyBindingAlone(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	b := addProxy(t, m, "http://127.0.0.1:1081")
	healthyNode(m, a)
	healthyNode(m, b)
	if err := m.Bind("u1", Binding{Mode: "fixed", ProxyID: a}); err != nil {
		t.Fatal(err)
	}
	for _, overwrite := range []bool{false, true} {
		res, err := m.Distribute([]Target{{UID: "u1", Realm: "cn"}}, "", overwrite)
		if err != nil || res.Assigned != 0 || res.Skipped != 1 {
			t.Fatalf("overwrite=%v 不该改写可用绑定：%+v %v", overwrite, res, err)
		}
		if got := m.Snapshot().Bindings["u1"].ProxyID; got != a {
			t.Fatalf("u1 绑定被改动：%s", got)
		}
	}
}

// TestDistributeRepairsBrokenBinding overwrite 的语义是「修复」：绑在失效节点
// （已停用）上的号改写到可用节点；不给 overwrite 时保持原样、留给人工决定。
func TestDistributeRepairsBrokenBinding(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	b := addProxy(t, m, "http://127.0.0.1:1081")
	healthyNode(m, a)
	healthyNode(m, b)
	if err := m.Bind("u1", Binding{Mode: "fixed", ProxyID: a}); err != nil {
		t.Fatal(err)
	}
	off := false
	if err := m.Update(a, Input{Enabled: &off}); err != nil { // a 停用 → 绑定失效
		t.Fatal(err)
	}
	res, err := m.Distribute([]Target{{UID: "u1", Realm: "cn"}}, "", false)
	if err != nil || res.Assigned != 0 || res.Skipped != 1 {
		t.Fatalf("不带 overwrite 时应保持失效绑定：%+v %v", res, err)
	}
	if got := m.Snapshot().Bindings["u1"].ProxyID; got != a {
		t.Fatalf("不该动失效绑定，实际 %s", got)
	}
	if _, err := m.Distribute([]Target{{UID: "u1", Realm: "cn"}}, "", true); err != nil {
		t.Fatal(err)
	}
	if got := m.Snapshot().Bindings["u1"].ProxyID; got != b {
		t.Fatalf("overwrite 应把失效绑定修到可用节点 b，实际 %s", got)
	}
}

// TestDistributeRealmFilter 按域筛选时不动另一个域的号。
func TestDistributeRealmFilter(t *testing.T) {
	m := testManager(t, "")
	id := addProxy(t, m, "http://127.0.0.1:1080")
	healthyNode(m, id)
	res, err := m.Distribute([]Target{{UID: "c1", Realm: "cn"}, {UID: "g1", Realm: "global"}}, "global", false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Assigned != 1 {
		t.Fatalf("只该分配 global 的号，assigned=%d", res.Assigned)
	}
	bind := m.Snapshot().Bindings
	if _, ok := bind["c1"]; ok {
		t.Fatal("cn 的号不该被分配")
	}
	if bind["g1"].Mode != "fixed" {
		t.Fatal("global 的号应被分配")
	}
}

// TestDistributeRealmDirectIsRespected 该域默认直连时，该域的号一个都不分。
func TestDistributeRealmDirectIsRespected(t *testing.T) {
	m := testManager(t, "")
	id := addProxy(t, m, "http://127.0.0.1:1080")
	healthyNode(m, id)
	if err := m.BindRealm("cn", Binding{Mode: "direct"}); err != nil {
		t.Fatal(err)
	}
	res, err := m.Distribute([]Target{{UID: "u1", Realm: "cn"}}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Assigned != 0 || res.Skipped != 1 {
		t.Fatalf("分区默认直连的号不该被分配：%+v", res)
	}
}

// TestDistributeIgnoresTransientHealth 候选集只看「启用」，不看瞬时探测健康：
// 一次探测抖动就让整批号换出口，正是「出口在漂」要避免的。停用/删除才是运维
// 的明确决定，那才该触发重新分配。
func TestDistributeIgnoresTransientHealth(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	b := addProxy(t, m, "http://127.0.0.1:1081")
	healthyNode(m, a)
	// b 没探测（pending），仍应被当作候选——重启后探测没跑完是常态。
	res, err := m.Distribute([]Target{{UID: "u1", Realm: "cn"}, {UID: "u2", Realm: "cn"}}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if res.Nodes != 2 || res.Assigned != 2 {
		t.Fatalf("pending 节点应参与分配：nodes=%d assigned=%d", res.Nodes, res.Assigned)
	}
	if res.PerNode[a] != 1 || res.PerNode[b] != 1 {
		t.Fatalf("两个号应各占一条：%v", res.PerNode)
	}
}

// TestDistributeNoEnabledNodeFailsLoudly 一条启用节点都没有必须报错，不静默什么都不做。
func TestDistributeNoEnabledNodeFailsLoudly(t *testing.T) {
	m := testManager(t, "")
	id := addProxy(t, m, "http://127.0.0.1:1080")
	off := false
	if err := m.Update(id, Input{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Distribute([]Target{{UID: "u1", Realm: "cn"}}, "", false); err == nil {
		t.Fatal("无可用节点应报错")
	}
}

// TestDistributeWarnsWhenAccountsExceedNodes 号多于节点时如实告警「做不到一号一 IP」。
func TestDistributeWarnsWhenAccountsExceedNodes(t *testing.T) {
	m := testManager(t, "")
	id := addProxy(t, m, "http://127.0.0.1:1080")
	healthyNode(m, id)
	res, err := m.Distribute([]Target{{UID: "u1", Realm: "cn"}, {UID: "u2", Realm: "cn"}}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "做不到一号一 IP") {
			found = true
		}
	}
	if !found {
		t.Fatalf("号多于节点时应告警，实际 %v", res.Warnings)
	}
}

// TestDistributePersists 分配结果必须落盘：重启后不用重新分一遍。
func TestDistributePersists(t *testing.T) {
	path := t.TempDir() + "/proxy-pool.json"
	m := testManager(t, path)
	id := addProxy(t, m, "http://127.0.0.1:1080")
	healthyNode(m, id)
	if _, err := m.Distribute([]Target{{UID: "u1", Realm: "cn"}}, "", false); err != nil {
		t.Fatal(err)
	}
	m.Close()
	again, err := New(path, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if got := again.Snapshot().Bindings["u1"]; got.Mode != "fixed" || got.ProxyID != id {
		t.Fatalf("分配结果没落盘：%+v", got)
	}
}

// TestPickForLoginSpreadsNewAccounts 加号是唯一「还没有 uid」的时机：这一刻按负载
// 挑节点，新号才会自动摊开。若退回随机挑，10 个新号会有相当概率全钉在同一条出口上，
// 而绑定是持久的、批量分配又不会重排可用节点上的号——「不同账号不同 IP」就悄悄落空。
//
// 判据是**确定性**的：a 已背 5 个号、b/c 空载，那么 30 次挑节点里一次都不该挑 a。
// 随机挑的话 1/3 概率命中 a，跑 30 次漏判的概率 ≈ 2e-6——这条测试才抓得住回归。
func TestPickForLoginSpreadsNewAccounts(t *testing.T) {
	m := testManager(t, "")
	a := addProxy(t, m, "http://127.0.0.1:1080")
	b := addProxy(t, m, "http://127.0.0.1:1081")
	c := addProxy(t, m, "http://127.0.0.1:1082")
	for _, id := range []string{a, b, c} {
		healthyNode(m, id)
	}
	for i := 0; i < 5; i++ {
		if err := m.Bind("busy"+string(rune('0'+i)), Binding{Mode: "fixed", ProxyID: a}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 30; i++ {
		switch got := m.PickForLogin(); got {
		case a:
			t.Fatalf("a 已背 5 个号、b/c 空载，第 %d 次仍挑到 a——新号会一直钉在同一条出口上", i+1)
		case b, c:
		default:
			t.Fatalf("挑到了池外节点 %q", got)
		}
	}
}
