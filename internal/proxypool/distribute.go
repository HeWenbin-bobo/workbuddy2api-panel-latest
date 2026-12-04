package proxypool

import (
	"errors"
	"sort"
	"strconv"
)

// 本文件是「批量分配出口」：把一批账号摊到可用节点上，写成固定绑定。
//
// 为什么需要它：账号行下拉一次只能绑一个号，几百个号逐个点不现实；而默认的
// random 模式是**每个请求重新抽节点**——同一个号的连续请求会从不同 IP 出去，
// 在多账号场景里这比固定更显眼（同一账号的出口在漂）。运维要的形状是
// 「这个号一直从这条 IP 说话，不同号尽量落在不同节点」。
//
// 为什么不做「自动模式」：绑定是持久化的既成事实，运维能看见、能改、能解释；
// 一个隐式按 hash 选节点的模式会让「这号到底走哪条出口」变成只能靠推理的结论，
// 而本项目对「界面显示与实际执行不一致」零容忍（见 AGENTS.md 踩坑 1/3）。

// Target 批量分配的输入：一个账号及其域。代理池本身不认识账号，清单由调用方
// （面板，从 pool.List() 取）提供；realm 只用于「跳过该域默认直连的号」与
// 按域筛选，不参与选节点。
type Target struct {
	UID   string
	Realm string
}

// DistributeResult 一次批量分配的结果，直接作为接口响应体。
type DistributeResult struct {
	Assigned int            `json:"assigned"`
	Skipped  int            `json:"skipped"`
	Nodes    int            `json:"nodes"`
	PerNode  map[string]int `json:"per_node,omitempty"`
	Warnings []string       `json:"warnings,omitempty"`
}

// Distribute 把账号摊到可用节点上并写成固定绑定。
//
// 节点集 = 启用且探测健康的节点；一条健康的都没有时退到「启用」的节点（重启后
// 探测还没跑完的常态），并在 Warnings 里说明——宁可先分好、探测完自然生效，
// 也不让「刚重启」变成「分不了」。
//
// 分配策略「最少负载优先」：负载 = 该节点已有的固定绑定数（含本次已分配的）。
// 节点按 ID 排序遍历，同样输入必得同样结果——重跑一次不会把整池打乱。
//
// 跳过规则（都要能对运维解释清楚）：
//   - 已绑在**候选节点**上的号：一律不动。重跑分配不该打乱已经摊好的绑定——
//     账号出口频繁变动本身就是风控眼里的信号，而「重跑一次全池换 IP」正是要避免的。
//   - 已绑在非候选节点（已删 / 停用 / 不健康）上的号：overwrite=false 跳过，
//     overwrite=true 改写到候选节点上（这是「修复」而非「重排」）。
//   - 显式 direct 的号：永不覆盖。那是运维明确选的「不走代理」，静默改成经代理
//     等于把一条刻意的决定抹掉（同族：selectLocked 里 fixed 不可用时不许静默直连）。
//   - 该域默认出口是 direct 的号：同理，默认直连不是「待分配的默认值」。
//   - realm 参数非空时，只处理该域的号。
func (m *Manager) Distribute(targets []Target, realm string, overwrite bool) (DistributeResult, error) {
	if realm != "" && realmKey(realm) == "" {
		return DistributeResult{}, errors.New("realm must be empty, cn or global")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return DistributeResult{}, errors.New("proxy pool is closed")
	}

	// 候选节点：健康优先，一条都没有则退到启用集。
	var healthy, enabled []string
	for _, n := range m.data.Nodes {
		if !n.Enabled {
			continue
		}
		enabled = append(enabled, n.ID)
		if m.health[n.ID].status == "healthy" {
			healthy = append(healthy, n.ID)
		}
	}
	res := DistributeResult{Nodes: 0, PerNode: map[string]int{}}
	candidates := healthy
	if len(candidates) == 0 {
		candidates = enabled
		if len(candidates) > 0 {
			res.Warnings = append(res.Warnings, "没有探测为可用的节点，本次按「已启用」节点分配（探测跑完前先分好，恢复后自动生效）")
		}
	}
	if len(candidates) == 0 {
		return res, errors.New("no enabled proxy available")
	}
	sort.Strings(candidates)
	res.Nodes = len(candidates)
	enabledSet := map[string]bool{}
	for _, id := range candidates {
		enabledSet[id] = true
	}

	// 负载基线：已有绑定（含绑到非候选节点上的）都要算进去，否则「先绑了 20 个号
	// 到 A、再跑一次分配」会把新号全摊到 B。
	load := map[string]int{}
	for _, b := range m.data.Bindings {
		if b.Mode == "fixed" {
			load[b.ProxyID]++
		}
	}

	d := m.copyLocked()
	order := append([]Target(nil), targets...)
	sort.Slice(order, func(i, j int) bool { return order[i].UID < order[j].UID })
	for _, t := range order {
		if t.UID == "" {
			continue
		}
		if realm != "" && t.Realm != realm {
			continue
		}
		if b, bound := d.Bindings[t.UID]; bound && b.Mode != "random" {
			if b.Mode == "direct" {
				res.Skipped++
				continue
			}
			if enabledSet[b.ProxyID] {
				// 已绑在可用节点上：重跑不动它（见函数头「跳过规则」）。
				res.Skipped++
				continue
			}
			if !overwrite {
				res.Skipped++
				continue
			}
			load[b.ProxyID]-- // 绑在失效节点上且允许修复：先把它从旧节点上摘下来
		}
		if rb, ok := d.Realms[realmKey(t.Realm)]; ok && rb.Mode == "direct" {
			res.Skipped++
			continue
		}
		best := candidates[0]
		for _, id := range candidates[1:] {
			if load[id] < load[best] {
				best = id
			}
		}
		d.Bindings[t.UID] = Binding{Mode: "fixed", ProxyID: best}
		load[best]++
		res.Assigned++
	}
	for _, id := range candidates {
		res.PerNode[id] = load[id]
	}
	if res.Assigned == 0 {
		return res, nil
	}
	if err := m.commitLocked(d); err != nil {
		return DistributeResult{}, err
	}
	total := 0
	for _, id := range candidates {
		total += load[id]
	}
	if total > len(candidates) {
		res.Warnings = append(res.Warnings,
			"账号数多于节点数：每个节点平均承担 "+strconv.Itoa(total/len(candidates))+" 个号，做不到一号一 IP（要一对一至少需要 "+strconv.Itoa(total)+" 条出口）")
	}
	return res, nil
}
