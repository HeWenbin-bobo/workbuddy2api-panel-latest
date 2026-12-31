package upstream

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// TestCNBillingPaginationPage2TransientRetry 首页已复用 retryBillingTransient，但补拉页（第 2~5 页）
// 直接走 billingMeterJSON 没有瞬时重试：一次 502 抖动就让整轮余额/积分包查询失败，
// 本域余额刷新被回退到 2 分钟短退避、面板积分构成整行报错。
func TestCNBillingPaginationPage2TransientRetry(t *testing.T) {
	old := billingRetryDelay
	billingRetryDelay = 0
	defer func() { billingRetryDelay = old }()

	var page2Calls atomic.Int32
	var pagesSeen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		pn := int(body["PageNumber"].(float64))
		pagesSeen = append(pagesSeen, fmt.Sprint(pn))
		if pn == 2 && page2Calls.Add(1) <= 2 {
			w.WriteHeader(http.StatusBadGateway)
			fmt.Fprint(w, "bad gateway")
			return
		}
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
	a := &auth.Auth{UID: "u-page2", AccessToken: "at"}

	remain, total, _, _, _, _, err := c.UserResourceSnapshot(a, 0)
	if err != nil {
		t.Fatalf("补拉页瞬时 502 应被重试自愈，实际失败: %v（pages=%v, page2Calls=%d）", err, pagesSeen, page2Calls.Load())
	}
	if remain != 1200 || total != 1200 {
		t.Fatalf("分页求和不完整: remain=%d total=%d want 1200/1200", remain, total)
	}
	if got := page2Calls.Load(); got != 3 {
		t.Fatalf("第 2 页应请求 3 次（2 次 502 + 1 次成功），实际 %d 次（pages=%v）", got, pagesSeen)
	}
}

// TestCNBillingPaginationPage2HardFailureStillErrors 补拉页非瞬时错误（或持续 5xx 超上限）必须
// 照旧报错并丢弃整轮结果：绝不把只含首页的部分包求和当全量余额、也不写回不完整到期桶。
func TestCNBillingPaginationPage2HardFailureStillErrors(t *testing.T) {
	old := billingRetryDelay
	billingRetryDelay = 0
	defer func() { billingRetryDelay = old }()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		pn := int(body["PageNumber"].(float64))
		if pn == 2 {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"code":12153,"msg":"offline user session"}`)
			return
		}
		rows := strings.Repeat(`{"PackageName":"p","CapacityRemain":10,"CapacitySize":10,"CapacityUnit":"credit"},`, 100)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"code":0,"data":{"Response":{"Data":{"TotalCount":120,"Accounts":[%s]}}}}`, strings.TrimSuffix(rows, ","))
	}))
	defer srv.Close()
	c := New()
	c.HTTP, c.ChatBaseCN, c.BillingBaseCN = srv.Client(), srv.URL, srv.URL
	a := &auth.Auth{UID: "u-page2-hard", AccessToken: "at"}

	remain, total, _, _, _, _, err := c.UserResourceSnapshot(a, 0)
	if err == nil {
		t.Fatalf("补拉页硬失败必须报错，却返回成功 remain=%d total=%d（部分求和被当全量）", remain, total)
	}
	if remain != 0 || total != 0 {
		t.Fatalf("补拉页失败时不能返回部分余额: remain=%d total=%d", remain, total)
	}
	if !strings.Contains(err.Error(), "100") {
		t.Fatalf("错误信息应带上已取页数便于排障，实际: %v", err)
	}
	if _, _, _, err := c.CreditPackages(a); err == nil {
		t.Fatal("CreditPackages 同样不能把补拉页失败静默当成功")
	}
}

// TestCNBillingPaginationOverCapWarns 超过硬上限（100/页 × 5 页 = 500 包）时不能静默把前 500 个
// 包当全量：必须留 WARN 说明截断与「余额可能被低估」（老号长期领包会越过该上限）。
func TestCNBillingPaginationOverCapWarns(t *testing.T) {
	old := billingRetryDelay
	billingRetryDelay = 0
	defer func() { billingRetryDelay = old }()

	const totalPackages = 520
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		pn := int(body["PageNumber"].(float64))
		start := (pn - 1) * 100
		end := start + 100
		if end > totalPackages {
			end = totalPackages
		}
		var sb strings.Builder
		for i := start; i < end; i++ {
			if i > start {
				sb.WriteByte(',')
			}
			fmt.Fprintf(&sb, `{"PackageName":"p%d","CapacityRemain":1,"CapacitySize":1,"CapacityUnit":"credit"}`, i)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"code":0,"data":{"Response":{"Data":{"TotalCount":%d,"Accounts":[%s]}}}}`, totalPackages, sb.String())
	}))
	defer srv.Close()
	c := New()
	c.HTTP, c.ChatBaseCN, c.BillingBaseCN = srv.Client(), srv.URL, srv.URL
	a := &auth.Auth{UID: "u-over-cap", AccessToken: "at"}

	prev := log.Writer()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	defer log.SetOutput(prev)
	packs, _, _, err := c.CreditPackages(a)
	if err != nil {
		t.Fatalf("硬截断属数据缺失而非调用失败，不应整体报错: %v", err)
	}
	if len(packs) != maxCNPackagePages*100 {
		t.Fatalf("应停在硬上限 500 包，实际 %d", len(packs))
	}
	out := buf.String()
	if !strings.Contains(out, "520") || !strings.Contains(out, "500") {
		t.Fatalf("超过硬上限必须 WARN 报出实际总数与已取包数，日志=%q", out)
	}
	if !strings.Contains(strings.ToLower(out), "warn") {
		t.Fatalf("截断必须打 WARN 级别日志，实际=%q", out)
	}
}
