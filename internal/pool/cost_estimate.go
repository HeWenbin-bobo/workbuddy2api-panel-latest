// cost_estimate.go 选号前的「本次请求预计扣费」预估（保留积分 / 积分保底用）。
//
// 为什么需要它：reserveBlocked / floorBlockedForRealmModel 原先只看**当前余额**——
// 余额 120、保留线 50、保底 100 的号，一笔 100+ 积分的请求（长上下文 / 高档位思考 /
// 并发多条）照样放行，一笔或一波就把余额打到 0。选号前按「输入 + 输出预算」估出
// 本次预计扣费，按「扣完预计后余额仍高于保留线/保底」才放行，并在上游调用期间
// 占住同一份预估（HoldCredit），并发请求之间互相可见。
package pool

import (
	"math"
	"strconv"
	"time"
)

// creditsPerTokenAtRate1 倍率 x1.0 下每 token 的积分基准（≈137 积分/百万 token）。
// 口径来自两处实测：kimi-k3-1 目录倍率 x1.62 对应 223 分/百万 token（223/1.62≈137.7）；
// 图像模型回执 credit = tokens/7300（≈137.0 分/百万）。用于目录倍率兜底估算——
// 有本地实测 CostPer1k 时以实测为准。
const creditsPerTokenAtRate1 = 1.0 / 7300.0

// requestCostEstimateLocked 估算本次请求在账号 e 上、模型 model 上预计扣多少积分。
// tokens 为请求的估算 token 数（输入 + 输出预算，见 upstream.EstimateCostTokens）。
// 优先级：本地实测台账（e.modelCostOf，含免费观测）> 上游目录倍率（p.modelRateOf）。
// 无观测且目录未知 / 免费 / tokens<=0 → 0（调用方据此退回旧的「只看当前余额」判据）。
// 调用方须持 p.mu。
func (p *Pool) requestCostEstimateLocked(e *entry, model, realm string, tokens int, now time.Time) float64 {
	if e == nil || tokens <= 0 || model == "" {
		return 0
	}
	if realm == "" {
		realm = e.a.Realm()
	}
	if mc, ok := e.modelCostOf(model, now); ok {
		if mc.CostPer1k <= 0 {
			return 0 // 实测免费（限免/夜间免费）
		}
		est := float64(tokens) * mc.CostPer1k / 1000
		if math.IsNaN(est) || math.IsInf(est, 0) || est < 0 {
			return 0
		}
		return est
	}
	if p.modelRateOf == nil {
		return 0
	}
	rate := p.modelRateOf(realm, model)
	if rate == "" {
		return 0
	}
	v, err := strconv.ParseFloat(rate, 64)
	if err != nil || v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	est := float64(tokens) * v * creditsPerTokenAtRate1
	if math.IsNaN(est) || math.IsInf(est, 0) {
		return 0
	}
	return est
}
