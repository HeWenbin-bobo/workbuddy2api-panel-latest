// 选号失败的成因拆解（issue #276）。
package pool

import (
	"fmt"
	"time"
)

// NoPick 一次「Pick 返回 nil」的成因拆解，每个账号按 pick 的实际判据顺序归一类。
//
// 为什么需要它：no_healthy_account 是一句笼统的「没有可用账号」，但池子里有 20 个有余额
// 用户只能看到这句话——真实原因可能是保留积分停牌、积分保底、当日预算满额、在途占满、
// 账号冷却或本次轮转已试过，六种成因的处置完全不同（充钱 / 调阈值 / 等次日 / 提并发 /
// 等冷却 / 换号）。
// 这与 ModelBlocked 解决的是同一类问题（号在，但一个都选不中）。
type NoPick struct {
	Total        int // 本域账号数（realm 过滤后）
	Healthy      int // 过了全部判据却没被选中：正常应为 0，非 0 说明 pick 里还有别的闸门
	Paused       int // 暂停选号
	Disabled     int // 已禁用
	Cooling      int // 账号级冷却（模型级冷却走 model_blocked，不在此处）
	RulesBlocked int // 被 model_rules 挡住（人工规则，不自愈，不是冷却）
	InFlightFull int // 在途名额占满（pool.max_in_flight）
	Reserve      int // 保留积分停牌（pool.reserve_credits，默认 10）
	Floor        int // 积分保底（pool.credit_floor，默认 0 = 关闭）
	DailyCapped  int // 当日积分预算用完（pool.daily_credit_limit，默认 0 = 关闭）
	Tried        int // 本次请求已试过（MaxRotate 轮转）
	// RealmHeld 本域正被域级派发闸停派（401 失效潮 / 11140 连坐，见 pool.SetRealmHold）。
	// 单独成项的原因：它是**整域**停派，不是某个号的状态——不列出来时 healthy>0 会把
	// 归因引向「在途/保底/冷却」，运维会去查错方向（2026-11-13 事故的翻版）。
	RealmHeld bool
}

// String 紧凑单行，供日志与 503 的 gateway_hint 直接引用。
func (n NoPick) String() string {
	s := fmt.Sprintf("total=%d healthy=%d cooling=%d rules_blocked=%d paused=%d disabled=%d in_flight_full=%d reserve=%d floor=%d daily_capped=%d tried=%d",
		n.Total, n.Healthy, n.Cooling, n.RulesBlocked, n.Paused, n.Disabled, n.InFlightFull, n.Reserve, n.Floor, n.DailyCapped, n.Tried)
	if n.RealmHeld {
		s += " realm_held=true"
	}
	return s
}

// NoPickForRealm 复刻 pick 的排除顺序给账号归类。tried 为 nil 时不计轮转。
//
// 判据顺序必须与 pick 一致，否则「选不到」与「归到哪一类」会自相矛盾：
// disabled/paused → 在途占满 → 保留积分 → 规则拒绝 → 健康（模型感知）→ 积分保底 → 可选。
// 规则单列出来是因为它与冷却的处置完全相反：冷却会自愈，规则不会，且规则是运维自己的意图。
//
// 域级派发闸（SetRealmHold）在 pick 里排在最前，这里同样先判：闸落下时所有号都
// 「健康但选不中」，若继续按号归类就会把 healthy 报成非 0，日志归因失真。
func (p *Pool) NoPickForRealm(model, realm string, tried map[string]bool) NoPick {
	return p.NoPickForRealmTokens(model, realm, tried, 0)
}

// NoPickForRealmTokens 同 NoPickForRealm，但按本次预估 token 复刻 pick 的带成本判定
// （保留积分/保底扣掉预估后触线也归入 Reserve/Floor）。tokens<=0 与 NoPickForRealm 一致。
func (p *Pool) NoPickForRealmTokens(model, realm string, tried map[string]bool, tokens int) NoPick {
	p.mu.RLock()
	defer p.mu.RUnlock()
	now := time.Now()
	var n NoPick
	n.RealmHeld = p.realmHolds != nil && realm != "" && p.realmHolds(realm)
	for uid, e := range p.byUID {
		if realm != "" && e.a.Realm() != realm {
			continue
		}
		n.Total++
		healthy := e.healthy(now)
		if model != "" {
			healthy = e.healthyForModel(now, model)
		}
		est := p.requestCostEstimateLocked(e, model, realm, tokens, now)
		switch {
		case tried != nil && tried[uid]:
			n.Tried++
		case e.disabled:
			n.Disabled++
		case e.paused:
			n.Paused++
		case p.inFlightFull(e):
			n.InFlightFull++
		case p.reserveBlockedWithCost(e, p.modelFreeOf(e, model), false, est):
			n.Reserve++
		case model != "" && e.blockedByRules(model):
			// 规则拒绝不是冷却：混进 Cooling 会让「我把这个模型拉黑了」显示成「号全挂了」（issue #304）。
			n.RulesBlocked++
		case !healthy:
			n.Cooling++
		case p.floorBlockedForRealmModel(e, model, realm, now) || p.projectedFloorBlocked(e, model, realm, now, est):
			n.Floor++
		case p.dailyCapped(e, now):
			// 满额不是冷却：混进 Cooling 会让运维按「号挂了」去查（同 RulesBlocked 口径）。
			n.DailyCapped++
		default:
			n.Healthy++
		}
	}
	return n
}
