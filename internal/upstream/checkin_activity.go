// checkin_activity.go 签到活动状态查询（POST /billing/meter/checkin-activity-status）。
//
// 逆向来源：HanawaBanana/workbuddy2api（延续上游 Sliverkiss 的副本）的
// internal/upstream/checkin_activity.go；路径与 daily-checkin 同族，cn 域带 /v2 前缀
// （实测无前缀也通，global 口径按 checkinMeterPaths 的老规矩先行无前缀、404 再回落）。
//
// 线上实测（2026-10-16，CN）：
//
//	{"code":0,"msg":"OK","data":{"active":true,"today_checked_in":true,"streak_days":17,
//	   "daily_credit":100,"today_credit":100,"is_streak_day":false,"next_streak_day":0,
//	   "streak_bonus_days":0,"streak_bonus_credit":0,"checkin_dates":["2026-10-16",...],
//	   "week_checkin_days":5,"week_progress":[true,...],"total_credits":1700,
//	   "start_time":"2026-10-01 00:00:00","end_time":"2026-10-31 23:59:59"}}
//
// 为什么值得一查：本机 pool 的 checkin_done 只记录**我们自己**发起的签到，用户从手机 /
// 官方客户端签过就看不到；上游的 today_checked_in 才是权威事实。且活动带截止日，
// 停摆（关机 / 排程关）会静默过期——active=false 与 end_time 让这件事提前显形。
// 本方法只读、无副作用，调用方失败只记日志（不得据此跳过签到）。
package upstream

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

const (
	checkinActivityPath   = "/billing/meter/checkin-activity-status"
	checkinActivityPathV2 = "/v2/billing/meter/checkin-activity-status"
)

// CheckinActivity 签到活动状态（只解析调用方要用的字段；数组字段刻意不收）。
type CheckinActivity struct {
	Active          bool   `json:"active"`            // 活动是否生效（false = 已结束/未开始）
	TodayCheckedIn  bool   `json:"today_checked_in"`  // 今天是否已签到（权威口径）
	StreakDays      int64  `json:"streak_days"`       // 当前连续签到天数
	DailyCredit     int64  `json:"daily_credit"`      // 每日签到积分
	TodayCredit     int64  `json:"today_credit"`      // 今天已到账积分
	WeekCheckinDays int64  `json:"week_checkin_days"` // 本周已签天数
	TotalCredits    int64  `json:"total_credits"`     // 活动累计积分
	EndTime         string `json:"end_time"`          // 活动截止（"2006-01-02 15:04:05"，无时区）
}

// checkinActivityPaths 与 checkinMeterPaths 同口径：global 先无 /v2 前缀、404 再回落；
// cn 单路径（有 /v2）。
func (c *Client) checkinActivityPaths(a *auth.Auth) []string {
	if c.globalOn(a) {
		return []string{checkinActivityPath, checkinActivityPathV2}
	}
	return []string{checkinActivityPathV2}
}

// GetCheckinActivityStatus 查签到活动状态。走 billingMeterJSON（与 daily-checkin 同域同头
// 同 fallback 语义）；只读，不参与任何账号惩罚。
//
// 字段名多形态兼容（对照 workbuddy-checkin 的 _flag）：上游不同版本 / 不同通道可能回
// snake_case、camelCase、字符串布尔或套一层 result/data。统一按「去下划线小写」归一后
// 取值，再转成 CheckinActivity；认不出的字段保持零值（active=false 且 end_time 空
// 仍 fail-open，不会误跳过签到）。
func (c *Client) GetCheckinActivityStatus(a *auth.Auth) (CheckinActivity, error) {
	data, err := c.billingMeterJSON(a, c.checkinActivityPaths(a), http.MethodPost, map[string]any{})
	if err != nil {
		return CheckinActivity{}, err
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return CheckinActivity{}, err
	}
	// 嵌套形态：{result:{...}} 或 {data:{...}}；顶层有已知字段时以顶层为准。
	for _, wrap := range []string{"result", "data"} {
		if sub, ok := m[wrap].(map[string]any); ok && !hasCheckinActivityKey(m) {
			m = sub
			break
		}
	}
	norm := map[string]any{}
	for k, v := range m {
		norm[normalizeKey(k)] = v
	}
	pick := func(keys ...string) any {
		for _, k := range keys {
			if v, ok := norm[normalizeKey(k)]; ok && v != nil {
				return v
			}
		}
		return nil
	}
	var st CheckinActivity
	st.Active = anyBool(pick("active", "is_active", "enabled", "is_open"))
	st.TodayCheckedIn = anyBool(pick("today_checked_in", "checked_in", "today_checked"))
	st.StreakDays = anyInt(pick("streak_days"))
	st.DailyCredit = anyInt(pick("daily_credit"))
	st.TodayCredit = anyInt(pick("today_credit"))
	st.WeekCheckinDays = anyInt(pick("week_checkin_days"))
	st.TotalCredits = anyInt(pick("total_credits"))
	st.EndTime = strings.TrimSpace(anyString(pick("end_time")))
	return st, nil
}

// normalizeKey 字段名归一：小写并去掉下划线 / 连字符，snake_case 与 camelCase 落到同一个键。
func normalizeKey(k string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(k) {
		if r == '_' || r == '-' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func hasCheckinActivityKey(m map[string]any) bool {
	for k := range m {
		switch normalizeKey(k) {
		case "active", "isactive", "enabled", "isopen", "todaycheckedin", "checkedin",
			"streakdays", "dailycredit", "todaycredit", "endtime":
			return true
		}
	}
	return false
}

// anyBool 宽松布尔：bool、数字（非 0 为真）、字符串（"true"/"1"/"yes"/"已签到" 等）。
func anyBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		switch strings.ToLower(strings.TrimSpace(x)) {
		case "true", "1", "yes", "y", "on", "是", "已签到", "已开启":
			return true
		}
	}
	return false
}

// anyInt 宽松整数：float64 / string / json.Number。
func anyInt(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case json.Number:
		n, _ := x.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	}
	return 0
}

func anyString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
