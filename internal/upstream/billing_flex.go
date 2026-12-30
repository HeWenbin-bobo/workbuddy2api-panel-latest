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
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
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

// fetchCNPackagesAll 拉取 CN 积分包并补齐分页；返回完整列表与「是否可能存在未拉全的包」。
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
	if totalCount > int64(len(all)) && len(all) > 0 {
		for page := 2; page <= maxCNPackagePages && int64(len(all)) < totalCount; page++ {
			next, _, err := c.fetchCNPackagePage(a, body, page)
			if err != nil {
				return all, fmt.Errorf("第 %d 页读取失败（已取 %d/%d 包）: %w", page, len(all), totalCount, err)
			}
			if len(next) == 0 {
				break
			}
			all = append(all, next...)
		}
	}
	return all, nil
}
