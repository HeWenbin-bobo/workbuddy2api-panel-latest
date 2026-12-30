package upstream

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// TestCNBillingDecimalAndPreciseParsing 上游下发小数与 *Precise 字符串时不再整次解析失败，
// 且小数余量按四舍五入保留（0.47 不再被直接截断成 0）。
func TestCNBillingDecimalAndPreciseParsing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"code":0,"data":{"Response":{"Data":{"TotalCount":"2","Accounts":[`+
			`{"PackageName":"p1","CapacityRemain":"0.6","CapacitySize":100,"CapacityUnit":"credit","DeductionEndTime":1798732799000},`+
			`{"PackageName":"p2","CycleCapacitySize":50,"CycleCapacityRemain":"0","CycleCapacityRemainPrecise":"12.6","CapacityUnit":"credit","CycleEndTime":4102444800}`+
			`]}}}}`)
	}))
	defer srv.Close()
	c := New()
	c.HTTP, c.ChatBaseCN, c.BillingBaseCN = srv.Client(), srv.URL, srv.URL
	a := &auth.Auth{UID: "u-dec", AccessToken: "at", Domain: "www.workbuddy.cn"}

	remain, total, exp, _, _, _, err := c.UserResourceSnapshot(a, 0)
	if err != nil {
		t.Fatalf("小数包解析不应报错: %v", err)
	}
	// p1 remain 0.6→1（size=100），p2 cycle size=50、CycleRemainPrecise=12.6→13 → remain=14, total=150
	if remain != 14 || total != 150 {
		t.Fatalf("remain=%d total=%d want 14/150", remain, total)
	}
	_ = exp

	packs, sumRemain, sumSize, err := c.CreditPackages(a)
	if err != nil || len(packs) != 2 || sumRemain != remain || sumSize != total {
		t.Fatalf("CreditPackages 与 UserResourceSnapshot 口径不一致: packs=%d sum=%d/%d err=%v", len(packs), sumRemain, sumSize, err)
	}
}

// TestCNBillingPaginationCompleteness TotalCount 超过 100 时分页补拉，绝不把第一页部分求和当全量余额。
func TestCNBillingPaginationCompleteness(t *testing.T) {
	var pages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		pn := int(body["PageNumber"].(float64))
		pages = append(pages, fmt.Sprint(pn))
		var sb strings.Builder
		start, end := 0, 100
		if pn == 2 {
			start, end = 100, 120
		}
		for i := start; i < end; i++ {
			if i > start {
				sb.WriteByte(',')
			}
			fmt.Fprintf(&sb, `{"PackageName":"p%d","CapacityRemain":10,"CapacitySize":10,"CapacityUnit":"credit"}`, i)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"code":0,"data":{"Response":{"Data":{"TotalCount":120,"Accounts":[%s]}}}}`, sb.String())
	}))
	defer srv.Close()
	c := New()
	c.HTTP, c.ChatBaseCN, c.BillingBaseCN = srv.Client(), srv.URL, srv.URL
	a := &auth.Auth{UID: "u-page", AccessToken: "at"}
	remain, total, _, _, _, _, err := c.UserResourceSnapshot(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	if remain != 1200 || total != 1200 {
		t.Fatalf("分页未补齐：remain=%d total=%d want 1200/1200（pages=%v）", remain, total, pages)
	}
	if len(pages) != 2 {
		t.Fatalf("应拉取 2 页，实际 pages=%v", pages)
	}
}

// TestEnterpriseResourceFractionalRemain 企业额度先减后取整（limit=1000.5, credit=999.2 → remain≈1）。
func TestEnterpriseResourceFractionalRemain(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"code":0,"data":{"credit":999.2,"limitNum":1000.5}}`)
	}))
	defer srv.Close()
	c := New()
	c.HTTP, c.ChatBaseCN, c.BillingBaseCN = srv.Client(), srv.URL, srv.URL
	// EnterpriseID 非空 → UsesEnterpriseBilling 为 true 走企业端点。
	a := &auth.Auth{UID: "ent-1", AccessToken: "at", EnterpriseID: "ent-123"}
	remain, total, _, _, _, err := c.enterpriseResource(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	_ = err
	if remain != 1 || total != 1001 {
		t.Fatalf("先减后取整失败: remain=%d total=%d want 1/1001（旧实现先取整 used=999 得 remain=2 或 used 整数误差）", remain, total)
	}
}
