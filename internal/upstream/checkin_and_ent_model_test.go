package upstream

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// 借鉴 L0NE-6 v69 / wbmux（MIT）：签到回执 credit 缺失时用 daily_credit + bonus_credit 加总；
// 活动未开始码 12302 归 Inactive（不补签、不刷失败）。
func TestCheckinCreditFallbackAnd12302(t *testing.T) {
	env := apiEnvelope{Code: 0, Msg: "OK", Data: json.RawMessage(`{"daily_credit":"25","bonus_credit":5}`)}
	rec := classifyCheckin(env, []byte(`{"code":0,"msg":"OK","data":{"daily_credit":"25","bonus_credit":5}}`), nil)
	if rec.State != CheckinChecked || !rec.CreditKnown || rec.Credit != 30 {
		t.Fatalf("daily_credit 25 + bonus_credit 5 应折算 Credit=30 CreditKnown=true，实际 %+v", rec)
	}
	// credit 明确给出非零值时仍以 credit 为准。
	env2 := apiEnvelope{Code: 0, Msg: "OK", Data: json.RawMessage(`{"credit":25,"daily_credit":10,"bonus_credit":5}`)}
	rec2 := classifyCheckin(env2, []byte(`{"code":0,"data":{"credit":25,"daily_credit":10,"bonus_credit":5}}`), nil)
	if !rec2.CreditKnown || rec2.Credit != 25 {
		t.Fatalf("credit 字段存在时应优先 credit=25，实际 %+v", rec2)
	}
	if !isCheckinInactiveCode(12302) || isCheckinInactiveCode(10000) {
		t.Fatalf("12302 应判为活动未开始 Inactive，普通码 10000 不是")
	}
}

// 借鉴 dsh-connect #578（MIT）：企业账号 custom:* 自定义模型只在
// GET /console/enterprises/{enterpriseId}/config/models 下发，需 best-effort 合并进 CN 目录。
func TestEnterpriseCustomModelsMerged(t *testing.T) {
	for _, envelopeShape := range []string{"array", "models_key"} {
		t.Run(envelopeShape, func(t *testing.T) {
			var customCalls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.Contains(r.URL.Path, "/config/models"):
					customCalls.Add(1)
					payload := `{"id":"custom-ent-model","name":"企业私有模型","maxInputTokens":64000,"maxOutputTokens":8192,"supportsToolCall":true}`
					if envelopeShape == "array" {
						_, _ = w.Write([]byte(`{"code":0,"data":[` + payload + `]}`))
					} else {
						_, _ = w.Write([]byte(`{"code":0,"data":{"models":[` + payload + `]}}`))
					}
				case strings.Contains(r.URL.Path, "/v3/config"):
					_, _ = w.Write([]byte(`{"code":0,"data":{"models":[{"id":"glm-5.2","maxInputTokens":200000,"maxOutputTokens":8192,"agents":[]}],"agents":[{"name":"cli","models":["glm-5.2"]}]}}`))
				case strings.Contains(r.URL.Path, "models"):
					_, _ = w.Write([]byte(`{"code":0,"data":{"models":[{"id":"glm-5.2","maxInputTokens":200000,"maxOutputTokens":8192}],"agents":[{"name":"cli","models":["glm-5.2"]}]}}`))
				default:
					_, _ = w.Write([]byte(`{"code":0,"data":{}}`))
				}
			}))
			defer srv.Close()

			c := &Client{HTTP: srv.Client(), ChatBaseCN: srv.URL, BillingBaseCN: srv.URL}
			entAuth := &auth.Auth{UID: "ent-u1", AccessToken: "at-ent", EnterpriseID: "ent-123", Domain: "www.codebuddy.cn"}
			infos, err := c.FetchModels(entAuth)
			if err != nil {
				t.Fatalf("FetchModels err=%v", err)
			}
			found := false
			for _, mi := range infos {
				if mi.ID == "custom-ent-model" {
					found = true
				}
			}
			if !found || customCalls.Load() < 1 {
				t.Fatalf("企业 custom 模型未合并进目录：found=%v customCalls=%d infos=%d", found, customCalls.Load(), len(infos))
			}

			// 非企业账号（EnterpriseID 为空）不应请求企业自定义端点。
			customCalls.Store(0)
			_, _ = c.FetchModels(&auth.Auth{UID: "per-u1", AccessToken: "at-per", Domain: "www.codebuddy.cn"})
			if customCalls.Load() != 0 {
				t.Fatalf("个人号不应请求企业自定义模型端点，实际调用 %d 次", customCalls.Load())
			}
		})
	}
}
