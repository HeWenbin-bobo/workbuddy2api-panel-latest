package proxypool

// pick.go 选节点时的统一候选排序：优先级 → 容量上限 → 国家偏好 → 负载 → ID。
//
// 为什么要一个共用函数：Distribute（首次分配）、RepairSwitches（自动换线）与
// PickForLogin（加号）三处都在做「从一批节点里挑一条」，各自写一份排序必然漂移
// ——而漂移的表现是「面板说按优先级挑、实际按 ID 挑」这种查不出来的错。
//
// 排序键（**严格按这个顺序**，前面的决定一切）：
//  1. **优先级**（node.Priority，大者优先）。用户明确说要「优先优先级」，
//     所以它排在国家偏好之前——两者冲突时优先级赢。
//  2. **容量**（Settings.MaxAccountsPerNode，0 = 不限）：已达上限的节点**直接排除**，
//     不是排在后面。全满时由调用方报错（「请加节点或调高上限」），不静默超额。
//  3. **国家偏好**（Settings.PreferredCountries）：非空时，出口画像已知且命中的优先；
//     **画像未知的节点排除**（不知道在哪就不算命中，否则「配了偏好等于没配」）。
//  4. **负载**（已绑账号数，少者优先）：把号摊开。
//  5. **ID**（字典序）：保证同输入同结果（重跑一次不会把整池打乱）。
//
// 「排除」与「排在后面」是两件事：容量满/画像未知是**排除**（调用方会看到
// 候选变少甚至为空），优先级低是**排在后面**（仍然可用）。

import (
	"sort"
	"strings"
)

// pickInput 一次挑选的全部输入。
type pickInput struct {
	nodes    []node              // 候选（调用方已按 enabled/retired/healthy 过滤）
	load     map[string]int      // 节点 → 已绑账号数
	health   map[string]health   // 节点 → 健康（只用于出口画像；空 map 安全）
	exit     map[string]ExitInfo // 节点 → 出口画像（空 map 安全）
	settings Settings
}

// eligible 报告该节点是否**可被选中**（容量与画像两道硬性排除）。
func (in pickInput) eligible(id string) bool {
	if max := in.settings.MaxAccountsPerNode; max > 0 && in.load[id] >= max {
		return false // 已达单节点账号上限
	}
	if len(in.settings.PreferredCountries) == 0 {
		return true
	}
	cc := strings.ToUpper(strings.TrimSpace(in.exit[id].CountryCode))
	if cc == "" {
		return false // 出口画像未知：跳过（用户明确要求）
	}
	for _, want := range in.settings.PreferredCountries {
		if strings.EqualFold(strings.TrimSpace(want), cc) {
			return true
		}
	}
	return false // 画像已知但不在偏好里
}

// pickBest 返回最优先的节点 ID。没有候选（全被排除）时 ok=false。
func (in pickInput) pickBest() (string, bool) {
	// 先过滤再排序：被排除的节点不该参与「最优先」的比较。
	eligible := make([]node, 0, len(in.nodes))
	for _, n := range in.nodes {
		if in.eligible(n.ID) {
			eligible = append(eligible, n)
		}
	}
	if len(eligible) == 0 {
		return "", false
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		a, b := eligible[i], eligible[j]
		if a.Priority != b.Priority {
			return a.Priority > b.Priority // 1. 优先级高者先
		}
		if la, lb := in.load[a.ID], in.load[b.ID]; la != lb {
			return la < lb // 4. 负载低者先
		}
		return a.ID < b.ID // 5. ID 字典序（确定性）
	})
	return eligible[0].ID, true
}

// noCandidateReason 给「一个候选都没有」生成可操作的错误文案。
//
// 三种原因必须分开说（否则运维不知道是该加节点、调上限、还是关偏好）：
// 池里没节点 / 全被容量上限挡住 / 全被国家偏好挡住。
func (in pickInput) noCandidateReason() string {
	if len(in.nodes) == 0 {
		return "没有可用的节点（全部停用/退役/探测不健康）"
	}
	byCap, byCountry := 0, 0
	for _, n := range in.nodes {
		if max := in.settings.MaxAccountsPerNode; max > 0 && in.load[n.ID] >= max {
			byCap++
			continue
		}
		byCountry++
	}
	if byCap == len(in.nodes) {
		return "所有节点已达上限（max_accounts_per_node=" +
			itoa(in.settings.MaxAccountsPerNode) + "）：请加节点或调高上限"
	}
	if byCountry == len(in.nodes) {
		return "所有节点都不符合国家偏好（preferred_countries=" +
			strings.Join(in.settings.PreferredCountries, ",") +
			"）：请放宽偏好，或先打开 proxy_exit_lookup 让出口画像可用"
	}
	return "没有可用的节点（全部停用/退役/探测不健康）"
}

// itoa 小工具（避免为一处 int 转字符串再引 strconv）。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
