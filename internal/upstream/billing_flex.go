// billing_flex.go CN 积分包接口（get-user-resource）的多形态字段兼容与分页完整性处理。
//
// 背景（对照 ithtelab/workbuddy-manager #622 上游补丁与本仓实测代码）：
//   - 上游部分网关把容量字段下发为 JSON 小数（如 100.5）或 *Precise 字符串（"100.47"），
//     本仓旧 struct 用 int64 直接 Unmarshal 会在遇到小数时报错导致「整次余额刷新失败」；
//   - CycleEndTime / ExpiredTime 偶发下发为 epoch 数字（秒或毫秒）而非字符串；
//   - PageSize=100 只拉第一页不校验 TotalCount：多批次包累积超过 100 个时求和偏低，
//     会把仍有余额的账号算成低余额 / 误判不解冻。
package upstream

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/logfmt"
)

// flexInt 兼容 JSON 数字、字符串数字、浮点数字符串的整数解析（用于 TotalCount 等分页字段）。
type flexInt int64

func (f *flexInt) UnmarshalJSON(raw []byte) error {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" || s == `""` {
		*f = 0
		return nil
	}
	if strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`) {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if s == "" {
		*f = 0
		return nil
	}
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		*f = flexInt(v)
		return nil
	}
	fv, err := strconv.ParseFloat(s, 64)
	if err != nil {
		// 单个分页计数脏值不拖垮整次查询（按 0 处理，外层以返回条数为准）。
		*f = 0
		return nil
	}
	*f = flexInt(math.Round(fv))
	return nil
}

// flexText 兼容 JSON 字符串与数字的时间字段（转回字符串交给 parsePackageEndTime 解析）。
type flexText string

func (t *flexText) UnmarshalJSON(raw []byte) error {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		*t = ""
		return nil
	}
	if s[0] == '"' {
		var str string
		if err := json.Unmarshal(raw, &str); err != nil {
			return err
		}
		*t = flexText(strings.TrimSpace(str))
		return nil
	}
	// 数字形态（可能是浮点形式 epoch）：规范化为整数字符串。
	if strings.ContainsAny(s, ".eE") {
		if fv, err := strconv.ParseFloat(s, 64); err == nil {
			*t = flexText(strconv.FormatInt(int64(fv), 10))
			return nil
		}
	}
	*t = flexText(s)
	return nil
}

func roundFlex(f flexFloat) int64 { return int64(math.Round(float64(f))) }

// cnPackageAccount CN 积分包单条：容量统一用 flexFloat 接（支持小数与字符串），
// 若提供 *Precise 字段优先使用 Precise（整数四舍五入到最近分，不向下截丢余量）。
type cnPackageAccount struct {
	PackageName               string    `json:"PackageName"`
	CapacityRemain            flexFloat `json:"CapacityRemain"`
	CapacityUsed              flexFloat `json:"CapacityUsed"`
	CapacitySize              flexFloat `json:"CapacitySize"`
	CycleCapacityRemain       flexFloat `json:"CycleCapacityRemain"`
	CycleCapacityUsed         flexFloat `json:"CycleCapacityUsed"`
	CycleCapacitySize         flexFloat `json:"CycleCapacitySize"`
	CapacityRemainPrecise     flexFloat `json:"CapacityRemainPrecise"`
	CapacitySizePrecise       flexFloat `json:"CapacitySizePrecise"`
	CapacityUsedPrecise       flexFloat `json:"CapacityUsedPrecise"`
	CycleCapacityRemainPrecise flexFloat `json:"CycleCapacityRemainPrecise"`
	CycleCapacitySizePrecise  flexFloat `json:"CycleCapacitySizePrecise"`
	CycleCapacityUsedPrecise  flexFloat `json:"CycleCapacityUsedPrecise"`
	DeductionEndTime          flexInt   `json:"DeductionEndTime"`
	ExpiredTime               flexText  `json:"ExpiredTime"`
	CycleEndTime              flexText  `json:"CycleEndTime"`
	CreateTime                flexInt   `json:"CreateTime"`
	PackageCode               string    `json:"PackageCode"`
	SubProductCode            string    `json:"SubProductCode"`
	SubProductName            string    `json:"SubProductName"`
	CapacityUnit              string    `json:"CapacityUnit"`
}

func (p cnPackageAccount) remainUsedSize() (remain, used, size int64) {
	return packageRemainUsed(respAccount{
		CapacityRemain:      pickFlex(p.CapacityRemain, p.CapacityRemainPrecise),
		CapacityUsed:        pickFlex(p.CapacityUsed, p.CapacityUsedPrecise),
		CapacitySize:        pickFlex(p.CapacitySize, p.CapacitySizePrecise),
		CycleCapacityRemain: pickFlex(p.CycleCapacityRemain, p.CycleCapacityRemainPrecise),
		CycleCapacityUsed:   pickFlex(p.CycleCapacityUsed, p.CycleCapacityUsedPrecise),
		CycleCapacitySize:   pickFlex(p.CycleCapacitySize, p.CycleCapacitySizePrecise),
	})
}

func pickFlex(base, precise flexFloat) int64 {
	if precise != 0 {
		return roundFlex(precise)
	}
	return roundFlex(base)
}

// fetchCNPackagePage 请求并解析单页 CN get-user-resource（从 env.Data.Response.Data 开始）。
func (c *Client) fetchCNPackagePage(a *auth.Auth, body map[string]any, pageNum int) ([]cnPackageAccount, int64, error) {
	body["PageNumber"] = pageNum
	body["PageSize"] = 100
	var data json.RawMessage
	var err error
	if pageNum == 1 {
		// 首页保留瞬时错误有界重试（5xx/网络抖动）。
		err = c.retryBillingTransient(func() error {
			var e error
			data, e = c.billingMeterJSON(a, c.billingMeterPaths(a), http.MethodPost, body)
			return e
		})
	} else {
		data, err = c.billingMeterJSON(a, c.billingMeterPaths(a), http.MethodPost, body)
	}

	if err != nil {
		return nil, 0, err
	}
	// 层级注意：billingMeterJSON / doJSON 已剥 apiEnvelope 返回 env.Data，所以从 Response.Data 读。
	var resp struct {
		Response struct {
			Data struct {
				Accounts   []cnPackageAccount `json:"Accounts"`
				TotalCount flexInt            `json:"TotalCount"`
			} `json:"Data"`
			TotalCount flexInt `json:"TotalCount"`
		} `json:"Response"`
	}
	if uerr := json.Unmarshal(data, &resp); uerr != nil {
		return nil, 0, fmt.Errorf("resource parse: %w", uerr)
	}
	tc := resp.Response.Data.TotalCount
	if tc == 0 {
		tc = resp.Response.TotalCount
	}
	return resp.Response.Data.Accounts, int64(tc), nil
}

// maxCNPackagePages 分页补拉上限：100/页 × 5 页 = 500 包，覆盖高频签到攒包场景且设硬上界防异常循环。
const maxCNPackagePages = 5

// fetchCNPackagesAll 拉取 CN 积分包并补齐分页。
//
// 错误语义：补拉页（第 2~5 页）失败时把**已取到的页**与非 nil error 一起返回——
// 调用方（CreditPackages / UserResourceSnapshot）在 err != nil 时必须丢弃整轮结果，
// 不得拿只含首页的部分包求和当全量余额或写回不完整到期桶。
// 触及硬上限（100/页 × maxCNPackagePages 页）而 TotalCount 仍未拉全时：返回已取部分 + nil error，
// 但打 WARN 明示「余额/到期分布可能被低估」，不静默当全量。
func (c *Client) fetchCNPackagesAll(a *auth.Auth) ([]cnPackageAccount, error) {
	now := time.Now()
	body := map[string]any{
		"ProductCode":              "p_tcaca",
		"Status":                   []int{0, 3},
		"PackageEndTimeRangeBegin": now.Format(packageEndLayout),
		"PackageEndTimeRangeEnd":   now.Add(365 * 101 * 24 * time.Hour).Format(packageEndLayout),
	}
	all, totalCount, err := c.fetchCNPackagePage(a, body, 1)
	if err != nil {
		return nil, err
	}
	truncated := false
	if totalCount > int64(len(all)) && len(all) > 0 {
		for page := 2; page <= maxCNPackagePages && int64(len(all)) < totalCount; page++ {
			// 补拉页与首页同样属于维护类只读调用：瞬时 5xx/网络抖动用同一退避重试口径
			//（此前只有首页带重试，第 2 页一次 502 就让整轮余额/积分包查询失败、面板整行报错，
			// 本域余额刷新被推到 2 分钟短退避）。页与页之间不做业务级睡眠（幂等 GET 语义）。
			next, _, err := c.fetchCNPackagePageRetry(a, body, page)
			if err != nil {
				return all, fmt.Errorf("第 %d 页读取失败（已取 %d/%d 包）: %w", page, len(all), totalCount, err)
			}
			if len(next) == 0 {
				break
			}
			all = append(all, next...)
		}
		truncated = int64(len(all)) < totalCount
	}
	if truncated {
		log.Printf("WARN: [billing] 积分包分页触及硬上限：已取 %d / 自报 %d 个包（上限 %d 页 × 100），"+
			"余额与到期分布可能被低估；请结合 pool 快照核对该账号（uid=%s）",
			len(all), totalCount, maxCNPackagePages, logfmt.Label(a.UID, a.NicknameValue()))
	}
	return all, nil
}

// fetchCNPackagePageRetry 与首页同口径的瞬时错误退避重试（签到安全风控拦截由
// isTransientBillingErr 排他，不会因套 5xx/429 外壳被误重试）。
// 只包装网络/HTTP 调用段：JSON 解析错误（200 畸形 JSON）与首页一样不重试。
func (c *Client) fetchCNPackagePageRetry(a *auth.Auth, body map[string]any, pageNum int) ([]cnPackageAccount, int64, error) {
	var packs []cnPackageAccount
	var tc int64
	err := c.retryBillingTransient(func() error {
		var e error
		data, e2 := c.billingMeterJSON(a, c.billingMeterPaths(a), http.MethodPost, bodyWithPage(body, pageNum))
		if e2 != nil {
			return e2
		}
		packs, tc, e = parseCNPackagePage(data)
		return e
	})
	return packs, tc, err
}

// bodyWithPage 返回带指定页码的 body 副本（不修改调用方共享的 map）。
func bodyWithPage(body map[string]any, pageNum int) map[string]any {
	cp := make(map[string]any, len(body)+2)
	for k, v := range body {
		cp[k] = v
	}
	cp["PageNumber"] = pageNum
	cp["PageSize"] = 100
	return cp
}

// parseCNPackagePage 解析单页响应（与 fetchCNPackagePage 的解析段同源）。
func parseCNPackagePage(data json.RawMessage) ([]cnPackageAccount, int64, error) {
	var resp struct {
		Response struct {
			Data struct {
				Accounts   []cnPackageAccount `json:"Accounts"`
				TotalCount flexInt            `json:"TotalCount"`
			} `json:"Data"`
			TotalCount flexInt `json:"TotalCount"`
		} `json:"Response"`
	}
	if uerr := json.Unmarshal(data, &resp); uerr != nil {
		return nil, 0, fmt.Errorf("resource parse: %w", uerr)
	}
	tc := resp.Response.Data.TotalCount
	if tc == 0 {
		tc = resp.Response.TotalCount
	}
	return resp.Response.Data.Accounts, int64(tc), nil
}
