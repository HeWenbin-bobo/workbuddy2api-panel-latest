package proxypool

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"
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
// 节点集 = **启用**的节点（不看瞬时探测健康，见下）。
//
// 分配策略「最少负载优先」：负载 = 该节点已有的固定绑定数（含本次已分配的）。
// 节点按 ID 排序遍历，同样输入必得同样结果——重跑一次不会把整池打乱。
//
// 跳过规则（都要能对运维解释清楚）：
//   - 已绑在**候选节点**上的号：一律不动。重跑分配不该打乱已经摊好的绑定——
//     账号出口频繁变动本身就是风控眼里的信号，而「重跑一次全池换 IP」正是要避免的。
//   - 已绑在非候选节点（已删 / 停用）上的号：overwrite=false 跳过，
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

	// 候选节点 = **启用**的节点。刻意不看探测健康：健康是**瞬时**结论，
	// 一次探测抖动就让整批号换出口，正是「出口在漂」要避免的。停用/删除才是
	// 运维的明确决定，那才该触发重新分配。
	// 代价是可能把号绑到一条当下不通的节点上——但 selectLocked 对 fixed 会报
	// 「no healthy proxy available」而不是静默直连，运维看得到、能处理；
	// 而「探测抖动 → 悄悄换 IP」是看不见的。
	var candidates []string
	var candidateNodes []node
	for _, n := range m.data.Nodes {
		if n.Enabled && !n.Retired {
			candidates = append(candidates, n.ID)
			candidateNodes = append(candidateNodes, n)
		}
	}
	res := DistributeResult{Nodes: 0, PerNode: map[string]int{}}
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
	lastReason := ""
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
		in := pickInput{nodes: candidateNodes, load: load, exit: m.exit, settings: m.data.Settings, now: time.Now()}
		if m.data.Settings.MaxAccountsPerExitIP > 0 {
			in.exitLoad = exitLoadOf(m.data.Nodes, load, m.exit, in.now)
		}
		best, ok := in.pickBest()
		if !ok {
			// 全被排除（容量满 / 国家偏好无命中）：**不静默超额、不改已有绑定**。
			// 把原因收集起来，整批结束后一次性报错（逐号报会把日志刷爆）。
			lastReason = in.noCandidateReason()
			res.Skipped++
			continue
		}
		d.Bindings[t.UID] = Binding{Mode: "fixed", ProxyID: best}
		delete(m.leases, t.UID) // 分配结果压过旧租约，别让它继续占 used 计数
		load[best]++
		res.Assigned++
	}
	for _, id := range candidates {
		res.PerNode[id] = load[id]
	}
	if res.Assigned == 0 {
		// 一个都没分配成功：如果是因为容量/偏好全被排除，必须报出来而不是回 200。
		if lastReason != "" && res.Skipped > 0 {
			return res, errors.New(lastReason)
		}
		return res, nil
	}
	if lastReason != "" {
		res.Warnings = append(res.Warnings, "部分账号未分配："+lastReason)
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

// autoRepairMinGap 自动修复的最小间隔：代理池/订阅会周期性变动，但每次变动
// 都立刻重排会让绑定抖个不停——而「出口在变」正是要避免的。
const autoRepairMinGap = 10 * time.Minute

// AutoRepair 把绑在**已不存在**节点上的号迁到可用节点，返回迁移数量。
//
// 与 Distribute 的差别：只处理「绑定指向的节点已经不在池里」（订阅更新把旧节点
// 换掉了、节点被删了），绝不重排已绑在现有节点上的号。停用不算「不存在」——
// 那是运维的临时决定，可能过一会儿又启用，自动迁走等于把决定抹掉。
//
// 由面板的周期性检查调用（见 panel 侧），带最小间隔节流：每次调用都先看上次
// 修复的时间，避免订阅每小时更新一次就整池迁一次。
func (m *Manager) AutoRepair() (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return 0, errors.New("proxy pool is closed")
	}
	now := time.Now()
	if !m.lastAutoRepair.IsZero() && now.Sub(m.lastAutoRepair) < autoRepairMinGap {
		return 0, nil
	}
	exists := map[string]bool{}
	var candidates []string
	for _, n := range m.data.Nodes {
		exists[n.ID] = true
		if n.Enabled {
			candidates = append(candidates, n.ID)
		}
	}
	var orphans []string
	for uid, b := range m.data.Bindings {
		if b.Mode == "fixed" && !exists[b.ProxyID] {
			orphans = append(orphans, uid)
		}
	}
	if len(orphans) == 0 {
		m.lastAutoRepair = now // 没有活干也记一笔，避免每轮都扫
		return 0, nil
	}
	if len(candidates) == 0 {
		// 有孤儿但池里一条启用节点都没有：**不能静默**。运维只会看到一堆 503，
		// 看不到「N 个绑定指向已删节点，池里没有可用节点可迁」。返回错误让调用
		// 侧打日志（AGENTS.md：异步/定时任务失败必须写日志且对用户可见）。
		m.lastAutoRepair = now
		return 0, fmt.Errorf("%d 个账号的绑定指向已删除的节点，但池里没有启用的节点可迁", len(orphans))
	}
	sort.Strings(orphans)
	sort.Strings(candidates)
	load := map[string]int{}
	for _, b := range m.data.Bindings {
		if b.Mode == "fixed" {
			load[b.ProxyID]++
		}
	}
	d := m.copyLocked()
	for _, uid := range orphans {
		best := candidates[0]
		for _, id := range candidates[1:] {
			if load[id] < load[best] {
				best = id
			}
		}
		d.Bindings[uid] = Binding{Mode: "fixed", ProxyID: best}
		load[best]++
	}
	if err := m.commitLocked(d); err != nil {
		return 0, err
	}
	m.lastAutoRepair = now
	return len(orphans), nil
}
