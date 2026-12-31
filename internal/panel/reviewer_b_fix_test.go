package panel

import (
	"encoding/json"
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

// B-M1：skill_share 的非幂等建渠道成功后，若上报步骤撞 429 软限流，外层 executeAutoTask
// 绝不能整段重跑 runSkillShare 在同一账号下再建一条真实分享渠道。
func TestSkillShareNoOuterRetryDuplicatesChannelOn429(t *testing.T) {
	oldGap, oldPoll, oldSoft := reportGap, claimPollGap, softRateGap
	reportGap = 0
	claimPollGap = 5 * time.Millisecond
	softRateGap = 0
	t.Cleanup(func() { reportGap, claimPollGap, softRateGap = oldGap, oldPoll, oldSoft })

	var mu sync.Mutex
	channelCalls, reportCalls := 0, 0
	up := &upstream.Client{
		HTTP: &http.Client{Transport: fakeRoundTripper(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			defer mu.Unlock()
			p := r.URL.Path
			switch {
			case strings.HasSuffix(p, "/tasks/accept"):
				return jsonRespPanel(200, `{"code":0,"data":{}}`), nil
			case strings.HasSuffix(p, "/market/skill/list"):
				return jsonRespPanel(200, `{"code":0,"data":{"skills":[{"skill_id":"s1","display_name_zh":"技能1"}]}}`), nil
			case strings.HasSuffix(p, "/asset-shares/c2c/channels"):
				channelCalls++
				return jsonRespPanel(200, `{"code":0,"data":{"channel_id":"ch_once","share_code":"sc_once","ways":[{"share_way":"link","resource_ref":"https://www.workbuddy.cn/s/once"}]}}`), nil
			case p == "/v2/report":
				reportCalls++
				return jsonRespPanel(429, `{"code":6004,"msg":"rate limit"}`), nil
			case strings.HasSuffix(p, "/v2/activity/growth/tasks"):
				return jsonRespPanel(200, `{"code":0,"data":{"tasks":[{"task_code":"skill_share","accept_status":"accepted","target":1,"current":0}]}}`), nil
			}
			return jsonRespPanel(200, `{"code":0,"data":{}}`), nil
		})},
		ChatBaseCN: "https://cn.example", BillingBaseCN: "https://cn.example", WebBaseCN: "https://cn.example",
	}
	p := pool.New("")
	p.Add(&auth.Auth{UID: "u1", AccessToken: "at", RefreshToken: "rt", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"})
	pn := New(Config{Version: "test", APIKey: "k", Pool: p, Upstream: up})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/panel/api/accounts/u1/tasks/auto", strings.NewReader(`{"task_code":"skill_share"}`))
	req.Header.Set("Authorization", "Bearer k")
	pn.ServeHTTP(rec, req)
	mu.Lock()
	defer mu.Unlock()
	if channelCalls != 1 {
		t.Fatalf("非幂等分享渠道绝不能因上报 429 被外层重跑重复创建：channelCalls=%d want 1 (reportCalls=%d body=%s)",
			channelCalls, reportCalls, rec.Body.String())
	}
}

// B-M2：accept results 中把原因写在 status 字段（message 为空）的 task does not require acceptance /
// task already completed 属非失败放行；taskAcceptAll 也不得把已达标任务塞进 accept 请求。
func TestTaskAcceptAllSkipsReachedAndToleratesStatusMessages(t *testing.T) {
	oldBatch := acceptBatchGap
	acceptBatchGap = 0
	t.Cleanup(func() { acceptBatchGap = oldBatch })

	var sentCodes []string
	up := &upstream.Client{
		HTTP: &http.Client{Transport: fakeRoundTripper(func(r *http.Request) (*http.Response, error) {
			p := r.URL.Path
			if p == "/v2/activity/growth/tasks" && r.Method == http.MethodGet {
				if r.Header.Get("X-Client-Platform") == "miniprogram" {
					return jsonRespPanel(200, `{"code":0,"data":{"tasks":[]}}`), nil
				}
				return jsonRespPanel(200, `{"code":0,"data":{"tasks":[
					{"task_code":"t_ok","accept_status":"not_accepted","target":5,"current":0},
					{"task_code":"t_done","accept_status":"not_accepted","target":5,"current":5},
					{"task_code":"t_auto","accept_status":"not_accepted","target":1,"current":0}
				]}}`), nil
			}
			if strings.HasSuffix(p, "/tasks/accept") {
				b, _ := io.ReadAll(r.Body)
				var req struct {
					Codes []string `json:"task_codes"`
				}
				_ = json.Unmarshal(b, &req)
				sentCodes = append(sentCodes, req.Codes...)
				res := []map[string]any{}
				for _, c := range req.Codes {
					switch c {
					case "t_ok":
						res = append(res, map[string]any{"task_code": c, "status": "accepted"})
					case "t_auto":
						res = append(res, map[string]any{"task_code": c, "status": "task does not require acceptance", "message": ""})
					case "t_done":
						res = append(res, map[string]any{"task_code": c, "status": "task already completed", "message": ""})
					}
				}
				outB, _ := json.Marshal(map[string]any{"code": 0, "data": map[string]any{"results": res}})
				return jsonRespPanel(200, string(outB)), nil
			}
			return jsonRespPanel(200, `{"code":0,"data":{}}`), nil
		})},
		ChatBaseCN: "https://cn.example", BillingBaseCN: "https://cn.example", WebBaseCN: "https://cn.example",
	}
	p := pool.New("")
	p.Add(&auth.Auth{UID: "u1", AccessToken: "at", RefreshToken: "rt", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"})
	pn := New(Config{Version: "test", APIKey: "k", Pool: p, Upstream: up})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/panel/api/accounts/u1/tasks/accept_all", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer k")
	pn.ServeHTTP(rec, req)
	var out struct {
		Accepted int      `json:"accepted"`
		Failed   []string `json:"failed"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	for _, c := range sentCodes {
		if c == "t_done" {
			t.Fatalf("已达标任务不应被塞进 accept 请求（增加被拒码概率）：sentCodes=%v", sentCodes)
		}
	}
	if out.Accepted != 2 || len(out.Failed) != 0 {
		t.Fatalf("status 中 does not require acceptance 属成功放行，期望 accepted=2 failed=[]，实际 accepted=%d failed=%v", out.Accepted, out.Failed)
	}
}

// B-L1：手动 /tasks/accept 传全空白码必须 400，不能 200 ok:true。
func TestAccountTaskAcceptRejectsBlankCodes(t *testing.T) {
	up := &upstream.Client{ChatBaseCN: "https://cn.example", BillingBaseCN: "https://cn.example", WebBaseCN: "https://cn.example"}
	p := pool.New("")
	p.Add(&auth.Auth{UID: "u1", AccessToken: "at", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"})
	pn := New(Config{Version: "test", APIKey: "k", Pool: p, Upstream: up})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/panel/api/accounts/u1/tasks/accept", strings.NewReader(`{"task_codes":["","   "]}`))
	req.Header.Set("Authorization", "Bearer k")
	pn.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("全空白 task_codes 应返回 400，实际 %d body=%s", rec.Code, rec.Body.String())
	}
}
