// skill_share.go 成长任务「分享技能给好友」（skill_share）的真实市场取技能 + 官方 Open Platform 建渠道。
//
// 协议与事件链依据（MIT 对照，独立 Go 实现）：
//   - niyouqianma/workbuddy2api-hub backend/wb_tasks.py 现行 _skill_share_market_skill /
//     _create_skill_share_channel / _skill_share_channel_events；
//   - L0NE-6/WorkBuddy-Daily v3.47 与后续实测纠错（6 个本地账号回读 claimed、各实到 +100积分+5能量；
//     事件口径锁定为单条 action=wechat / panelAction=success / id=服务端 channel_id——旧的
//     link/click + clipboard 双事件实测不计分，切勿混用）。
//
// 出口纪律：一律经 c.do 账号感知出口（受 TestAccountHTTPExitsUseProxyRouting AST 守卫约束），
// 严禁 http.DefaultClient 或裸 c.HTTP.Do 直连。
package upstream

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

const (
	skillSharePreferredID   = "skill_2097350077599879168"
	skillShareChannelURL    = "https://open.workbuddy.cn/api/v2/open-platform/asset-shares/c2c/channels"
	skillShareMarketRelPath = "/v2/operation-platform/market/skill/list"
)

// SkillShareItem 可分享的市场技能条目。
type SkillShareItem struct {
	ID          string
	Name        string
	Description string
}

// doSkillShareJSON 发 POST 并校验 HTTP 2xx 与业务 code ∈ {0,200}（含字符串 "0"/"200"），返回 data map。
func (c *Client) doSkillShareJSON(a *auth.Auth, url string, body any, isChannel bool) (map[string]any, error) {
	rawBody, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(rawBody))
	if err != nil {
		return nil, err
	}
	_ = isChannel
	// 桌面同源头族（与紧随其后的 ReportDesktopEvent 完全同一身份，绝不混用 billing axios UA）：
	// UA=desktopUAFor 桌面指纹；X-Domain 取 desktopHost(a)（当前桌面 chatBase 裸主机名）与事件上报同源；
	// 桌面 X-Client-* 身份与设备令牌一并注入。
	req.Header.Set("Authorization", "Bearer "+a.AccessTokenValue())
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("User-Agent", c.desktopUAFor(a))
	req.Header.Set("X-Domain", c.desktopHost(a))
	req.Header.Set("X-Product", "SaaS")
	if a.UID != "" {
		req.Header.Set("X-User-Id", a.UID)
	}
	c.injectClientIdentityHeaders(req, a)
	c.injectDeviceToken(req, a)
	resp, err := c.do(req, a, false)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if raw, err = decodeResponseBody(resp, raw); err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &Error{Kind: Classify(resp.StatusCode, string(raw)), Status: resp.StatusCode, Raw: string(raw), Msg: fmt.Sprintf("skill share http %d: %s", resp.StatusCode, truncate(string(raw), 160))}
	}
	var env struct {
		Code    any             `json:"code"`
		Msg     string          `json:"msg"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("skill share 响应非合法 JSON: %w", err)
	}
	codeStr := strings.TrimSpace(fmt.Sprint(env.Code))
	if env.Code == nil || (codeStr != "0" && codeStr != "200") {
		msg := env.Msg
		if msg == "" {
			msg = env.Message
		}
		return nil, fmt.Errorf("skill share 业务拒绝 code=%s msg=%s", codeStr, truncate(msg, 120))
	}
	var data map[string]any
	if len(env.Data) > 0 {
		_ = json.Unmarshal(env.Data, &data)
	}
	if data == nil {
		data = map[string]any{}
	}
	return data, nil
}

func skillShareStr(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

// FetchSkillShareMarketSkill 拉技能市场列表并挑选可分享技能（优先实测偏好 ID，其次首个有效项）。
// 无候选技能时返回 error，绝不伪造技能 ID 分享。
func (c *Client) FetchSkillShareMarketSkill(a *auth.Auth) (SkillShareItem, error) {
	// 跟随桌面 chatBase（与本仓桌面指纹同源），不跟随 cn.billing_base 自定义镜像覆盖
	u := strings.TrimRight(c.chatBase(a), "/") + skillShareMarketRelPath
	data, err := c.doSkillShareJSON(a, u, map[string]any{"page": 1, "page_size": 20}, false)
	if err != nil {
		return SkillShareItem{}, err
	}
	rows, _ := data["skills"].([]any)
	cands := make([]SkillShareItem, 0, len(rows))
	for _, r := range rows {
		m, ok := r.(map[string]any)
		if !ok {
			continue
		}
		id := skillShareStr(m["skill_id"])
		if id == "" {
			id = skillShareStr(m["id"])
		}
		name := skillShareStr(m["display_name_zh"])
		if name == "" {
			name = skillShareStr(m["name"])
		}
		if name == "" {
			name = skillShareStr(m["display_name_en"])
		}
		if id == "" || name == "" {
			continue
		}
		desc := skillShareStr(m["description_zh"])
		if desc == "" {
			desc = skillShareStr(m["description"])
		}
		if desc == "" {
			desc = skillShareStr(m["description_en"])
		}
		if r := []rune(desc); len(r) > 60 {
			desc = string(r[:60])
		}
		cands = append(cands, SkillShareItem{ID: id, Name: name, Description: desc})
	}
	if len(cands) == 0 {
		return SkillShareItem{}, fmt.Errorf("技能市场未返回可分享技能（不伪造分享）")
	}
	for _, it := range cands {
		if it.ID == skillSharePreferredID {
			return it, nil
		}
	}
	return cands[0], nil
}

// CreateSkillShareChannel 在官方 Open Platform 创建真实分享渠道，返回 channel_id。
// 上游契约要求 channel_id、share_code、ways 中 link 的 resource_ref 三者均非空，缺一报错不进入事件上报。
func (c *Client) CreateSkillShareChannel(a *auth.Auth, item SkillShareItem) (string, error) {
	if strings.TrimSpace(item.ID) == "" {
		return "", fmt.Errorf("市场技能 ID 为空")
	}
	assetRef, err := json.Marshal(map[string]string{"asset_id": item.ID})
	if err != nil {
		return "", err
	}
	body := map[string]any{
		"asset_kind":   "skill",
		"asset_source": "market",
		"asset_ref":    string(assetRef), // 字符串形态的紧凑 JSON（不是嵌套对象）
		"ways":         []string{"link", "wxacode", "wxapath"},
		"extra": map[string]any{
			"name":              item.Name,
			"description":       item.Description,
			"shareKey":          item.ID,
			"marketplaceSource": "builtin-market",
		},
	}
	data, err := c.doSkillShareJSON(a, skillShareChannelURL, body, true)
	if err != nil {
		return "", err
	}
	channelID := skillShareStr(data["channel_id"])
	shareCode := skillShareStr(data["share_code"])
	link := ""
	if ways, ok := data["ways"].([]any); ok {
		for _, w := range ways {
			wm, ok := w.(map[string]any)
			if !ok || skillShareStr(wm["share_way"]) != "link" {
				continue
			}
			link = skillShareStr(wm["resource_ref"])
			break
		}
	}
	if channelID == "" || shareCode == "" || link == "" {
		return "", fmt.Errorf("创建分享渠道返回缺少 channel_id、share_code 或 link（不进入上报）")
	}
	return channelID, nil
}

// SkillShareChannelEvent 构造唯一经验证可计分的渠道成功事件（单条，无 click 事件）。
func SkillShareChannelEvent(skillID, skillName, channelID string) DesktopEvent {
	return DesktopEvent{
		"eventCode":        "skill_share_channel_action",
		"skillId":          skillID,
		"skillName":        skillName,
		"skillType":        "market",
		"skillSource":      "market",
		"action":           "wechat",
		"panelAction":      "success",
		"panelType":        "mini_program_card",
		"isSuccessful":     true,
		"cost":             0,
		"id":               channelID,
		"actionAt":         time.Now().UnixMilli(),
		"entry":            "skill_detail",
		"status":           "safe",
		"actionSuccessful": true,
	}
}
