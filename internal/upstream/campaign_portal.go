// campaign_portal.go 活动中心 portal 协议确认、隐藏任务事件上报、进度回读与转盘抽奖。
//
// 借鉴 L0NE-6/WorkBuddy-Daily v70/v71（campaign_annual_2026 活动期 2026-12-28 ~ 2027-01-12）
// 并按本仓安全口径重写：
//   - 写接口幂等：event_id / client_token 由调用方在一次逻辑操作内固定传入，网络/限流重试复用同一键；
//   - 不拿 POST 200 当完成/到账：年报上报后回读 progress.completed_at/claimed_at，任务领奖走 CampaignClaimVerified；
//   - 付费任务（CampaignTaskIsPaid）只读跳过；错误码 12330/12352（协议未同意）、12331（结束）、
//     12332（次数不足）、12333（已领）、12334/12354（无权限）、12337/12338（繁忙/限流）分类清晰。
package upstream

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// Portal 活动业务码（见文件头来源）。
const (
	campaignCodeAgreementRequired = 12330
	campaignCodeAgreementAlt      = 12352
	campaignCodeEnded             = 12331
	campaignCodeNoChances         = 12332
	campaignCodeAlreadyClaimed    = 12333
	campaignCodeNoPermA           = 12334
	campaignCodeNoPermB           = 12354
	campaignCodeLotteryBusyA      = 12337
	campaignCodeLotteryBusyB      = 12338
)

// AnnualReportActivityCode 2026 年度报告活动码与隐藏任务/事件标识（活动期 2026-12-28 ~ 2027-01-12）。
const (
	AnnualReportActivityCode = "campaign_annual_2026"
	AnnualReportTaskCode     = "annual_report"
	AnnualReportEventCode    = "annual_report_completed"
)

func campaignCodeIn(err error, codes ...int) bool {
	var ce *CampaignError
	if !errors.As(err, &ce) || ce == nil {
		return false
	}
	for _, c := range codes {
		if ce.Code == c {
			return true
		}
	}
	return false
}

func IsCampaignAgreementRequiredErr(err error) bool {
	return campaignCodeIn(err, campaignCodeAgreementRequired, campaignCodeAgreementAlt)
}
func IsCampaignEndedErr(err error) bool {
	return campaignCodeIn(err, campaignCodeEnded) || campaignCodeIn(err, 410)
}
func IsCampaignNoChancesErr(err error) bool   { return campaignCodeIn(err, campaignCodeNoChances) }
func IsCampaignAlreadyDoneErr(err error) bool { return campaignCodeIn(err, campaignCodeAlreadyClaimed) }
func IsCampaignNoPermErr(err error) bool {
	return campaignCodeIn(err, campaignCodeNoPermA, campaignCodeNoPermB)
}
func IsCampaignLotteryBusyErr(err error) bool {
	return campaignCodeIn(err, campaignCodeLotteryBusyA, campaignCodeLotteryBusyB)
}

// campaignPortalJSON 发一次 /portal/activity 下的请求（带 JSON body 支持 POST）。
// 头按年报活动接口实测口径：X-Domain: www.workbuddy.cn / X-Product: WorkBuddy / X-Client-Platform: mobile。
func (c *Client) campaignPortalJSON(a *auth.Auth, method, path string, bodyObj any, out any) error {
	var rdr io.Reader
	if bodyObj != nil {
		b, err := json.Marshal(bodyObj)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.chatBase(a)+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.AccessTokenValue())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	if a.UID != "" {
		req.Header.Set("X-User-Id", a.UID)
	}
	req.Header.Set("X-Domain", "www.workbuddy.cn")
	req.Header.Set("X-Product", "WorkBuddy")
	req.Header.Set("X-Client-Platform", "mobile")
	resp, err := c.do(req, a, false)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusGone {
		return &CampaignError{Status: resp.StatusCode, Code: campaignCodeEnded, Msg: "activity gone"}
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return &CampaignError{Status: resp.StatusCode, Code: 0, Msg: "auth rejected: HTTP " + strings.TrimSpace(string(raw[:min(len(raw), 120)]))}
	}
	var env struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return &CampaignError{Status: resp.StatusCode, Code: 0, Msg: "bad json envelope: HTTP " + strings.TrimSpace(resp.Status)}
	}
	if resp.StatusCode >= 400 || env.Code != 0 {
		return &CampaignError{Status: resp.StatusCode, Code: env.Code, Msg: env.Msg}
	}
	if out == nil || len(env.Data) == 0 {
		return nil
	}
	return json.Unmarshal(env.Data, out)
}

func portalQuery(code string) string { return url.Values{"activity_code": {code}}.Encode() }

// CampaignAgreementStatus 读活动协议同意状态（GET /portal/activity/agreement/status）。
func (c *Client) CampaignAgreementStatus(a *auth.Auth, code string) (bool, error) {
	var out struct {
		Agreed bool `json:"agreed"`
	}
	err := c.campaignPortalJSON(a, http.MethodGet, "/portal/activity/agreement/status?"+portalQuery(code), nil, &out)
	return out.Agreed, err
}

// CampaignAgree 同意活动协议（POST /portal/activity/agreement）。只在用户显式触发巡检时调用。
func (c *Client) CampaignAgree(a *auth.Auth, code string) error {
	return c.campaignPortalJSON(a, http.MethodPost, "/portal/activity/agreement", map[string]any{"activity_code": code}, nil)
}

// CampaignReportEvent 上报活动任务事件（POST /portal/activity/tasks/report）。
// eventID 由调用方在一次逻辑操作内固定生成并复用（幂等键）。
func (c *Client) CampaignReportEvent(a *auth.Auth, code, eventCode, eventID string, data map[string]any) error {
	if data == nil {
		data = map[string]any{}
	}
	body := map[string]any{
		"event_id":      eventID,
		"event_code":    eventCode,
		"data":          data,
		"activity_code": code,
	}
	return c.campaignPortalJSON(a, http.MethodPost, "/portal/activity/tasks/report", body, nil)
}

// CampaignProgressMap 读 /portal/activity/tasks 的 progress 数组并转成 task_code → 条目 map。
// 隐藏任务（如 annual_report）不在 tasks 数组里，但会出现在 progress 数组里，回读确认必须查这里。
func (c *Client) CampaignProgressMap(a *auth.Auth, code string) (map[string]CampaignProgressEntry, error) {
	var out struct {
		Progress []struct {
			TaskCode    string `json:"task_code"`
			Progress    int    `json:"progress"`
			CompletedAt string `json:"completed_at"`
			ClaimedAt   string `json:"claimed_at"`
		} `json:"progress"`
	}
	err := c.campaignPortalJSON(a, http.MethodGet, "/portal/activity/tasks?"+portalQuery(code), nil, &out)
	m := make(map[string]CampaignProgressEntry, len(out.Progress))
	for _, p := range out.Progress {
		m[p.TaskCode] = CampaignProgressEntry{Progress: p.Progress, CompletedAt: p.CompletedAt, ClaimedAt: p.ClaimedAt}
	}
	return m, err
}

type CampaignProgressEntry struct {
	Progress    int    `json:"progress"`
	CompletedAt string `json:"completed_at"`
	ClaimedAt   string `json:"claimed_at"`
}

// Done 报告该任务是否已完成或已领奖（completed_at 或 claimed_at 任一非空）。
func (p CampaignProgressEntry) Done() bool {
	return strings.TrimSpace(p.CompletedAt) != "" || strings.TrimSpace(p.ClaimedAt) != ""
}

// CampaignLotteryChances 读转盘抽奖剩余次数（GET /portal/activity/lottery/profile → data.chances.balance）。
func (c *Client) CampaignLotteryChances(a *auth.Auth, code string) (int, error) {
	var out struct {
		Chances struct {
			Balance int `json:"balance"`
		} `json:"chances"`
	}
	err := c.campaignPortalJSON(a, http.MethodGet, "/portal/activity/lottery/profile?"+portalQuery(code), nil, &out)
	return out.Chances.Balance, err
}

// CampaignPrize 一次转盘抽奖结果。
type CampaignPrize struct {
	PrizeName     string `json:"prize_name"`
	PrizeCode     string `json:"prize_code,omitempty"`
	CreditAmount  int    `json:"credit_amount"`
	BalanceAfter  int    `json:"balance_after"`
}

// CampaignLotteryDraw 抽一次转盘（POST /portal/activity/lottery/wheel/draw）。
// clientToken 是一次抽奖的幂等键：重试时必须复用同一个 clientToken，防重复扣次数/重复发奖。
func (c *Client) CampaignLotteryDraw(a *auth.Auth, code, clientToken string) (CampaignPrize, error) {
	var out CampaignPrize
	err := c.campaignPortalJSON(a, http.MethodPost, "/portal/activity/lottery/wheel/draw",
		map[string]any{"client_token": clientToken, "activity_code": code}, &out)
	return out, err
}
