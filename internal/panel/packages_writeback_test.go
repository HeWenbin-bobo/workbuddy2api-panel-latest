package panel

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// TestPackagesWritebackExpiryBuckets 上游 issue #450 问题一：/panel/api/packages 拉到
// 上游真实包后顺手纠回池内到期桶（CN 个人号），同时验证：
// ① 不覆写池内 e.credits；
// ② 查询失败的账号不动旧桶；
// ③ global 号跳过写回（防 CN 分页 body 解空误清 global 桶）。
func TestPackagesWritebackExpiryBuckets(t *testing.T) {
	now := time.Now()
	day1 := now.Add(2 * 24 * time.Hour)
	day2 := now.Add(5 * 24 * time.Hour)
	up := &upstream.Client{
		HTTP: &http.Client{Transport: fakeRoundTripper(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Authorization") == "Bearer bad-at" {
				return &http.Response{StatusCode: 500, Header: http.Header{"Content-Type": []string{"application/json"}},
					Body: io.NopCloser(strings.NewReader(`{"code":500,"msg":"boom"}`))}, nil
			}
			body := `{"code":0,"data":{"Response":{"Data":{"Accounts":[` +
				`{"PackageName":"p1","CapacityRemain":8,"CapacitySize":8,"DeductionEndTime":` + strconv.FormatInt(day1.UnixMilli(), 10) + `,"CapacityUnit":"credit"},` +
				`{"PackageName":"p2","CapacityRemain":10,"CapacitySize":10,"DeductionEndTime":` + strconv.FormatInt(day2.UnixMilli(), 10) + `,"CapacityUnit":"credit"}` +
				`]}}}}`
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(body))}, nil
		})},
		ChatBaseCN: "https://cn.example", BillingBaseCN: "https://cn.example",
		ChatBaseGlobal: "https://gl.example", BillingBaseGlobal: "https://gl.example",
	}

	p := pool.New("")
	oldDay := now.Add(10 * 24 * time.Hour)
	for _, uid := range []string{"u-ok", "u-fail"} {
		p.Add(&auth.Auth{UID: uid, AccessToken: map[string]string{"u-ok": "ok-at", "u-fail": "bad-at"}[uid], ExpiresAt: 9999999999, Domain: "www.workbuddy.cn"})
		p.SetCreditsSnapshot(uid, pool.CreditsSnapshot{
			Remain: 500, Total: 500,
			ExpiryBuckets: []pool.ExpiryBucket{{Date: oldDay.Format("2006-01-02"), ExpireAt: oldDay, Remain: 500}},
		})
	}
	g := &auth.Auth{UID: "u-gl", AccessToken: "gl-at", ExpiresAt: 9999999999, Domain: "www.workbuddy.ai"}
	if _, err := auth.BackfillRealmFor(g, "global"); err != nil {
		t.Fatal(err)
	}
	p.Add(g)
	p.SetCreditsSnapshot("u-gl", pool.CreditsSnapshot{
		Remain: 777, Total: 800,
		ExpiryBuckets: []pool.ExpiryBucket{{Date: oldDay.Format("2006-01-02"), ExpireAt: oldDay, Remain: 300}},
	})

	pn := New(Config{Version: "test", APIKey: "k", Pool: p, Upstream: up})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/panel/api/packages?refresh=1", nil)
	req.Header.Set("Authorization", "Bearer k")
	pn.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("packages status=%d body=%s", rec.Code, rec.Body.String())
	}

	okSt, _ := p.Status("u-ok")
	if len(okSt.CreditsExpiryBuckets) != 2 || okSt.CreditsExpiryBuckets[0].Remain != 8 || okSt.CreditsExpiryBuckets[1].Remain != 10 {
		t.Fatalf("u-ok 到期桶未被真实包纠回: %+v", okSt.CreditsExpiryBuckets)
	}
	if okSt.Credits != 500 {
		t.Fatalf("回写不得改动池内 credits，实得 %d want 500", okSt.Credits)
	}
	if okSt.CreditsUpdatedAt.IsZero() {
		t.Fatal("u-ok CreditsUpdatedAt 应更新")
	}

	failSt, _ := p.Status("u-fail")
	if len(failSt.CreditsExpiryBuckets) != 1 || failSt.CreditsExpiryBuckets[0].Remain != 500 {
		t.Fatalf("查询失败的账号旧桶被动了: %+v", failSt.CreditsExpiryBuckets)
	}

	glSt, _ := p.Status("u-gl")
	if len(glSt.CreditsExpiryBuckets) != 1 || glSt.CreditsExpiryBuckets[0].Remain != 300 {
		t.Fatalf("global 号不应按 CN 分页包写回桶: %+v", glSt.CreditsExpiryBuckets)
	}
}
