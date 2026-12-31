// billing_global_batch_test.go 国际版「同 PackageCode + 同到期时刻、不同发放批次」
// 不得被归并压成一条（上游 issue #471：签到包每天一批共用 PackageCode 且 DeductionEndTime
// 都是同一天 23:59:59，按 (PackageCode, end) 归并会把 21 批 376 分压成最大的一条 124）。
package upstream

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// globalBatchRow 一条 paid/free 明细夹具；created 用 any 以兼容数字/字符串 CreateTime。
type globalBatchRow struct {
	code    string
	endMs   int64
	remain  float64
	total   float64
	created any // nil = 报文不带 CreateTime
}

func runGlobalBatchSnapshot(t *testing.T, paid, free []globalBatchRow, soon time.Duration) (expiring, earliestRemaining int64, buckets []ExpiryBucket) {
	t.Helper()
	render := func(rows []globalBatchRow) string {
		var parts []string
		for _, r := range rows {
			extra := ""
			switch v := r.created.(type) {
			case nil:
			case string:
				extra = fmt.Sprintf(`,"CreateTime":%q`, v)
			default:
				extra = fmt.Sprintf(`,"CreateTime":%v`, v)
			}
			parts = append(parts, fmt.Sprintf(
				`{"PackageCode":%q,"PackageName":"Check-in Bonus Credits","Status":0,`+
					`"CapacitySize":%.2f,"CapacityRemain":%.2f,"CapacityRemainPrecise":%.2f,`+
					`"CycleCapacitySize":%.2f,"CycleCapacityRemain":%.2f,`+
					`"DeductionEndTime":%d%s}`,
				r.code, r.total, r.remain, r.remain, r.total, r.remain, r.endMs, extra))
		}
		return `{"code":0,"msg":"OK","data":{"Accounts":[` + strings.Join(parts, ",") + `],"TotalCount":` + fmt.Sprint(len(rows)) + `}}`
	}
	var sumRemain, sumTotal float64
	// 去重后按 (endMs, 存在 CreateTime 时的 CreateTime) 合成 summary 总额与剩余。
	type sk struct {
		end int64
		cr  string
	}
	seen := map[sk]globalBatchRow{}
	for _, r := range free {
		k := sk{r.endMs, fmt.Sprint(r.created)}
		if r.created == nil {
			k.cr = ""
		}
		if cur, ok := seen[k]; !ok || r.remain > cur.remain {
			seen[k] = r
		}
	}
	for _, r := range seen {
		sumRemain += r.remain
		sumTotal += r.total
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/get-user-resource-summary"):
			w.Write([]byte(fmt.Sprintf(`{"code":0,"msg":"OK","data":{"Packages":[{"PackageCode":"TCACA_code_053_x","CycleTotalCapacity":"%.2f","CycleRemainCapacity":"%.2f"}]}}`, sumTotal, sumRemain)))
		case strings.HasSuffix(req.URL.Path, "/get-user-resource-free-packages"):
			w.Write([]byte(render(free)))
		case strings.HasSuffix(req.URL.Path, "/get-user-resource-paid-packages"):
			w.Write([]byte(render(paid)))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	c := &Client{HTTP: srv.Client(), BillingBaseGlobal: srv.URL, GlobalEnabled: true}
	_, _, exp, _, earliestRem, bks, err := c.UserResourceSnapshot(globalAuth(), soon)
	if err != nil {
		t.Fatalf("UserResourceSnapshot: %v", err)
	}
	return exp, earliestRem, bks
}

func TestGlobalExpirySameEndSameCodeBatchesSummed(t *testing.T) {
	end := dayAt(1).Add(23*time.Hour + 59*time.Minute + 59*time.Second)
	endMs := end.UnixMilli()
	const code = "TCACA_code_053_x"
	free := []globalBatchRow{
		{code: code, endMs: endMs, remain: 100, total: 30, created: int64(1780000000001)},
		{code: code, endMs: endMs, remain: 150, total: 30, created: "1780000000002"}, // 字符串形态 CreateTime
		{code: code, endMs: endMs, remain: 126, total: 30, created: int64(1780000000003)},
	}
	// 跨端点重复下发：paid 里也有一条 t1 的同批（CreateTime 相同、剩余值略小），仍应去重不双算。
	paid := []globalBatchRow{
		{code: code, endMs: endMs, remain: 80, total: 30, created: int64(1780000000001)},
	}
	exp, earliestRem, buckets := runGlobalBatchSnapshot(t, paid, free, 7*24*time.Hour)
	if len(buckets) != 1 {
		t.Fatalf("同一到期日应只有 1 个按日聚合桶，实际 %d: %+v", len(buckets), buckets)
	}
	if buckets[0].Remain != 376 {
		t.Fatalf("同码同到期不同批次应求和 100+150+126=376（不能被压成最大的一条），实际 Remain=%d", buckets[0].Remain)
	}
	if exp != 376 || earliestRem != 376 {
		t.Fatalf("expiring/earliestRemaining 应与桶一致 = 376，实际 exp=%d earliestRem=%d", exp, earliestRem)
	}

	// 兼容旧报文：缺 CreateTime 时回落 0，保持原有 (PackageCode, end) 去重取最大（issue #200 契约不变）。
	legacyFree := []globalBatchRow{
		{code: code, endMs: endMs, remain: 100, total: 100},
		{code: code, endMs: endMs, remain: 126, total: 126},
	}
	_, _, b2 := runGlobalBatchSnapshot(t, nil, legacyFree, 7*24*time.Hour)
	if len(b2) != 1 || b2[0].Remain != 126 {
		t.Fatalf("缺 CreateTime 时应保持旧去重口径 Remain=126，实际 %+v", b2)
	}
}

// 上游 Error 携带未截断原始体，供 11140「code + 文案」联合判据使用（不再依赖截断格式化后的 Msg）。
func TestUpstreamMediaErrorCarriesRawBody(t *testing.T) {
	longPad := strings.Repeat("x", 400)
	rawBody := `{"code":11140,"msg":"request illegal","pad":"` + longPad + `"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(rawBody))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), ChatBaseCN: srv.URL}
	_, err := c.ImageGenerations(globalAuth(), map[string]any{"model": "hunyuan-image-alpha", "prompt": "x"})
	var ue *Error
	if !errors.As(err, &ue) {
		t.Fatalf("期望 *Error，实际 %v", err)
	}
	if got := ue.RawBody(); !strings.Contains(got, `"code":11140`) || len(got) != len(rawBody) {
		t.Fatalf("RawBody() 应保留完整未截断原始报文，实际 len=%d body=%s", len(got), got)
	}
	if ue.Kind != ErrAccountFault || !IsAccountRestriction(ue.RawBody()) {
		t.Fatalf("应满足 11140 连坐判据：kind=%v isRestr=%v", ue.Kind, IsAccountRestriction(ue.RawBody()))
	}
	// JSON 合法性自检（夹具本身有效）
	_ = json.Valid([]byte(rawBody))
}

// PR #472（上游官方修复）抓出的周期口径边界：归并键加 CreateTime 后 merged 是批次粒度，
// 「单周期码借用 summary 余额」必须按 (码, end) 周期数判定而非批次条数——否则单周期一天发多批时
// 批次数 >1 把借用兜底误关，自报 0 的套餐周期桶直接变空。
func TestGlobalExpirySingleCycleManyBatchesStillBorrowsSummary(t *testing.T) {
	end := dayAt(10)
	endMs := end.UnixMilli()
	rows := []globalBatchRow{
		{code: "PKG-SUB", endMs: endMs, remain: 0, total: 500, created: endMs - 2*86400000},
		{code: "PKG-SUB", endMs: endMs, remain: 0, total: 500, created: endMs - 1*86400000},
	}
	// summary 该码当前周期剩余 45（明细自报 0、summary 有数，借用兜底应触发且只借一次 45）。
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/get-user-resource-summary"):
			_, _ = w.Write([]byte(`{"code":0,"msg":"OK","data":{"Packages":[{"PackageCode":"PKG-SUB","CycleTotalCapacity":"1000","CycleRemainCapacity":"45"}]}}`))
		case strings.HasSuffix(r.URL.Path, "/get-user-resource-free-packages"):
			parts := make([]string, 0, len(rows))
			for _, rr := range rows {
				parts = append(parts, fmt.Sprintf(`{"PackageCode":%q,"Status":0,"CapacityRemain":0,"CycleCapacityRemain":0,"DeductionEndTime":%d,"CreateTime":%d}`, rr.code, rr.endMs, rr.created))
			}
			_, _ = w.Write([]byte(`{"code":0,"msg":"OK","data":{"Accounts":[` + strings.Join(parts, ",") + `],"TotalCount":2}}`))
		default:
			_, _ = w.Write([]byte(`{"code":0,"data":{"Accounts":[],"TotalCount":0}}`))
		}
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), BillingBaseGlobal: srv.URL, GlobalEnabled: true}
	_, _, _, _, _, buckets, err := c.UserResourceSnapshot(globalAuth(), 0)
	if err != nil {
		t.Fatalf("UserResourceSnapshot err: %v", err)
	}
	if len(buckets) != 1 || buckets[0].Remain != 45 {
		t.Fatalf("单周期多批明细自报 0 时应借一次 summary 余额 45，实际 %+v（周期口径被批次数误关）", buckets)
	}
}

// R5-A3：国际版明细响应若带回 summary 之外的升级前残留包码（cc-switch #11134 实案多算 500 今天到期），
// 到期桶与 expiring 只认 summary Packages 白名单内的码，不破坏「到期额度 ⊆ 当前余额」不变量。
func TestGlobalExpiryIgnoresStaleDetailOutsideSummary(t *testing.T) {
	futureMs := time.Now().Add(2 * 24 * time.Hour).UnixMilli()
	summary := `{"code":0,"data":{"Packages":[{"PackageCode":"code_007","CycleTotalCapacity":"3000","CycleRemainCapacity":"2393"}],"IsPaidUser":true}}`
	paid := `{"code":0,"data":{"Accounts":[],"TotalCount":0}}`
	free := `{"code":0,"data":{"Accounts":[` +
		`{"PackageCode":"code_007","PackageName":"Pro","CapacityUnit":"credits","CycleCapacityRemain":"2393","CycleCapacitySize":"3000","DeductionEndTime":` + fmt.Sprint(futureMs) + `},` +
		`{"PackageCode":"code_008","PackageName":"Legacy","CapacityUnit":"credits","CycleCapacityRemain":"500","CycleCapacitySize":"500","DeductionEndTime":` + fmt.Sprint(futureMs) + `}` +
		`],"TotalCount":2}}`
	c := testClient(func(r *http.Request) (*http.Response, error) {
		p := r.URL.Path
		switch {
		case strings.Contains(p, "get-user-resource-summary"):
			return jsonResp(200, summary), nil
		case strings.Contains(p, "get-user-resource-paid-packages"):
			return jsonResp(200, paid), nil
		case strings.Contains(p, "get-user-resource-free-packages"):
			return jsonResp(200, free), nil
		}
		return jsonResp(200, `{"code":0,"data":{}}`), nil
	})
	remain, total, expiring, _, _, _, err := c.globalUserResource(&auth.Auth{UID: "g-whitelist-1", AccessToken: "at", Domain: "www.workbuddy.ai"}, 7*24*time.Hour)
	if err != nil {
		t.Fatalf("globalUserResource err=%v", err)
	}
	// remain 与 total 始终以 summary 为准
	if remain != 2393 || total != 3000 {
		t.Fatalf("summary 权威 remain/total 被改动：remain=%d total=%d want 2393/3000", remain, total)
	}
	// expiring 只算白名单内 code_007 的 2393，绝不把 summary 外残留包 code_008 的 500 算进去（2393+500=2893 或误显 500）
	if expiring != 2393 {
		t.Fatalf("expiring 不应混入 summary 外残留包：got %d want 2393", expiring)
	}
}
