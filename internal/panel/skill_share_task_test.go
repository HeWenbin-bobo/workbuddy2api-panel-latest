package panel

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// skill_share 全链端到端（走 /tasks/auto 单任务一键完成既有入口）：
// 要求顺序为 accept（未接取时）→ 市场列表 → 创建渠道（校验 asset_ref JSON 字符串）→ 恰好 1 条 wechat/success 事件
// （id==服务端 channel_id，无 click 事件）→ 进度回读 1/1 → 默认 ClaimReward 领奖。
func TestSkillShareTaskEndToEndAndHonesty(t *testing.T) {
	oldGap, oldPoll := reportGap, claimPollGap
	reportGap = 0
	claimPollGap = 5 * time.Millisecond
	t.Cleanup(func() { reportGap, claimPollGap = oldGap, oldPoll })

	runCase := func(t *testing.T, marketEmpty, badChannel, progressNever bool) (map[string]any, int, int, int) {
		var mu sync.Mutex
		acceptedState := false
		current := int64(0)
		marketCalls, channelCalls, reportCount, claimCount := 0, 0, 0, 0
		reportedEvents := []map[string]any{}
		var channelAssetRefStr string
		var channelDomainHdr string
		marketHosts := []string{}
		marketUAs := []string{}

		up := &upstream.Client{
			HTTP: &http.Client{Transport: fakeRoundTripper(func(r *http.Request) (*http.Response, error) {
				var b []byte
				if r.Body != nil {
					b, _ = io.ReadAll(r.Body)
				}
				mu.Lock()
				defer mu.Unlock()
				p := r.URL.Path
				switch {
				case strings.HasSuffix(p, "/tasks/accept"):
					acceptedState = true
					return jsonRespPanel(200, `{"code":0,"data":{}}`), nil
				case strings.HasSuffix(p, "/market/skill/list"):
					marketCalls++
					marketHosts = append(marketHosts, r.URL.Host)
					marketUAs = append(marketUAs, r.Header.Get("User-Agent"))
					if marketEmpty {
						return jsonRespPanel(200, `{"code":0,"data":{"skills":[]}}`), nil
					}
					return jsonRespPanel(200, `{"code":0,"data":{"skills":[
						{"skill_id":"skill_other","display_name_zh":"其它技能"},
						{"skill_id":"skill_2097350077599879168","display_name_zh":"实测偏好技能","description_zh":"好用"}
					]}}`), nil
				case strings.HasSuffix(p, "/asset-shares/c2c/channels"):
					channelCalls++
					channelDomainHdr = r.Header.Get("X-Domain")

					var bodyMap map[string]any
					_ = json.Unmarshal(b, &bodyMap)
					channelAssetRefStr, _ = bodyMap["asset_ref"].(string)
					if badChannel {
						return jsonRespPanel(200, `{"code":0,"data":{"channel_id":"ch-only-id"}}`), nil // 缺 share_code 与 link
					}
					return jsonRespPanel(200, `{"code":200,"data":{"channel_id":"ch_real_001","share_code":"sc_abc","ways":[{"share_way":"link","resource_ref":"https://www.workbuddy.cn/s/abc"}]}}`), nil
				case strings.Contains(p, "report") && r.Method == http.MethodPost:
					var arr []map[string]any
					_ = json.Unmarshal(b, &arr)
					found := false
					for _, em := range arr {
						if em["eventCode"] == "skill_share_channel_action" {
							reportedEvents = append(reportedEvents, em)
							reportCount++
							found = true
						}
					}
					if found {
						if acceptedState && !progressNever {
							current = 1
						}
						return jsonRespPanel(200, `{"code":0,"data":{}}`), nil
					}
					return jsonRespPanel(200, `{"code":0,"data":{}}`), nil
				case strings.HasSuffix(p, "/activity/growth/tasks/skill_share/claim"):
					claimCount++
					return jsonRespPanel(200, `{"code":0,"data":{"credit":100,"energy":5}}`), nil
				case strings.HasSuffix(p, "/v2/activity/growth/tasks"):
					st := "not_accepted"
					if acceptedState {
						st = "accepted"
					}
					if current >= 1 {
						st = "completed"
					}
					return jsonRespPanel(200, fmt.Sprintf(`{"code":0,"data":{"tasks":[{"task_code":"skill_share","accept_status":%q,"target":1,"current":%d,"status":%q}]}}`, st, current, st)), nil
				}
				return jsonRespPanel(200, `{"code":0,"data":{}}`), nil
			})},
			ChatBaseCN: "https://cn.example", BillingBaseCN: "https://billing-other.example", WebBaseCN: "https://cn.example",
		}
		p := pool.New("")
		p.Add(&auth.Auth{UID: "u1", AccessToken: "at", RefreshToken: "rt", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"})
		pn := New(Config{Version: "test", APIKey: "k", Pool: p, Upstream: up})
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/panel/api/accounts/u1/tasks/auto", strings.NewReader(`{"task_code":"skill_share"}`))
		req.Header.Set("Authorization", "Bearer k")
		pn.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		mu.Lock()
		defer mu.Unlock()
		// 校验渠道请求关键字段
		if channelCalls > 0 && !badChannel && !marketEmpty {
			var ar map[string]string
			if err := json.Unmarshal([]byte(channelAssetRefStr), &ar); err != nil || ar["asset_id"] != "skill_2097350077599879168" {
				t.Errorf("asset_ref 应为含偏好技能 ID 的紧凑 JSON 字符串，实际 %q err=%v", channelAssetRefStr, err)
			}
			if channelDomainHdr != "cn.example" {
				t.Errorf("渠道请求 X-Domain 应与桌面 chatBase 主机同源（cn.example），实际 %q", channelDomainHdr)
			}
			if len(marketHosts) == 0 || marketHosts[0] != "cn.example" {
				t.Errorf("市场列表应走桌面 chatBase（cn.example）而非 billing_base 镜像，实际 hosts=%v", marketHosts)
			}
			if len(marketUAs) == 0 || !strings.Contains(marketUAs[0], "WorkBuddy/5.13.2") || strings.Contains(marketUAs[0], "axios") {
				t.Errorf("市场请求 UA 应为桌面指纹 WorkBuddy/5.13.2 而非 axios：%v", marketUAs)
			}
		}
		if reportCount == 1 {
			ev := reportedEvents[0]
			if ev["action"] != "wechat" || ev["panelAction"] != "success" || ev["panelType"] != "mini_program_card" || ev["id"] != "ch_real_001" {
				t.Errorf("分享成功事件字段不符：%v", ev)
			}
		}
		return out, marketCalls, channelCalls, claimCount
	}

	// 正常全链
	out, mC, cC, clC := runCase(t, false, false, false)
	if out["status"] != "done" || out["claimed"] != true {
		t.Fatalf("全链应完成并领奖，实际 %v", out)
	}
	if mC != 1 || cC != 1 || clC != 1 {
		t.Fatalf("期望 market=1 channel=1 claim=1，实际 m=%d c=%d cl=%d", mC, cC, clC)
	}

	// 市场空：不建渠道、不领奖
	outE, _, cCE, clCE := runCase(t, true, false, false)
	if outE["status"] != "error" || cCE != 0 || clCE != 0 {
		t.Fatalf("市场空时应报错且不建渠道不领奖：out=%v channels=%d claim=%d", outE, cCE, clCE)
	}

	// 渠道回包缺 share_code/link：不上报不领奖（reportCount 内嵌为 0 才能通过 claimCount==0 间接验证）
	outB, _, _, clCB := runCase(t, false, true, false)
	if outB["status"] != "error" || clCB != 0 {
		t.Fatalf("渠道要素不全时应报错不领奖：%v", outB)
	}

	// 上报成功但进度始终 0/1：必须 awaiting_progress 且 0 次领奖（未确认达标绝不领奖）
	outP, _, _, clCP := runCase(t, false, false, true)
	if outP["status"] != "awaiting_progress" || clCP != 0 {
		t.Fatalf("进度未达标时不得领奖：%v claim=%d", outP, clCP)
	}
}
