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
	"time"
)

// pickInput 一次挑选的全部输入。
type pickInput struct {
	nodes    []node              // 候选（调用方已按 enabled/retired/healthy 过滤）
	load     map[string]int      // 节点 → 已绑账号数
	health   map[string]health   // 节点 → 健康（只用于出口画像；空 map 安全）
	exit     map[string]ExitInfo // 节点 → 出口画像（空 map 安全）
	settings Settings
	// fromExitIP 换线时的旧节点出口 IP（仅 PreferDistinctExitIP 开启时参与排除）。
	fromExitIP string
	// exitLoad 出口 IP → 已绑账号数（仅 MaxAccountsPerExitIP > 0 时参与排除）。
	exitLoad map[string]int
	// now 判断出口画像是否新鲜；零值按 time.Now() 处理。
	now time.Time
}

// exitIPOf 该节点当前有效的出口 IP（画像为空或过期视为未知，返回空串）。
func exitIPOf(id string, exit map[string]ExitInfo, now time.Time) string {
	e := exit[id]
	if e.IP == "" {
		return ""
	}
	if now.IsZero() {
		now = time.Now()
	}
	if !e.fresh(now) {
		return ""
	}
	return e.IP
}

// exitLoadOf 统计每个有效出口 IP 已承担的固定绑定数（按节点负载累加）。
func exitLoadOf(nodes []node, load map[string]int, exit map[string]ExitInfo, now time.Time) map[string]int {
	out := map[string]int{}
	for _, n := range nodes {
		if ip := exitIPOf(n.ID, exit, now); ip != "" {
			out[ip] += load[n.ID]
		}
	}
	return out
}

// excludeReason 报告该节点**不能**被选中的原因；空串 = 可选中。
//
// 排除顺序与排序键一致：容量 → 国家偏好 → 同出口 IP。原因是稳定英文枚举
// （capacity_full / country_filter / exit_ip_same / exit_ip_full），
// 供换线汇总与手动修复结果展示。
func (in pickInput) excludeReason(id string) string {
	if max := in.settings.MaxAccountsPerNode; max > 0 && in.load[id] >= max {
		return "capacity_full" // 已达单节点账号上限
	}
	if len(in.settings.PreferredCountries) > 0 {
		cc := strings.ToUpper(strings.TrimSpace(in.exit[id].CountryCode))
		if cc == "" {
			return "country_filter" // 出口画像未知：跳过（用户明确要求）
		}
		matched := false
		for _, want := range in.settings.PreferredCountries {
			if strings.EqualFold(strings.TrimSpace(want), cc) {
				matched = true
				break
			}
		}
		if !matched {
			return "country_filter" // 画像已知但不在偏好里
		}
	}
	// 同出口 IP 防护只在画像新鲜时生效：画像未知/过期不排除（保持旧行为）。
	if ip := exitIPOf(id, in.exit, in.now); ip != "" {
		if in.settings.PreferDistinctExitIP && in.fromExitIP != "" && ip == in.fromExitIP {
			return "exit_ip_same"
		}
		if in.settings.MaxAccountsPerExitIP > 0 && in.exitLoad[ip] >= in.settings.MaxAccountsPerExitIP {
			return "exit_ip_full"
		}
	}
	return ""
}

// eligible 报告该节点是否**可被选中**（容量、画像与同出口 IP 硬性排除）。
func (in pickInput) eligible(id string) bool {
	return in.excludeReason(id) == ""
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

// noCandidateCode 给「一个候选都没有」归类成稳定英文枚举（写入汇总/日志/接口）：
// no_healthy（池里没有健康候选）/ capacity_full / country_filter / exit_ip_full / no_candidate。
func (in pickInput) noCandidateCode() string {
	if len(in.nodes) == 0 {
		return "no_healthy"
	}
	counts := map[string]int{}
	for _, n := range in.nodes {
		r := in.excludeReason(n.ID)
		if r == "" {
			return "no_candidate"
		}
		counts[r]++
	}
	if counts["capacity_full"] == len(in.nodes) {
		return "capacity_full"
	}
	if counts["country_filter"] == len(in.nodes) {
		return "country_filter"
	}
	if counts["exit_ip_full"] > 0 {
		return "exit_ip_full"
	}
	if counts["exit_ip_same"] > 0 {
		return "exit_ip_same"
	}
	return "no_candidate"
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
		switch in.excludeReason(n.ID) {
		case "capacity_full":
			byCap++
		case "country_filter":
			byCountry++
		}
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
	if in.noCandidateCode() == "exit_ip_full" {
		return "所有候选的出口 IP 都已达到 max_accounts_per_exit_ip=" +
			itoa(in.settings.MaxAccountsPerExitIP) + " 上限：请加节点或调高上限"
	}
	if in.noCandidateCode() == "exit_ip_same" {
		return "没有与旧节点出口 IP 不同的健康候选（prefer_distinct_exit_ip 开启中）：请加节点或关闭该开关"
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
