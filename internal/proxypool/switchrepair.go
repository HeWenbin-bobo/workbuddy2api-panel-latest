package proxypool

// switchrepair.go 每日限次的出口迁移 + 手动修复。
//
// 为什么不在 selectLocked 里换：那是请求路径，持有全局 Manager.mu，而换绑定要
// commitLocked（写盘 + fsync）。在请求路径换节点 = 每次换线把所有并发请求与探测
// 串行化在一次磁盘写后面。所以 selectLocked 只负责「报告为什么不能用」，真正的
// 迁移在后台 ticker 里做。
//
// 触发条件只有两种（手工停用不在此列——那是运维的决定，与 AutoRepair 同口径）：
//  1. 绑定节点已退役（订阅里没有了）；
//  2. 绑定节点被判 unhealthy 且**持续**超过 switchUnhealthyGrace。
//
// 换的目标：同订阅优先，同订阅没有健康节点才跨订阅；按「最少 fixed 绑定」挑，
// 同负载按 ID 排序保证确定性（与 Distribute 同一套规则）。
//
// 额度：每账号每 UTC+8 自然日最多 MaxSwitchPerDay 次，**跨重启存活**（落盘）。
// 换不成（无候选）不扣次数——没换成就不能算一次。
//
// 退役修复与额度解耦：节点已从订阅里消失，绑定必然失效，不该被 MaxSwitchPerDay=0
// 永久卡住（subscriptions.repair_retired，默认 true；显式 false 才退回旧语义）。

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
)

// RepairOptions 手动修复（POST /panel/api/proxies/repair）的选项。
type RepairOptions struct {
	// Realm 空 = 全部；否则只处理该域的账号（cn / global）。
	Realm string
	// IncludeUnhealthy 是否修复「持续不健康超过 grace」的绑定。
	IncludeUnhealthy bool
	// IncludeRetired 是否修复「节点已退役（或已不存在）」的绑定。
	IncludeRetired bool
	// DryRun true = 只返回计划，不落盘、不改绑定。
	DryRun bool
}

// RepairMove 手动修复计划里的一条迁移。
type RepairMove struct {
	UID    string `json:"uid"`
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

// RepairSkipped 手动修复里被跳过的账号与原因（稳定英文枚举，前端映射中文）。
type RepairSkipped struct {
	UID    string `json:"uid"`
	Reason string `json:"reason"`
}

// RepairResult 手动修复的结果，直接作为接口响应体。
type RepairResult struct {
	DryRun  bool            `json:"dry_run"`
	Moves   []RepairMove    `json:"moves"`
	Skipped []RepairSkipped `json:"skipped"`
	Summary SwitchSummary   `json:"summary"`
}

// move 一轮换线里的一条迁移（内部用）。
type move struct {
	uid, from, to, reason, sub string
	overflow                   bool
}

// graceLocked 当前生效的「持续不健康」防抖时长。调用方必须已持 m.mu。
func (m *Manager) graceLocked() time.Duration {
	if m.subCfg.SwitchUnhealthyGrace <= 0 {
		return DefaultSwitchUnhealthyGrace // 未装配路径（裸用/测试）零回归
	}
	return m.subCfg.SwitchUnhealthyGrace
}

// pendingSwitchCounts 当前绑定里「待修复」的账号数（退役/孤儿 + 持续不健康），
// 供 Snapshot 实时展示。orphan（节点已不存在）按退役计——手动修复也把它当退役处理。
func pendingSwitchCounts(d disk, health map[string]health, now time.Time, grace time.Duration) (retired, unhealthy int) {
	idx := make(map[string]node, len(d.Nodes))
	for _, n := range d.Nodes {
		idx[n.ID] = n
	}
	for _, b := range d.Bindings {
		if b.Mode != "fixed" {
			continue
		}
		n, ok := idx[b.ProxyID]
		if !ok {
			retired++ // 孤儿绑定（AutoRepair 负责迁）
			continue
		}
		if n.Retired {
			retired++
			continue
		}
		if needsSwitch(n, health[n.ID], now, grace) {
			unhealthy++
		}
	}
	return retired, unhealthy
}

// capacityHeadroom 启用且健康的节点剩余容量之和（max_accounts_per_node - 当前绑定数）。
// MaxAccountsPerNode <= 0（不限）返回 -1；容量已满返回 0。
func capacityHeadroom(d disk, health map[string]health) int {
	max := d.Settings.MaxAccountsPerNode
	if max <= 0 {
		return -1
	}
	load := map[string]int{}
	for _, b := range d.Bindings {
		if b.Mode == "fixed" {
			load[b.ProxyID]++
		}
	}
	free := 0
	for _, n := range d.Nodes {
		if !n.Enabled || n.Retired || health[n.ID].status != "healthy" {
			continue
		}
		if room := max - load[n.ID]; room > 0 {
			free += room
		}
	}
	return free
}

// healthyCandidateCount 健康候选节点数（启用、未退役、探测 healthy）。
func healthyCandidateCount(d disk, health map[string]health) int {
	n := 0
	for _, nd := range d.Nodes {
		if nd.Enabled && !nd.Retired && health[nd.ID].status == "healthy" {
			n++
		}
	}
	return n
}

// applyMove 把一条迁移写进 d / load / Switches，并作废旧租约。调用方持锁。
func (m *Manager) applyMove(d *disk, load map[string]int, uid string, b Binding, to, reason, today string, now time.Time) {
	load[b.ProxyID]--
	load[to]++
	d.Bindings[uid] = Binding{Mode: "fixed", ProxyID: to}
	count := 1
	if rec := d.Switches[uid]; rec.Day == today {
		count = rec.Count + 1
	}
	d.Switches[uid] = switchRec{Day: today, Count: count, At: now, From: b.ProxyID, To: to, Reason: reason}
	delete(m.leases, uid) // 旧租约会让 used 计数虚高（同 Bind / Distribute）
}

// RepairSwitches 把绑在「已退役」或「持续不可用」节点上的账号迁走。
// 只动 fixed 绑定；random / direct / 手工停用节点一律不碰。
//
// 分两段：
//  1. 退役修复（节点已不在订阅里，绑定必然失效）：默认不受 MaxSwitchPerDay
//     限制（subscriptions.repair_retired=true）；false 时退回旧语义，落入第二段。
//  2. 不健康修复：受 MaxSwitchPerDay 限制，并受大面积故障熔断约束
//     （switch_max_accounts_per_tick / switch_min_healthy_nodes）。
//
// realm 默认出口始终修复（不占账号额度，也不被 MaxSwitchPerDay=0 跳过）。
func (m *Manager) RepairSwitches() (switched, skipped int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, 0, fmt.Errorf("proxy pool is closed")
	}
	now := time.Now()
	today := switchDay(now)
	grace := m.graceLocked()

	d := m.copyLocked()
	idx := make(map[string]int, len(d.Nodes))
	for i := range d.Nodes {
		idx[d.Nodes[i].ID] = i
	}
	// 当前 fixed 负载（决定新目标挑谁），随分配累加。
	load := map[string]int{}
	for _, b := range d.Bindings {
		if b.Mode == "fixed" {
			load[b.ProxyID]++
		}
	}

	summary := SwitchSummary{}
	var moves []move
	processed := map[string]bool{}
	allowOverflow := m.subCfg.FailoverAllowOverflow
	repairRetired := m.subCfg.repairRetired()

	// 1) 退役修复：与每日额度解耦（repair_retired=false 时留到第二段按额度处理）。
	if repairRetired {
		for _, uid := range sortedUIDs(d.Bindings) {
			b := d.Bindings[uid]
			if b.Mode != "fixed" {
				continue
			}
			i, ok := idx[b.ProxyID]
			if !ok {
				continue // 节点根本不存在：那是 AutoRepair 的活（不限次）
			}
			n := d.Nodes[i]
			if !n.Retired {
				continue
			}
			processed[uid] = true
			best, reason, ok := pickTargetLocked(d, n, load, m.health, m.exit, now, allowOverflow)
			if !ok {
				summary.addBlocked(reason)
				summary.noteBlockedSample(uid)
				skipped++
				continue
			}
			overflow := isOverflow(d, best, load)
			m.applyMove(&d, load, uid, b, best, "retired", today, now)
			moves = append(moves, move{uid: uid, from: b.ProxyID, to: best, reason: "retired", sub: n.Source, overflow: overflow})
		}
	}

	// 2) 不健康修复：受每日额度与熔断约束。
	if m.subCfg.MaxSwitchPerDay > 0 {
		var unhealthyMoves []move
		// 先在负载副本上模拟候选挑选，熔断不通过时整批丢弃（不改 d / Switches）。
		baseLoad := make(map[string]int, len(load))
		for k, v := range load {
			baseLoad[k] = v
		}
		simLoad := make(map[string]int, len(load))
		for k, v := range load {
			simLoad[k] = v
		}
		for _, uid := range sortedUIDs(d.Bindings) {
			if processed[uid] {
				continue
			}
			b := d.Bindings[uid]
			if b.Mode != "fixed" {
				continue
			}
			i, ok := idx[b.ProxyID]
			if !ok {
				continue
			}
			n := d.Nodes[i]
			if !needsSwitch(n, m.health[n.ID], now, grace) {
				continue
			}
			// 额度：今天已换满 → 跳过（该号随后按 selectLocked 的 cap 文案 503）。
			rec := d.Switches[uid]
			if rec.Day == today && rec.Count >= m.subCfg.MaxSwitchPerDay {
				summary.BlockedCap++
				summary.noteBlockedSample(uid)
				skipped++
				continue
			}
			best, reason, ok := pickTargetLocked(d, n, simLoad, m.health, m.exit, now, allowOverflow)
			if !ok {
				summary.addBlocked(reason)
				summary.noteBlockedSample(uid)
				skipped++ // 无候选：不扣额度（没换成就不能算一次）
				continue
			}
			overflow := isOverflow(d, best, simLoad)
			simLoad[b.ProxyID]--
			simLoad[best]++
			unhealthyMoves = append(unhealthyMoves, move{uid: uid, from: b.ProxyID, to: best, reason: "unhealthy", sub: n.Source, overflow: overflow})
		}
		// 大面积故障熔断：不健康迁移数量超限、或健康候选不足时本轮不执行不健康换线。
		blocked := false
		if len(unhealthyMoves) > 0 {
			if lim := m.subCfg.SwitchMaxAccountsPerTick; lim > 0 && len(unhealthyMoves) > lim {
				blocked = true
			}
			if min := m.subCfg.SwitchMinHealthyNodes; min > 0 && healthyCandidateCount(d, m.health) < min {
				blocked = true
			}
		}
		if blocked {
			summary.BlockedMassOutage += len(unhealthyMoves)
			for _, mv := range unhealthyMoves {
				summary.noteBlockedSample(mv.uid)
			}
			skipped += len(unhealthyMoves)
		} else {
			// 按原负载副本重放一遍 applyMove（applyMove 自己维护 load）。
			load = baseLoad
			for _, mv := range unhealthyMoves {
				b := d.Bindings[mv.uid]
				m.applyMove(&d, load, mv.uid, b, mv.to, "unhealthy", today, now)
			}
			moves = append(moves, unhealthyMoves...)
		}
	}

	// realm 默认出口：同样的触发条件与挑法，但**不受额度约束**——realm 不是账号、
	// 没有额度。否则订阅丢掉 realm 默认节点会让整个域永久 503，清理阶段也删不掉它。
	for realm, b := range d.Realms {
		if b.Mode != "fixed" {
			continue
		}
		i, ok := idx[b.ProxyID]
		if !ok {
			continue
		}
		n := d.Nodes[i]
		if !needsSwitch(n, m.health[n.ID], now, grace) {
			continue
		}
		best, reason, ok := pickTargetLocked(d, n, load, m.health, m.exit, now, false)
		if !ok {
			summary.addBlocked(reason)
			summary.noteBlockedSample("realm:" + realm)
			skipped++
			continue
		}
		load[b.ProxyID]--
		load[best]++
		d.Realms[realm] = Binding{Mode: "fixed", ProxyID: best}
		// 该域的租约按旧口径挑的，作废（租约键是 uid，按 proxyID 清即可）。
		m.dropLease(b.ProxyID)
		reasonText := "unhealthy"
		if n.Retired {
			reasonText = "retired"
		}
		moves = append(moves, move{uid: "realm:" + realm, from: b.ProxyID, to: best, reason: reasonText, sub: n.Source})
	}

	// 清掉非今日的换线记账（上限 = 账号数，不必留历史）。
	pruned := false
	for uid, rec := range d.Switches {
		if rec.Day != today {
			delete(d.Switches, uid)
			pruned = true
		}
	}
	m.switchSummary = summary
	if len(moves) == 0 && !pruned {
		return 0, skipped, nil
	}
	// 整轮只落盘一次（绝不逐账号 commit）。
	m.pruneRetiredLocked(&d)
	if err := m.commitLocked(d); err != nil {
		return 0, skipped, err
	}
	for _, mv := range moves {
		reason := "节点不可用"
		switch mv.reason {
		case "retired":
			reason = "订阅里已下线"
		case "unhealthy":
			reason = "节点不可用"
		case "manual":
			reason = "手动修复"
		}
		if mv.overflow {
			reason += "；容量溢出（临时超上限 1 个）"
		}
		log.Printf("[proxypool] 换线 %s：%s -> %s（%s；同订阅优先）", mv.uid, nodeLabelOf(d, mv.from), nodeLabelOf(d, mv.to), reason)
	}
	return len(moves), skipped, nil
}

// isOverflow 报告本次选中的目标是否超过 max_accounts_per_node（仅当
// failover_allow_overflow 开启时可能发生）。
func isOverflow(d disk, best string, load map[string]int) bool {
	max := d.Settings.MaxAccountsPerNode
	return max > 0 && load[best] >= max
}

// Repair 手动修复：把绑定在「退役/已不存在」或「持续不健康」节点上的账号迁走。
//
// targets 由调用方（面板从账号池取）给出；为空表示处理全部 fixed 绑定。
// 只动 fixed 绑定；random / direct 不动；手工停用节点永远跳过（运维的决定）。
// dry_run=true 只返回计划，不落盘、不改绑定；apply 时整批只 commit 一次，
// 记账 Reason="manual" 并计入当日次数（保持「今日换线」表一致）。
func (m *Manager) Repair(targets []Target, opts RepairOptions) (RepairResult, error) {
	if opts.Realm != "" && realmKey(opts.Realm) == "" {
		return RepairResult{}, errors.New("realm must be empty, cn or global")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return RepairResult{}, errors.New("proxy pool is closed")
	}
	now := time.Now()
	today := switchDay(now)
	grace := m.graceLocked()

	d := m.copyLocked()
	idx := make(map[string]int, len(d.Nodes))
	for i := range d.Nodes {
		idx[d.Nodes[i].ID] = i
	}
	load := map[string]int{}
	for _, b := range d.Bindings {
		if b.Mode == "fixed" {
			load[b.ProxyID]++
		}
	}

	res := RepairResult{DryRun: opts.DryRun, Moves: []RepairMove{}, Skipped: []RepairSkipped{}}
	var moves []move
	summary := SwitchSummary{}

	type item struct{ uid, realm string }
	var items []item
	if len(targets) == 0 {
		for _, uid := range sortedUIDs(d.Bindings) {
			items = append(items, item{uid: uid})
		}
	} else {
		for _, t := range targets {
			if t.UID == "" {
				continue
			}
			if opts.Realm != "" && t.Realm != opts.Realm {
				continue
			}
			items = append(items, item{uid: t.UID, realm: t.Realm})
		}
	}
	seen := map[string]bool{}
	for _, it := range items {
		uid := it.uid
		if seen[uid] {
			continue
		}
		seen[uid] = true
		b, bound := d.Bindings[uid]
		if !bound {
			res.Skipped = append(res.Skipped, RepairSkipped{UID: uid, Reason: "not_found"})
			continue
		}
		if b.Mode != "fixed" {
			res.Skipped = append(res.Skipped, RepairSkipped{UID: uid, Reason: "not_fixed"})
			continue
		}
		i, exists := idx[b.ProxyID]
		if !exists {
			// 孤儿绑定：按退役处理（AutoRepair 也会处理，谁先到算谁的）。
			if !opts.IncludeRetired {
				res.Skipped = append(res.Skipped, RepairSkipped{UID: uid, Reason: "retired"})
				continue
			}
			from := node{ID: b.ProxyID}
			best, reason, ok := pickTargetLocked(d, from, load, m.health, m.exit, now, false)
			if !ok {
				summary.addBlocked(reason)
				res.Skipped = append(res.Skipped, RepairSkipped{UID: uid, Reason: reason})
				continue
			}
			m.applyMove(&d, load, uid, b, best, "manual", today, now)
			moves = append(moves, move{uid: uid, from: b.ProxyID, to: best, reason: "retired"})
			res.Moves = append(res.Moves, RepairMove{UID: uid, From: b.ProxyID, To: best, Reason: "retired"})
			continue
		}
		n := d.Nodes[i]
		switch {
		case n.Retired:
			if !opts.IncludeRetired {
				res.Skipped = append(res.Skipped, RepairSkipped{UID: uid, Reason: "retired"})
				continue
			}
		case !n.Enabled:
			// 手工停用：运维的决定，手动修复也不动（除非未来单独加显式开关）。
			res.Skipped = append(res.Skipped, RepairSkipped{UID: uid, Reason: "manual_disabled"})
			continue
		case needsSwitch(n, m.health[n.ID], now, grace):
			if !opts.IncludeUnhealthy {
				res.Skipped = append(res.Skipped, RepairSkipped{UID: uid, Reason: "unhealthy"})
				continue
			}
		default:
			reason := "healthy"
			if m.health[n.ID].status != "healthy" {
				reason = "not_unhealthy"
			}
			res.Skipped = append(res.Skipped, RepairSkipped{UID: uid, Reason: reason})
			continue
		}
		best, reason, ok := pickTargetLocked(d, n, load, m.health, m.exit, now, false)
		if !ok {
			summary.addBlocked(reason)
			res.Skipped = append(res.Skipped, RepairSkipped{UID: uid, Reason: reason})
			continue
		}
		moveReason := "unhealthy"
		if n.Retired {
			moveReason = "retired"
		}
		m.applyMove(&d, load, uid, b, best, "manual", today, now)
		moves = append(moves, move{uid: uid, from: b.ProxyID, to: best, reason: moveReason})
		res.Moves = append(res.Moves, RepairMove{UID: uid, From: b.ProxyID, To: best, Reason: moveReason})
	}

	// 待修复计数按当前绑定实时算（dry_run 时也基于当前状态，不改任何东西）。
	summary.RetiredPending, summary.UnhealthyPending = pendingSwitchCounts(m.data, m.health, now, grace)
	res.Summary = summary

	if opts.DryRun || len(moves) == 0 {
		return res, nil
	}
	// 整批只落盘一次。
	m.pruneRetiredLocked(&d)
	if err := m.commitLocked(d); err != nil {
		return RepairResult{}, err
	}
	for _, mv := range moves {
		log.Printf("[proxypool] 手动修复 %s：%s -> %s（%s；同订阅优先）", mv.uid, nodeLabelOf(d, mv.from), nodeLabelOf(d, mv.to), mv.reason)
	}
	return res, nil
}

// needsSwitch 报告该节点上的账号是否该迁走。
//
// 手工停用（!Enabled 且未退役）**不触发**：那是运维的决定，自动迁走等于把决定抹掉
// （与 AutoRepair 同口径）。grace 来自 subscriptions.switch_unhealthy_grace_minutes。
func needsSwitch(n node, h health, now time.Time, grace time.Duration) bool {
	if n.Retired {
		return true
	}
	if !n.Enabled || h.status != "unhealthy" {
		return false
	}
	return !h.unhealthySince.IsZero() && now.Sub(h.unhealthySince) >= grace
}

// pickTargetLocked 给「旧节点 n」挑一个新目标。
//
// 两层过滤：先「同订阅」（有订阅来源时），再放开到全池；每层内部用 pickBest
// 的排序键（优先级 → 容量 → 国家偏好 → 负载 → ID）。同订阅优先是需求，
// 但**容量/国家偏好/同出口 IP 是硬性排除**——同订阅全被排除时才会落到全池。
//
// allowOverflow=true 时（subscriptions.failover_allow_overflow），正常挑不到候选
// 才会允许目标临时超 max_accounts_per_node 1 个号（仅退役/不健康修复使用）。
//
// 返回原因枚举（no_healthy / capacity_full / country_filter / exit_ip_same /
// exit_ip_full / no_candidate），供换线汇总与手动修复结果展示。
func pickTargetLocked(d disk, from node, load map[string]int, health map[string]health, exit map[string]ExitInfo, now time.Time, allowOverflow bool) (string, string, bool) {
	nodes := func(sameSub bool) []node {
		out := make([]node, 0, len(d.Nodes))
		for _, n := range d.Nodes {
			if n.ID == from.ID || !n.Enabled || n.Retired {
				continue
			}
			if health[n.ID].status != "healthy" {
				continue
			}
			if sameSub && n.Source != from.Source {
				continue
			}
			out = append(out, n)
		}
		return out
	}
	mk := func(list []node) pickInput {
		in := pickInput{nodes: list, load: load, exit: exit, settings: d.Settings, now: now}
		if d.Settings.PreferDistinctExitIP {
			in.fromExitIP = exitIPOf(from.ID, exit, now)
		}
		if d.Settings.MaxAccountsPerExitIP > 0 {
			in.exitLoad = exitLoadOf(d.Nodes, load, exit, now)
		}
		return in
	}
	try := func(list []node) (string, string, bool) {
		in := mk(list)
		if id, ok := in.pickBest(); ok {
			return id, "", true
		}
		reason := in.noCandidateCode()
		if allowOverflow && d.Settings.MaxAccountsPerNode > 0 && reason == "capacity_full" {
			// 溢出：临时允许超上限 1 个号（只在容量是唯一障碍时）。
			in.settings.MaxAccountsPerNode = d.Settings.MaxAccountsPerNode + 1
			if id, ok := in.pickBest(); ok {
				return id, "", true
			}
			reason = in.noCandidateCode()
		}
		return "", reason, false
	}
	// 同订阅优先（from.Source 为空 = 手工导入的节点，没有「同订阅」可言，直接走全池）。
	lastReason := "no_healthy"
	if from.Source != "" {
		if id, reason, ok := try(nodes(true)); ok {
			return id, "", true
		} else {
			lastReason = reason
		}
	}
	if id, reason, ok := try(nodes(false)); ok {
		return id, "", true
	} else if reason != "no_healthy" || lastReason == "no_healthy" {
		lastReason = reason
	}
	return "", lastReason, false
}

// nodeLabelOf 节点展示名（不含 URL）；节点已被清理时返回短 ID。
func nodeLabelOf(d disk, id string) string {
	for _, n := range d.Nodes {
		if n.ID == id {
			if n.Name != "" {
				return n.Name
			}
			break
		}
	}
	return shortID(id)
}

// SwitchBlockedAlert 最近一次 RepairSwitches 的阻塞汇总（无阻塞返回空串），
// 供 main.go 的 ticker 推送到告警 webhook。消息里只含计数与最多 5 个样本 UID，
// 不含代理 URL/密码/订阅 token。
func (m *Manager) SwitchBlockedAlert() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.switchSummary
	if s.BlockedCap+s.BlockedNoCandidate+s.BlockedNoCapacity+s.BlockedMassOutage+s.BlockedCountry == 0 {
		return ""
	}
	var parts []string
	if s.BlockedCap > 0 {
		parts = append(parts, fmt.Sprintf("每日换线额度已用完 %d 个", s.BlockedCap))
	}
	if s.BlockedNoCapacity > 0 {
		parts = append(parts, fmt.Sprintf("容量已满 %d 个", s.BlockedNoCapacity))
	}
	if s.BlockedCountry > 0 {
		parts = append(parts, fmt.Sprintf("被国家偏好排除 %d 个", s.BlockedCountry))
	}
	if s.BlockedNoCandidate > 0 {
		parts = append(parts, fmt.Sprintf("无健康候选 %d 个", s.BlockedNoCandidate))
	}
	if s.BlockedMassOutage > 0 {
		parts = append(parts, fmt.Sprintf("大面积故障熔断暂停 %d 个", s.BlockedMassOutage))
	}
	// 样本 UID：本轮真正被阻塞的账号（最多 5 个，脱敏只给短 UID）。
	samples := make([]string, 0, len(s.BlockedSamples))
	for _, uid := range s.BlockedSamples {
		if len(uid) > 12 {
			uid = uid[:12]
		}
		samples = append(samples, uid)
	}
	msg := "[proxypool] 自动换线被阻塞：" + strings.Join(parts, "；")
	if len(samples) > 0 {
		msg += "（样本 UID：" + strings.Join(samples, ", ") + "）"
	}
	return msg
}
