// campaign_sweep.go 运营活动巡检：浏览打点、免费达标任务领奖、年报隐藏任务上报与转盘抽奖。
//
// 与 campaign.go 的「读进度 + 单活动领奖」互补：
//   - 活动码来源合并：内置当期码（annual_2026 / 202612）+ 官方横幅发现的全部候选码（不只取 [0]）；
//     显式传 code 时只处理该活动码。
//   - 安全边界：复用 campaignEligible（仅 CN 个人号，国际版/企业号/API Key 跳过）；
//     付费任务（CampaignTaskIsPaid）绝不碰；写操作支持 dry_run 预演，真实执行由用户在面板确认；
//     年报上报回读 progress 确认完成才算数（不拿 POST 200 假绿）；抽奖按 balance 抽、上限 20 次/活动防爆，
//     重试复用同一 client_token 幂等键。
package panel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/loginsite"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// campaignSweepBuiltinCodes 当期已知活动码兜底（即使 banner 未下发也能发现年报活动）。
var campaignSweepBuiltinCodes = []string{
	upstream.AnnualReportActivityCode,
	"campaign_202612",
}

// 变量便于测试把间隔压到零。
var (
	campaignLotteryRetryGap = 2 * time.Second
	campaignAnnualVerifyGap = 600 * time.Millisecond
)

// 单活动最多抽 20 次：正常活动余额是个位数，20 足以抽完又防服务端异常返回大 balance 死循环。
const campaignMaxDrawsPerActivity = 20

type campaignSweepRow struct {
	UID         string   `json:"uid"`
	Nickname    string   `json:"nickname"`
	Activities  []string `json:"activities,omitempty"`
	Reported    []string `json:"reported,omitempty"`
	WouldReport []string `json:"would_report,omitempty"`
	Claimed     []string `json:"claimed,omitempty"`
	WouldClaim  []string `json:"would_claim,omitempty"`
	Viewed      []string `json:"viewed,omitempty"`
	Prizes      []string `json:"prizes,omitempty"`
	PrizeCredit int      `json:"prize_credit"`
	ChancesLeft int      `json:"chances_left"`
	Notes       []string `json:"notes,omitempty"`
}

func dedupeCampaignCodes(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range in {
		c = strings.TrimSpace(c)
		if c == "" || !campaignIdentRe.MatchString(c) || seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out
}

// campaignDiscoverAllCodes 从池里第一个可用 CN 个人号读 banner 拿全部候选活动码（只读，失败静默）。
func (p *Panel) campaignDiscoverAllCodes() []string {
	if p.cfg.Pool == nil || p.cfg.Upstream == nil {
		return nil
	}
	for _, st := range p.cfg.Pool.List() {
		if st.Disabled {
			continue
		}
		a := p.cfg.Pool.AuthByUID(st.UID)
		if !campaignEligible(a) {
			continue
		}
		codes, err := p.cfg.Upstream.CampaignBannerCodes(a)
		if err == nil {
			return codes
		}
		return nil
	}
	return nil
}

// campaignSweep POST /panel/api/campaign/sweep
// body: {"uids":["..."],"code":"可选","dry_run":false}；uids 为空时返回 400（显式圈定账号，不默认全池盲写）。
func (p *Panel) campaignSweep(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UIDs   []string `json:"uids"`
		Code   string   `json:"code"`
		DryRun bool     `json:"dry_run"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	want := map[string]bool{}
	for _, u := range req.UIDs {
		if u = strings.TrimSpace(u); u != "" {
			want[u] = true
		}
	}
	if len(want) == 0 {
		writeErr(w, http.StatusBadRequest, "请指定要巡检的账号 uids（前端默认传当前可见的国内个人号）")
		return
	}
	if !campaignIdentRe.MatchString(strings.TrimSpace(req.Code)) {
		writeErr(w, http.StatusBadRequest, "code 只允许字母、数字、下划线和连字符")
		return
	}
	if p.cfg.Upstream == nil || p.cfg.Pool == nil {
		writeErr(w, http.StatusServiceUnavailable, "上游或账号池未装配")
		return
	}
	if !p.campaignMu.TryLock() {
		writeErr(w, http.StatusConflict, "已有一轮活动查询/领奖/巡检在执行，请稍后再试")
		return
	}
	defer p.campaignMu.Unlock()
	if !req.DryRun {
		p.campaignCacheMu.Lock()
		p.campaignCache = campaignCacheEntry{}
		p.campaignCacheMu.Unlock()
	}

	codes := []string{}
	if c := strings.TrimSpace(req.Code); c != "" {
		codes = []string{c}
	} else {
		codes = append(codes, campaignSweepBuiltinCodes...)
		codes = append(codes, p.campaignDiscoverAllCodes()...)
	}
	codes = dedupeCampaignCodes(codes)

	ctx := r.Context()
	rows := make([]campaignSweepRow, 0)
	wroteAny := false
	for _, st := range p.cfg.Pool.List() {
		if st.Disabled || !want[st.UID] {
			continue
		}
		a := p.cfg.Pool.AuthByUID(st.UID)
		if !campaignEligible(a) {
			continue
		}
		if ctx.Err() != nil {
			break
		}
		row := campaignSweepRow{UID: a.UID, Nickname: a.NicknameValue()}
		for _, code := range codes {
			if ctx.Err() != nil {
				break
			}
			if wroteAny && !req.DryRun && !sleepCampaignGap(ctx) {
				break
			}
			snap, err := p.cfg.Upstream.CampaignTasks(a, campaignDefaultModule, code)
			if err != nil {
				row.Notes = append(row.Notes, code+": 读取活动任务失败（"+conciseNote(err.Error(), 80)+"）")
				continue
			}
			if !snap.InPeriod {
				continue // 活动未开放/已结束静默跳过，只处理真正在窗口内的活动
			}
			row.Activities = append(row.Activities, code)
			sweepOneActivity(ctx, p, &row, a, code, snap.Tasks, req.DryRun, &wroteAny)
		}
		rows = append(rows, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dry_run": req.DryRun, "codes": codes, "results": rows})
}

func conciseNote(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		s = string(r[:n])
	}
	return s
}

func (r *campaignSweepRow) addNote(s string) {
	if len(r.Notes) < 8 { // 单号最多记 8 条备注，防异常批量错误撑爆响应
		r.Notes = append(r.Notes, s)
	}
}

func sleepCtxBool(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// ensureAgreement 确认协议已同意，未同意则调用 CampaignAgree（用户已在面板显式确认巡检）。
func ensureAgreement(a *auth.Auth, up *upstream.Client, code string) error {
	agreed, err := up.CampaignAgreementStatus(a, code)
	if err == nil && agreed {
		return nil
	}
	return up.CampaignAgree(a, code)
}

// sweepOneActivity 处理单个在期活动的一个账号（协议/上报/任务/抽奖均幂等与回读校验）。
func sweepOneActivity(ctx context.Context, p *Panel, row *campaignSweepRow, a *auth.Auth, code string, tasks []upstream.CampaignTask, dryRun bool, wroteAny *bool) {
	up := p.cfg.Upstream

	// 1) 年报隐藏任务：先查 progress 里是否已 done，未 done 才上报（幂等 event_id 贯穿重试）。
	if code == upstream.AnnualReportActivityCode {
		prog, perr := up.CampaignProgressMap(a, code)
		alreadyDone := perr == nil && prog[upstream.AnnualReportTaskCode].Done()
		if !alreadyDone {
			if dryRun {
				row.WouldReport = append(row.WouldReport, upstream.AnnualReportTaskCode)
			} else {
				var repErr error
				if aerr := ensureAgreement(a, up, code); aerr != nil {
					repErr = aerr
				} else {
					*wroteAny = true
					eventID := loginsite.NewLoginSessionID()
					repErr = up.CampaignReportEvent(a, code, upstream.AnnualReportEventCode, eventID, nil)
					if upstream.IsCampaignAgreementRequiredErr(repErr) {
						// 12330/12352 协议未同意：补同意后用同一 event_id 重试一次。
						_ = up.CampaignAgree(a, code)
						repErr = up.CampaignReportEvent(a, code, upstream.AnnualReportEventCode, eventID, nil)
					}
				}
				if repErr != nil {
					switch {
					case upstream.IsCampaignEndedErr(repErr):
						row.addNote(code + ": 活动已结束，跳过年报任务与后续处理")
						return
					case upstream.IsCampaignNoPermErr(repErr):
						row.addNote(code + ": 当前账号无年报活动权限")
					default:
						row.addNote(code + ": 年报上报失败（" + conciseNote(repErr.Error(), 80) + "）")
					}
				} else {
					// 回读确认：completed_at 或 claimed_at 出现才算真完成（POST 200 不算数）。
					if !sleepCtxBool(ctx, campaignAnnualVerifyGap) {
						return
					}
					after, rerr := up.CampaignProgressMap(a, code)
					if rerr == nil && after[upstream.AnnualReportTaskCode].Done() {
						row.Reported = append(row.Reported, upstream.AnnualReportTaskCode)
					} else {
						row.addNote(code + ": 年报事件已提交，但回读 progress 尚未标记完成（未确认计入）")
					}
				}
			}
		}
	}

	// 2) 普通任务：need_view 打点（只读进度更新）+ 免费达标任务领奖（回读 claimed_at）。
	for _, t := range tasks {
		if t.Enabled == 0 || t.Code == "" || t.Code == upstream.AnnualReportTaskCode || upstream.CampaignTaskIsPaid(t) {
			continue
		}
		if t.NeedView && strings.TrimSpace(t.ViewedAt) == "" {
			if !dryRun {
				*wroteAny = true
				if err := up.CampaignViewTask(a, campaignDefaultModule, code, t.Code); err != nil {
					// viewed 失败不阻塞后续已达标任务的领奖判断。
					row.addNote(t.Code + " 浏览打点未成功")
				} else {
					row.Viewed = append(row.Viewed, t.Code)
				}
			}
		}
		if !upstream.CampaignTaskReady(t) {
			continue
		}
		if dryRun {
			row.WouldClaim = append(row.WouldClaim, t.Code)
			continue
		}
		*wroteAny = true
		ok, err := up.CampaignClaimVerified(a, campaignDefaultModule, code, t.Code)
		switch {
		case ok:
			row.Claimed = append(row.Claimed, t.Code)
		case err != nil && (upstream.IsCampaignNotMet(err) || upstream.IsCampaignAlreadyDoneErr(err) || upstream.IsCampaignEndedErr(err)):
			// 12304 未达标 / 12333 已领 / 12331 已结束均为正常并发状态，不报错。
		case err != nil && upstream.IsCampaignAgreementRequiredErr(err):
			if aerr := ensureAgreement(a, up, code); aerr == nil {
				if ok2, _ := up.CampaignClaimVerified(a, campaignDefaultModule, code, t.Code); ok2 {
					row.Claimed = append(row.Claimed, t.Code)
					continue
				}
			}
			row.addNote(t.Code + " 领奖需协议/重试未成功")
		default:
			if ok {
				row.Claimed = append(row.Claimed, t.Code)
			} else {
				row.addNote(t.Code + " 领奖未确认入账（下轮可重试）")
			}
		}
	}

	// 3) 转盘抽奖：按 balance 抽干（上限防爆），重试复用同一 client_token。
	if dryRun {
		return
	}
	for draws := 0; draws < campaignMaxDrawsPerActivity; draws++ {
		if ctx.Err() != nil {
			return
		}
		balance, err := up.CampaignLotteryChances(a, code)
		if err != nil {
			break // 查询次数失败不报错（部分活动未配抽奖会 404/业务码拒绝）
		}
		row.ChancesLeft = balance
		if balance <= 0 {
			return
		}
		clientToken := loginsite.NewLoginSessionID()
		prize, derr := drawWithRetry(ctx, up, a, code, clientToken)
		if derr == nil {
			*wroteAny = true
			name := prize.PrizeName
			if name == "" {
				name = prize.PrizeCode
			}
			if name == "" {
				name = "奖品"
			}
			if prize.CreditAmount > 0 {
				row.Prizes = append(row.Prizes, fmt.Sprintf("%s（+%d 积分）", name, prize.CreditAmount))
			} else {
				row.Prizes = append(row.Prizes, name)
			}
			row.PrizeCredit += prize.CreditAmount
			row.ChancesLeft = prize.BalanceAfter
			continue
		}
		switch {
		case upstream.IsCampaignNoChancesErr(derr), upstream.IsCampaignAlreadyDoneErr(derr), upstream.IsCampaignEndedErr(derr):
			return
		case upstream.IsCampaignNoPermErr(derr):
			return
		default:
			row.addNote(code + " 抽奖未成功（" + conciseNote(derr.Error(), 60) + "）")
			return
		}
	}
}

// drawWithRetry 单次抽奖：协议错误补同意重试一次；繁忙/限流等待后用同一 client_token 重试一次。
func drawWithRetry(ctx context.Context, up *upstream.Client, a *auth.Auth, code, clientToken string) (upstream.CampaignPrize, error) {
	prize, err := up.CampaignLotteryDraw(a, code, clientToken)
	if err == nil {
		return prize, nil
	}
	if upstream.IsCampaignAgreementRequiredErr(err) {
		_ = up.CampaignAgree(a, code)
		return up.CampaignLotteryDraw(a, code, clientToken)
	}
	if upstream.IsCampaignLotteryBusyErr(err) {
		if !sleepCtxBool(ctx, campaignLotteryRetryGap) {
			return upstream.CampaignPrize{}, ctx.Err()
		}
		return up.CampaignLotteryDraw(a, code, clientToken)
	}
	return upstream.CampaignPrize{}, err
}
