package upstream

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

func noSleepMiora(t *testing.T) {
	orig := sleepMioraPoll
	sleepMioraPoll = func(ctx context.Context, d time.Duration) error { return ctx.Err() }
	t.Cleanup(func() { sleepMioraPoll = orig })
}

// R4-A7 场景 1：batch-get 持续 401 且 refresh 失败（上游 token 失效）——已提交在跑的计费任务不能被网关主动 cancel 杀掉。
func TestMioraPoll401DoesNotCancelRunningTask(t *testing.T) {
	noSleepMiora(t)
	var batchCalls, cancelCalls, refreshCalls atomic.Int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		p := r.URL.Path
		switch {
		case p == "/miora/v1/tasks/batch-get":
			batchCalls.Add(1)
			return jsonResp(http.StatusUnauthorized, `{"code":401,"error_code":"UNAUTHENTICATED","message":"token expired"}`), nil
		case p == "/miora/v1/tasks/task-poll-1/cancel":
			cancelCalls.Add(1)
			return jsonResp(200, `{"code":0,"data":{}}`), nil
		case p == "/v2/plugin/auth/token/refresh":
			refreshCalls.Add(1)
			return jsonResp(500, `{"code":10001,"msg":"upstream transient refresh error"}`), nil
		}
		return jsonResp(200, `{"code":0,"data":{}}`), nil
	})
	a := &auth.Auth{UID: "m-u1", AccessToken: "at-old", RefreshToken: "rt-old",
		ExpiresAt: time.Now().Add(-time.Hour).Unix(), Domain: "www.codebuddy.cn"}
	task, err := c.MioraPollTask(context.Background(), a, "task-poll-1", nil, 10*time.Second)
	_ = task
	if err == nil {
		t.Fatal("持续 401 应返回错误")
	}
	var tf *MioraTaskFailure
	if !errors.As(err, &tf) || !tf.Submitted {
		t.Fatalf("轮询鉴权失败应返回 Submitted=true 的 MioraTaskFailure（防上层换号重提），实际 %T: %v", err, err)
	}
	if got := cancelCalls.Load(); got != 0 {
		t.Fatalf("轮询 401 鉴权失败绝不该取消上游可能正在跑且已计费的付费任务，cancel 被调用 %d 次", got)
	}
}

// R4-A7 场景 2：batch-get 首遇 401 → 单次强制 refresh 换新 AT → 下一轮带新 AT 查到 succeeded。
func TestMioraPoll401RefreshesTokenOnceAndRecovers(t *testing.T) {
	noSleepMiora(t)
	var refreshCalls, cancelCalls, batchWithNewAT atomic.Int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		p := r.URL.Path
		switch {
		case strings.HasSuffix(p, "/plugin/auth/token/refresh"):
			refreshCalls.Add(1)
			return jsonResp(200, `{"code":0,"data":{"accessToken":"at-fresh-new","refreshToken":"rt-new-2","expiresIn":7200}}`), nil
		case p == "/miora/v1/tasks/batch-get":
			if r.Header.Get("Authorization") == "Bearer at-fresh-new" {
				batchWithNewAT.Add(1)
				return jsonResp(200, `{"code":0,"data":{"tasks":[{"task_id":"task-poll-2","status":"succeeded","artifacts":[{"url":"https://cos.tj-global.qq.com/x.png"}]}]}}`), nil
			}
			return jsonResp(http.StatusUnauthorized, `{"code":401,"error_code":"UNAUTHENTICATED","message":"token expired"}`), nil
		case p == "/miora/v1/tasks/task-poll-2/cancel":
			cancelCalls.Add(1)
			return jsonResp(200, `{"code":0,"data":{}}`), nil
		}
		return jsonResp(200, `{"code":0,"data":{}}`), nil
	})
	a := &auth.Auth{UID: "m-u2", AccessToken: "at-old", RefreshToken: "rt-old",
		ExpiresAt: time.Now().Add(2 * time.Hour).Unix(), Domain: "www.codebuddy.cn"} // AT 未到期但上游判 401：需强制刷新
	task, err := c.MioraPollTask(context.Background(), a, "task-poll-2", nil, 10*time.Second)
	if err != nil {
		t.Fatalf("refresh 换 AT 后应恢复查询成功，实际 err=%v", err)
	}
	if !task.Succeeded() {
		t.Fatalf("任务应为 succeeded，实际 %+v", task)
	}
	if refreshCalls.Load() != 1 || batchWithNewAT.Load() == 0 || cancelCalls.Load() != 0 {
		t.Fatalf("期望 refresh=1、带新 AT 查询>0、cancel=0，实际 refresh=%d newAT=%d cancel=%d",
			refreshCalls.Load(), batchWithNewAT.Load(), cancelCalls.Load())
	}
}

func TestMioraQueryVideoTaskRetriesTransientFailureOnceWithoutCancel(t *testing.T) {
	noSleepMiora(t)
	var calls, cancelCalls atomic.Int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/miora/v1/tasks/batch-get":
			if calls.Add(1) == 1 {
				return jsonResp(503, `{"code":503,"message":"temporary upstream busy"}`), nil
			}
			return jsonResp(200, `{"code":0,"data":{"tasks":[{"task_id":"task-query-1","status":"succeeded","artifacts":[{"url":"https://cos.tj-global.qq.com/x.png"}]}]}}`), nil
		case "/miora/v1/tasks/task-query-1/cancel":
			cancelCalls.Add(1)
			return jsonResp(200, `{"code":0,"data":{}}`), nil
		}
		return jsonResp(200, `{"code":0,"data":{}}`), nil
	})
	a := &auth.Auth{UID: "m-query", AccessToken: "at", ExpiresAt: time.Now().Add(time.Hour).Unix(), Domain: "www.codebuddy.cn"}
	state, _, err := c.MioraQueryVideoTask(context.Background(), a, "task-query-1")
	if err != nil || state.Status != "succeeded" || calls.Load() != 2 || cancelCalls.Load() != 0 {
		t.Fatalf("普通查询应同账号原地重试一次并恢复，state=%+v calls=%d cancel=%d err=%v", state, calls.Load(), cancelCalls.Load(), err)
	}
}

func TestMioraQueryVideoTaskDoesNotRetryNonTransientRejection(t *testing.T) {
	noSleepMiora(t)
	var calls atomic.Int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return jsonResp(http.StatusBadRequest, `{"error_code":"INVALID_ARGUMENT","message":"bad size"}`), nil
	})
	a := &auth.Auth{UID: "m-query-2", AccessToken: "at", ExpiresAt: time.Now().Add(time.Hour).Unix(), Domain: "www.codebuddy.cn"}
	_, _, err := c.MioraQueryVideoTask(context.Background(), a, "task-query-2")
	if err == nil || calls.Load() != 1 {
		t.Fatalf("非瞬时 4xx 必须原样失败且不重试，calls=%d err=%v", calls.Load(), err)
	}
}
func TestMioraPollNonTransient4xxStopsWithoutCancel(t *testing.T) {
	noSleepMiora(t)
	var batchCalls, cancelCalls atomic.Int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/miora/v1/tasks/batch-get" {
			batchCalls.Add(1)
			return jsonResp(http.StatusBadRequest, `{"error_code":"INVALID_ARGUMENT","message":"bad size"}`), nil
		}
		if r.URL.Path == "/miora/v1/tasks/task-poll-3/cancel" {
			cancelCalls.Add(1)
			return jsonResp(200, `{"code":0,"data":{}}`), nil
		}
		return jsonResp(200, `{"code":0,"data":{}}`), nil
	})
	a := &auth.Auth{UID: "m-u3", AccessToken: "at-old", RefreshToken: "rt-old",
		ExpiresAt: time.Now().Add(time.Hour).Unix(), Domain: "www.codebuddy.cn"}
	_, err := c.MioraPollTask(context.Background(), a, "task-poll-3", nil, 10*time.Second)
	var tf *MioraTaskFailure
	if !errors.As(err, &tf) || !tf.Submitted {
		t.Fatalf("非瞬时 4xx 应返回 Submitted=true 的 MioraTaskFailure，实际 %v", err)
	}
	if batchCalls.Load() != 1 {
		t.Fatalf("非瞬时 4xx 不应空重试 5 次，batch-get 调用 %d 次（期望 1 次）", batchCalls.Load())
	}
	if cancelCalls.Load() != 0 {
		t.Fatalf("非瞬时 4xx 查询失败不应取消上游在跑任务，cancel 调用 %d 次", cancelCalls.Load())
	}
}
