package panel

import (
	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// runSkillShare 完成 skill_share（分享技能给好友）：拉真实市场技能 → 在 Open Platform 创建真实分享渠道
// → 上报单条 wechat/success（id=服务端 channel_id）事件。
// 进度确认与领奖复用外层 executeAutoTask 的 taskByCodeWaiting 回读与 claimAutoTask（未确认达标绝不领奖）——
// 本函数内部不做长轮询，避免把后续查询 429 误当动作失败触发整段重跑重复建渠道。
func runSkillShare(p *Panel, a *auth.Auth) (string, error) {
	item, err := p.cfg.Upstream.FetchSkillShareMarketSkill(a)
	if err != nil {
		return "", err
	}
	channelID, err := p.cfg.Upstream.CreateSkillShareChannel(a, item)
	if err != nil {
		return "", err
	}
	ev := upstream.SkillShareChannelEvent(item.ID, item.Name, channelID)
	if err := p.cfg.Upstream.ReportDesktopEvent(a, ev); err != nil {
		return "", err
	}
	return "已创建技能「" + item.Name + "」的真实分享渠道并上报分享成功事件（id=" + channelID + "）", nil
}
