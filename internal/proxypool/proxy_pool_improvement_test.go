package proxypool

// proxy_pool_improvement_test.go 代理池自愈改进方案的回归测试：
// 退役修复解耦额度、快照可观测性、熔断、手动修复、同出口 IP 防护、按需探测、多探针。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func setSwitchCfg(t *testing.T, m *Manager, maxPerDay int, mutate func(*SubscriptionConfig)) {
	t.Helper()
	c := SubscriptionConfig{
		RefreshInterval: time.Hour, SSRFMode: SSRFModeLenient, MaxSwitchPerDay: maxPerDay,
	}
	if mutate != nil {
		mutate(&c)
	}
	if err := m.ConfigureSubscriptions(c); err != nil {
		t.Fatal(err)
	}
}

// TestSnapshotSwitchZeroVisible max_switch_per_day=0 必须原样序列化（不能 omitempty），
// 且 auto_switch_enabled 显式派生。
func TestSnapshotSwitchZeroVisible(t *testing.T) {
	m, _, _, _ := setupSwitchPool(t)
	setSwitchCfg(t, m, 0, nil)
	snap := m.Snapshot()
	if snap.MaxSwitchPerDay != 0 || snap.AutoSwitchEnabled {
		t.Fatalf("MaxSwitchPerDay=%d AutoSwitchEnabled=%v want 0/false", snap.MaxSwitchPerDay, snap.AutoSwitchEnabled)
	}
	raw, _ := json.Marshal(snap)
	if !strings.Contains(string(raw), `"max_switch_per_day":0`) {
		t.Fatalf("JSON 必须包含 max_switch_per_day:0（不能 omitempty）: %s", raw)
	}
}

// TestRepairSwitchesRetiredCapZero 退役修复与每日额度解耦：cap=0 时退役节点上的绑定仍迁走。
func TestRepairSwitchesRetiredCapZero(t *testing.T) {
	m, a, b, _ := setupSwitchPool(t)
	setSwitchCfg(t, m, 0, nil)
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
		t.Fatalf("退役绑定应迁到 B，实际 %s", got)
	}
	if rec := m.data.Switches["u1"]; rec.Reason != "retired" {
		t.Fatalf("Reason 应为 retired，得到 %+v", rec)
	}
}

// TestRepairSwitchesRetiredCapZeroDisabled repair_retired=false 时退回旧语义：cap=0 连退役也不迁。
func TestRepairSwitchesRetiredCapZeroDisabled(t *testing.T) {
	m, a, _, _ := setupSwitchPool(t)
	off := false
	setSwitchCfg(t, m, 0, func(c *SubscriptionConfig) { c.RepairRetired = &off })
	m.mu.Lock()
	for i := range m.data.Nodes {
		if m.data.Nodes[i].ID == a {
			m.data.Nodes[i].Retired = true
			m.data.Nodes[i].Enabled = false
		}
	}
	m.mu.Unlock()
	if n, _, _ := m.RepairSwitches(); n != 0 {
		t.Fatalf("repair_retired=false 且 cap=0 不应迁移，得到 %d", n)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if got := m.data.Bindings["u1"].ProxyID; got != a {
		t.Fatalf("绑定应保持 aaaa，实际 %s", got)
	}
}

// TestRepairSwitchesRepairRetiredFalseCapOne repair_retired=false 且 cap>0 时，退役绑定
// 走不健康/额度分支（旧语义）：仍会迁，但受每日额度约束、第二次 blocked_cap。
func TestRepairSwitchesRepairRetiredFalseCapOne(t *testing.T) {
	m, a, b, _ := setupSwitchPool(t)
	off := false
	setSwitchCfg(t, m, 1, func(cfg *SubscriptionConfig) { cfg.RepairRetired = &off })
	m.mu.Lock()
	for i := range m.data.Nodes {
		if m.data.Nodes[i].ID == a {
			m.data.Nodes[i].Retired = true
			m.data.Nodes[i].Enabled = false
		}
	}
	m.mu.Unlock()
	n, _, err := m.RepairSwitches()
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("repair_retired=false 且 cap=1 时退役绑定仍应迁走（旧语义），得到 %d", n)
	}
	m.mu.Lock()
	if got := m.data.Bindings["u1"].ProxyID; got != b {
		m.mu.Unlock()
		t.Fatalf("应迁到 B，实际 %s", got)
	}
	// 新节点 B 也退役：今天额度已用完 → 不再迁，记 blocked_cap。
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
		t.Fatalf("额度用完后退役绑定不应再迁：switched=%d skipped=%d", n, skipped)
	}
	if sum := m.Snapshot().SwitchSummary; sum.BlockedCap != 1 {
		t.Fatalf("应记 blocked_cap=1，得到 %+v", sum)
	}
}

// TestRepairSwitchesUnhealthyCap 不健康修复仍受每日额度限制；第二次返回 blocked_cap。
func TestRepairSwitchesUnhealthyCap(t *testing.T) {
	m, a, b, _ := setupSwitchPool(t)
	markUnhealthy(m, a, time.Now().Add(-DefaultSwitchUnhealthyGrace-time.Minute))
	n, _, err := m.RepairSwitches()
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("首次应迁 1 个，得到 %d", n)
	}
	m.mu.Lock()
	if got := m.data.Bindings["u1"].ProxyID; got != b {
		m.mu.Unlock()
		t.Fatalf("应迁到 B，实际 %s", got)
	}
	// 新节点也变不健康：今天额度已用完 → 不再迁，且记 blocked_cap。
	m.health[b] = health{status: "unhealthy", unhealthySince: time.Now().Add(-DefaultSwitchUnhealthyGrace - time.Minute)}
	m.mu.Unlock()
	n, skipped, err := m.RepairSwitches()
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 || skipped != 1 {
		t.Fatalf("额度用完后不应再迁：switched=%d skipped=%d", n, skipped)
	}
	if sum := m.Snapshot().SwitchSummary; sum.BlockedCap != 1 {
		t.Fatalf("应记 blocked_cap=1，得到 %+v", sum)
	}
}

// TestRepairSwitchesManualDisabled 手工停用节点不迁。
func TestRepairSwitchesManualDisabled(t *testing.T) {
	m, a, _, _ := setupSwitchPool(t)
	m.mu.Lock()
	for i := range m.data.Nodes {
		if m.data.Nodes[i].ID == a {
			m.data.Nodes[i].Enabled = false
		}
	}
	m.mu.Unlock()
	if n, _, _ := m.RepairSwitches(); n != 0 {
		t.Fatalf("手工停用不应迁，得到 %d", n)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if got := m.data.Bindings["u1"].ProxyID; got != a {
		t.Fatalf("绑定应保持 aaaa，实际 %s", got)
	}
}

// TestRepairSwitchesCapacityFull 候选全满：不迁、记 blocked_no_capacity、不写盘。
func TestRepairSwitchesCapacityFull(t *testing.T) {
	m, a, b, c := setupSwitchPool(t)
	m.mu.Lock()
	for i := range m.data.Nodes {
		if m.data.Nodes[i].ID == a {
			m.data.Nodes[i].Retired = true
			m.data.Nodes[i].Enabled = false
		}
	}
	m.data.Settings.MaxAccountsPerNode = 1
	m.data.Bindings["x1"] = Binding{Mode: "fixed", ProxyID: b}
	m.data.Bindings["x2"] = Binding{Mode: "fixed", ProxyID: c}
	m.mu.Unlock()
	n, skipped, err := m.RepairSwitches()
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 || skipped != 1 {
		t.Fatalf("容量满不应迁移：switched=%d skipped=%d", n, skipped)
	}
	if sum := m.Snapshot().SwitchSummary; sum.BlockedNoCapacity != 1 {
		t.Fatalf("应记 blocked_no_capacity=1，得到 %+v", sum)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if got := m.data.Bindings["u1"].ProxyID; got != a {
		t.Fatalf("容量满时绑定应保持 aaaa，实际 %s", got)
	}
}

// TestRepairSwitchesMassOutage 单轮上限触发熔断：不批量迁，记 blocked_mass_outage。
func TestRepairSwitchesMassOutage(t *testing.T) {
	m := subManager(t)
	m.mu.Lock()
	d := m.copyLocked()
	d.Nodes = []node{
		{ID: "bad1", Name: "bad1", URL: "http://bad1.example:8080", Enabled: true},
		{ID: "bad2", Name: "bad2", URL: "http://bad2.example:8080", Enabled: true},
		{ID: "ok1", Name: "ok1", URL: "http://ok1.example:8080", Enabled: true},
		{ID: "ok2", Name: "ok2", URL: "http://ok2.example:8080", Enabled: true},
	}
	d.Bindings = map[string]Binding{
		"u1": {Mode: "fixed", ProxyID: "bad1"},
		"u2": {Mode: "fixed", ProxyID: "bad2"},
	}
	if err := m.commitLocked(d); err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	old := time.Now().Add(-DefaultSwitchUnhealthyGrace - time.Minute)
	m.health["bad1"] = health{status: "unhealthy", unhealthySince: old}
	m.health["bad2"] = health{status: "unhealthy", unhealthySince: old}
	m.health["ok1"] = health{status: "healthy"}
	m.health["ok2"] = health{status: "healthy"}
	m.mu.Unlock()
	setSwitchCfg(t, m, 1, func(c *SubscriptionConfig) { c.SwitchMaxAccountsPerTick = 1 })
	n, skipped, err := m.RepairSwitches()
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 || skipped != 2 {
		t.Fatalf("超过单轮上限应整批不迁：switched=%d skipped=%d", n, skipped)
	}
	if sum := m.Snapshot().SwitchSummary; sum.BlockedMassOutage != 2 {
		t.Fatalf("应记 blocked_mass_outage=2，得到 %+v", sum)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data.Bindings["u1"].ProxyID != "bad1" || m.data.Bindings["u2"].ProxyID != "bad2" {
		t.Fatalf("熔断时绑定不应变化: %+v", m.data.Bindings)
	}
}

// TestRepairManualDryRun 手动修复 dry_run 返回计划但不改绑定/不写盘；apply 落盘且 Reason=manual。
func TestRepairManualDryRun(t *testing.T) {
	m, a, b, _ := setupSwitchPool(t)
	markUnhealthy(m, a, time.Now().Add(-DefaultSwitchUnhealthyGrace-time.Minute))
	before, _ := json.Marshal(m.Snapshot().Bindings)
	res, err := m.Repair([]Target{{UID: "u1", Realm: "cn"}}, RepairOptions{IncludeUnhealthy: true, IncludeRetired: true, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !res.DryRun || len(res.Moves) != 1 || res.Moves[0].UID != "u1" || res.Moves[0].To != b || res.Moves[0].Reason != "unhealthy" {
		t.Fatalf("dry_run 结果不对: %+v", res)
	}
	after, _ := json.Marshal(m.Snapshot().Bindings)
	if string(before) != string(after) {
		t.Fatalf("dry_run 不应改绑定: before=%s after=%s", before, after)
	}
	// apply：落盘、改绑定、Reason=manual。
	res2, err := m.Repair([]Target{{UID: "u1", Realm: "cn"}}, RepairOptions{IncludeUnhealthy: true, IncludeRetired: true, DryRun: false})
	if err != nil {
		t.Fatal(err)
	}
	if len(res2.Moves) != 1 || res2.DryRun {
		t.Fatalf("apply 结果不对: %+v", res2)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if got := m.data.Bindings["u1"].ProxyID; got != b {
		t.Fatalf("apply 后应迁到 B，实际 %s", got)
	}
	if rec := m.data.Switches["u1"]; rec.Reason != "manual" || rec.Count != 1 {
		t.Fatalf("apply 应记 Reason=manual Count=1，得到 %+v", rec)
	}
}

// TestRepairManualSkipsManualDisabled 手动修复跳过手工停用节点，未知 UID 记 not_found。
func TestRepairManualSkipsManualDisabled(t *testing.T) {
	m, a, _, _ := setupSwitchPool(t)
	m.mu.Lock()
	for i := range m.data.Nodes {
		if m.data.Nodes[i].ID == a {
			m.data.Nodes[i].Enabled = false // 手工停用但未退役
		}
	}
	m.mu.Unlock()
	res, err := m.Repair(nil, RepairOptions{IncludeUnhealthy: true, IncludeRetired: true, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Moves) != 0 || len(res.Skipped) != 1 || res.Skipped[0].Reason != "manual_disabled" {
		t.Fatalf("手工停用应被跳过: %+v", res)
	}
	// 未知 UID → not_found（不 404 整个请求）。
	res, err = m.Repair([]Target{{UID: "ghost"}}, RepairOptions{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Skipped) != 1 || res.Skipped[0].Reason != "not_found" {
		t.Fatalf("未知 UID 应记 not_found: %+v", res)
	}
}

// TestPickBestDistinctExitIP 换线排除与旧节点同出口 IP 的候选（PreferDistinctExitIP）。
func TestPickBestDistinctExitIP(t *testing.T) {
	now := time.Now()
	nodes := []node{
		{ID: "a", Enabled: true},
		{ID: "b", Enabled: true},
		{ID: "c", Enabled: true},
	}
	exit := map[string]ExitInfo{
		"a": {IP: "1.1.1.1", At: now},
		"b": {IP: "1.1.1.1", At: now},
		"c": {IP: "2.2.2.2", At: now},
	}
	in := pickInput{nodes: nodes, load: map[string]int{}, exit: exit, now: now,
		settings: Settings{PreferDistinctExitIP: true}, fromExitIP: "1.1.1.1"}
	got, ok := in.pickBest()
	if !ok || got != "c" {
		t.Fatalf("应排除同出口 IP 的 a/b，选 c，得到 %q ok=%v", got, ok)
	}
	// 关闭开关时不排除：同 IP 也能被选中。
	in.settings.PreferDistinctExitIP = false
	got, ok = in.pickBest()
	if !ok || got != "a" {
		t.Fatalf("关闭开关时不应排除同 IP，得到 %q ok=%v", got, ok)
	}
	// 画像过期视为未知 → 不排除。
	in.settings.PreferDistinctExitIP = true
	in.exit = map[string]ExitInfo{"a": {IP: "1.1.1.1", At: now.Add(-2 * intelTTL)}}
	got, ok = in.pickBest()
	if !ok || got != "a" {
		t.Fatalf("过期画像应视为未知不排除，得到 %q ok=%v", got, ok)
	}
}

// TestPickBestMaxAccountsPerExitIP 单出口 IP 账号上限：达到上限的 IP 被排除（exit_ip_full）。
func TestPickBestMaxAccountsPerExitIP(t *testing.T) {
	now := time.Now()
	nodes := []node{{ID: "a", Enabled: true}, {ID: "b", Enabled: true}}
	exit := map[string]ExitInfo{
		"a": {IP: "1.1.1.1", At: now},
		"b": {IP: "1.1.1.1", At: now},
	}
	in := pickInput{nodes: nodes, load: map[string]int{"a": 1, "b": 0}, exit: exit, now: now,
		settings: Settings{MaxAccountsPerExitIP: 1}}
	in.exitLoad = exitLoadOf(nodes, in.load, exit, now)
	if _, ok := in.pickBest(); ok {
		t.Fatal("出口 IP 已达上限不应有候选")
	}
	if code := in.noCandidateCode(); code != "exit_ip_full" {
		t.Fatalf("原因应为 exit_ip_full，得到 %q", code)
	}
	// 出口画像未知时不排除（保持旧行为）。
	in.exit = nil
	in.exitLoad = nil
	if _, ok := in.pickBest(); !ok {
		t.Fatal("画像未知时不应排除")
	}
}

// TestSelectFixedFailureRequestsCheck fixed 绑定节点不健康 → 按需探测标记被设置，
// 错误语义仍是 no healthy proxy available。
func TestSelectFixedFailureRequestsCheck(t *testing.T) {
	m, a, _, _ := setupSwitchPool(t)
	m.mu.Lock()
	m.health[a] = health{status: "unhealthy", unhealthySince: time.Now()}
	m.mu.Unlock()
	_, _, err := m.selectLocked("u1", "cn")
	if err == nil || !strings.Contains(err.Error(), "no healthy proxy available") {
		t.Fatalf("错误语义应保持 no healthy proxy available，得到 %v", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.requested[a] {
		t.Fatal("fixed 绑定失败后应设置 requested[a] 触发按需探测")
	}
}

// TestProbeURLsAny 多探针：一个 URL 失败、一个成功，mode=any 健康；all 模式失败。
func TestProbeURLsAny(t *testing.T) {
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) }))
	defer okSrv.Close()
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer badSrv.Close()
	// 节点是一个 HTTP 代理：健康检查经代理转发，按目标 URL 返回不同状态。
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.IsAbs() && strings.HasPrefix(r.URL.String(), badSrv.URL) {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))
	defer proxySrv.Close()
	m := testManager(t, "")
	id := addProxy(t, m, proxySrv.URL)
	// 两个外部目标：代理直接按目标回状态码（不真转发）。
	settings := DefaultSettings()
	settings.URL = okSrv.URL
	settings.ProbeURLs = []string{badSrv.URL, okSrv.URL}
	settings.ProbeMode = "any"
	if err := m.Configure(settings); err != nil {
		t.Fatal(err)
	}
	if err := m.Probe(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if got := m.Snapshot().Proxies[0].Status; got != "healthy" {
		t.Fatalf("any 模式一成一败应 healthy，得到 %s", got)
	}
	// all 模式：全部成功才健康 → 一个失败即 unhealthy（阈值 3 次失败）。
	// Configure 会 resetLocked 清空健康状态（重新探测），所以从 pending 起连续 3 次失败。
	settings.ProbeMode = "all"
	if err := m.Configure(settings); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		_ = m.Probe(context.Background(), id)
	}
	if got := m.Snapshot().Proxies[0].Status; got != "unhealthy" {
		t.Fatalf("all 模式一成一败应 unhealthy，得到 %s", got)
	}
}

// TestProbeURLsAll 多探针 all 模式：全部成功才健康。
func TestProbeURLsAll(t *testing.T) {
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.IsAbs() && strings.HasSuffix(r.URL.Path, "/bad") {
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))
	defer proxySrv.Close()
	m := testManager(t, "")
	id := addProxy(t, m, proxySrv.URL)
	settings := DefaultSettings()
	settings.URL = proxySrv.URL + "/good"
	settings.ProbeURLs = []string{proxySrv.URL + "/bad", proxySrv.URL + "/good"}
	settings.ProbeMode = "all"
	if err := m.Configure(settings); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		_ = m.Probe(context.Background(), id)
	}
	if got := m.Snapshot().Proxies[0].Status; got != "unhealthy" {
		t.Fatalf("all 模式一成一败应 unhealthy，得到 %s", got)
	}
	// 全部成功 → 健康（恢复需连续 2 次成功）。
	settings.ProbeURLs = []string{proxySrv.URL + "/good"}
	if err := m.Configure(settings); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		_ = m.Probe(context.Background(), id)
	}
	if got := m.Snapshot().Proxies[0].Status; got != "healthy" {
		t.Fatalf("all 模式全部成功应 healthy，得到 %s", got)
	}
}
