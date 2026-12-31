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

func jsonRespPanel(code int, body string) *http.Response {
	return &http.Response{
		StatusCode: code,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

// taskAcceptAll / accountTaskAccept 必须解析上游 data.results 逐项回执：外层 code:0 但部分码 status=error
// 时不能报「接受 3 个、failed 空」假绿。data 无 results 时保持旧行为全计成功。
func TestTaskAcceptAllHonorsItemResults(t *testing.T) {
	modeResults := true
	up := &upstream.Client{
		HTTP: &http.Client{Transport: fakeRoundTripper(func(r *http.Request) (*http.Response, error) {
			p := r.URL.Path
			if p == "/v2/activity/growth/tasks" && r.Method == http.MethodGet {
				if r.Header.Get("X-Client-Platform") == "miniprogram" {
					return jsonRespPanel(200, `{"code":0,"data":{"tasks":[]}}`), nil
				}
				return jsonRespPanel(200, `{"code":0,"data":{"tasks":[
					{"task_code":"t1","accept_status":"not_accepted","target":1,"current":0},
					{"task_code":"t2","accept_status":"not_accepted","target":1,"current":0},
					{"task_code":"t3","accept_status":"not_accepted","target":1,"current":0}
				]}}`), nil
			}
			if strings.HasSuffix(p, "/tasks/accept") {
				if modeResults {
					return jsonRespPanel(200, `{"code":0,"data":{"results":[
						{"task_code":"t1","status":"accepted"},
						{"task_code":"t2","status":"error","message":"prerequisite not met"},
						{"task_code":"t3","status":"already_accepted"}
					]}}`), nil
				}
				return jsonRespPanel(200, `{"code":0,"msg":"OK","data":{}}`), nil
			}
			return jsonRespPanel(200, `{"code":0,"data":{}}`), nil
		})},
		ChatBaseCN: "https://cn.example", BillingBaseCN: "https://cn.example", WebBaseCN: "https://cn.example",
	}
	p := pool.New("")
	p.Add(&auth.Auth{UID: "u1", AccessToken: "at", RefreshToken: "rt", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"})
	pn := New(Config{Version: "test", APIKey: "k", Pool: p, Upstream: up})

	rec := httptest.NewRecorder()
	reqA := httptest.NewRequest("POST", "/panel/api/accounts/u1/tasks/accept_all", strings.NewReader(`{}`))
	reqA.Header.Set("Authorization", "Bearer k")
	pn.ServeHTTP(rec, reqA)
	if rec.Code != 200 {
		t.Fatalf("accept_all status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out struct {
		Accepted int      `json:"accepted"`
		Failed   []string `json:"failed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("bad json: %v body=%s", err, rec.Body.String())
	}
	// t1 accepted + t3 already_accepted = 2；t2 被拒必须进 failed
	if out.Accepted != 2 || len(out.Failed) != 1 || out.Failed[0] != "t2" {
		t.Fatalf("逐项回执分类错误（假绿计数）：accepted=%d want 2, failed=%v want [t2]（完整 body=%s）", out.Accepted, out.Failed, rec.Body.String())
	}

	// 无 results 数组的兼容旧响应仍全计成功
	modeResults = false
	rec2 := httptest.NewRecorder()
	reqA2 := httptest.NewRequest("POST", "/panel/api/accounts/u1/tasks/accept_all", strings.NewReader(`{}`))
	reqA2.Header.Set("Authorization", "Bearer k")
	pn.ServeHTTP(rec2, reqA2)
	var out2 struct {
		Accepted int      `json:"accepted"`
		Failed   []string `json:"failed"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &out2)
	if out2.Accepted != 3 || len(out2.Failed) != 0 {
		t.Fatalf("无 results 兼容分支应全计成功 3，实际 %+v rec2.code=%d body=%s", out2, rec2.Code, rec2.Body.String())
	}
}

// tasksweep 批量 accept 失败原先只打 WARN 却返回 err=nil，导致摘要「接受 0 · 出错 0」假绿。
func TestTaskSweepReportsAcceptFailureHonestly(t *testing.T) {
	up := &upstream.Client{
		HTTP: &http.Client{Transport: fakeRoundTripper(func(r *http.Request) (*http.Response, error) {
			p := r.URL.Path
			if p == "/v2/activity/growth/tasks" && r.Method == http.MethodGet {
				if r.Header.Get("X-Client-Platform") == "miniprogram" {
					return jsonRespPanel(200, `{"code":0,"data":{"tasks":[]}}`), nil
				}
				return jsonRespPanel(200, `{"code":0,"data":{"tasks":[{"task_code":"poison_task","accept_status":"not_accepted","target":3,"current":0}]}}`), nil
			}
			if strings.HasSuffix(p, "/tasks/accept") {
				return jsonRespPanel(400, `{"code":10001,"msg":"task prerequisite not met"}`), nil
			}
			return jsonRespPanel(200, `{"code":0,"data":{"tasks":[]}}`), nil
		})},
		ChatBaseCN: "https://cn.example", BillingBaseCN: "https://cn.example", WebBaseCN: "https://cn.example",
	}
	p := pool.New("")
	p.Add(&auth.Auth{UID: "u1", AccessToken: "at", RefreshToken: "rt", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"})
	pn := New(Config{Version: "test", APIKey: "k", Pool: p, Upstream: up})
	_, summary := pn.RunTaskSweepNow()
	if !strings.Contains(summary, "接受 0") || strings.Contains(summary, "出错 0") {
		t.Fatalf("accept 全部失败时清扫摘要必须如实计入出错（不能出错 0 假绿），实际：%s", summary)
	}
}

// 单任务「一键完成」（POST /tasks/auto）对未 accept 的非 MP 任务必须先补 accept 再上报行为事件：
// 上游只对已接取任务累计进度，不 accept 直接报事件永远 0/5 落 awaiting_progress。
func TestSingleAutoTaskAcceptsNotAcceptedBeforeReport(t *testing.T) {
	oldGap, oldPoll := reportGap, claimPollGap
	reportGap = 0
	claimPollGap = 5 * time.Millisecond
	t.Cleanup(func() { reportGap, claimPollGap = oldGap, oldPoll })

	var mu sync.Mutex
	acceptedState := false
	current := int64(0)
	claimed := false
	events := []string{}

	taskJSON := func() string {
		return fmt.Sprintf(`{"task_code":"chat_5","accept_status":%q,"target":5,"current":%d,"status":%q}`,
			map[bool]string{true: "accepted", false: "not_accepted"}[acceptedState], current,
			map[bool]string{true: "completed", false: "accepted"}[claimed || current >= 5])
	}

	up := &upstream.Client{
		HTTP: &http.Client{Transport: fakeRoundTripper(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			defer mu.Unlock()
			p := r.URL.Path
			switch {
			case strings.HasSuffix(p, "/v2/activity/growth/tasks/accept"):
				acceptedState = true
				events = append(events, "accept")
				return jsonRespPanel(200, `{"code":0,"data":{"results":[{"task_code":"chat_5","status":"accepted"}]}}`), nil
			case p == "/v2/report":
				events = append(events, "report")
				if acceptedState {
					current++ // 上游只对已接取任务累计进度
				}
				return jsonRespPanel(200, `{"code":0,"data":{}}`), nil
			case strings.HasSuffix(p, "/activity/growth/tasks/chat_5/claim"):
				claimed = true
				return jsonRespPanel(200, `{"code":0,"data":{"credit":100,"energy":5}}`), nil
			case strings.HasSuffix(p, "/v2/activity/growth/tasks"):
				return jsonRespPanel(200, `{"code":0,"data":{"tasks":[`+taskJSON()+`]}}`), nil
			}
			return jsonRespPanel(200, `{"code":0,"data":{}}`), nil
		})},
		ChatBaseCN: "https://cn.example", BillingBaseCN: "https://cn.example", WebBaseCN: "https://cn.example",
	}
	p := pool.New("")
	p.Add(&auth.Auth{UID: "u1", AccessToken: "at", RefreshToken: "rt", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"})
	pn := New(Config{Version: "test", APIKey: "k", Pool: p, Upstream: up})

	rec := httptest.NewRecorder()
	reqB := httptest.NewRequest("POST", "/panel/api/accounts/u1/tasks/auto", strings.NewReader(`{"task_code":"chat_5"}`))
	reqB.Header.Set("Authorization", "Bearer k")
	pn.ServeHTTP(rec, reqB)
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	mu.Lock()
	evCopy := append([]string(nil), events...)
	mu.Unlock()
	if out["status"] != "done" || out["claimed"] != true {
		t.Fatalf("未 accept 的 chat_5 单点一键完成应补 accept 后达标领奖，实际 status=%v message=%v events=%v", out["status"], out["message"], evCopy)
	}
	if len(evCopy) == 0 || evCopy[0] != "accept" {
		t.Fatalf("第一次行为上报之前必须先发出 accept，实际事件序列=%v", evCopy)
	}
}
