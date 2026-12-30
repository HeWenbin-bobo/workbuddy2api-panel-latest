// enterprise_custom_models.go 企业作用域自定义模型（custom:*）补拉与合并。
//
// 借鉴 dsh-connect #578（MIT，commit e74f4244）：携带 enterpriseId 的企业账号，/v3/config 与个人
// /console/enterprises/personal/models 只下发个人目录；企业自定义模型只由独立端点
// GET /console/enterprises/{enterpriseId}/config/models 下发，官方桌面端在客户端侧合并。
package upstream

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// fetchEnterpriseCustomModels best-effort 拉取企业自定义模型：任何失败/非零信封/空数据返回 nil，
// 绝不影响主目录结果；过滤与 dynModelEntry → ModelInfo 映射复用 fetchEnterpriseModels 同一实现。
func (c *Client) fetchEnterpriseCustomModels(a *auth.Auth) []ModelInfo {
	if a == nil || strings.TrimSpace(a.EnterpriseID) == "" || c == nil {
		return nil
	}
	endpoint := c.chatBase(a) + "/console/enterprises/" + url.PathEscape(strings.TrimSpace(a.EnterpriseID)) + "/config/models"
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return nil
	}
	c.CommonHeaders(req, a)
	req.Header.Set("Authorization", "Bearer "+a.AccessTokenValue())
	resp, err := c.do(req, a, false)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil
	}
	var env struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if json.Unmarshal(raw, &env) != nil || env.Code != 0 || len(env.Data) == 0 {
		return nil
	}
	var entries []dynModelEntry
	trimmed := strings.TrimSpace(string(env.Data))
	if strings.HasPrefix(trimmed, "[") {
		if json.Unmarshal(env.Data, &entries) != nil {
			return nil
		}
	} else {
		var wrap struct {
			Models []dynModelEntry `json:"models"`
		}
		if json.Unmarshal(env.Data, &wrap) != nil {
			return nil
		}
		entries = wrap.Models
	}
	if len(entries) == 0 {
		return nil
	}
	out := make([]ModelInfo, 0, len(entries))
	for _, m := range entries {
		if m.ID == "" || m.Disabled || nonChatModel(m.ID, m.MaxOutputTokens, m.Tags) {
			continue
		}
		out = append(out, m.modelInfo())
	}
	return out
}
