// media_restrict_slot_test.go 媒体与非 chat 端点的 11140 连坐保护 + 在途名额接入回归。
//
// 背景（上游 issue #467 / PR #468 实测事故，本仓同构存在）：
//   - 出图 / 出视频循环只调 applyErrorPolicy 换号、不调 noteRestriction，也不查 11140 域级暂停：
//     一个请求连换 3 个号把号送进 11140，连坐门 h.restrict 计不上数，永不触发域暂停。
//   - 非 chat 端点（search / audio / embeddings / 3D 等）同样只 applyErrorPolicy 换号。
//   - 所有媒体路径不占 Pool.Acquire 名额，max_in_flight 对出图/出视频形同虚设（实测峰值在途 108）。
package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
)

const mediaRestrict11140Body = `{"code":11140,"msg":"request illegal","displayMsg":{"zh":"账号存在异常行为，已被限制使用"},"requestId":"req11140abc"}`

func mediaRestrictPool(n int) *pool.Pool {
	auths := make([]*auth.Auth, 0, n)
	for i := 0; i < n; i++ {
		auths = append(auths, &auth.Auth{
			UID: fmt.Sprintf("mrc%d", i), AccessToken: "at-mrc", ExpiresAt: 9999999999,
			Domain: "www.codebuddy.cn",
		})
	}
	return testPoolWith(auths...)
}

func countDisabledForRealm(p *pool.Pool, realm string) int {
	_, _, _, disabled, _ := p.CountsDetailedForRealm(realm)
	return disabled
}

func TestMedia11140StopsRotationAndTriggersHold(t *testing.T) {
	cases := []struct {
		name       string
		reqPath    string
		reqBody    string
		upPath     string
		mioraOn    bool
		wantStatus int
	}{
		{"legacy_images", "/v1/images/generations", `{"model":"cn:hunyuan-image-alpha","prompt":"x"}`, "/v2/images/generations", false, 403},
		{"legacy_videos", "/v1/videos/generations", `{"model":"cn:kling-video-v3","prompt":"x","seconds":4}`, "/v2/videos/generations", false, 403},
		{"miora_images", "/v1/images/generations", `{"model":"cn:hy-image-3.5-official","prompt":"x"}`, "/miora/v1/tasks", true, 403},
		{"miora_videos", "/v1/videos/generations", `{"model":"cn:minimax-h3","prompt":"x","seconds":4}`, "/miora/v1/tasks", true, 403},
		{"search", "/v1/search", `{"query":"hello","max_results":3}`, "/agenttool/v1/search", false, 403},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &mioraSrvFake{onCall: func(c mioraSrvCall) (int, string) {
				if c.Path == tc.upPath {
					return 403, mediaRestrict11140Body
				}
				return 200, mioraSrvCapabilitiesJSON
			}}
			p := mediaRestrictPool(4)
			h := NewHandler(Config{Pool: p, Upstream: f.client(), RestrictionHold: time.Minute, MaxRotate: 3})
			h.SetMioraMedia(tc.mioraOn, "", "", 30)
			p.SetRealmHold(h.HoldsActive)

			post := func() *httptest.ResponseRecorder {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest("POST", tc.reqPath, strings.NewReader(tc.reqBody)))
				return rec
			}

			rec1 := post()
			if got := f.count(tc.upPath); got != 1 {
				t.Fatalf("第 1 个请求命中 11140 后不应换号连撞：上游调用次数=%d，期望 1；resp=%s", got, rec1.Body.String())
			}
			// 只禁用当前 1 个号，其余号不应被拖下水。
			if got := countDisabledForRealm(p, "cn"); got != 1 {
				t.Fatalf("第 1 个请求后禁用号数=%d，期望 1", got)
			}
			if d := h.restrict.remaining("cn"); d > 0 {
				t.Fatalf("单号 11140 不应立即触发域暂停（阈值 max(2, n/10)>=2）, remaining=%v", d)
			}

			// 第 2 个请求选中另一个号再撞 11140 → 域内第 2 个不同账号命中，触发连坐暂停。
			_ = post()
			if d := h.restrict.remaining("cn"); d <= 0 {
				t.Fatalf("域内第 2 个不同账号命中 11140 后应触发连坐暂停，实际 remaining=%v", d)
			}
			beforeCalls := f.count(tc.upPath)

			// 第 3 个请求：连坐暂停生效，不得再打上游。
			rec3 := post()
			if rec3.Code != http.StatusServiceUnavailable {
				t.Fatalf("域暂停期应快速失败 503，实际 %d body=%s", rec3.Code, rec3.Body.String())
			}
			if got := f.count(tc.upPath); got != beforeCalls {
				t.Fatalf("域暂停期仍向媒体上游派单：before=%d after=%d", beforeCalls, got)
			}
		})
	}
}

func TestMedia11140HonorsRestrictHoldSwitchOff(t *testing.T) {
	// 关掉 11140 域暂停开关后：「命中即停手」仍然生效（止损），但不做整域暂停。
	f := &mioraSrvFake{onCall: func(c mioraSrvCall) (int, string) {
		if c.Path == "/v2/images/generations" {
			return 403, mediaRestrict11140Body
		}
		return 200, imageOK
	}}
	p := mediaRestrictPool(3)
	h := NewHandler(Config{Pool: p, Upstream: f.client(), RestrictionHold: time.Minute, MaxRotate: 3})
	h.SetHolds(true, false, time.Minute)
	h.SetMioraMedia(false, "", "", 0)
	p.SetRealmHold(h.HoldsActive)

	for i := 1; i <= 3; i++ {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/images/generations",
			strings.NewReader(`{"model":"cn:hunyuan-image-alpha","prompt":"x"}`)))
		if got := f.count("/v2/images/generations"); got != i {
			t.Fatalf("开关关闭时第 %d 个请求也必须就地停手（累计上游调用应为 %d），实际 %d", i, i, got)
		}
		if dCnt := countDisabledForRealm(p, "cn"); dCnt != i {
			t.Fatalf("第 %d 个请求后累计禁用号应为 %d（每请求仅换 0 次号），实际 %d", i, i, dCnt)
		}
	}
	if d := h.restrict.remaining("cn"); d != 0 {
		t.Fatalf("开关关闭时不应触发域暂停，remaining=%v", d)
	}
}

func TestMedia11140DoesNotStopOnSoftRate429(t *testing.T) {
	// 普通 429 软限流（6004）不应被 noteRestriction 当成 11140 停手：仍允许换号。
	f := &mioraSrvFake{onCall: func(c mioraSrvCall) (int, string) {
		if c.Path == "/v2/images/generations" {
			return 429, `{"code":6004,"msg":"rate limit exceeded, reset at 23:59:59"}`
		}
		return 200, imageOK
	}}
	p := mediaRestrictPool(3)
	h := NewHandler(Config{Pool: p, Upstream: f.client(), RestrictionHold: time.Minute})
	h.SetMioraMedia(false, "", "", 0)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/images/generations",
		strings.NewReader(`{"model":"cn:hunyuan-image-alpha","prompt":"x"}`)))
	if got := f.count("/v2/images/generations"); got != 3 {
		t.Fatalf("普通 429 软限流应照常换号（期望 3 次），实际 %d", got)
	}
	if d := h.restrict.remaining("cn"); d != 0 {
		t.Fatalf("软限流不应触发 11140 域暂停，remaining=%v", d)
	}
}

func TestMediaInFlightSlotsEnforced(t *testing.T) {
	t.Run("legacy_images_peak_one", func(t *testing.T) {
		var active, peak atomic.Int32
		f := &mioraSrvFake{onCall: func(c mioraSrvCall) (int, string) {
			if c.Path == "/v2/images/generations" {
				cur := active.Add(1)
				for {
					pk := peak.Load()
					if cur <= pk || peak.CompareAndSwap(pk, cur) {
						break
					}
				}
				time.Sleep(80 * time.Millisecond)
				active.Add(-1)
				return 200, imageOK
			}
			return 200, imageOK
		}}
		p := mediaRestrictPool(1)
		p.SetMaxInFlight(1)
		oldCap := busyWaitCap
		busyWaitCap = 2 * time.Second
		defer func() { busyWaitCap = oldCap }()

		h := NewHandler(Config{Pool: p, Upstream: f.client()})
		h.SetMioraMedia(false, "", "", 0)

		var wg sync.WaitGroup
		codes := make([]int, 5)
		for i := 0; i < 5; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/images/generations",
					strings.NewReader(`{"model":"cn:hunyuan-image-alpha","prompt":"x"}`)))
				codes[idx] = rec.Code
			}(i)
		}
		wg.Wait()
		for i, c := range codes {
			if c != 200 {
				t.Fatalf("请求 %d 状态码=%d，期望排队后全部 200", i, c)
			}
		}
		if pk := peak.Load(); pk != 1 {
			t.Fatalf("max_in_flight=1 时出图并发峰值应为 1，实际峰值=%d", pk)
		}
	})

	t.Run("miora_images_peak_one", func(t *testing.T) {
		var active, peak atomic.Int32
		f := &mioraSrvFake{onCall: func(c mioraSrvCall) (int, string) {
			if c.Path == "/miora/v1/tasks" {
				cur := active.Add(1)
				for {
					pk := peak.Load()
					if cur <= pk || peak.CompareAndSwap(pk, cur) {
						break
					}
				}
				time.Sleep(60 * time.Millisecond)
				active.Add(-1)
				return 200, `{"code":0,"data":{"task_id":"mmt_slot_1","status":"succeeded","progress":100,"artifacts":[{"kind":"image","url":"https://cos.example/s.png"}],"billing":{"actual_credit":"1.5"}}}`
			}
			return 200, mioraSrvCapabilitiesJSON
		}}
		p := mediaRestrictPool(1)
		p.SetMaxInFlight(1)
		oldCap := busyWaitCap
		busyWaitCap = 2 * time.Second
		defer func() { busyWaitCap = oldCap }()
		h := NewHandler(Config{Pool: p, Upstream: f.client()})
		h.SetMioraMedia(true, "", "", 30)

		var wg sync.WaitGroup
		codes := make([]int, 4)
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/images/generations",
					strings.NewReader(`{"model":"cn:hy-image-3.5-official","prompt":"x"}`)))
				codes[idx] = rec.Code
			}(i)
		}
		wg.Wait()
		for i, c := range codes {
			if c != 200 {
				t.Fatalf("miora 请求 %d 状态码=%d，期望排队后全部 200", i, c)
			}
		}
		if pk := peak.Load(); pk != 1 {
			t.Fatalf("miora 出图 max_in_flight=1 时并发峰值应为 1，实际峰值=%d", pk)
		}
	})
}

func TestMediaInFlightExhaustedReturns429Busy(t *testing.T) {
	f := &mioraSrvFake{onCall: func(c mioraSrvCall) (int, string) {
		return 200, imageOK
	}}
	p := mediaRestrictPool(1)
	p.SetMaxInFlight(1)
	oldCap := busyWaitCap
	busyWaitCap = 20 * time.Millisecond
	defer func() { busyWaitCap = oldCap }()

	h := NewHandler(Config{Pool: p, Upstream: f.client()})
	h.SetMioraMedia(false, "", "", 0)

	// 手动占住唯一在途名额，模拟另一个 chat 正在跑。
	if !p.Acquire("mrc0") {
		t.Fatal("预占名额失败")
	}
	defer p.Release("mrc0")

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/images/generations",
		strings.NewReader(`{"model":"cn:hunyuan-image-alpha","prompt":"x"}`)))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("名额占满应回 429 pool_busy，实际 %d body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Fatalf("429 pool_busy 应带 Retry-After 响应头")
	}
	if f.count("/v2/images/generations") != 0 {
		t.Fatalf("名额未抢到时不应发上游请求，实际发了 %d 次", f.count("/v2/images/generations"))
	}
}
