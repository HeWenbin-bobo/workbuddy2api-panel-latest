package panel

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

type sweepMockState struct {
	mu            sync.Mutex
	agreed        map[string]bool // uid -> agreed
	annualDone    map[string]bool // uid -> annual_report completed
	annualRefuse  bool            // true 模拟「服务端不认事件上报」：POST 200 但 progress 不置 completed
	annualEventIDs []string
	claimedTasks  map[string]map[string]bool
	lotteryTokens []string
	lotteryBal    map[string]int
	drawAttempts  int
}

// 构造模拟 /portal/activity 全族端点的 mock 上游。
func newSweepMockUpstream(t *testing.T, st *sweepMockState) *upstream.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st.mu.Lock()
		defer st.mu.Unlock()
		uid := r.Header.Get("X-User-Id")
		p := r.URL.Path
		code := r.URL.Query().Get("activity_code")
		w.Header().Set("Content-Type", "application/json")
		if st.agreed == nil {
			st.agreed = map[string]bool{}
		}
		if st.annualDone == nil {
			st.annualDone = map[string]bool{}
		}
		if st.claimedTasks == nil {
			st.claimedTasks = map[string]map[string]bool{}
		}
		if st.claimedTasks[uid] == nil {
			st.claimedTasks[uid] = map[string]bool{}
		}
		if st.lotteryBal == nil {
			st.lotteryBal = map[string]int{}
		}

		switch {
		case p == "/portal/activity/config":
			fmt.Fprintf(w, `{"code":0,"data":{"config":{"activity_code":%q,"in_period":true}}}`, code)
		case p == "/portal/activity/vouchers":
			fmt.Fprint(w, `{"code":0,"data":{"items":[]}}`)
		case p == "/v2/activity/workbuddy/banner":
			fmt.Fprint(w, `{"code":0,"data":{"activity_id":"campaign_custom_banner"}}`)
		case p == "/portal/activity/tasks" && r.Method == http.MethodGet:
			if code == upstream.AnnualReportActivityCode {
				comp, clm := "", ""
				if st.annualDone[uid] {
					comp, clm = "2026-12-30T10:00:00Z", "2026-12-30T10:00:00Z"
				}
				fmt.Fprintf(w, `{"code":0,"data":{"tasks":[],"progress":[{"task_code":"annual_report","completed_at":%q,"claimed_at":%q}]}}`, comp, clm)
				return
			}
			cl := func(name string) string {
				if st.claimedTasks[uid][name] {
					return `"2026-12-30T10:00:00Z"`
				}
				return `""`
			}
			fmt.Fprintf(w, `{"code":0,"data":{"tasks":[
				{"task_code":"t_view","title":"看教程","target_count":1,"reward_credit":10,"enabled":1,"need_view":true},
				{"task_code":"t_paid","title":"开通会员领100","target_count":1,"reward_credit":100,"enabled":1,"claim_mode":"auto"},
				{"task_code":"t_free","title":"每日登录","target_count":1,"reward_credit":20,"enabled":1}
			],"progress":[
				{"task_code":"t_view","progress":1,"viewed_at":"","claimed_at":%s},
				{"task_code":"t_paid","progress":1,"viewed_at":"","claimed_at":""},
				{"task_code":"t_free","progress":1,"viewed_at":"","claimed_at":%s}
			]}}`, cl("t_view"), cl("t_free"))
		case p == "/portal/activity/agreement/status":
			fmt.Fprintf(w, `{"code":0,"data":{"agreed":%v}}`, st.agreed[uid])
		case p == "/portal/activity/agreement":
			st.agreed[uid] = true
			fmt.Fprint(w, `{"code":0,"data":{}}`)
		case p == "/portal/activity/tasks/report":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			st.annualEventIDs = append(st.annualEventIDs, fmt.Sprint(body["event_id"]))
			if !st.agreed[uid] {
				w.WriteHeader(200)
				fmt.Fprint(w, `{"code":12330,"msg":"agreement required"}`)
				return
			}
			// 只有服务端认可时 progress 才完成（annualRefuse=true 时 POST 也回 200 但不完成）
			if !st.annualRefuse {
				st.annualDone[uid] = true
			}
			fmt.Fprint(w, `{"code":0,"data":{}}`)
		case strings.Contains(p, "/viewed"):
			// /tasks/<code>/viewed
			fmt.Fprint(w, `{"code":0,"data":{}}`)
		case strings.Contains(p, "/claim") && strings.HasPrefix(p, "/portal/activity/tasks/"):
			tc := strings.Split(p, "/")[4]
			st.claimedTasks[uid][tc] = true
			fmt.Fprint(w, `{"code":0,"data":{}}`)
		case p == "/portal/activity/lottery/profile":
			fmt.Fprintf(w, `{"code":0,"data":{"chances":{"balance":%d}}}`, st.lotteryBal[uid])
		case p == "/portal/activity/lottery/wheel/draw":
			st.drawAttempts++
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			st.lotteryTokens = append(st.lotteryTokens, fmt.Sprint(body["client_token"]))
			if !st.agreed[uid] {
				fmt.Fprint(w, `{"code":12330,"msg":"agreement required"}`)
				return
			}
			// 第 1 次 drawAttempts 模拟 12337 繁忙一次（测试幂等 client_token 复用）
			if st.drawAttempts == 1 {
				fmt.Fprint(w, `{"code":12337,"msg":"busy"}`)
				return
			}
			if st.lotteryBal[uid] <= 0 {
				fmt.Fprint(w, `{"code":12332,"msg":"no chances"}`)
				return
			}
			st.lotteryBal[uid]--
			fmt.Fprintf(w, `{"code":0,"data":{"prize_name":"积分福袋","credit_amount":50,"balance_after":%d}}`, st.lotteryBal[uid])
		default:
			fmt.Fprint(w, `{"code":0,"data":{}}`)
		}
	}))
	t.Cleanup(srv.Close)
	up := upstream.New()
	up.HTTP, up.ChatBaseCN, up.BillingBaseCN = srv.Client(), srv.URL, srv.URL
	return up
}

func setupSweepPanel(t *testing.T, up *upstream.Client) *Panel {
	t.Helper()
	oldGap, oldLGap, oldAGap := campaignClaimGap, campaignLotteryRetryGap, campaignAnnualVerifyGap
	campaignClaimGap, campaignLotteryRetryGap, campaignAnnualVerifyGap = 0, 0, 0
	t.Cleanup(func() { campaignClaimGap, campaignLotteryRetryGap, campaignAnnualVerifyGap = oldGap, oldLGap, oldAGap })

	p := pool.New("")
	p.Add(&auth.Auth{UID: "cn-1", Nickname: "国内1", AccessToken: "at-cn1"})
	p.Add(&auth.Auth{UID: "cn-2", Nickname: "国内2", AccessToken: "at-cn2"})
	p.Add(&auth.Auth{UID: "ent-1", Nickname: "企业1", AccessToken: "at-ent", EnterpriseID: "E1"})
	return New(Config{Pool: p, Upstream: up})
}

func callSweep(p *Panel, body string) (int, map[string]any) {
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/panel/api/campaign/sweep", bytes.NewBufferString(body)))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestCampaignSweepAnnualReportAndLottery(t *testing.T) {
	st := &sweepMockState{lotteryBal: map[string]int{"cn-1": 2}}
	up := newSweepMockUpstream(t, st)
	p := setupSweepPanel(t, up)

	// 1) 空 uids 拒绝 400（防误触全池写操作）。
	code, _ := callSweep(p, `{"dry_run":false}`)
	if code != http.StatusBadRequest {
		t.Fatalf("空 uids 应 400，实得 %d", code)
	}

	// 2) dry_run=true：只预演，绝不发任何写请求。
	code, out := callSweep(p, `{"uids":["cn-1"],"code":"campaign_annual_2026","dry_run":true}`)
	if code != http.StatusOK {
		t.Fatalf("dry_run 状态码 %d", code)
	}
	if len(st.annualEventIDs) != 0 || st.drawAttempts != 0 || len(st.lotteryTokens) != 0 {
		t.Fatalf("dry_run 不应产生上报或抽奖写调用: events=%v draws=%d", st.annualEventIDs, st.drawAttempts)
	}
	drRow := out["results"].([]any)[0].(map[string]any)
	if wr, _ := drRow["would_report"].([]any); len(wr) != 1 {
		t.Fatalf("dry_run 预演应列出将上报的年报任务: %v", drRow)
	}

	// 3) 真实执行：cn-1（2 次抽奖次数）+ cn-2（0 次）+ ent-1（企业号应被 campaignEligible 跳过）。
	code, out = callSweep(p, `{"uids":["cn-1","cn-2","ent-1"],"code":"campaign_annual_2026","dry_run":false}`)
	if code != http.StatusOK {
		t.Fatalf("sweep status=%d body=%v", code, out)
	}
	rows, _ := out["results"].([]any)
	if len(rows) != 2 {
		t.Fatalf("企业号不应参与巡检，结果行数=%d want 2", len(rows))
	}
	r0 := rows[0].(map[string]any)
	// 年报任务上报回读成功 → Reported 含 annual_report。
	rep, _ := r0["reported"].([]any)
	if len(rep) != 1 || rep[0] != "annual_report" {
		t.Fatalf("年报应上报并回读确认完成，got reported=%v notes=%v", rep, r0["notes"])
	}
	// cn-1 抽 2 次全中（每次 50 积分），其中第一次遇 12337 busy 重试（client_token 复用）。
	if r0["prize_credit"] != float64(100) {
		t.Fatalf("cn-1 抽奖应得 2×50=100 积分，实得 %v（prizes=%v notes=%v）", r0["prize_credit"], r0["prizes"], r0["notes"])
	}
	// 幂等验证：第 1 次 12337 与第 2 次重试必须用同一个 client_token。
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.lotteryTokens) < 3 || st.lotteryTokens[0] != st.lotteryTokens[1] {
		t.Fatalf("12337 重试必须复用同一 client_token，实得 %v", st.lotteryTokens)
	}
}

func TestCampaignSweepDoesNotFakeSuccessWhenServerIgnoresReport(t *testing.T) {
	// 本仓 11-12 campaign-probe 教训：上报 POST 200 不等于任务被服务端计入。
	// annualRefuse=true 模拟上游收了请求但 progress 不置 completed：必须如实记 Notes 而不进 Reported。
	st := &sweepMockState{annualRefuse: true}
	up := newSweepMockUpstream(t, st)
	p := setupSweepPanel(t, up)
	code, out := callSweep(p, `{"uids":["cn-1"],"code":"campaign_annual_2026","dry_run":false}`)
	if code != http.StatusOK {
		t.Fatalf("code=%d", code)
	}
	r0 := out["results"].([]any)[0].(map[string]any)
	if rep, ok := r0["reported"].([]any); ok && len(rep) > 0 {
		t.Fatalf("服务端未确认完成时绝不能假绿报 Reported: %v", rep)
	}
	notes := fmt.Sprint(r0["notes"])
	if !strings.Contains(notes, "回读") {
		t.Fatalf("应写明回读未确认完成的备注，实得 %s", notes)
	}
}

func TestCampaignSweepSkipsPaidAndViewsTasks(t *testing.T) {
	st := &sweepMockState{}
	up := newSweepMockUpstream(t, st)
	p := setupSweepPanel(t, up)
	// campaign_202612 普通活动：t_view 和 t_free 应领，t_paid（claim_mode=auto 开通会员）绝不领。
	code, out := callSweep(p, `{"uids":["cn-1"],"code":"campaign_202612","dry_run":false}`)
	if code != http.StatusOK {
		t.Fatalf("code=%d", code)
	}
	st.mu.Lock()
	gotView, gotFree, gotPaid := st.claimedTasks["cn-1"]["t_view"], st.claimedTasks["cn-1"]["t_free"], st.claimedTasks["cn-1"]["t_paid"]
	st.mu.Unlock()
	if !gotView || !gotFree {
		t.Fatalf("免费达标任务应领取成功: view=%v free=%v", gotView, gotFree)
	}
	if gotPaid {
		t.Fatal("付费任务（claim_mode=auto）绝不可自动领取！")
	}
	gotClaimed := fmt.Sprint(out["results"].([]any)[0].(map[string]any)["claimed"])
	if !strings.Contains(gotClaimed, "t_view") || !strings.Contains(gotClaimed, "t_free") || strings.Contains(gotClaimed, "t_paid") {
		t.Fatalf("返回 claimed 列表与后端判定不一致: %s", gotClaimed)
	}
	// 上报幂等性验证：先正常上报一次（1 次写），完成后再跑一次（仍为 1 次写，不重复上报）。
	_, _ = callSweep(p, `{"uids":["cn-1"],"code":"campaign_annual_2026","dry_run":false}`)
	st.mu.Lock()
	first := len(st.annualEventIDs)
	st.mu.Unlock()
	_, _ = callSweep(p, `{"uids":["cn-1"],"code":"campaign_annual_2026","dry_run":false}`)
	st.mu.Lock()
	defer st.mu.Unlock()
	if first != 1 || len(st.annualEventIDs) != 1 {
		t.Fatalf("首次应上报 1 次、完成后不应再重复上报，first=%d total=%v", first, st.annualEventIDs)
	}
}
