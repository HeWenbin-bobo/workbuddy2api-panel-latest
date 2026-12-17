package proxypool

// subscriptions.go 订阅拉取与节点同步。
//
// 与 subscription.go（纯文本归一化，不抓网络）的分工：本文件负责「拿回正文 →
// 与池内节点比对 → 新增/退役/清理」。真正的解析仍交给 ParseSubscription。
//
// 三条设计约束（每一条都对应一个会静默出错的坑）：
//
//  1. **同 URL 的节点 ID 必须保持不变**。绑定是按 ID 存的；重新导入生成新 ID 会让
//     所有绑定悬空。所以合并按「归一化 URL」比对，命中的节点原封不动。
//  2. **退役不删除**。订阅里消失但仍有绑定引用的节点只置 Retired+Enabled=false：
//     删掉会变孤儿绑定，而 AutoRepair 迁孤儿是不限次、不看订阅的，会静默绕开
//     「同订阅优先 + 每日一次」这两条规则。零引用后由清理阶段删除。
//  3. **全局去重**。New() 遇到重复 URL 会拒绝启动，所以新节点入池前必须查全池索引，
//     不能只在本订阅内比对。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/cst"
)

const (
	// subscriptionMaxBytes 订阅正文上限。500 个节点约 100 KB，4 MiB 是「异常」而不是「大」。
	subscriptionMaxBytes int64 = 4 << 20
	// subscriptionTimeout 单次拉取的总预算（独立于 Settings.TimeoutSeconds：
	// 那是经代理探测的预算，不是直连文档下载）。
	subscriptionTimeout = 20 * time.Second
	// DefaultSwitchUnhealthyGrace 节点被判 unhealthy 后要「持续」这么久的默认值。
	// 抗抖动：一次探测抖动不该烧掉当天唯一一次换线额度。可经
	// subscriptions.switch_unhealthy_grace_minutes 覆盖。
	DefaultSwitchUnhealthyGrace = 10 * time.Minute
)

// SubscriptionConfig 订阅策略（真源是 config.json，只在内存里存一份）。
type SubscriptionConfig struct {
	RefreshInterval time.Duration
	SSRFMode        string
	AllowHosts      []string
	// MaxSwitchPerDay 每账号每 UTC+8 自然日最多换几次出口。0 = 关闭自动换线
	// （行为退回「节点不可用就报错」）。
	MaxSwitchPerDay int
	// SwitchUnhealthyGrace 节点被判 unhealthy 后要「持续」这么久才允许迁走账号。
	// <=0 时取 DefaultSwitchUnhealthyGrace。
	SwitchUnhealthyGrace time.Duration
	// RepairRetired 退役节点（订阅里消失）的绑定强制修复，不受 MaxSwitchPerDay
	// 阻塞。用 *bool + 缺键归一（同 LeaseMinutes / upstream.auth_hold_enabled）：
	// nil = 默认 true；显式 false = 退回「0 额度连退役也不迁」的旧行为。
	RepairRetired *bool
	// SwitchMaxAccountsPerTick 单轮「不健康换线」最多迁几个账号（0 = 不限制）。
	// 超过时本轮不执行不健康换线并记 blocked_mass_outage（退役修复不受限）。
	SwitchMaxAccountsPerTick int
	// SwitchMinHealthyNodes 健康候选节点数低于该值时暂停不健康换线（0 = 不启用）。
	SwitchMinHealthyNodes int
	// FailoverAllowOverflow 容量满时是否允许临时超 max_accounts_per_node 1 个号
	// （默认 false；仅用于退役/不健康修复，不用于批量分配）。
	FailoverAllowOverflow bool
}

// repairRetired 退役修复是否开启（nil = 开启）。
func (c SubscriptionConfig) repairRetired() bool {
	if c.RepairRetired == nil {
		return true
	}
	return *c.RepairRetired
}

// DefaultSubscriptionConfig 零值安全的默认策略：6 小时、strict、每日一次、防抖 10 分钟、
// 退役修复开启、不限制单轮数量、不熔断、不允许溢出。
func DefaultSubscriptionConfig() SubscriptionConfig {
	v := true
	return SubscriptionConfig{
		RefreshInterval:      6 * time.Hour,
		SSRFMode:             SSRFModeStrict,
		MaxSwitchPerDay:      1,
		SwitchUnhealthyGrace: DefaultSwitchUnhealthyGrace,
		RepairRetired:        &v,
	}
}

// ConfigureSubscriptions 更新订阅策略（启动装配与面板保存后各调一次）。热生效。
func (m *Manager) ConfigureSubscriptions(c SubscriptionConfig) error {
	if c.SSRFMode == "" {
		c.SSRFMode = SSRFModeStrict
	}
	if c.SSRFMode != SSRFModeStrict && c.SSRFMode != SSRFModeLenient {
		return fmt.Errorf("ssrf_mode 必须是 strict 或 lenient，得到 %q", c.SSRFMode)
	}
	if c.RefreshInterval <= 0 {
		c.RefreshInterval = 6 * time.Hour
	}
	if c.MaxSwitchPerDay < 0 {
		c.MaxSwitchPerDay = 0
	}
	if c.SwitchUnhealthyGrace <= 0 {
		c.SwitchUnhealthyGrace = DefaultSwitchUnhealthyGrace
	}
	if c.SwitchMaxAccountsPerTick < 0 {
		c.SwitchMaxAccountsPerTick = 0
	}
	if c.SwitchMinHealthyNodes < 0 {
		c.SwitchMinHealthyNodes = 0
	}
	c.AllowHosts = append([]string(nil), c.AllowHosts...)
	m.mu.Lock()
	prev := m.subCfg
	m.subCfg = c
	m.mu.Unlock()
	// 策略变了就立刻重试一轮：改了 SSRF 模式/白名单后，之前被拒的订阅应该马上
	// 有机会拉成功，而不是等下一个 6 小时周期。刷新周期本身变长变短不必立刻拉，
	// 但多拉一次无害（订阅内容是幂等的）。
	if prev.SSRFMode != c.SSRFMode || !sameStrings(prev.AllowHosts, c.AllowHosts) {
		m.pokeSub()
	}
	return nil
}

// sameStrings 逐项比较两个字符串列表（顺序无关）。主机白名单与国家偏好共用。
func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]int, len(a))
	for _, s := range a {
		seen[s]++
	}
	for _, s := range b {
		if seen[s] == 0 {
			return false
		}
		seen[s]--
	}
	return true
}

// SubscriptionsSnapshot 订阅列表（脱敏），供面板。
func (m *Manager) SubscriptionsSnapshot() []SubscriptionView {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.copyLocked()
	perSub := map[string]int{}
	for _, n := range d.Nodes {
		if n.Source != "" {
			perSub[n.Source]++
		}
	}
	out := make([]SubscriptionView, 0, len(d.Subscriptions))
	for _, s := range d.Subscriptions {
		out = append(out, SubscriptionView{
			ID: s.ID, Name: s.Name, URLMask: maskSubURL(s.URL), Enabled: s.Enabled,
			LastFetchAt: s.LastFetchAt, LastError: s.LastError, LastNodes: s.LastNodes,
			Nodes: perSub[s.ID],
		})
	}
	return out
}

// AddSubscription 新增一条订阅并立即排队拉一次。
//
// strict 模式的「允许列表为空」在这里拒绝，而不是放在启动校验：默认就是 strict +
// 空白名单，放启动校验会让全新安装直接起不来。
func (m *Manager) AddSubscription(name, rawURL string) (string, error) {
	name = strings.TrimSpace(name)
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return "", errors.New("订阅地址不能为空")
	}
	m.mu.Lock()
	policy := m.policyLocked()
	m.mu.Unlock()
	if _, err := policy.validateURL(rawURL); err != nil {
		return "", err
	}
	if policy.Mode == SSRFModeStrict && len(policy.AllowHosts) == 0 {
		return "", errors.New("当前是 strict 模式但允许列表为空：请先在「配置」页的 subscriptions.ssrf_allow_hosts 里加上订阅主机名")
	}
	if name == "" {
		if u, err := policy.validateURL(rawURL); err == nil {
			name = u.Hostname()
		} else {
			name = "订阅"
		}
	}
	var idb [8]byte
	if _, err := rand.Read(idb[:]); err != nil {
		return "", err
	}
	id := hex.EncodeToString(idb[:])

	m.mu.Lock()
	d := m.copyLocked()
	d.Subscriptions = append(d.Subscriptions, subscription{ID: id, Name: name, URL: rawURL, Enabled: true})
	if err := m.commitLocked(d); err != nil {
		m.mu.Unlock()
		return "", err
	}
	m.mu.Unlock()
	m.pokeSub()
	return id, nil
}

// UpdateSubscription 改名字 / 地址 / 启用状态。rawURL 为空 = 保持原值
// （与代理密码「留空保持」同语义：URL 是秘密，面板回显的是脱敏形态）。
func (m *Manager) UpdateSubscription(id, name, rawURL string, enabled *bool) error {
	rawURL = strings.TrimSpace(rawURL)
	m.mu.Lock()
	policy := m.policyLocked()
	m.mu.Unlock()
	if rawURL != "" {
		if _, err := policy.validateURL(rawURL); err != nil {
			return err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.copyLocked()
	for i := range d.Subscriptions {
		if d.Subscriptions[i].ID != id {
			continue
		}
		if n := strings.TrimSpace(name); n != "" {
			d.Subscriptions[i].Name = n
		}
		if rawURL != "" {
			d.Subscriptions[i].URL = rawURL
			// 地址变了，旧的拉取结果不再代表它。
			d.Subscriptions[i].LastError = ""
			d.Subscriptions[i].LastFetchAt = time.Time{}
		}
		if enabled != nil {
			d.Subscriptions[i].Enabled = *enabled
		}
		return m.commitLocked(d)
	}
	return ErrNotFound
}

// DeleteSubscription 删除订阅定义，并把它名下的节点置为退役。
//
// 不直接删节点：退役节点可能还被账号绑着，删掉会变孤儿绑定（AutoRepair 会不限次
// 地把它迁走，绕开每日额度）。零引用后由清理阶段删除。
func (m *Manager) DeleteSubscription(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.copyLocked()
	idx := -1
	for i := range d.Subscriptions {
		if d.Subscriptions[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrNotFound
	}
	d.Subscriptions = append(d.Subscriptions[:idx], d.Subscriptions[idx+1:]...)
	for i := range d.Nodes {
		if d.Nodes[i].Source == id {
			d.Nodes[i].Retired = true
			d.Nodes[i].Enabled = false
			m.resetLocked(d.Nodes[i].ID)
		}
	}
	m.pruneRetiredLocked(&d)
	return m.commitLocked(d)
}

// RequestSubscriptionRefresh 排队一次「立即拉取」（面板按钮）。id 为空 = 全部。
//
// 与「到期检查」无关：手动刷新必须真的拉，不能因为 LastFetchAt 还没到期就被跳过。
// 所以这里把目标订阅的 LastFetchAt 清零（= 立即到期），再唤醒循环。
func (m *Manager) RequestSubscriptionRefresh(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	found := false
	d := m.copyLocked()
	for i := range d.Subscriptions {
		if id == "" || d.Subscriptions[i].ID == id {
			d.Subscriptions[i].LastFetchAt = time.Time{}
			found = true
		}
	}
	if !found {
		return ErrNotFound
	}
	if err := m.commitLocked(d); err != nil {
		return err
	}
	m.pokeSub()
	return nil
}

// pokeSub 非阻塞唤醒订阅循环。
func (m *Manager) pokeSub() {
	select {
	case m.subWake <- struct{}{}:
	default:
	}
}

// RunSubscriptions 订阅刷新主循环，阻塞直到 ctx 取消。
//
// 形态与 Run（transport.go）一致：粗粒度 ticker + 循环内判到期，这样
// refresh_hours 改了不用重建循环（热生效）。
func (m *Manager) RunSubscriptions(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	m.refreshDueSubscriptions(ctx) // 启动时立刻跑一轮
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-m.subWake:
		}
		m.refreshDueSubscriptions(ctx)
	}
}

// refreshDueSubscriptions 拉取所有到期的订阅。
//
// **网络 I/O 必须在锁外**：持 m.mu 做一次 20 秒的 HTTP 拉取会把整个网关（所有
// 经代理请求 + 全部探测）卡死。
func (m *Manager) refreshDueSubscriptions(ctx context.Context) {
	m.mu.Lock()
	policy := m.policyLocked()
	interval := m.subCfg.RefreshInterval
	now := time.Now()
	type due struct{ id, name, url string }
	var list []due
	for _, s := range m.data.Subscriptions {
		if !s.Enabled {
			continue
		}
		if s.LastFetchAt.IsZero() || now.Sub(s.LastFetchAt) >= interval {
			list = append(list, due{s.ID, s.Name, s.URL})
		}
	}
	m.mu.Unlock()

	for _, s := range list {
		if ctx.Err() != nil {
			return
		}
		body, err := fetchSubscription(ctx, policy, s.url)
		if err != nil {
			m.noteSubscriptionResult(s.id, 0, err)
			log.Printf("[proxypool] 订阅 %s 拉取失败：%v", s.name, err)
			continue
		}
		entries, perr := ParseSubscription(string(body))
		if perr != nil {
			m.noteSubscriptionResult(s.id, 0, perr)
			log.Printf("[proxypool] 订阅 %s 解析失败：%v", s.name, perr)
			continue
		}
		added, retired := m.mergeSubscription(s.id, entries)
		m.noteSubscriptionResult(s.id, len(entries), nil)
		if added+retired > 0 {
			log.Printf("[proxypool] 订阅 %s 已同步：新增 %d 个节点，退役 %d 个", s.name, added, retired)
		}
	}
}

// noteSubscriptionResult 回写一次拉取结果（失败原因已脱敏，不含 URL）。
func (m *Manager) noteSubscriptionResult(id string, nodes int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.copyLocked()
	for i := range d.Subscriptions {
		if d.Subscriptions[i].ID != id {
			continue
		}
		d.Subscriptions[i].LastFetchAt = time.Now()
		d.Subscriptions[i].LastNodes = nodes
		if err != nil {
			d.Subscriptions[i].LastError = err.Error()
		} else {
			d.Subscriptions[i].LastError = ""
		}
		_ = m.commitLocked(d)
		return
	}
}

// fetchSubscription 拉取订阅正文。错误文本**不含 URL**（URL 带 token）。
func fetchSubscription(ctx context.Context, policy SSRFPolicy, rawURL string) ([]byte, error) {
	if _, err := policy.validateURL(rawURL); err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, subscriptionTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, errors.New("构造订阅请求失败")
	}
	// 部分机场按 UA 决定回 Clash YAML 还是 HTML 订阅页。用 Clash 客户端的 UA
	// 是这类订阅的事实标准。
	req.Header.Set("User-Agent", "clash-meta/1.18.0")
	req.Header.Set("Accept", "*/*")

	client := policy.guardedClient(subscriptionTimeout)
	resp, err := client.Do(req)
	if err != nil {
		// *url.Error 会把完整（带 token 的）URL 拼进错误文本，必须解包。
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("拉取失败：%v", scrubURLError(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return nil, fmt.Errorf("订阅返回 %d 重定向（出于安全不跟随，请直接填最终地址）", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("订阅返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, subscriptionMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取订阅正文失败：%v", err)
	}
	if int64(len(body)) > subscriptionMaxBytes {
		return nil, fmt.Errorf("订阅正文超过 %d MiB 上限", subscriptionMaxBytes>>20)
	}
	return body, nil
}

// scrubURLError 兜底：即便走到了未解包的错误，也不让完整 URL 出现在文本里。
func scrubURLError(err error) error {
	if err == nil {
		return nil
	}
	s := err.Error()
	if i := strings.Index(s, "://"); i >= 0 {
		// 保留 "://" 之后的 scheme 片段之前的内容，抹掉后面的地址。
		return errors.New("网络错误（地址已隐去）")
	}
	return err
}

// mergeSubscription 把一份订阅内容并进节点表，返回新增 / 退役数。
func (m *Manager) mergeSubscription(subID string, entries []SubEntry) (added, retired int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.copyLocked()

	// 全池索引（含手工导入与其它订阅）：New() 拒绝重复 URL，所以这里必须全局去重。
	byURL := map[string]int{}
	for i := range d.Nodes {
		byURL[d.Nodes[i].URL] = i
	}
	// 本订阅这次给了哪些 URL（归一化后）。
	want := map[string]SubEntry{}
	for _, e := range entries {
		if e.URL == "" {
			continue
		}
		u, err := parseURL(e.URL)
		if err != nil {
			continue // 不支持的协议（ss/vmess 等）在导入路径里已逐条报账
		}
		want[u.String()] = e
	}

	var newIDs []string
	// 1) 本订阅已有节点：URL 仍在 → 原封不动（ID 不变 ⇒ 绑定存活）；不在 → 退役。
	for i := range d.Nodes {
		n := &d.Nodes[i]
		if n.Source != subID {
			continue
		}
		if _, ok := want[n.URL]; ok {
			delete(want, n.URL) // 已存在，不用再新建
			if n.Retired {
				n.Retired = false
				n.Enabled = true
				m.resetLocked(n.ID) // 回来了：重新探测
			}
			continue
		}
		if !n.Retired {
			n.Retired = true
			n.Enabled = false
			m.resetLocked(n.ID)
			retired++
		}
	}
	// 2) 新 URL：全局去重后再建节点。
	for _, e := range want {
		u, err := parseURL(e.URL)
		if err != nil {
			continue
		}
		if _, exists := byURL[u.String()]; exists {
			continue // 已被其它订阅或手工导入占用：一条 URL 只能有一个节点
		}
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			continue
		}
		id := hex.EncodeToString(b[:])
		d.Nodes = append(d.Nodes, node{
			ID: id, Name: nodeName(u.Hostname(), e.Name), URL: u.String(), Enabled: true, Source: subID,
		})
		byURL[u.String()] = len(d.Nodes) - 1
		newIDs = append(newIDs, id)
		added++
	}
	// 3) 清理：零引用的退役节点直接删（这是退役节点唯一的删除点）。
	m.pruneRetiredLocked(&d)
	if err := m.commitLocked(d); err != nil {
		log.Printf("[proxypool] 订阅同步落盘失败：%v", err)
		return 0, 0
	}
	for _, id := range newIDs {
		m.generation[id] = 1
		m.requested[id] = true // 让 Run 立刻探测新节点
	}
	m.signal()
	return added, retired
}

// pruneRetiredLocked 删除「已退役且零引用」的节点。调用方必须已持锁。
//
// 零引用 = 既没有账号 fixed 绑定，也没有 realm 默认出口指向它。
//
// 收 *disk 而不是 disk：d.Nodes 是切片，按值传入时 d.Nodes = keep 只改局部副本，
// 调用方那份仍指向旧长度——清理会静默失效（2026-12-09 单测抓到）。
func (m *Manager) pruneRetiredLocked(d *disk) {
	if len(d.Nodes) == 0 {
		return
	}
	ref := map[string]bool{}
	for _, b := range d.Bindings {
		if b.Mode == "fixed" && b.ProxyID != "" {
			ref[b.ProxyID] = true
		}
	}
	for _, b := range d.Realms {
		if b.Mode == "fixed" && b.ProxyID != "" {
			ref[b.ProxyID] = true
		}
	}
	keep := d.Nodes[:0]
	for _, n := range d.Nodes {
		if n.Retired && !ref[n.ID] {
			m.resetLocked(n.ID)
			continue
		}
		keep = append(keep, n)
	}
	d.Nodes = keep
}

// policyLocked 当前生效的 SSRF 策略。调用方必须已持锁。
func (m *Manager) policyLocked() SSRFPolicy {
	return SSRFPolicy{Mode: m.subCfg.SSRFMode, AllowHosts: m.subCfg.AllowHosts}
}

// switchDay 今天的 UTC+8 自然日（与签到 / 额度窗口同一口径）。
func switchDay(t time.Time) string { return cst.Day(t) }

// sortedUIDs 按 uid 排序的固定绑定清单（换线遍历顺序要确定，否则同输入不同结果）。
func sortedUIDs(bindings map[string]Binding) []string {
	out := make([]string, 0, len(bindings))
	for uid := range bindings {
		out = append(out, uid)
	}
	sort.Strings(out)
	return out
}
