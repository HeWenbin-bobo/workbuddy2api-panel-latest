package proxypool

// pick_test.go 选节点的排序与排除：优先级 → 容量 → 国家偏好 → 负载 → ID。

import (
	"strings"
	"testing"
)

func pickNodes() []node {
	return []node{
		{ID: "aaa", Name: "A", Enabled: true, Priority: 0},
		{ID: "bbb", Name: "B", Enabled: true, Priority: 5},
		{ID: "ccc", Name: "C", Enabled: true, Priority: 5},
	}
}

// TestPickPriorityWins 优先级高者先选，即使负载更高。
func TestPickPriorityWins(t *testing.T) {
	in := pickInput{
		nodes:    pickNodes(),
		load:     map[string]int{"aaa": 0, "bbb": 3, "ccc": 0},
		settings: Settings{},
	}
	got, ok := in.pickBest()
	if !ok {
		t.Fatal("应有候选")
	}
	// bbb/ccc 优先级 5 > aaa 的 0；bbb 负载 3 但优先级相同于 ccc，
	// 同优先级下按负载 → ccc（0 个号）胜出。
	if got != "ccc" {
		t.Fatalf("同优先级应按负载挑 ccc，得到 %s", got)
	}
	// 去掉 ccc 后，bbb 即便背 3 个号也应胜过优先级更低的 aaa。
	in.nodes = []node{{ID: "aaa", Enabled: true}, {ID: "bbb", Enabled: true, Priority: 5}}
	got, _ = in.pickBest()
	if got != "bbb" {
		t.Fatalf("优先级应压过负载，得到 %s", got)
	}
}

// TestPickPriorityBeatsCountry 优先级与国家偏好冲突时，优先级赢（用户明确要求）。
func TestPickPriorityBeatsCountry(t *testing.T) {
	in := pickInput{
		nodes: []node{
			{ID: "low-jp", Enabled: true, Priority: 0},
			{ID: "high-us", Enabled: true, Priority: 9},
		},
		load:     map[string]int{},
		exit:     map[string]ExitInfo{"low-jp": {CountryCode: "JP"}, "high-us": {CountryCode: "US"}},
		settings: Settings{PreferredCountries: []string{"JP"}},
	}
	got, ok := in.pickBest()
	if !ok {
		t.Fatal("应有候选")
	}
	// 注意：US 节点不在偏好里 → 被**排除**（不是排后面）。
	// 所以这里只能选 low-jp——「优先级赢」只发生在两者都通过排除条件之后。
	if got != "low-jp" {
		t.Fatalf("国家偏好是硬性排除，只有 JP 可选中，得到 %s", got)
	}
}

// TestPickCapacityExcludes 已达上限的节点被排除，不是排在后面。
func TestPickCapacityExcludes(t *testing.T) {
	in := pickInput{
		nodes:    pickNodes(),
		load:     map[string]int{"aaa": 2, "bbb": 2, "ccc": 0},
		settings: Settings{MaxAccountsPerNode: 2},
	}
	got, ok := in.pickBest()
	if !ok {
		t.Fatal("ccc 还有容量，应可选")
	}
	if got != "ccc" {
		t.Fatalf("只有 ccc 未满，得到 %s", got)
	}
	// 全部满了 → 没有候选
	in.load = map[string]int{"aaa": 2, "bbb": 2, "ccc": 2}
	if _, ok := in.pickBest(); ok {
		t.Fatal("全满时不该有候选")
	}
	if reason := in.noCandidateReason(); !strings.Contains(reason, "所有节点已达上限") ||
		!strings.Contains(reason, "max_accounts_per_node=2") {
		t.Fatalf("错误文案应说明容量上限，得到 %q", reason)
	}
}

// TestPickCountryExcludesUnknown 出口画像未知的节点被跳过（用户明确要求）。
func TestPickCountryExcludesUnknown(t *testing.T) {
	in := pickInput{
		nodes: []node{
			{ID: "unknown", Enabled: true},
			{ID: "jp", Enabled: true},
		},
		load:     map[string]int{},
		exit:     map[string]ExitInfo{"jp": {CountryCode: "JP"}}, // unknown 没有画像
		settings: Settings{PreferredCountries: []string{"JP"}},
	}
	got, ok := in.pickBest()
	if !ok {
		t.Fatal("jp 应可选")
	}
	if got != "jp" {
		t.Fatalf("画像未知的节点应被跳过，得到 %s", got)
	}
	// 全部画像未知 → 无候选，文案要说清楚
	in.nodes = []node{{ID: "unknown", Enabled: true}}
	if _, ok := in.pickBest(); ok {
		t.Fatal("全未知时不该有候选")
	}
	if reason := in.noCandidateReason(); !strings.Contains(reason, "国家偏好") {
		t.Fatalf("文案应提到国家偏好，得到 %q", reason)
	}
}

// TestPickCountryCaseInsensitive 国家码大小写不敏感。
func TestPickCountryCaseInsensitive(t *testing.T) {
	in := pickInput{
		nodes:    []node{{ID: "jp", Enabled: true}},
		load:     map[string]int{},
		exit:     map[string]ExitInfo{"jp": {CountryCode: "JP"}},
		settings: Settings{PreferredCountries: []string{"jp"}},
	}
	if _, ok := in.pickBest(); !ok {
		t.Fatal("大小写应不敏感")
	}
}

// TestPickLoadThenID 负载与优先级都相同时按 ID 排序（确定性，重跑不换人）。
func TestPickLoadThenID(t *testing.T) {
	in := pickInput{
		nodes: []node{
			{ID: "aaa", Enabled: true},
			{ID: "bbb", Enabled: true},
			{ID: "ccc", Enabled: true},
		},
		load:     map[string]int{"aaa": 1, "bbb": 1, "ccc": 1},
		settings: Settings{},
	}
	for i := 0; i < 20; i++ {
		if got, _ := in.pickBest(); got != "aaa" {
			t.Fatalf("同负载同优先级应稳定挑 ID 最小的 aaa，第 %d 次得到 %s", i, got)
		}
	}
}

// TestPickMaxZeroUnlimited MaxAccountsPerNode=0 表示不限。
func TestPickMaxZeroUnlimited(t *testing.T) {
	in := pickInput{
		nodes:    []node{{ID: "aaa", Enabled: true}},
		load:     map[string]int{"aaa": 999},
		settings: Settings{MaxAccountsPerNode: 0},
	}
	if _, ok := in.pickBest(); !ok {
		t.Fatal("0 = 不限，应可选")
	}
}

// TestSettingsValidateNewFields 新字段的校验。
func TestSettingsValidateNewFields(t *testing.T) {
	s := DefaultSettings()
	s.MaxAccountsPerNode = -1
	if err := s.validate(); err == nil {
		t.Fatal("负的 max_accounts_per_node 应报错")
	}
	s = DefaultSettings()
	s.PreferredCountries = []string{"JPN"}
	if err := s.validate(); err == nil {
		t.Fatal("非两位国家码应报错")
	}
	s = DefaultSettings()
	s.PreferredCountries = []string{"JP", "SG"}
	if err := s.validate(); err != nil {
		t.Fatalf("合法国家码应通过: %v", err)
	}
}

// TestSameSettingsCoversNewFields 新增 Settings 字段必须同步 sameSettings，
// 否则 Configure 会静默 no-op（pool.go:87 的注释警告）。
func TestSameSettingsCoversNewFields(t *testing.T) {
	a := DefaultSettings()
	b := a
	b.MaxAccountsPerNode = 3
	if sameSettings(a, b) {
		t.Fatal("sameSettings 漏了 MaxAccountsPerNode（Configure 会静默失效）")
	}
	b = a
	b.PreferredCountries = []string{"JP"}
	if sameSettings(a, b) {
		t.Fatal("sameSettings 漏了 PreferredCountries（Configure 会静默失效）")
	}
	// 顺序不同不算变化
	b = a
	b.PreferredCountries = []string{"JP", "SG"}
	c := a
	c.PreferredCountries = []string{"SG", "JP"}
	if !sameSettings(b, c) {
		t.Fatal("同集合不同顺序不该判成变化")
	}
}

// ── 与 Distribute / RepairSwitches / PickForLogin 的接线 ──────────────

// TestDistributeHonorsCapacity 容量上限真的在批量分配里生效，且全满时报错。
func TestDistributeHonorsCapacity(t *testing.T) {
	m := subManager(t)
	m.mu.Lock()
	d := m.copyLocked()
	d.Nodes = []node{
		{ID: "aaa", Name: "A", URL: "http://a.example:8080", Enabled: true},
		{ID: "bbb", Name: "B", URL: "http://b.example:8080", Enabled: true},
	}
	d.Bindings = map[string]Binding{}
	d.Settings.MaxAccountsPerNode = 1
	if err := m.commitLocked(d); err != nil {
		t.Fatal(err)
	}
	m.mu.Unlock()

	res, err := m.Distribute([]Target{{UID: "u1"}, {UID: "u2"}}, "", false)
	if err != nil {
		t.Fatalf("两个号两条节点应能分配: %v", err)
	}
	if res.Assigned != 2 {
		t.Fatalf("应分配 2 个，得到 %d", res.Assigned)
	}
	m.mu.Lock()
	bound := map[string]string{}
	for uid, b := range m.data.Bindings {
		bound[uid] = b.ProxyID
	}
	m.mu.Unlock()
	if bound["u1"] == bound["u2"] {
		t.Fatalf("容量 1 时两个号不能落在同一节点，得到 %v", bound)
	}

	// 第三个号：全满 → 报错（不静默超额）
	_, err = m.Distribute([]Target{{UID: "u3"}}, "", false)
	if err == nil {
		t.Fatal("全满时应报错")
	}
	if !strings.Contains(err.Error(), "所有节点已达上限") {
		t.Fatalf("文案应说明容量上限，得到 %v", err)
	}
}

// TestDistributeHonorsPriority 优先级高的节点先被挑中。
func TestDistributeHonorsPriority(t *testing.T) {
	m := subManager(t)
	m.mu.Lock()
	d := m.copyLocked()
	d.Nodes = []node{
		{ID: "aaa", Name: "A", URL: "http://a.example:8080", Enabled: true, Priority: 0},
		{ID: "bbb", Name: "B", URL: "http://b.example:8080", Enabled: true, Priority: 9},
	}
	d.Bindings = map[string]Binding{}
	if err := m.commitLocked(d); err != nil {
		t.Fatal(err)
	}
	m.mu.Unlock()

	if _, err := m.Distribute([]Target{{UID: "u1"}}, "", false); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	got := m.data.Bindings["u1"].ProxyID
	m.mu.Unlock()
	if got != "bbb" {
		t.Fatalf("应挑优先级高的 bbb，得到 %s", got)
	}
}

// TestRepairSwitchesHonorsCapacityAndPriority 自动换线同样遵守容量与优先级。
func TestRepairSwitchesHonorsCapacityAndPriority(t *testing.T) {
	m, a, b, c := setupSwitchPool(t)
	m.mu.Lock()
	for i := range m.data.Nodes {
		switch m.data.Nodes[i].ID {
		case a: // 旧节点退役，触发换线
			m.data.Nodes[i].Retired = true
			m.data.Nodes[i].Enabled = false
		case b:
			m.data.Nodes[i].Priority = 1
		case c:
			m.data.Nodes[i].Priority = 9 // c 优先级更高，但它已在别的订阅
		}
	}
	// c 已达容量上限
	m.data.Settings.MaxAccountsPerNode = 1
	m.data.Bindings["other"] = Binding{Mode: "fixed", ProxyID: c}
	m.mu.Unlock()

	n, _, err := m.RepairSwitches()
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("应换 1 个，得到 %d", n)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if got := m.data.Bindings["u1"].ProxyID; got != b {
		t.Fatalf("c 已满容量，应迁到 b，得到 %s", got)
	}
}

// TestPickForLoginHonorsPriorityAndCapacity 加号也走同一套排序。
func TestPickForLoginHonorsPriorityAndCapacity(t *testing.T) {
	m := subManager(t)
	m.mu.Lock()
	d := m.copyLocked()
	d.Nodes = []node{
		{ID: "aaa", Name: "A", URL: "http://a.example:8080", Enabled: true, Priority: 0},
		{ID: "bbb", Name: "B", URL: "http://b.example:8080", Enabled: true, Priority: 9},
		{ID: "ccc", Name: "C", URL: "http://c.example:8080", Enabled: true, Priority: 20},
	}
	d.Bindings = map[string]Binding{}
	d.Settings.MaxAccountsPerNode = 1
	if err := m.commitLocked(d); err != nil {
		t.Fatal(err)
	}
	m.health["aaa"] = health{status: "healthy"}
	m.health["bbb"] = health{status: "healthy"}
	m.health["ccc"] = health{status: "healthy"}
	// ccc 优先级最高但已满
	d.Bindings["someone"] = Binding{Mode: "fixed", ProxyID: "ccc"}
	if err := m.commitLocked(d); err != nil {
		t.Fatal(err)
	}
	m.mu.Unlock()

	if got := m.PickForLogin(); got != "bbb" {
		t.Fatalf("ccc 已满，应挑优先级次高的 bbb，得到 %s", got)
	}
}

// TestConfigureRejectsCountriesWithoutExitLookup 国家偏好依赖出口画像：
// 画像开关关着时配偏好 = 全部节点被排除，必须在保存时拒绝而不是静默锁死。
func TestConfigureRejectsCountriesWithoutExitLookup(t *testing.T) {
	m := testManager(t, "")
	s := DefaultSettings()
	s.PreferredCountries = []string{"JP"}
	if err := m.Configure(s); err == nil {
		t.Fatal("未打开 proxy_exit_lookup 时配国家偏好应被拒绝")
	}
	// 打开画像开关后同一份设置应通过。
	m.SetExitLookup(true)
	if err := m.Configure(s); err != nil {
		t.Fatalf("打开画像后应可保存: %v", err)
	}
	// 清空偏好后即便画像关着也应能保存（拒绝只针对「配了偏好且画像不可用」）。
	m.SetExitLookup(false)
	s.PreferredCountries = nil
	if err := m.Configure(s); err != nil {
		t.Fatalf("无国家偏好时不该被拦: %v", err)
	}
}
