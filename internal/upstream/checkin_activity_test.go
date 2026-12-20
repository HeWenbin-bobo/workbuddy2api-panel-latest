package upstream

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// TestGetCheckinActivityStatusShape CN 路径带 /v2 前缀 + 全字段解析（线上实测口径）。
func TestGetCheckinActivityStatusShape(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if r.Method != http.MethodPost {
			t.Errorf("method=%s want POST（同路径 GET 上游 404）", r.Method)
		}
		_, _ = w.Write([]byte(`{"code":0,"msg":"OK","data":{"active":true,"today_checked_in":true,` +
			`"streak_days":17,"daily_credit":100,"today_credit":100,"is_streak_day":false,` +
			`"checkin_dates":["2026-10-16"],"week_checkin_days":5,"week_progress":[true,false],` +
			`"total_credits":1700,"start_time":"2026-10-01 00:00:00","end_time":"2026-10-31 23:59:59"}}`))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), ChatBaseCN: srv.URL, BillingBaseCN: srv.URL}
	st, err := c.GetCheckinActivityStatus(&auth.Auth{UID: "u1", AccessToken: "at", Domain: "www.codebuddy.cn"})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if gotPath != "/v2/billing/meter/checkin-activity-status" {
		t.Errorf("path=%s want /v2/billing/meter/checkin-activity-status（CN）", gotPath)
	}
	if !st.Active || !st.TodayCheckedIn || st.StreakDays != 17 || st.DailyCredit != 100 ||
		st.TodayCredit != 100 || st.WeekCheckinDays != 5 || st.TotalCredits != 1700 ||
		st.EndTime != "2026-10-31 23:59:59" {
		t.Fatalf("解析不符: %+v", st)
	}
}

// TestGetCheckinActivityStatusGlobalFallsBack global 先无 /v2 前缀，404 再回落带前缀
// （与 checkinMeterPaths 同口径）。
func TestGetCheckinActivityStatusGlobalFallsBack(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/billing/meter/checkin-activity-status" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"msg":"OK","data":{"active":true,"today_checked_in":false}}`))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), ChatBaseCN: srv.URL, BillingBaseCN: srv.URL,
		ChatBaseGlobal: srv.URL, BillingBaseGlobal: srv.URL, GlobalEnabled: true}
	a, err := auth.Parse([]byte(`{"uid":"g1","accessToken":"at","realm":"global","domain":"www.workbuddy.ai","expiresAt":9999999999}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetCheckinActivityStatus(a); err != nil {
		t.Fatalf("err=%v", err)
	}
	if len(paths) != 2 || paths[0] != "/billing/meter/checkin-activity-status" || paths[1] != "/v2/billing/meter/checkin-activity-status" {
		t.Fatalf("global fallback 路径不符: %v", paths)
	}
}

// 字段名多形态兼容（对照 workbuddy-checkin 的 _flag）：camelCase、字符串布尔、
// 嵌套 result/data 都要能解出来，不能静默全零（active=false 会被误当活动结束）。
func TestGetCheckinActivityStatusKeyCompat(t *testing.T) {
	cases := []struct {
		name string
		body string
		want CheckinActivity
	}{
		{
			name: "camelCase",
			body: `{"code":0,"data":{"active":true,"todayCheckedIn":true,"streakDays":5,"dailyCredit":100,"todayCredit":50,"weekCheckinDays":3,"totalCredits":800,"endTime":"2026-12-31 23:59:59"}}`,
			want: CheckinActivity{Active: true, TodayCheckedIn: true, StreakDays: 5, DailyCredit: 100, TodayCredit: 50, WeekCheckinDays: 3, TotalCredits: 800, EndTime: "2026-12-31 23:59:59"},
		},
		{
			name: "string bool + alt keys",
			body: `{"code":0,"data":{"is_active":"true","checked_in":"已签到","streak_days":"7","daily_credit":"100","end_time":" 2026-12-31 "}}`,
			want: CheckinActivity{Active: true, TodayCheckedIn: true, StreakDays: 7, DailyCredit: 100, EndTime: "2026-12-31"},
		},
		{
			name: "nested result",
			body: `{"code":0,"data":{"result":{"active":true,"today_checked_in":true,"streak_days":9}}}`,
			want: CheckinActivity{Active: true, TodayCheckedIn: true, StreakDays: 9},
		},
		{
			name: "string false",
			body: `{"code":0,"data":{"active":"false","today_checked_in":"0"}}`,
			want: CheckinActivity{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(func(r *http.Request) (*http.Response, error) {
				return jsonResp(200, tc.body), nil
			})
			st, err := c.GetCheckinActivityStatus(&auth.Auth{UID: "u1", AccessToken: "at"})
			if err != nil {
				t.Fatalf("err=%v", err)
			}
			if st != tc.want {
				t.Fatalf("got %+v\nwant %+v", st, tc.want)
			}
		})
	}
}
