// media_slot.go 媒体（出图 / 出视频 / miora）的在途名额准入。
//
// 与 chat 同一套语义（handler.go 的 Pool.Acquire/Release 与 issue #117 slot-wait）：
//   - 选号已按 max_in_flight 跳过满额账号，Acquire 是并发抢名额的 CAS 兜底；
//   - 抢名额失败时退回选号占住的预估积分 hold，不消耗上游尝试次数，按 slotPoll（50ms）退避重选；
//     总等待预算不超过 busyWaitCap（与 chat slot-wait 同一预算）。按时间预算轮询而非「只等一次」，
//     是为了免疫并发惊群：N 个请求同时等 1 个名额被唤醒时只有一个抢到 CAS，若只允许等一次，
//     其余 N-1 个会在几毫秒后就有空位的情况下直接误报 429。循环上界由 deadline 严格约束；
//   - 名额只覆盖「正在上游执行的那一次调用」（出图全程、视频仅提交阶段、不覆盖异步轮询），
//     由调用方用 defer Pool.Release 保证函数返回或 panic 都归还；
//   - 仅因名额占满而未发出上游请求时回 429 pool_busy + Retry-After（同 issue #316），
//     池里真没有可用账号时仍按原口径回 503 no_account。
package server

import (
	"context"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
)

// mediaSlotGate 单次媒体请求内的名额等待状态（每次请求新建，无跨请求共享状态）。
type mediaSlotGate struct {
	init     bool
	deadline time.Time
	// blocked 本轮是否确实因「在途名额占满」受阻过（区别于池里真无可用账号）。
	blocked bool
}

func (g *mediaSlotGate) ensureDeadline() {
	if !g.init {
		g.deadline = time.Now().Add(busyWaitCap)
		g.init = true
	}
}

// noteNoAccount Pick 返回 nil 时记录成因：仅当账号健康只是因为名额满时才算名额阻塞。
func (g *mediaSlotGate) noteNoAccount(p *pool.Pool, model, realm string, tried map[string]bool) {
	if p != nil && onlyInFlightFull(p.NoPickForRealm(model, realm, tried)) {
		g.blocked = true
	}
}

// acquire 尝试为选中的账号 a 占用在途名额；未抢到则调 releaseHold() 退回积分并标记 blocked。
func (g *mediaSlotGate) acquire(p *pool.Pool, uid string, releaseHold func()) bool {
	if p.Acquire(uid) {
		return true
	}
	g.blocked = true
	if releaseHold != nil {
		releaseHold()
	}
	return false
}

// sleepSlot 名额受阻后睡一个退避间隔（不超 busyWaitCap 剩余预算）；预算耗尽或 ctx 取消返回 false。
func (g *mediaSlotGate) sleepSlot(ctx context.Context) bool {
	g.ensureDeadline()
	if ctx.Err() != nil || !time.Now().Before(g.deadline) {
		return false
	}
	d := time.Until(g.deadline)
	if d > slotPoll {
		d = slotPoll
	}
	if d <= 0 {
		return false
	}
	return sleepCtx(ctx, d)
}

// resetTried 清空本轮因满载临时排除的账号集合（保留 map 本身引用）。
func resetTried(tried map[string]bool) {
	for k := range tried {
		delete(tried, k)
	}
}
