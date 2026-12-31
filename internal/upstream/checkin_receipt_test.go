// checkin_receipt_test.go 钉住签到回执的四态判定。
//
// 线上实测样本（2026-11-12 07:08 CST，CN 号，同一号连打两次）：
//
//	首次  HTTP 200 {"credit":100,"streak_days":44,"is_streak_day":false}
//	重复  HTTP 400 {"code":10001,"msg":"今天已签到，请明天再来","requestId":"…"}
//
// 回归点：
//   - 重复签到不能算「本次签到成功」（同类项目 hub#875：生产 1288 条记录里 250 条
//     幂等拒绝被报成「签到成功 (+100积分)」）；
//   - 「签到失败，已签到天数不足 7 天」同时含「失败」和「已签到」，必须判 failed，
//     不能被 already 抢走；
//   - 积分只能取上游回执里真实带回的字段，没带回时 CreditKnown 必须为假（调用方
//     据此不显示数字，而不是显示 0 或硬编码的 100）。
package upstream

import (
	"net/http"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

func TestCheckinReceiptClassifies(t *testing.T) {
	shortBillingRetry(t)
	cases := []struct {
		name   string
		status int
		body   string
		want   CheckinState
		credit int
		known  bool
	}{
		// 成功回执是平铺的（没有 {code,msg,data} 信封），积分必须从原始 body 里取。
		{"fresh flat", 200, `{"credit":100,"streak_days":44,"is_streak_day":false}`, CheckinChecked, 100, true},
		{"fresh enveloped", 200, `{"code":0,"msg":"OK","data":{"credit":100,"streak_days":12}}`, CheckinChecked, 100, true},
		{"fresh no credit field", 200, `{"code":0,"msg":"OK","data":{}}`, CheckinChecked, 0, false},
		{"fresh zero credit", 200, `{"code":0,"msg":"OK","data":{"credit":0}}`, CheckinChecked, 0, true},

		// 重复签到：本题的核心。
		{"repeat http400 10001", 400, `{"code":10001,"msg":"今天已签到，请明天再来","requestId":"x"}`, CheckinAlready, 0, false},
		{"repeat http200 10001", 200, `{"code":10001,"msg":"今日已签到，明天再来吧"}`, CheckinAlready, 0, false},
		// 另一版本上游把幂等拒绝放在 code=0 里（hub#875 生产实测），同样不能当成本次签到。
		{"repeat code0 wording", 200, `{"code":0,"msg":"今天已签到，请明天再来"}`, CheckinAlready, 0, false},

		// 「失败」是硬词，必须压过 already。
		{"failed streak short", 200, `{"code":10001,"msg":"签到失败，已签到天数不足 7 天"}`, CheckinFailed, 0, false},
		// HTTP 200 + code=0 的失败回执：没有 error，只能靠文案识别，不能当成签到成功或幂等成功。
		{"failed code0 streak short", 200, `{"code":0,"msg":"签到失败，已签到天数不足 7 天"}`, CheckinFailed, 0, false},
		{"failed code0 retry later", 200, `{"code":0,"msg":"签到失败，请稍后重试"}`, CheckinFailed, 0, false},
		{"failed retry later", 400, `{"code":10001,"msg":"签到失败，请稍后重试"}`, CheckinFailed, 0, false},
		{"failed activity off", 400, `{"code":10001,"msg":"check-in activity not started"}`, CheckinFailed, 0, false},
		{"failed enterprise", 400, `{"code":10001,"msg":"企业账号不支持该操作"}`, CheckinFailed, 0, false},

		// 「请求处理中」是临时态：不是终态失败，可以稍后重试。
		{"pending processing", 429, `{"code":12000,"msg":"请求处理中，请勿重复操作"}`, CheckinPending, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(func(r *http.Request) (*http.Response, error) {
				return jsonResp(tc.status, tc.body), nil
			})
			rec, _ := c.CheckinReceipt(&auth.Auth{AccessToken: "at"})
			if rec.State != tc.want {
				t.Fatalf("state=%q want %q (code=%d msg=%q)", rec.State, tc.want, rec.Code, rec.Msg)
			}
			if rec.CreditKnown != tc.known || (tc.known && rec.Credit != tc.credit) {
				t.Fatalf("credit=%d known=%v want %d/%v", rec.Credit, rec.CreditKnown, tc.credit, tc.known)
			}
			if tc.want == CheckinAlready && rec.Msg == "" {
				t.Fatal("already 必须带回上游原文，面板要能显示「今天已签到」的依据")
			}
			if tc.want == CheckinAlready && rec.CreditKnown {
				t.Fatal("already 绝不能带积分：上游这次一个积分都没发")
			}
		})
	}
}

// TestDailyCheckinErrorSemanticsUnchanged 老调用方（调度器 / CLI）只看 error：
// checked/already 成功，pending/failed 失败，语义与改造前一致。
func TestDailyCheckinErrorSemanticsUnchanged(t *testing.T) {
	shortBillingRetry(t)
	cases := []struct {
		name    string
		status  int
		body    string
		wantErr bool
	}{
		{"fresh", 200, `{"credit":100}`, false},
		{"repeat", 400, `{"code":10001,"msg":"今天已签到，请明天再来"}`, true},
		// 改造前 IsAlreadyCheckin 会把这条当幂等成功，面板因此显示「今日已签」；
		// 语义其实是失败（含「失败」硬词），必须仍然报错。
		{"failed streak short", 200, `{"code":10001,"msg":"签到失败，已签到天数不足 7 天"}`, true},
		// code=0 的失败回执 HTTP 层没有错误：老调用方只看 error，必须补一个，否则被当成签到成功。
		{"failed code0", 200, `{"code":0,"msg":"签到失败，已签到天数不足 7 天"}`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(func(r *http.Request) (*http.Response, error) {
				return jsonResp(tc.status, tc.body), nil
			})
			err := c.DailyCheckin(&auth.Auth{AccessToken: "at"})
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v wantErr=%v", err, tc.wantErr)
			}
		})
	}
}

// TestCheckinReceiptGlobalFallbackKeepsRaw 404 换路径的老语义不变：global 先打无 /v2
// 前缀，404 后回落 /v2，且回落成功时回执照常解析。
func TestCheckinReceiptGlobalFallbackKeepsRaw(t *testing.T) {
	shortBillingRetry(t)
	a := &auth.Auth{AccessToken: "at"}
	if _, err := auth.BackfillRealmFor(a, "global"); err != nil {
		t.Fatalf("set realm: %v", err)
	}
	var paths []string
	c := testClient(func(r *http.Request) (*http.Response, error) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/billing/meter/daily-checkin" {
			return jsonResp(404, `{"code":404,"msg":"not found"}`), nil
		}
		return jsonResp(200, `{"credit":50}`), nil
	})
	c.GlobalEnabled = true
	rec, err := c.CheckinReceipt(a)
	if err != nil {
		t.Fatalf("global 回落应成功: %v", err)
	}
	if len(paths) != 2 || rec.State != CheckinChecked || !rec.CreditKnown || rec.Credit != 50 {
		t.Fatalf("paths=%v rec=%+v", paths, rec)
	}
}

// TestCheckinInactiveCodes 1002（无资格）/ 1003（活动结束）不是故障：State 仍是 failed
// （没签成），但 Inactive 必须为真，调用方据此不重试、不记失败、不报红。
func TestCheckinInactiveCodes(t *testing.T) {
	shortBillingRetry(t)
	cases := []struct {
		name     string
		status   int
		body     string
		code     int
		inactive bool
	}{
		{"1002 http400", 400, `{"code":1002,"msg":"无参与资格"}`, 1002, true},
		{"1003 http400", 400, `{"code":1003,"msg":"活动已结束"}`, 1003, true},
		{"1003 http200", 200, `{"code":1003,"msg":"活动已结束"}`, 1003, true},
		{"10001 is not inactive", 400, `{"code":10001,"msg":"签到失败，请稍后重试"}`, 10001, false},
		{"1002-like 10020 not inactive", 400, `{"code":10020,"msg":"x"}`, 10020, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(func(r *http.Request) (*http.Response, error) {
				return jsonResp(tc.status, tc.body), nil
			})
			rec, _ := c.CheckinReceipt(&auth.Auth{AccessToken: "at"})
			if rec.State != CheckinFailed {
				t.Fatalf("state=%q want failed（Inactive 不改 State）", rec.State)
			}
			if rec.Inactive != tc.inactive {
				t.Fatalf("inactive=%v want %v (code=%d)", rec.Inactive, tc.inactive, rec.Code)
			}
			if tc.inactive && rec.Code != tc.code {
				t.Fatalf("code=%d want %d", rec.Code, tc.code)
			}
		})
	}
}

// TestCheckinCode1002WithAlreadyMsgIsAlreadyNotInactive 上游部分端点用 code=1002 返回「今天已签到」：
// 文案已明确是已签到时 Inactive 必须为 false（否则面板 accountCheckin 会把 already 覆盖成
// 「活动未开放」、checkinGlobal 台账也会把已签错记为未签，违反判据同源）。纯「无资格」1002 仍 inactive。
func TestCheckinCode1002WithAlreadyMsgIsAlreadyNotInactive(t *testing.T) {
	shortBillingRetry(t)
	cases := []struct {
		name         string
		status       int
		body         string
		wantState    CheckinState
		wantInactive bool
	}{
		{"1002 + 今天已签到 http400 → already 且非 inactive", 400, `{"code":1002,"msg":"今天已签到，请勿重复签到"}`, CheckinAlready, false},
		{"1002 + already checked in http400 → already 且非 inactive", 400, `{"code":1002,"msg":"already checked in today"}`, CheckinAlready, false},
		{"1002 无资格文案 → 仍 failed + inactive", 400, `{"code":1002,"msg":"无参与资格"}`, CheckinFailed, true},
		{"1003 活动已结束 → 仍 failed + inactive", 400, `{"code":1003,"msg":"活动已结束"}`, CheckinFailed, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(func(r *http.Request) (*http.Response, error) {
				return jsonResp(tc.status, tc.body), nil
			})
			rec, _ := c.CheckinReceipt(&auth.Auth{AccessToken: "at"})
			if rec.State != tc.wantState || rec.Inactive != tc.wantInactive {
				t.Fatalf("got state=%q inactive=%v, want state=%q inactive=%v", rec.State, rec.Inactive, tc.wantState, tc.wantInactive)
			}
		})
	}
}

// ithtelab PR #638 对齐：HTTP 200 code=0 信封若带显式拒绝标记（ok:false / success:false / 非空 error /
// 非 0 errcode），绝不判「本次签到成功」记 CheckinChecked（否则 Pool.NoteCheckinDone 落盘今天已签、跳过补签）。
func TestCheckinExplicitRejectMarkers(t *testing.T) {
	shortBillingRetry(t)
	rejectBodies := []string{
		`{"code":0,"ok":false,"msg":"稍后重试"}`,
		`{"code":0,"success":false,"data":{}}`,
		`{"code":0,"errcode":6020,"msg":"Too many requests"}`,
		`{"code":0,"error":"denied"}`,
		`{"code":0,"error_code":"5001","msg":"failed code"}`,
	}
	for _, b := range rejectBodies {
		c := testClient(func(r *http.Request) (*http.Response, error) { return jsonResp(200, b), nil })
		rec, err := c.CheckinReceipt(&auth.Auth{AccessToken: "at"})
		if rec.State != CheckinFailed || err == nil {
			t.Errorf("显式拒绝回执 %s 应判 CheckinFailed 且返回 error，实际 state=%q err=%v", b, rec.State, err)
		}
	}
	// 正向对照：缺 code/success 的真机平铺成功、正常 code=0、ok:true+errcode:0 都不得误杀
	okBodies := []string{
		`{"credit":100,"streak_days":5}`,
		`{"code":0,"data":{"credit":25}}`,
		`{"code":0,"ok":true,"success":true,"errcode":0,"data":{"credit":50}}`,
		`{"code":0,"msg":"ok","error":null}`,
	}
	for _, b := range okBodies {
		c := testClient(func(r *http.Request) (*http.Response, error) { return jsonResp(200, b), nil })
		rec, err := c.CheckinReceipt(&auth.Auth{AccessToken: "at"})
		if rec.State != CheckinChecked || err != nil {
			t.Errorf("正常成功回执 %s 被误杀：state=%q err=%v", b, rec.State, err)
		}
	}
}
