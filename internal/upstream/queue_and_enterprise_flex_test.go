package upstream

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// 上游裸 i18n 文案排队 429（无数字 code:6020/6021，只有 msg="queue.waiting.title"）：
// 渠道容量信号应归 ErrUpstreamBusy（不罚号），不能掉到 ErrSoftRate 软冷却最长 2h。
func TestClassifyBareQueueWaitingEnvelope(t *testing.T) {
	pos := []string{
		`{"msg":"queue.waiting.title"}`,
		`{"message":"queue.waiting.title"}`,
		`{"error":{"message":"WorkBuddy: queue.waiting.title"}}`,
		`{"msg":"queue.full.title"}`,
		`{"error":{"message":"WorkBuddy AI: queue.full.title"}}`,
	}
	for _, b := range pos {
		if got := Classify(http.StatusTooManyRequests, b); got != ErrUpstreamBusy {
			t.Errorf("裸排队 429 应归 ErrUpstreamBusy（不软冷却账号），实际 %v for %s", got, b)
		}
	}
	neg := []struct {
		status int
		body   string
	}{
		{429, `{"msg":"too many requests"}`},
		{429, `{"msg":"queue.waiting.title later"}`},
		{429, `{"msg":"Another: queue.waiting.title"}`},
		{429, `{"request":{"message":"queue.waiting.title"}}`},
		{400, `{"msg":"queue.waiting.title"}`},
		{429, `{"code":6004,"msg":"queue.waiting.title"}`},
	}
	for _, tc := range neg {
		if got := Classify(tc.status, tc.body); got == ErrUpstreamBusy {
			t.Errorf("非精确排队信封不应误判 ErrUpstreamBusy：status=%d body=%s", tc.status, tc.body)
		}
	}
}

// 企业额度接口上游把 credit/used_num 下发为字符串数字、cycleEndTime 下发为 epoch 毫秒/字符串数字：
// 裸 float64/string 字段 Unmarshal 类型错误会让整次余额刷新失败（2 分钟退避空转）。
func TestEnterpriseResourceFlexStringAndEpoch(t *testing.T) {
	futureMs := time.Now().Add(10 * 24 * time.Hour).UnixMilli()
	cases := []string{
		fmt.Sprintf(`{"code":0,"data":{"credit":"999.6","limit_num":"2000","cycleEndTime":%d}}`, futureMs),
		fmt.Sprintf(`{"code":0,"data":{"used_num":"500.5","limitNum":"1500","cycleResetTime":"%d"}}`, futureMs),
	}
	for i, body := range cases {
		c := testClient(func(r *http.Request) (*http.Response, error) { return jsonResp(200, body), nil })
		remain, total, _, earliestAt, earliestRem, err := c.UserResourceDetailedWithExpiry(&auth.Auth{UID: "u1", AccessToken: "at", EnterpriseID: "ent-1"}, 7*24*time.Hour)
		if err != nil {
			t.Fatalf("case %d 字符串/epoch 企业回包解析失败：%v body=%s", i, err, body)
		}
		if total != 2000 && total != 1500 {
			t.Fatalf("case %d total 异常：%d", i, total)
		}
		if remain <= 0 || earliestRem != remain || earliestAt.IsZero() {
			t.Fatalf("case %d 到期桶/剩余解析异常：remain=%d earliestRem=%d at=%v", i, remain, earliestRem, earliestAt)
		}
	}
}
