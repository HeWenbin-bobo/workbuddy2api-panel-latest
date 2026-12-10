package proxypool

// switchrepair.go 每日限次的出口迁移。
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

import (
	"fmt"
	"log"
	"time"
)

// RepairSwitches 把绑在「已退役」或「持续不可用」节点上的账号迁走。
// 只动 fixed 绑定；random / direct / 手工停用节点一律不碰。
func (m *Manager) RepairSwitches() (switched, skipped int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, 0, fmt.Errorf("proxy pool is closed")
	}
	// 0 = 关闭自动换线（行为退回「节点不可用就报错」，与引入本功能前一致）。
	if m.subCfg.MaxSwitchPerDay <= 0 {
		return 0, 0, nil
	}
	now := time.Now()
	today := switchDay(now)
	grace := m.subCfg.SwitchUnhealthyGrace
	if grace <= 0 {
		grace = DefaultSwitchUnhealthyGrace // 未装配路径（裸用/测试）零回归
	}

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

	type move struct{ uid, from, to, sub string }
	var moves []move

	// 按 uid 排序遍历：同输入必得同结果（否则重跑一次分布就变）。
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
		if !needsSwitch(n, m.health[n.ID], now, grace) {
			continue
		}
		// 额度：今天已换满 → 跳过（该号随后按 selectLocked 的 cap 文案 503）。
		rec := d.Switches[uid]
		if m.subCfg.MaxSwitchPerDay > 0 && rec.Day == today && rec.Count >= m.subCfg.MaxSwitchPerDay {
			skipped++
			continue
		}
		best, ok := pickTargetLocked(d, n, load, m.health, m.exit)
		if !ok {
			skipped++ // 无候选：不扣额度（没换成就不能算一次）
			continue
		}
		load[b.ProxyID]--
		load[best]++
		d.Bindings[uid] = Binding{Mode: "fixed", ProxyID: best}
		count := 1
		if rec.Day == today {
			count = rec.Count + 1
		}
		d.Switches[uid] = switchRec{Day: today, Count: count, At: now, From: b.ProxyID, To: best}
		delete(m.leases, uid) // 旧租约会让 used 计数虚高（同 Bind / Distribute）
		moves = append(moves, move{uid: uid, from: b.ProxyID, to: best, sub: n.Source})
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
		best, ok := pickTargetLocked(d, n, load, m.health, m.exit)
		if !ok {
			skipped++
			continue
		}
		load[b.ProxyID]--
		load[best]++
		d.Realms[realm] = Binding{Mode: "fixed", ProxyID: best}
		// 该域的租约按旧口径挑的，作废（租约键是 uid，按 proxyID 清即可）。
		m.dropLease(b.ProxyID)
		moves = append(moves, move{uid: "realm:" + realm, from: b.ProxyID, to: best, sub: n.Source})
	}

	// 清掉非今日的换线记账（上限 = 账号数，不必留历史）。
	pruned := false
	for uid, rec := range d.Switches {
		if rec.Day != today {
			delete(d.Switches, uid)
			pruned = true
		}
	}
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
		if i, ok := idx[mv.from]; ok && d.Nodes[i].Retired {
			reason = "订阅里已下线"
		}
		log.Printf("[proxypool] 换线 %s：%s -> %s（%s；同订阅优先）", mv.uid, nodeLabelOf(d, mv.from), nodeLabelOf(d, mv.to), reason)
	}
	return len(moves), skipped, nil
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
// 但**容量/国家偏好是硬性排除**——同订阅全被排除时才会落到全池。
func pickTargetLocked(d disk, from node, load map[string]int, health map[string]health, exit map[string]ExitInfo) (string, bool) {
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
	in := func(list []node) pickInput {
		return pickInput{nodes: list, load: load, exit: exit, settings: d.Settings}
	}
	// 同订阅优先（from.Source 为空 = 手工导入的节点，没有「同订阅」可言，直接走全池）。
	if from.Source != "" {
		if id, ok := in(nodes(true)).pickBest(); ok {
			return id, true
		}
	}
	return in(nodes(false)).pickBest()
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
