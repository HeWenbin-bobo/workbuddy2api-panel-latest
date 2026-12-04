package proxypool

import (
	"math/rand/v2"
	"time"
)

// DefaultLeaseMinutes 「随机」绑定的默认出口租约时长。
const DefaultLeaseMinutes = 30

// lease.go 「随机」绑定的出口租约：一个账号在一段时间内固定走同一条节点。
//
// 原来的 random 是**每个请求重新抽节点**——同一个号的连续请求从不同 IP 出去。
// 多账号场景里这比固定更显眼：风控看的是「这个账号的出口在漂」。而运维要的
// 「随机」本意是「从池里挑一条给我」，不是「每次换一条」。
//
// 语义：
//   - 租约期（Settings.lease_minutes，缺键 = 30 分钟）内同一 uid 复用同一条节点；
//   - 到期后重新按负载挑（最少已租账号优先），**尽量挑另一条**——换一次是
//     「定期轮换」而不是「每次漂移」；只有一条可用节点时当然还是它；
//   - 租约只存在于内存：重启后重新挑，与健康状态一样不持久化；
//   - 节点被停用/删除/探测失败，或 realm 默认出口改了，租约立即失效重挑
//     ——否则「绑定失效仍走旧节点」会让停用形同虚设。
//
// 与 fixed 的关系：租约只服务 random 模式。显式绑定的号永远走绑定（那是运维
// 的决定）；批量分配会把号写成 fixed，之后不再受租约影响。

// lease 一条账号级出口租约。
type lease struct {
	proxyID string
	realm   string
	expires time.Time
}

// leaseLocked 取该 uid 当前有效的租约（不存在或已失效返回零值）。
func (m *Manager) leaseLocked(uid, realm string, now time.Time) (lease, bool) {
	l, ok := m.leases[uid]
	if !ok || !now.Before(l.expires) || l.realm != realm {
		return lease{}, false
	}
	// 租到的节点可能已被停用/删除/探测失败：那种情况下租约必须失效，否则
	// 「节点停了但请求还在往上打」——用户会以为停用没生效。
	if !m.nodeUsableLocked(l.proxyID) {
		delete(m.leases, uid)
		return lease{}, false
	}
	return l, true
}

// nodeUsableLocked 节点存在、启用且探测为可用。
func (m *Manager) nodeUsableLocked(id string) bool {
	for _, n := range m.data.Nodes {
		if n.ID == id {
			return n.Enabled && m.health[id].status == "healthy"
		}
	}
	return false
}

// acquireLeaseLocked 给该 uid 挑一条节点并登记租约。
//
// 优先「没被其他号租着」的节点（按当前租约数最少），其次才复用别人租着的——
// 这样号少节点多时天然一号一 IP；号多节点少时也能均匀摊开。到期轮换时
// avoid 参数让本次尽量不挑回同一条（只有一条可用时才回退）。
func (m *Manager) acquireLeaseLocked(uid, realm string, now time.Time, avoid string) (node, bool) {
	// 候选 = 启用且健康的节点（random 模式下「一条都没有」由调用方回落直连）。
	var candidates []node
	for _, n := range m.data.Nodes {
		if n.Enabled && m.health[n.ID].status == "healthy" {
			candidates = append(candidates, n)
		}
	}
	if len(candidates) == 0 {
		return node{}, false
	}
	used := make(map[string]int, len(candidates))
	for other, l := range m.leases {
		if other != uid && now.Before(l.expires) {
			used[l.proxyID]++
		}
	}
	// 两轮：先排除 avoid（换一条），挑不到再允许挑回同一条。
	for _, skipAvoid := range []bool{true, false} {
		var best *node
		bestLoad := 0
		tied := 0
		for i := range candidates {
			n := &candidates[i]
			if skipAvoid && n.ID == avoid && len(candidates) > 1 {
				continue
			}
			load := used[n.ID]
			switch {
			case best == nil || load < bestLoad:
				best, bestLoad, tied = n, load, 1
			case load == bestLoad:
				tied++
				if rand.IntN(tied) == 0 {
					best = n
				}
			}
		}
		if best != nil {
			m.pruneLeasesLocked(now)
			m.leases[uid] = lease{proxyID: best.ID, realm: realm, expires: now.Add(m.leaseDurationLocked())}
			return *best, true
		}
	}
	return node{}, false
}

// leaseDurationLocked 租约时长（Settings.lease_minutes，缺键 = 默认 30 分钟）。
// 显式 0 = 关闭租约、退回「每个请求重抽」——留一条不改代码的回滚路。
func (m *Manager) leaseDurationLocked() time.Duration {
	return time.Duration(m.data.Settings.leaseMinutes()) * time.Minute
}

// leaseDisabled 显式关闭租约时走原来的「每个请求重抽」逻辑。
func (m *Manager) leaseDisabled() bool {
	return m.data.Settings.leaseMinutes() == 0
}

// dropLease 节点失效时清掉所有指向它的租约（停用/删除/探测失败）。
func (m *Manager) dropLease(id string) {
	for uid, l := range m.leases {
		if l.proxyID == id {
			delete(m.leases, uid)
		}
	}
}

// pruneLeasesLocked 清掉过期租约，避免长期运行时 map 只增不减。
//
// 只在新租约登记时调用（acquireLeaseLocked 内）：那是唯一会让 map 增长的路径，
// 挂在那里就不会漏。单独开一个定时器清理属于过度设计——过期租约本身在
// leaseLocked 里已经不被复用，这里只是回收内存。
func (m *Manager) pruneLeasesLocked(now time.Time) {
	for uid, l := range m.leases {
		if !now.Before(l.expires) {
			delete(m.leases, uid)
		}
	}
}
