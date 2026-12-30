// hold401.go 网关 401「token 已确认作废」的分域连坐暂停（面板可手动恢复）。
//
// 与 restrict.go 的 11140 连坐同构、判据不同：
//   - 11140 判在上游的设备/出口上，命中即停手 + 阈值触发域暂停；
//   - 网关 401 判在 token 上。单个号的 token 失效由它自己的 session dead 计数
//     （连续 3 次才禁用，见 pool.NoteSessionDead）兜底；危险的是「一批 token 被
//     同时作废」（上游批量注销 / 换端登录）：轮转会顺着池子把一个个号都送去 401，
//     每个都记一次 session dead，最后整池被逐个禁用。这里加一道域级闸。
//
//	策略（用户口径，2026-12-02；12-30 补齐 12153 铁证与预刷新判死两条同源信号）：
//	  - 本域出现第一个「token 被确认作废」的号（refresh 求证判死 VerifyDead、或响应带
//	    revoked / refresh_token_expired 铁证直禁、或预刷新 RT 判死且 AT 不可用直禁）
//	    → 暂停该域派发 hold401Base（1h），并立即停止当前请求的换号轮转；
//	  - 暂停到期后、平静窗口（hold401Calm）内**另一个号**也确认作废 → 失效潮仍在继续，
//	    暂停翻倍（1h → 2h → 4h 封顶）；
//	  - 同一个号反复命中不重复触发：那是它自己的 session dead 计数该处理的事。
//	    11-13 事故的教训：少数账号出事不能让整域反复停摆；
//	  - 距上次暂停结束超过 hold401Calm 没有新的号确认作废 → 判失效潮结束，计数清零；
//	  - 本域可用号 ≤1 时不触发（没有「其余账号」需要保护）。
//
// 只挂在 Handler.HoldsActive → pool.SetRealmHold（单回调，绝不能另调 SetRealmHold 覆盖）；
// 状态在进程内、重启清零；面板「派发暂停」卡片可手动恢复派发（kind="gateway401"）。
package server

import (
	"log"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/logfmt"
)

// 时长是固定口径（用户给定），var 只为测试能调短。
var (
	// hold401Base 首次暂停时长；hold401Max 退避上限。
	hold401Base = time.Hour
	hold401Max  = 4 * time.Hour
	// hold401Calm 失效潮的平静判定：上次暂停结束后这么久没有新的号 401，
	// 连续计数清零、重新从基数起。
	hold401Calm = time.Hour
)

// HoldView 一个生效中的域级派发暂停（面板展示与手动恢复用，JSON 形状稳定）。
type HoldView struct {
	Realm        string `json:"realm"`
	Kind         string `json:"kind"` // gateway401 / restriction
	Label        string `json:"label"`
	Until        string `json:"until"`
	RemainingSec int    `json:"remaining_sec"`
	Streak       int    `json:"streak"`
}

func newHoldView(realm, kind, label string, until time.Time, streak int, now time.Time) HoldView {
	remain := int(until.Sub(now).Seconds() + 0.999)
	if remain < 0 {
		remain = 0
	}
	return HoldView{
		Realm:        realm,
		Kind:         kind,
		Label:        label,
		Until:        until.Format(time.RFC3339),
		RemainingSec: remain,
		Streak:       streak,
	}
}

// hold401State 一个域的 401 失效潮状态。
type hold401State struct {
	until   time.Time            // 暂停截止；零值 = 未暂停
	lastEnd time.Time            // 上次暂停结束时刻（判平静清零）
	streak  int                  // 连续触发次数（决定本次暂停时长）
	seen    map[string]time.Time // 本波已触发过的 uid（只有不同号才翻倍）
}

// hold401Gate 按域的 401 连坐状态机。零值可用。
type hold401Gate struct {
	mu sync.Mutex
	m  map[string]*hold401State
}

// note 记一次「refresh 求证为死」的网关 401，返回本次施加的暂停时长（0 = 未触发）。
// healthy 是本域当前可用号数：≤1 时没有「其余账号」可保护，不触发。
//
// 同一 uid 在本波内重复命中只记录、不增计数；暂停期内新号命中记入本波但不翻倍
// （其它未受闸的端点仍可能打到上游）；到期后平静窗口内的新号才翻倍。
func (g *hold401Gate) note(realm, uid string, healthy int) time.Duration {
	if healthy <= 1 {
		return 0
	}
	now := time.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.m == nil {
		g.m = map[string]*hold401State{}
	}
	st := g.m[realm]
	if st == nil {
		st = &hold401State{seen: map[string]time.Time{}}
		g.m[realm] = st
	}
	// 平静期已过：上一波结束，重新计数（同一批号可以再次触发）。
	if !st.lastEnd.IsZero() && now.After(st.lastEnd.Add(hold401Calm)) {
		st.streak = 0
		st.seen = map[string]time.Time{}
	}
	if _, dup := st.seen[uid]; dup {
		return 0 // 同一个号反复 401：归它自己的 session dead 计数
	}
	st.seen[uid] = now
	if now.Before(st.until) {
		return 0 // 暂停期内：记入本波，不延长也不翻倍
	}
	st.streak++
	hold := hold401Base
	for i := 1; i < st.streak; i++ {
		hold *= 2
		if hold >= hold401Max {
			hold = hold401Max
			break
		}
	}
	st.until = now.Add(hold)
	st.lastEnd = st.until
	log.Printf("WARN: [server] gateway 401 wave realm=%q: acct=%s token confirmed dead, %d healthy accounts in realm; dispatch paused %s (until %s, streak=%d)",
		realm, logfmt.Label(uid, ""), healthy, hold, st.until.Format(time.RFC3339), st.streak)
	return hold
}

// remaining realm 的暂停剩余时长（0 = 未暂停，可正常派发）。
func (g *hold401Gate) remaining(realm string) time.Duration {
	g.mu.Lock()
	defer g.mu.Unlock()
	if st := g.m[realm]; st != nil {
		if d := time.Until(st.until); d > 0 {
			return d
		}
	}
	return 0
}

// release 手动恢复派发（面板按钮）：清暂停、清连续计数、清本波已触发的号——
// 运维确认风险已过去后，下一个 401 应从 1 小时重新起算，而不是接着上一波的倍数。
// 返回是否确实解除了一条生效中的暂停。
func (g *hold401Gate) release(realm string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	st := g.m[realm]
	if st == nil {
		return false
	}
	active := time.Now().Before(st.until)
	st.until = time.Time{}
	st.lastEnd = time.Time{}
	st.streak = 0
	st.seen = map[string]time.Time{}
	return active
}

// snapshot 当前生效中的暂停（面板展示用）。
func (g *hold401Gate) snapshot(now time.Time) []HoldView {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []HoldView
	for realm, st := range g.m {
		if now.Before(st.until) {
			out = append(out, newHoldView(realm, "gateway401", "401 连坐", st.until, st.streak, now))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Realm < out[j].Realm })
	return out
}

// holdSettings 两道域级连坐闸的开关与时长（面板保存后热生效）。
// 零值 = 全开 + 配置时长（与缺省行为一致）。
type holdSettings struct {
	authHold      atomic.Bool  // 401 失效潮连坐总开关
	restrictHold  atomic.Bool  // 11140 风控连坐总开关
	restrictSpan  atomic.Int64 // 11140 暂停时长上限（纳秒）
	authHoldReady atomic.Bool  // authHold 是否已初始化（零值 Bool 是 false，需区分）
}

// SetHolds 更新两道闸的开关与时长（main 启动装配与面板保存后各调一次）。
// span <= 0 = 11140 只停手不暂停（与原 RestrictionHoldSeconds=0 同义）。
func (h *Handler) SetHolds(authHold, restrictHold bool, span time.Duration) {
	h.holdCfg.authHold.Store(authHold)
	h.holdCfg.authHoldReady.Store(true)
	h.holdCfg.restrictHold.Store(restrictHold)
	h.holdCfg.restrictSpan.Store(int64(span))
}

// holdsEnabled 当前两道闸的开关与 11140 时长（未初始化时按「全开 + 配置时长」兜底，
// 裸用 handler 的测试路径不装配也保持既有行为）。
func (h *Handler) holdsEnabled() (authHold, restrictHold bool, span time.Duration) {
	if !h.holdCfg.authHoldReady.Load() {
		return true, true, h.cfg.RestrictionHold
	}
	return h.holdCfg.authHold.Load(), h.holdCfg.restrictHold.Load(),
		time.Duration(h.holdCfg.restrictSpan.Load())
}

// HoldsActive 该域当前是否有任一域级派发暂停（401 失效潮 / 11140 连坐）生效。
// 注入给 pool.SetRealmHold：在 pick 的锁内调用，必须无阻塞、不回调 pool。
// 开关在这里也判一次：面板刚关掉某道闸时，残留的暂停状态不应继续拦选号。
func (h *Handler) HoldsActive(realm string) bool {
	if realm == "" {
		return false
	}
	authHold, restrictHold, _ := h.holdsEnabled()
	if authHold && h.hold401.remaining(realm) > 0 {
		return true
	}
	return restrictHold && h.restrict.remaining(realm) > 0
}

// HoldsSnapshot 当前生效的域级派发暂停（401 连坐 + 11140 风控连坐），面板展示用。
func (h *Handler) HoldsSnapshot() []HoldView {
	now := time.Now()
	out := h.hold401.snapshot(now)
	out = append(out, h.restrict.snapshot(now)...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Realm != out[j].Realm {
			return out[i].Realm < out[j].Realm
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

// ReleaseHold 手动解除某域某类派发暂停（面板按钮）。kind: "gateway401" / "restriction" /
// "" 或 "all" = 两类都解。返回是否确实解除了一条生效中的暂停。
func (h *Handler) ReleaseHold(realm, kind string) bool {
	switch kind {
	case "gateway401":
		return h.hold401.release(realm)
	case "restriction":
		return h.restrict.releaseRealm(realm)
	case "", "all":
		a := h.hold401.release(realm)
		b := h.restrict.releaseRealm(realm)
		return a || b
	}
	return false
}
