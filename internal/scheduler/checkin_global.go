// checkin_global.go 国际版（global realm）每日签到。
//
// 2026-10-29 复验端点：POST /billing/meter/checkin-activity-status（返回 active /
// today_checked_in / daily_credit）与 POST /v2/billing/meter/daily-checkin（活动未开启时
// 400 code=10001）。
// 2026-12-16 起国际版签到活动正式开放（每日 25 积分基础 + 阶梯奖励；原每日 30 积分活跃
// 奖励取消，见上游 issue #434 与 panel task_realm_test.go），但仍须先查 status、只在
// 「active 且当天未签」时才发 claim——若上游某天再临时下线活动，盲发只会撞 10001。
// 签到/幂等已签后由 runCheckin 公共段顺手刷新余额与到期桶，用户立刻能看到到账积分。
package scheduler

import (
	"fmt"
	"log"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/logfmt"
	"github.com/misakano7545/workbuddy2api-panel/internal/taskhist"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// checkinGlobal 国际版签到：状态查询 → （仅 active 且未签）claim。
//
// 状态查询失败时不发写请求：国际版活动状态完全由服务端配置决定，网络/鉴权出错时
// 盲发只会把一个可诊断的读失败变成两个错误（与 CN 的 fail-open 不同，CN 活动常开幂等无害）。
func (s *Scheduler) checkinGlobal(a *auth.Auth) (done bool, err error) {
	// 企业版无签到体系：上游对 daily-checkin 直接 400 10001「企业账号不支持该操作」。
	if !a.SupportsPersonalEndpoints() {
		return false, errCheckinActivityClosed
	}
	label := logfmt.Label(a.UID, a.NicknameValue())
	recEntry := func(ok bool, status, note string, once bool) {
		e := taskhist.Entry{
			UID: a.UID, Nickname: a.NicknameValue(), Realm: a.Realm(), Task: taskhist.TaskCheckin,
			Trigger: taskhist.TriggerSchedule, OK: ok, Status: status, Note: taskhist.SanitizeNote(note),
		}
		if once {
			_ = s.cfg.Tasks.RecordOnce(e)
		} else {
			_ = s.cfg.Tasks.Record(e)
		}
	}
	act, actErr := s.cfg.Upstream.GetCheckinActivityStatus(a)
	if actErr != nil {
		log.Printf("WARN: checkin %s: 国际版活动状态查询失败（不发签到请求）: %v", label, actErr)
		recEntry(false, "failed", "活动状态查询失败: "+actErr.Error(), false)
		// 查询失败不发签到写请求（不把读失败变成两次错误）；返回原始 err，若属瞬时错误由排程补签。
		return false, actErr
	}
	if !act.Active {
		// 活动未配置/临时下线时显形一行（只在到点时打一次），不重试（用 errCheckinActivityClosed 哨兵）。
		log.Printf("checkin %s: 国际版签到活动未开启（每日 %d 积分），跳过签到", label, act.DailyCredit)
		recEntry(false, taskhist.StatusInactive, fmt.Sprintf("国际版签到活动未开启（active=false，每日 %d 积分）", act.DailyCredit), true)
		return false, errCheckinActivityClosed
	}
	if act.TodayCheckedIn {
		s.cfg.Pool.NoteCheckinDone(a.UID)
		log.Printf("checkin %s: 国际版今天已签到（连登 %d 天，每日 %d 积分）", label, act.StreakDays, act.DailyCredit)
		recEntry(true, "already", fmt.Sprintf("上游显示今天已签到（连登 %d 天）", act.StreakDays), true)
		return true, nil
	}
	if rec, cerr := s.cfg.Upstream.CheckinReceipt(a); cerr != nil {
		if rec.Inactive && !upstream.IsAlreadyCheckin(cerr) {
			log.Printf("checkin %s: 国际版签到活动未开放/无资格（code=%d %s），跳过", label, rec.Code, rec.Msg)
			recEntry(false, taskhist.StatusInactive, fmt.Sprintf("code=%d %s", rec.Code, rec.Msg), true)
			return false, errCheckinActivityClosed
		}
		if upstream.IsAlreadyCheckin(cerr) {
			s.cfg.Pool.NoteCheckinDone(a.UID)
			log.Printf("checkin %s: 国际版今天已签到（幂等）", label)
			recEntry(true, "already", "上游返回今天已签到（幂等）", true)
			return true, nil
		}
		log.Printf("WARN: checkin %s: 国际版签到失败: %v", label, cerr)
		recEntry(false, "failed", cerr.Error(), false)
		return false, cerr
	}
	s.cfg.Pool.NoteCheckinDone(a.UID)
	log.Printf("checkin %s: 国际版签到成功（每日 %d 积分）", label, act.DailyCredit)
	recEntry(true, "ok", fmt.Sprintf("国际版签到成功（每日 %d 积分）", act.DailyCredit), false)
	return true, nil
}
