<p align="center">
  <img src="https://raw.githubusercontent.com/DGZSbot/ai-icon/refs/heads/main/WorkBuddy.png" alt="WorkBuddy2API" width="120">
</p>

<h1 align="center">WorkBuddy2API Panel</h1>

<p align="center">
  <b>把腾讯 CodeBuddy 账号变成 OpenAI 兼容 API 的多账号网关 · 附 Web 控制台</b><br>
  Web 面板 · OAuth 浏览器登录 · 账号池轮转 · 熔断与冷却 · 会话粘性 · **联网检索** · 定时签到 / 活跃 / 旅行 / 保活 · <b>成长任务一键完成（17/18）</b> · 流式 / 非流式
</p>

<p align="center">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.26.10-00ADD8?logo=go&logoColor=white&style=flat-square">
  <img alt="API" src="https://img.shields.io/badge/API-OpenAI%20%7C%20Anthropic-412991?style=flat-square">
  <img alt="Deploy" src="https://img.shields.io/badge/Deploy-Single_Binary%20%7C%20Docker-2496ED?style=flat-square">
  <img alt="License" src="https://img.shields.io/badge/License-MIT-green?style=flat-square">
</p>

---

> **本项目是 [Sliverkiss/workbuddy2api](https://github.com/Sliverkiss/workbuddy2api) 的增强分支**（fork）。
> 在上游基础上重构了可视化运维层；对上游的同步止于其停更前的最后一次更新（`ea8b1e5`），此后由本分支独立演进。
> 差异概览见 [与上游的差异](#-与上游的差异)；上游设计的精巧之处（账号池调度、错误分类、提示词体系）原样保留，详见下文与上游 README。
>
> 感谢 [linguo2625469/workbuddy2api-panel](https://github.com/linguo2625469/workbuddy2api-panel/)，以及原仓库删库后的延续 [HanawaBanana/workbuddy2api](https://github.com/HanawaBanana/workbuddy2api)。

> [!IMPORTANT]
> **本仓的源头 [Sliverkiss/workbuddy2api](https://github.com/Sliverkiss/workbuddy2api) 早已删库停更**：原仓库连同代码、issue 与提交历史整体消失，不再可访问。本仓属于那次删库之后延续下来的分支，链路为 `Sliverkiss/workbuddy2api` → `linguo2625469/workbuddy2api-panel` → 本仓，**中间每一环都没有官方支持与后续保障**。
>
> **本仓的直接上游 [linguo2625469/workbuddy2api-panel](https://github.com/linguo2625469/workbuddy2api-panel) 已于 2026-10-21 宣布停止维护**：不再更新代码、不跟进上游变化、不再处理新的 issue / PR。原话给出的原因是上游开始禁用反代、作者精力有限，以及批量小号 / 售卖额度的滥用。
>
> 本仓不是它的官方延续，是自用增强分支，**仍在按自己的节奏维护**——已合入的修复不回退，问题与 PR 在本仓处理。
>
> **维护方式披露**：本仓的 issue / PR 处置、代码审查、测试与修复实现由 **Ekko Studio + Hermes Agent**（AI 编码 agent）辅助完成，合并与发布决策由维护者本人作出。这与上游停更前一贯的披露方式相同，请知悉后再使用或参与贡献。
>
> **关于作者与维护节奏**：本仓作者现实身份是一名在读大学生、摄影爱好者，也是玉林市公共汽车公司的公交迷。因家庭经济困难，周末需兼职于玉林市某公司从事相关工作，业余还有自己的兴趣与生活。**这不代表作者有全部精力投入维护**——本项目是兴趣驱动，更新随缘、响应不定，可能出现较长时间没有提交；也请不要把它当作有 SLA 的商业项目或有求必应的服务。作者没有跑路，只是精力有限，看到的问题会在有余力时处理。
>
> 尽管时间有限，作者仍保有一部分精力用于维护本项目——在自己的电脑上对相关请求做抓包分析（自有设备、本人账号），据此定位并修复接口变化。**感谢上游仓库及相关维护者，在作者最艰难的时期仍给予支持、陪着这个项目继续开发；也感谢腾讯 WorkBuddy 提供的相关服务。**
>
> **AutoBot CI（开发中）**：本仓正在开发 `.github/workflows/autobot.yml` + 根目录 `AutoBot.yml`——每天定时 clone 一批同类实现（含本仓上游与其他参考仓库），由 agent 读代码写差异报告，再按报告写 Go 实现并开 PR。**该流水线目前处于开发阶段**：分片策略、报告质量与自动 PR 的筛选规则都还在调整，可能误报、漏报、开出需要人工打回的 PR，请勿把它的产出当作既成能力依赖；稳定性与信任度以后续说明为准。
>
> 风险自评：**上游随时可能彻底收紧导致通道不可用**；因使用非官方客户端导致的账号风控 / 封禁，由使用者自行承担。

> [!WARNING]
> **郑重提醒**——这段话针对两类人：**现实中与作者同校的使用者**，以及**拿本项目搭建对外中转站、做批量小号 / 售卖额度等恶意滥用的人**。
>
> 作者无法追踪、也不会去追踪任何人的行为，不对任何人行使监控。但必须把话说清楚：上述用法**严重违背上游项目作者与维护者的初衷**，也是消耗本仓作者维护动力的最大来源——本项目免费、开源、由一名学生用课余时间维护，不是给任何人拿去转卖的资源。
>
> 如果哪一天这个项目**确确实实让作者心力憔悴、不再有动力维护，本仓会像上游那样停止维护**，且不另行通知。上游的今天，可能就是本仓的明天，请自重。
>
> 同样的底线也适用于**同校使用者**：若有人出于一己私利，或以作者无法理解、也不知情的行为，把本项目的情况反映到**学校信息中心**、作者所在的**二级学院**，乃至**学院院长与校方其他上级领导**，藉此换取奖学金等个人好处，**本仓也会同时停止维护**。这不是赌气——接受核查、说明与后续处理所占用的时间与心力，已经超出本仓能承受的维护成本。

## 项目简介

WorkBuddy2API 是一个自托管的 **OpenAI 兼容反向代理网关**，将腾讯 CodeBuddy（`copilot.tencent.com`）账号包装为统一服务。入站支持 `chat_completions`（`POST /v1/chat/completions`）、`codex_responses`（`POST /v1/responses`）与 `anthropic_messages`（`POST /v1/messages`，同样接受 `POST /messages`）。

- 官方不提供 OpenAI 形态的开放 API，本项目通过 **OAuth 设备授权**（面板「添加账号」或 `login.sh`）获取账号凭证，在网关侧做 token 自动刷新、账号池调度与流量治理；
- 面向 **个人多账号** 场景：多账号共享、单号故障自动换号、冷却 / 熔断防止雪崩、会话粘性保证多轮上下文不跳号；
- 对客户端暴露 `chat_completions`、`codex_responses` 与 `anthropic_messages`。模型名原样交给上游，不把 `claude-*` 改写成别的模型。

> ⚠️ 合规须知：本项目是**非官方**网关，使用 CodeBuddy 账号作为上游，**仅限本人授权账号、本机 / 私有环境测试**。详细边界见[安全与合规](#安全与合规)。

## 合作伙伴

如果本项目对你有帮助，可以通过 [爱发电](https://afdian.com/a/Misaka-blog) 赞助维护。

<a href="https://www.ipwo.net/?ref=githubworkbuddy2apipanel"><img width="5120" height="601" alt="30f235b8d74c22bdf31db956230949a6" src="https://github.com/user-attachments/assets/e74e1c0a-d60f-46df-ae2f-84cbfb796db2" /></a>

IPWO 住宅代理：为全球 API 连接提供灵活的网络支持。
覆盖 195+ 个国家和地区的 9000 万+ 住宅 IP 资源，支持 HTTP(S)、SOCKS5 协议，以及国家和城市级定位。适用于 API 接入、跨境开发、网络连接测试及数据采集等场景。动态支持免费测试，静态IP低至9.9元/月/条。90折扣码：`0200`

注册地址：https://www.ipwo.net/?ref=githubworkbuddy2apipanel

## 核心能力

| 能力 | 说明 |
|---|---|
| 🔑 **OAuth 一键登录** | `login.sh` / 面板设备授权流程，三站点可选（CN / 官方国际站 / 旧桌面端），自动落盘凭证并加载新账号 |
| 🔄 **多账号池** | 快过期积分优先（硬优先）+ 成本分层 + **可选选号策略**（加权随机 / 轮询 / 顺序耗尽，`pool.selection_strategy`，热生效）+ Top-5 候选 + 防惊群 |
| 🛡️ **熔断与冷却** | 429 软冷却 600s 起指数退避（封顶 `soft_rate_max`）、404 固定 60s 短冷却、402 硬冷却至次日 04:00、连续失败熔断、在途租约限流 |
| 🧲 **会话粘性** | 同一会话（`conversation_id` / `session_id` / `thread_id` / `metadata` 内层同名字段 / `metadata.user_id`、`user_id`、`user` 中的 `_session_` 会话段 / `X-BuddyHub-Session-ID`、`X-Conversation-ID`、`conversation-id` 请求头）尽量绑定同一账号，TTL 滚动续期，可镜像 Redis 防重启丢失；每个会话保留最近用过的 `session_sticky.history_depth` 个暖号（默认 3），号临时不可用（429 软冷却 / 在途满 / 模型 6004）只后移不删除，请求开头按 MRU 优先接回暖号，**请求内换号重试也按 MRU 优先试尚未试过的暖号**（仍受换号预算与本地配额排除约束），都不行了再回池普通轮换；支持**按模型缓存时间统计自动设定 TTL**（默认开启，可手动按模型覆盖，见下） |
| ⏰ **定时任务** | 签到（09/21 点，末尾自动跑**连登管家**：兑换已解锁档位 + 抽完抽奖次数）+ 活跃上报（10 点，点亮连登 / 解锁领养 + streak 自检；国际号另跑**网页会话腿**，见下）+ 猫猫旅行（09/21 点，独立排程）+ token 保活（22 点）+ **成长任务队列**（11 点，自动跑一遍任务中心待办），各类独立开关 |
| ⚡ **流式 + 非流式** | 出站强制 `stream:true`；SSE 帧按规范白名单重建；非流式由本地聚合为单响应 |
| 🧠 **推理模型兼容** | DeepSeek 思维链注入（`thinking.type=enabled` + 默认档）、`reasoning_content` 多轮回填、effort 档位自动对齐到模型支持的**最近档**（同距优先模型默认档，行里显示生效档位）；网关侧 `thinking.*` 档位策略（客户端优先 / 网关优先 + 作用域「只档位 / 档位与开关」，含按模型覆盖、`off` 尊重与保存后热生效），另有 `thinking.no_think_models` 清单（默认 `hy4flash, hy4flash-free`，仅它们认 `reasoning_effort:"no_think"` 关思考；客户端传 `off` 也自动翻译，清单外模型收到 `no_think` 转标准关闭，保存即热生效） |
| 💬 **系统提示词体系** | 网关自有提示词替换客户端 system（默认 `custom`），从源头消灭 system 来源的内容误报；`passthrough` 遇拦截自动降级重试 |
| 🗑️ **指纹脱敏** | 出站请求体黑名单指纹字段清洗（可关闭），与提示词体系两层叠加 |
| 📊 **可观测** | 每请求一行表格日志（TTFB / token 速率 / uid）；**运行日志按天落盘**（重启回填、按今日/3 天/7 天导出 ZIP）；**上游劣化滑窗告警**（5 分钟窗内 TTFB≥8s 占比≥30% 或 5xx≥10% 时打一条聚合 WARN——「全 200 但每个请求 20 秒」这种无告警停摆从此可见）；`/healthz` 带 `service` 身份标识可接负载均衡 / 宿主探活 |
| 💾 **状态持久化** | 池状态本地原子落盘 + Upstash Redis 异步镜像（可选），重启择新恢复 |
| 🎬 **媒体生成 + MCP** | 生图 / 改图 / 出视频（异步任务，可阻塞等结果）与 `POST /mcp`（MCP 工具：生成图片、改图、生成视频、查任务、列媒体模型）；支持**第一方 miora 媒体通道**（默认开启、可按开关回退旧接口）与旧 `/v2/images`、`/v2/videos` 双通道；记账、换号、错误策略与对话走同一条路径。另有**可选**的「裁掉右下角水印」后处理（默认关闭）。3D 生成（`/v1/3d/*` + `generate_3d` / `get_3d_task`）代码已就绪但**默认关闭**，打开后临时云凭证由网关用已登录账号自动签发（默认，无须手工收集；也可手工覆盖，见下） |
| 🖥️ **Web 控制台** | 内嵌单页面板（明暗主题），账号运维 / 模型档位查询 / 在线改配置（热生效）/ 运行日志 / 积分任务 |

### 模型名与域前缀

请求里的 `model` 可带 `cn:` / `global:` 前缀（`cn:deepseek-v4.1-flash` / `global:deepseek-v4.1-flash`），它是**网关侧的选号协议**，出站前剥掉、上游只认裸名。**不带前缀默认固定走 cn 域**，不是两域负载均衡：`/v1/models` 的条目全部带 `cn:` / `global:` 前缀，没有裸名条目（issue #320）。

两个域是不同站点——模型目录、免费窗口、积分各自独立，同名模型的价格常不一样（例：`cn:deepseek-v4.1-flash` 倍率 `x0.11`，`global:` 同名限时 `x0.00`），所以跨域要**点名**。

客户端只肯发裸名、又想让它走别的域，两条路：

**A. 裸名域偏好**（`models.bare_realm`，面板「设置 → 裸名域偏好」，保存即热生效）：

| 档位 | 行为 |
|---|---|
| 留空 / `cn` | 固定走 cn（默认，现状零变化） |
| `global` | global 有健康号**且**该域目录里确有这个模型才走 global，否则回 cn |
| `auto` | 两域目录都已知时按「可接号数」取多，平手回 cn |

目录未知的域不参与选择（宁可回 cn 也不把裸名打到没有该模型的域上——上游回请求级 4xx 不换号）；显式 `cn:` / `global:` 前缀与模型映射目标永远不被改写；只对对话主路径（`/v1/chat/completions`、`/v1/messages`、`/v1/responses`）生效。代价：目录冷缓存时首个裸名请求会多一次上游目录探测（CN 10 分钟 / global 1 小时各一次）；上游刚上架的新模型在目录刷新前裸名打不到，用 `cn:新模型` 显式点名。

**B. 模型映射**（`models.aliases`，面板「模型映射」是同一份配置，键不带前缀＝两域都生效）：

```
deepseek-v4.1-flash=global:deepseek-v4.1-flash
```

改道后这个裸名只走国际站号，国际站满了回 `429 pool_busy` 而不会回落 cn（别名是单目标，没有兜底链）；要保留 cn 兜底就用上面的 `bare_realm: global`，或让客户端直接发 `global:` 前缀。

### 模型缓存时间统计（智能设定会话粘性）

会话粘性的 TTL 不再只有一个全局值：网关从**实时请求事件**（与请求日志同源）推断每个模型的前缀缓存存活时间，并可按模型自动设定 TTL，辅助设置会话粘性参数。

**记录方式**（`internal/cachestat`）：

- 按 `realm:model` 分模型统计；同模型、同账号、同会话的相邻两次成功请求为一组样本。
- `gap = 本次请求开始时间 − 上一次请求写入缓存时刻`（写入时刻 ≈ 上一次请求开始 + TTFB）。
- 本次缓存命中（`hit/(hit+miss) ≥ 50%`）→ **有效样本**：缓存至少活了 `gap`（下界）；本次整段未命中（`hit=0` 且 `miss>0`）→ **失效样本**：缓存在此之前已失效（上界）。
- 仅接受续轮（本次 prompt token 不少于上一次）且 `gap ∈ (0, 7d]` 的样本（多日缓存也能观测到）。**只有间隔 ≥5 分钟、prompt（hit+miss）≥10000 token 的空闲样本参与建议值**：连续任务内间隔 <5 分钟的命中只计入 `active_valid` 展示计数；<10K token 的短 prompt 上游基本不缓存（命中恒为 0），会把失效样本污染成分钟级。
- 样本按 `(模型, 会话)` 记忆上一轮，不按账号：会话换号后那个号的前缀已经落后，必然 miss。**失效样本要求本次账号 == 上一轮账号**；命中样本不论账号都算数（命中就是缓存确实活着）。
- 每模型保留最近 512 个空闲有效样本、256 个空闲失效样本（按时间淘汰），默认只用最近 72h 内的样本。

**建议值计算**：

- `L = max(空闲有效样本)`（观测到的最长空闲命中，已知至少能活这么久），`建议值 = ceil5m(L × 1.2)`（加 20% 余量，向上取整到 5 分钟）。不用分位数：观测到的间隔分布被用户行为截断（大多数人几分钟就回来），P90 反映的是「用户多久回来一次」而不是缓存寿命——实测 deepseek 的 P90 只有 18 分钟，但同一账号 23.8 小时后仍然命中。
- 只有 `gap > L` 的失效样本才算上界证据（`gap ≤ L` 的失效与已观测到的命中直接矛盾：账号切换、前缀变化、上游偶发未命中）；这类样本 ≥ 5 个时取 `U = P25(它们)`，`建议值 = min(建议值, floor5m(U × 0.9))`。
- 没有上界时只有下界证据：若建议值低于当前生效 TTL，视为证据不足不调整（只上调、不下调），避免仅凭「还没观察到更长的命中」就把 TTL 调小、反而丢掉仍有效的缓存。
- 建议值限制在 5 分钟 ~ 7 天（上游上下文缓存官方口径是「数小时到数天」）；空闲有效样本不足 `min_samples`（默认 20）时不产出建议，沿用全局 `session_sticky.ttl`（默认 30 分钟）。

**自动应用**（`session_sticky.smart_ttl`，默认 **开启**）：

- 后台按 `eval_interval`（默认 5 分钟）刷新统计并落盘；这**不是**改参频率——同一模型两次调整至少间隔 `auto_apply_interval`（默认 6h）。
- 建议值相对当前生效值变化不足 `max(5 分钟, 当前值 × change_threshold_percent%)`（默认 20%）时不改，避免频繁改动。
- 手动 `model_ttl` 覆盖该模型时跳过自动调整。
- 关闭后停止自动更新，TTL 按「手动按模型 TTL > 上一次生效值 > 全局 TTL」解析。

**配置**（`config.json` 的 `session_sticky` 节，全部热生效，无需重启）：

| 键 | 默认 | 说明 |
|---|---|---|
| `smart_ttl` | `true` | 智能设定会话粘性：自动应用建议值；关闭后冻结上一次生效值 |
| `model_ttl` | `{}` | 手动按模型 TTL：`{"deepseek-v4.1-flash":"15m","global:glm-5.3":"1h"}`，裸名同时作用于 cn/global |
| `auto_apply_interval` | `"6h"` | 同一模型两次自动调整的最小间隔 |
| `eval_interval` | `"5m"` | 后台刷新统计/落盘的节拍（只影响统计刷新，不影响改参频率） |
| `sample_window` | `"72h"` | 统计样本窗口 |
| `min_samples` | `20` | 建议值生效所需的最少空闲有效样本数（间隔 ≥5 分钟、prompt ≥10K token） |
| `change_threshold_percent` | `20` | 建议值相对当前生效值的变化阈值（%，合法 0~90） |
| `ttl` | `"30m"` | 全局兜底 TTL（数据不足/无模型值时使用） |

统计状态持久化在状态文件同目录的 `cache-stats.json`；会话粘性绑定本身也会原子落盘到同目录的 `session-sticky.json`（去抖合并写、优雅停机冲盘），未配 Redis 时重启/升级后也能恢复前缀缓存粘性（过期条目按模型 TTL 自动丢弃，文件内不含消息正文或令牌）。开关与参数在面板 **配置 → 模型缓存时间统计（会话粘性）** 区块查看和切换；同一区块展示每个模型的有效/失效样本数、最近有效/失效时间、有效最大 / 失效 P25、建议 TTL、当前生效 TTL 与来源（手动 / 自动 / 上一次生效 / 全局），数据来自 `GET /panel/api/cache_stats`。

## 🎬 媒体生成：生图 / 改图 / 出视频 / MCP

网关除了对话，还把 WorkBuddy 的**媒体模型**包成 OpenAI 形态的 HTTP 接口，并额外给出一个 **MCP（Model Context Protocol）** 端点——Claude Code / Codex / Cursor / DeepSeekRuntime（DSH）这类 agent 配一行就能拿到「出图 / 出视频」工具，不必自己实现一遍鉴权、轮询和记账。

### 接口一览

| 方法 | 路径 | 用途 |
|---|---|---|
| POST | `/v1/images/generations` | 文生图 |
| POST | `/v1/images/edits` | 改图 / 图生图；`image` 可传公网 URL、`data:` URL 或 multipart 文件 |
| POST | `/v1/videos` | 提交视频任务（OpenAI Videos 资源的路径，等价于下一行）。缺省秒回 `task_id`（异步，客户端自己轮询）；`wait=true` 才阻塞到出片后回 200 |
| POST | `/v1/videos/generations` | 同上 |
| GET | `/v1/videos/{task_id}` | 查任务（`queued` / `in_progress` / `completed` / `failed`） |
| GET | `/v1/videos/{task_id}/content` | 取成品字节（流式转发签名直链，不落盘；任务没出片回 409） |
| POST | `/v1/videos/tasks` | 查任务，body `{"task_id":"..."}`（给不方便用路径参数的客户端） |
| POST | `/v1/3d/generations` | 文生 / 图生 3D；默认异步返回 `job_id`（需 `features.three_d_enabled`） |
| POST | `/v1/3d/tasks` | 查 3D 任务，body `{"job_id":"..."}` |
| GET | `/v1/3d/{job_id}` | 查 3D 任务 |
| POST | `/v1/images/strip-watermark` | 裁掉底部纯白留白（顺带去水印），默认关闭；见「去水印」 |
| POST | `/mcp` | MCP（JSON-RPC 2.0，Streamable HTTP 形态），见下 |

视频回执按 OpenAI Videos 的 Video 资源出（`object:"video"`、`status` 四态、`seconds` 是字符串、`progress` 只有 0/100、`error` 是 `{code,message}` 对象），另带 `data[].url` / `videos[].url` / `usage.credit` 这几个自解释字段。OpenAI 的 Videos API 本身已于 2026-09-24 关停，这里对齐的是它还留在各家 SDK 里的形状。图片侧 `response_format:"b64_json"` 由网关取直链后转 base64（上游无视该参数）；`n>1` 直接回 400 —— 上游一次只出一张，宁可拒绝也不静默少给。

模型名带域前缀（`cn:` / `global:`）。`/v1/models` 会把媒体模型单列并带 `image_generation` / `video_generation` 标记（`modalities.output` 分别是 `["image"]` / `["video"]`）。面板「模型与档位」里出图/视频模型标「出图模型 / 视频模型」，不显示对话探针的「测」按钮。

#### miora 媒体通道（`upstream.miora_media_enabled`，默认开启，保存即热生效）

网关接入了 WorkBuddy **第一方 miora 媒体能力接口**（`{chatBase}/miora/v1/*`，直接用账号 OAuth token，扣 **WorkBuddy 同一积分池**，走各账号绑定的 `fixed` 出口代理与凭据隔离连接池），与旧 `/v2/images`、`/v2/videos` 并存。路由规则如下（引擎与 README 同一口径）：

| 请求情况 | 走的通道 |
|---|---|
| `miora_media_enabled: false` | 全部走旧 `/v2/images`、`/v2/videos`（行为与旧版完全一致） |
| **未传 `model`**（缺省，且无 `mask`） | 走 **miora**，模型取该账号 `GET /miora/v1/capabilities` 的 **`default_model`**（可用 `miora_default_image_model` / `miora_default_video_model` 覆盖，须在目录内且未被黑白名单拦截）；若全池拉不到 miora 目录且没有任何任务被提交，自动回退旧缺省模型（`cn:hunyuan-image-alpha` / `cn:minimax-video-h3`） |
| **显式点名旧通道模型**（`hunyuan-image-alpha`、`hunyuan-image-alpha-edit`、`global:hy-image-3.5`（该模型仅在 global 有旧路由）、`minimax-video-h3`、`kling-video-v3` 等） | 保持旧 `/v2/images`、`/v2/videos`（保住已验证便宜路径与客户端指定语义）；`cn:hy-image-3.5` 在旧 CN 无路由自动走 miora；想强制 miora 同名模型可写 `miora:global:hy-image-3.5`（`miora:` 前缀后可再接 `cn:`/`global:`） |
| **显式点名 miora 目录模型**（见下） | 走 miora（按账号各自 `capabilities` 判定，该账号目录不含此模型则自动换含它的账号，不罚号） |
| 改图带 `mask`（蒙版） | legacy 模型照旧走 `/v2/images/edits`（miora 不支持 `mask`，**绝不静默丢掉蒙版变整图重绘**）；显式 miora 独占模型带 `mask` 回 400 提示换模型 |

国际版 miora `capabilities` 真机实测下发的模型（2026-12-30 五个健康国际号实测一致；CN 具体清单以各账号实时 `capabilities` 为准，会动态下发，网关**不写死静态模型清单**）：

- **`image.generate`**：默认 `hy-image-3.5-official`（2K 档、最低像素约 368 万，实测同步约 16s、实扣 **4.06** 积分）；`nano-banana-3`（1K/2K/4K）；`midjourney-v8.2`（分辨率档只有 `["720P"]`，越界分辨率本地直接 400 不发给上游）；`gpt-image-2.6-sunburst-f`（名字带 Free，实测 `actual_credit="0"` 真 0 积分）。
- **`video.generate`**：默认 **`minimax-h3`**（注意 ID 是 `minimax-h3` 不带 `-video-`，分辨率 `768P`/`2K`，时长 4~15s，实测 768P/4s 约 107s 出片、实扣 **40.64** 积分）；`wan-3.0`、`custom-model-happywan`、`custom-model-happywan-prime`、`seedance-2.5`；`pixverse-video-v7-f`（官方标「活动限免」，实测 3s/480P 约 100s 完成、`actual_credit="0"`）。

miora 通道使用须知与保护机制（均有单测与测试钉住）：

- **积分同一池、`-f` 不等于永久免费**：miora 任务 `billing.policy="modelhub"`，扣的是 WorkBuddy 积分；`-f` 型号当前是活动限免，随时可能结束收费。网关每次按任务终态 **`billing.actual_credit`**（字符串数字，含 `"0"`）如实记账并落 `usage.credit`，绝不硬编码免费；`estimated_credit` 实测恒 `"0"`，网关不拿它报价。
- **同步模型直接消费提交响应**：`supportsAsyncSubmit: false` 的图像模型提交 `POST /miora/v1/tasks` 时响应就已是 `status:"succeeded"` + 完整 `artifacts`，网关直接消费本次返回，**不会再调一次 `batch-get`**；异步任务（视频等）按上游每次动态返回的 **`next_poll_after_ms`**（夹到 0.5~15s）轮询，且**只用提交它的同一账号**查询。
- **防重复扣费红线**：提交必须带 `Idempotency-Key`；一旦拿到非空 `task_id`（哪怕状态 `failed`）或提交遇到**超时 / 5xx / 响应解析不出 `task_id`**（上游可能已受理），网关**绝不换号重提、绝不回退旧接口重发**。只有明确在建任务前被拒（401/403/429、额度耗尽、会话失效、模型权限等）才换号，并换新 `Idempotency-Key`。出图总预算默认 `miora_image_timeout_seconds`（默认 180 秒，范围 `0`（恢复默认 180）或 `30..600`，禁止 `1..29` 过小值防掐断同步出图），超时尽力调用 `/tasks/{id}/cancel` 止损。
- **参数与产物口径**：`params.size` 与 `resolution`/`aspect_ratio` 互斥；尺寸规划会按模型 `sizeConstraint`（如 `minPixels`、`pixelMultiple`）自动调整过小的尺寸、按 `aspectRatioSizes` 换算或尊重 `720P` 这类特殊档位。视频越界 `seconds` / `resolution` / 宽高比在**本地直接 400**（不发上游撞 14407 白打号）。产物 `artifacts[].url` 是**完整直链（约 24h 有效）**，网关不截断；域名白名单已精确放行 `cos.tj-global.qq.com`（不放行整个 `.qq.com`），`response_format:"b64_json"` 与托管出图取 base64 可直接用。
- **水印 `footnote`**：miora 的 `params_schema` 写明**省略 `footnote` 默认保留可见水印**（原生无水印模型除外）——不要误以为 miora 一律无水印。想关水印可在请求里传 `"watermark": false` 或 `"footnote": "0"`（对支持水印控制的模型按 `watermarkFootnoteValues.disable` / `"0"` 下发；原生无水印模型省略即可）。
- **参考素材上传**：图生图/图生视频的参考图会先经 `/miora/v1/uploads` 换取 `file_key`（支持秒传 `reused` 与按 `inputFileFormats` / 魔数校验 PNG/JPEG/WebP/MP4/MOV/MP3/WAV），未命中秒传时向预签名 `upload.url` 发 PUT——**该 PUT 只带上游给定的 `upload.headers`，绝不携带业务 `Authorization` / `Cookie`**；URL 形式的参考素材下载带严格 SSRF 防护（禁内网/私网/元数据地址、DNS 固定 IP 防 rebinding、限 2 次重定向与字节上限）。

对应新增 4 个配置（全部在 `upstream` 段，**保存即热生效**，不进重启清单；面板「配置 → 上游与高级」有控件）：

| 配置键 | 默认 | 说明 |
|---|---|---|
| `upstream.miora_media_enabled` | `true` | miora 图像/视频总开关（`*bool` 缺键默认 true） |
| `upstream.miora_default_image_model` | `""` | 缺省 miora 图像模型覆盖；空串 = 跟随上游 `default_model` |
| `upstream.miora_default_video_model` | `""` | 缺省 miora 视频模型覆盖；空串 = 跟随上游 `default_model` |
| `upstream.miora_image_timeout_seconds` | `180` | miora 单次出图总预算秒数（填 `0` 恢复默认 180；或 `30..600`，禁止 `1..29` 过小值防掐断同步出图；面板输入框留空表示不修改当前值） |

### 生图 / 改图

```bash
curl -s http://127.0.0.1:7863/v1/images/generations \
  -H "Authorization: Bearer $WB2API_KEY" -H 'Content-Type: application/json' \
  -d '{"prompt":"一只戴礼帽的柴犬，像素风","size":"1024x1024"}'

# 改图：image 支持公网 URL / data: URL / multipart 文件
curl -s http://127.0.0.1:7863/v1/images/edits \
  -H "Authorization: Bearer $WB2API_KEY" -H 'Content-Type: application/json' \
  -d '{"model":"cn:hunyuan-image-alpha-edit","prompt":"把背景换成星空","image":"https://…/in.png"}'
```

回执**原样透传**上游（`{created, data:[{url}], usage:{credit, …}}`），网关不转存字节——图是签名直链，约 24h 有效，要长期保存请自行落盘。实测 5.71 积分/张（`cn:hunyuan-image-alpha`）。

> 改图的输入图必须是上游**取得到**的地址。拿「刚生成的那张图的签名直链」直接回投给改图接口，实测上游会回 `invoke model error`（它取不到/不认那个 URL）；用 `data:` URL 或自己可控的公网地址最稳。

### 出视频（异步任务）

```bash
# 提交（缺省就是异步：秒回 task_id，不占连接等出片）
curl -s http://127.0.0.1:7863/v1/videos/generations \
  -H "Authorization: Bearer $WB2API_KEY" -H 'Content-Type: application/json' \
  -d '{"prompt":"一杯热咖啡，热气缓缓上升","seconds":4}'
# → {"id":"1312831544-WandVideo-…","object":"video","task_id":"…","status":"queued", …}

# 查（GET 不阻塞：立刻回当前状态；status=completed 时 data[].url 就是成品）
curl -s http://127.0.0.1:7863/v1/videos/1312831544-WandVideo-… \
  -H "Authorization: Bearer $WB2API_KEY"

# 非要同步也行（自己的请求预算够长再这么用：minimax 约 124s、kling 约 473s）
curl -s http://127.0.0.1:7863/v1/videos/generations \
  -H "Authorization: Bearer $WB2API_KEY" -H 'Content-Type: application/json' \
  -d '{"prompt":"一杯热咖啡，热气缓缓上升","seconds":4,"wait":true,"timeout_seconds":900}'
```

请求参数：`prompt`（必填）、`model`、`seconds`（实测 4-15）、`resolution`、`aspect_ratio`（`16:9` / `9:16` / `1:1`）、`negative_prompt`、`enable_audio`（默认 `true`）、`watermark`（默认 `true`）、`image`（图生视频，公网/签名 URL）、`last_image`（尾帧）、`reference_images` / `reference_videos` / `reference_audios`（参考素材，`["url", …]` 或上游原形 `[{"image_url": …}]` 都收，网关补成上游的对象数组）、`wait`（缺省 `false`，异步秒回 `task_id`；`true` 才同步等到出片）、`timeout_seconds`（同步等待上限，配合 `wait:true` 生效：缺省 900，封顶 1800）。除 `wait` / `timeout_seconds` 与三个 `reference_*` 的形状转换外，都原样交给上游。

回执（出片后）：

```json
{"id":"…","object":"video","task_id":"…","status":"completed","model":"cn:minimax-video-h3",
 "created_at":1793801279,"completed_at":1793801403,"size":"768P","seconds":4,
 "data":[{"url":"https://aigc-output-video-….cos.ap-guangzhou.myqcloud.com/….mp4?q-signature=…"}],
 "videos":[{"url":"…"}],
 "usage":{"credit":57.14,"output_video_tokens":200000,"output_video_duration":4,"output_video_coefficient":1},
 "hint":"视频地址是签名直链（约 12 小时有效）；需要长期保存请自行落盘。"}
```

实测口径（2026-11-04，CN 池）：

| 模型 | 请求 | 实际扣费 | 出片耗时 | 回执 size |
|---|---|---|---|---|
| `cn:minimax-video-h3` | 4s / 16:9 / 有声 | 57.14 | ≈124s | `768P` |
| `cn:minimax-video-h3` | 4s 图生视频 | 57.14 | ≈124s | `768P` |
| `cn:kling-video-v3` | 4s（实际出 5s） | 102.86 | ≈473s | 不回该字段 |

几个必须知道的坑：

- **上游不校验 `aspect_ratio` / `resolution`**：`4:3`、`999x999` 都能提交成功并正常出片。网关同样不假装校验（只把合法值写进文档），免得把上游未来支持的比例挡在外面。
- **上游 `usage` 只回一次**：第一次查到 `completed` 时回，之后重复查询没有 `usage`（kling 连 `size` 都不回）。网关在任务台账里缓存这次用量，重复查询照样能拿到 `credit` / `size` / `seconds`。
- **计费只记一次**：提交不扣钱，出片完成那一刻按 `usage.credit` 记一次（任务台账里的「已记账」标记 + 同步/异步两条路径共用同一把锁），重复查询、并发查询都不会重复记账。
- **任务是账号级可见**：上游任务只对提交它的账号可见，账号结构里没有数字租户 id 可以反推，所以网关自己维护「task → 账号」台账；**台账在进程内存里**，重启后查询会退化成逐个账号试、命中即收养（此时若上游不再回 `usage`，这次查询就不带积分明细，但也不会重复扣费）。
- **kling 慢一个量级**：minimax 一出片约 124s、kling 约 473s，所以 `POST /v1/videos/generations` **缺省异步**——秒回 `task_id`，出片后自己 `GET /v1/videos/{id}` 取。以前缺省是同步等到出片，但任何客户端的单次请求预算都远小于出片时长（实测 DSH 插件 dsh-imagegen 的提交预算是 120s），提交必然在 120s 被客户端掐断：上游任务已建好、积分照扣，客户端只看到断连（面板日志里就是 `video | 499 | total=120.0s | out=interrupted`）。要同步必须显式 `wait=true`，那等于自己认下这段等待预算。
- **MCP 侧仍默认阻塞**：`generate_video` 的工具描述承诺「默认阻塞等到出片」，所以 MCP 入口在调用方没写 `wait` 时自己补一次 `wait:true`；显式 `wait:false` 照旧秒回 `task_id`，再用 `get_video_task` 收片。

### 生 3D（异步任务，默认关闭）

> **状态说明（请先读）**：这条链路要的是官方签发的 `ck_t_` 形式**临时云凭证**，不是账号的 OAuth
> access token。签发协议已从官方桌面客户端（5.9.3）静态提取并于 **2026-11-14 真机验证通过**：
> 网关默认用已登录账号自己的 access token 调官方 `/v2/api-keys` 自动签发（与官方客户端
> `connect_cloud_service` 同款行为），提交 → 轮询 → 终态 → 计费 → 产物下载全链路实测可用，
> 约 30 积分/次（3.1 文生 + PBR），产物为 COS 签名直链。

开启（`config.json`）——默认零配置，打开开关即可：

```json
{
  "features": {
    "three_d_enabled": true
  }
}
```

凭证怎么来（`features.three_d_auto_token`，默认 true）：

- **自动签发**：网关拿提交账号的 access token 调 `POST /v2/api-keys`
  （body `{name:"workbuddy-connect-cloud-service", expire_in_seconds:900, temporary:true}`）换
  `ck_t_`，按账号缓存到过期前，上游 401/403 拒绝时自动重签；并发同账号只签一次。请求的 900s
  TTL 上游并不严格执行（实测签发 27 分钟后仍有效）。静态 API Key 账号（`ck_`/`pt_` 前缀）没有
  OAuth 身份，签不出来，该账号的 3D 请求回 503。
- **手工覆盖**：`three_d_temp_tokens` 仍然可用，键是账号 UID、`"*"` 兜底；填了的账号直接用手工
  凭证、不再签发。显式 `"three_d_auto_token": false` 可整体退回「只用手工凭证表」。
- 凭证只进内存，不写日志、不回显到面板、不进错误信息。

`three_d_temp_tokens` 的键是账号 UID，特殊键 `"*"` 作为兜底（不区分账号的凭证）。凭证只进内存，
不写日志、不回显到面板、不进错误信息；官方 TTL 未证实，过期后上游会拒绝，换一份即可。

```bash
curl -s http://127.0.0.1:7863/v1/3d/generations \
  -H "Authorization: Bearer $WB2API_KEY" -H 'Content-Type: application/json' \
  -d '{"prompt":"Q版古代灯笼，PBR材质","model":"3.1","enable_pbr":true}'
# → {"job_id":"…","status":"SUBMITTED"}

curl -s http://127.0.0.1:7863/v1/3d/tasks \
  -H "Authorization: Bearer $WB2API_KEY" -H 'Content-Type: application/json' \
  -d '{"job_id":"…"}'
```

MCP 对应 `generate_3d` / `get_3d_task`（开关关闭时这两个工具不出现在 `tools/list` 里）。文本、`image_url`、`image_base64` 或 `multi_view_images` 至少给一种；支持 `model=3.0|3.1`、`enable_pbr`、`face_count`（10000～1500000）、`generate_type`、`polygon_type`、`result_format`。`LowPoly` 需要 3.0；`Sketch` 需要 prompt 加图片，不支持 3.1；`polygon_type` 仅用于 LowPoly。多视角需同时给单图 `image_url`/`image_base64`，不能与 prompt 同时提供；视角枚举为 `back`、`left`、`right`、`top`、`bottom`、`left_front`、`right_front`。默认 `wait=false`；`wait=true` 时每个进程最长等待 600 秒，`timeout_seconds` 只能把这段时间**缩短**、不能延长。

几个边界要清楚：

- **凭证缺失 / 开关关闭**：分别是 `503 three_d_credential_missing` 与 `403 three_d_disabled`，都不打上游。
- **上游鉴权**：TC3-HMAC-SHA256，`Credential=hy-3d.<临时凭证>`，service `ai3d`、version `2025-05-13`、region `ap-guangzhou`；签名算法与凭证签发均已真机验证。
- **查询回到提交账号**：任务台账在进程内存；**重启后**查询退化为有界探测（与视频同一套：负缓存 / 每分钟额度 / 换号），命中即收养。探测撞限流只暂停探测，不罚账号。
- **记账**：查到终态且有 `ResultCreditConsumed` 时按积分记一次，重复查询、并发查询都只记一次；用量快照存在台账里，后续查询仍能看到 `usage.credit`。
- **重启收养终态任务不补记账**：避免给重启前可能已经记过的任务重复计费；若从未观察过终态，重启后才查到 DONE 的任务可能漏记。
- **单租户前提**：网关只有一个共享 API key，台账只记「提交账号」不记「调用方」——持有 key 即可查任意 `job_id`。这与视频功能是同一信任模型，多租户场景请勿直接暴露。

### MCP 端点（`POST /mcp`）

MCP 端点走 **Streamable HTTP** 的纯 POST 形态（不提供 SSE 流、不维护 session）：客户端发一条 JSON-RPC 就回一条 JSON-RPC。鉴权与 REST 相同（`Authorization: Bearer <api_key>`）；`GET /mcp` 回 405 + `Allow: POST`（客户端据此退回纯 POST）。

```bash
curl -s http://127.0.0.1:7863/mcp \
  -H "Authorization: Bearer $WB2API_KEY" -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"c","version":"0"}}}'
```

工具（7 个；`generate_3d` / `get_3d_task` 仅在 `features.three_d_enabled` 打开时出现，`strip_watermark` 仅在 `features.watermark_strip_enabled` 打开时出现）：

| 工具 | 说明 |
|---|---|
| `list_generation_models` | 列可用的生图 / 出视频模型（读目录旁路缓存，不打上游），带计费与直链时效说明 |
| `generate_image` | 文生图，参数 `prompt`（必填）、`model`、`size`、`quality`、`n`；同步回 URL |
| `edit_image` | 改图，参数 `prompt`（必填）、`image`（URL 或 `data:` URL，必填）、`model` |
| `generate_video` | 出视频，参数 `prompt`（必填）、`model`、`seconds`、`resolution`、`aspect_ratio`、`negative_prompt`、`enable_audio`、`image`、`last_image`、`wait`（缺省 `true`） |
| `get_video_task` | 查任务 / 收片，参数 `task_id` |
| `generate_3d` | 文生 / 图生 3D，默认返回 `job_id`；支持模型版本、PBR、面数和多视角输入 |
| `get_3d_task` | 查 3D 任务，参数 `job_id`；返回 GLB/OBJ 产物与实际积分用量 |

客户端配置（Claude Code / DSH / 任何支持 HTTP MCP 的宿主）：

```json
{"mcpServers":{"wb2api":{"type":"http","url":"http://127.0.0.1:7863/mcp",
  "headers":{"Authorization":"Bearer <api_key>"}}}}
```

约定：**工具执行失败**（上游 4xx/5xx、任务 failed）回 `result.isError=true` + 上游原话进 `content[0].text`，让模型自己读到「时长只支持 4-15 秒」这类可行动信息；**参数不合法**（缺 `prompt` / 缺 `task_id` / 未知工具）才走 JSON-RPC `-32602`。工具调用内部直接复用网关自己的 HTTP handler（`httptest` 形态），所以换号、错误策略、记账、请求日志与 REST 完全同一条路径——不会出现「REST 记了账、MCP 漏了账」这种分叉。

### 去水印（可选，默认关闭）

成品右下角有「AI生成 / WORKBUDD>.」水印。它是**白色半透明**、锚在右下角（距右边 / 下边各约 10px）：1024 / 1536 边长档量出来固定 **111×51px**，1344×1792 档约 126×80px，**不随画布缩放**。

两条路，按需选：

1. **白底上它本来就不显眼**——纯白区像素均值 255.0 / 标准差 0.1，成品最终排在白底上时肉眼看不出来，可以不处理。
2. **要彻底去干净就裁**：让画面底部真有一条纯白留白，再把这条留白整条裁掉，水印必然一起消失（水印最高约 80px，留白 ≥ 90px 才安全）。

模型不总肯留白（实测：杯子 38.5%、猫 31.2%、深色木桌那张只有 1.0%），所以稳的打法是两步：

```bash
# 1) 生成时直接要留白（不给白边就补一刀）
curl -s http://127.0.0.1:7863/v1/images/generations   -H "Authorization: Bearer $KEY" -H "Content-Type: application/json"   -d '{"model":"cn:hunyuan-image-alpha","size":"1024x1536",
       "prompt":"……；画面最下方三分之一是完全纯白留白，不要有任何物体、阴影、反光、文字"}'

# 留白不够？用改图补一条白边（约 5.71 credit）
curl -s http://127.0.0.1:7863/v1/images/edits   -H "Authorization: Bearer $KEY"   -F image=@photo.png   -F 'prompt=把图片最下方约三分之一区域涂成纯白色（#FFFFFF）空白留白，不要改变上方画面'

# 2) 裁掉留白（本地解码裁剪，不扣积分）
curl -s http://127.0.0.1:7863/v1/images/strip-watermark   -H "Authorization: Bearer $KEY" -H "Content-Type: application/json"   -d '{"image":"https://….myqcloud.com/….png","min_blank_px":90}'
```

回执（`data_url` 是裁好的图，`return:"meta"` 时只回数字不返回图）：

```json
{
  "object": "image.strip",
  "width": 1024, "height": 1536, "out_width": 1024, "out_height": 944,
  "boundary": 944, "blank_px": 592, "blank_ratio": 0.385, "blank_lum": 254.4,
  "min_blank": 90, "white_lum": 248, "safe": true, "format": "png",
  "data_url": "data:image/png;base64,…",
  "usage": {"credit": 0, "hint": "本地后处理，不消耗上游积分"}
}
```

参数：`image`（必填：上游产物域 URL / `data:` URL / 裸 base64）、`min_blank_px`（默认 90）、`keep_blank`（裁完在内容下方留几像素白边，默认 0）、`format`（`png` / `jpeg`，省略跟随输入）、`quality`（JPEG 默认 92）、`return`（`data_url` 默认；`meta` 只回数字，适合先校验留白够不够）。

留白不够时回 **422 `no_blank_strip`**，`gateway_hint` 里带实测数字和下一步（先 `edit_image` 涂白）。MCP 侧同名工具 `strip_watermark`，回 MCP `image` content（base64）+ 文本元数据。

开关 `features.watermark_strip_enabled`（默认 `false`，面板保存后热生效）：关着时端点回 **403 `watermark_strip_disabled`**，MCP 的 `strip_watermark` 也不出现在 `tools/list` 里，其它生成接口完全不受影响。默认关是因为它要把成品图回读、解码、再 base64 回传（1024×1536 PNG 约 2.5MB → base64 3.4MB），只在真要彻底去水印时划算。

边界：只裁「整条纯白留白」，不做 inpainting；`min_blank_px` 调小会切到画面内容；裁切会改画幅，介意就 `keep_blank` 少裁一点。图片地址只允许上游产物域（`.myqcloud.com`），防止被当成 SSRF 跳板。

## 代理池与账号绑定

面板「代理池」支持一行一个批量添加，接受 `http`、`https`、`socks5`、`socks5h` URL，包括用户名密码。空行忽略，重复项跳过，无效行单独报告，其他有效行仍保存。例如：

```text
http://user:password@127.0.0.1:8080
https://127.0.0.1:8443
socks5://user:password@127.0.0.1:1080
socks5h://127.0.0.1:1081
```

账号池每行的代理菜单保存后立即生效：

| 模式 | 出站行为 |
|---|---|
| 默认随机 | 从可用节点里挑一条并**保持一段时间**（出口租约，默认 30 分钟）；租约期内同一账号固定走同一条节点，到期才换一条（尽量换不同的）；该请求的重定向和响应流始终同一节点 |
| 直连 | 使用原有直连传输 |
| 固定代理 | 只用绑定节点；节点故障时保留绑定并返回代理错误 |
| 固定地区（绑定请求） | 请求体 `{"mode":"region","region":"CN|广东"}`：按出口画像的地区分组，在同地区启用且未判不健康、未达绑号上限的节点里选绑号最少的一条，落盘为 `region` 绑定（`region` + 当前 `proxy_id` + `auto:true`）；之后当前节点故障只在本地区内换节点 |

**出口租约**（`lease_minutes`，缺键 = 30 分钟，面板「自动测活设置」可改）：账号行选「默认随机」时，同一个号在租约期内**固定走同一条节点**，到期才重新挑（按「当前被租账号数最少」优先，并尽量避开原节点）。原实现是每个请求重抽节点——同一个号的连续请求从不同 IP 出去，在多账号场景里这比固定更显眼：风控看的是「这个账号的出口在变」。租约只存内存，重启后重新挑；节点被停用/删除/探测失败、或分区默认出口改动时，指向它的租约立即失效并重挑（否则「停用」对已租出去的号不生效）。设 0 可退回每请求重抽（不推荐，留作回滚）。想让某个号**永久**固定就写成固定绑定（账号行下拉，或下面的批量分配）。

**批量分配出口**（面板「代理池 → 批量分配出口」，`POST /panel/api/proxies/distribute`）：把账号摊到**启用**的节点上并写成固定绑定，按「该节点已绑账号数最少」优先，账号按 UID 排序遍历——同一批输入必得同一结果。候选集只看「启用」，**不看瞬时探测健康**——一次探测抖动就让整批号换出口，正是要避免的漂移。一条启用节点都没有时返回 400，不静默什么都不做。

跳过规则都是刻意的：**已绑在可用节点上的账号重跑也不动**（出口频繁变动本身就是风控信号，而「重跑一次全池换 IP」正是要避免的）；`overwrite` 的语义是**修复**——只把绑在已删/停用节点上的号改写到现有节点；显式「直连」与该域默认直连一律不动。号多于节点时结果里如实告警「做不到一号一 IP」。账号清单由服务端从账号池取（`uids` 可选，用于只分配选中的几个），不接受前端传来的「当前页」——否则会变成只分配看得见的那 25 个。

**⚠️ 配之前先确认「节点」是不是真的不同出口**：不同端口 ≠ 不同 IP。实测 v2rayA 的 20170/20171/20172 三个端口只是同一个 `v2raya_core` 的三个 inbound（SOCKS5 / HTTP / HTTP），**出口 IP 完全相同**——把 26 个号分到这三条「节点」上，风控看到的仍是同一个地址，而且因为集中反而更显眼。逐个验证：

```bash
for p in 20170 20171 20172; do echo -n "$p: "; curl -s -m 10 --socks5-hostname 127.0.0.1:$p https://api.ipify.org; echo; done
```

输出里出现不同 IP 才算多条出口。全一样就先在 v2rayA 里配多个服务器 + 负载均衡/分流。

容器连宿主机上的代理还有两个前提：`v2raya_core` 默认只绑 `127.0.0.1`（容器访问不到），且常有 `-A INPUT ! -i lo -p tcp --dports 20170:20172 -j DROP` 这类显式防火墙（那是刻意的安全设计）。最省事且不破坏原设计的做法是让容器用 `--network host`。


分区默认出口（面板「代理池 → 分区默认出口」）按 realm 指定：`cn` 与 `global` 各一条，账号行没单独指定代理时取它。查表顺序是**账号绑定 > realm 默认 > 随机池 > 直连**——账号行里点过「直连」的号不会被 realm 默认覆盖。

**地区自动分组与分配**：代理出口画像里的国家、省级地区和城市（`ip-api.com` 的 `country` / `regionName` / `city`）会在面板「代理池」里按 `region_key`（国家码 + 省级地区，如 `CN|广东`）自动分组、显示分组统计并可按地区筛选；香港、澳门、台湾、新加坡按地区级（`HK`/`MO`/`TW`/`SG`）分组，避免 ip-api 的区/县/英文名把同一地区拆碎，台湾显示名统一为「台湾」。没有画像的节点归「未知地区」，不参与按地区自动分配。账号行的代理下拉和「添加账号」的出口下拉都按地区分组，并提供「固定地区」。`proxy-pool.json` 的 `settings.max_bindings_per_proxy`（默认 `0` = 不限）限制按地区分配时每个代理最多绑几个号；达到上限或同地区没有可用节点时分配报错，不会超绑。**固定地区绑定**（`mode:region`）在节点被判不健康（连续失败达到 `failure_threshold`）后立即在本地区内换到绑号最少、未到上限的可用节点；同地区没有可用节点就保持原绑定，绝不跨地区，手工指定/直连绑定不动。旧式 `fixed + auto` 绑定仍按 `settings.rebind_minutes`（默认 `0` = 关闭）的连续不可用分钟数改绑；该设置不影响 `region` 绑定。改绑在代理测活结果更新时检查，`downSince` 仅保存在内存（重启后重新计时）。

池为空时默认随机使用直连。池中已有节点但没有可用节点时返回错误。代理故障不处罚账号，不触发额外换号重试。聊天、图片、搜索、嵌入、token 刷新、余额和账号后台任务使用同一账号路由入口。加号（OAuth 登录）另有一条专用规则，见下；更新下载沿用原出站行为。

**加号出口（`features.login_bind_proxy`，缺省 `true`，热生效）**：登录那一刻账号还不存在，上面那张查表三级在它身上全部落空，旧行为必然是直连机房 IP。打开这个开关后，`POST /panel/api/login/start` 先从号池里挑一条**启用**节点（优先「启用且健康」，同档内取**已绑账号数最少**的一条），`auth/state`、`auth/token`、`login/account` 三个端点全部经这条出口发出；账号落盘后立刻写成该号的**固定绑定**，随后的注册激活、签到、余额刷新与所有任务/聊天都走同一条出口——「哪条 IP 注册的号就一直用哪条」。一条启用节点都没有（或开关关掉）时回落直连并在日志里留一行，不让没配代理的部署因此加不了号；有启用节点但一条都不健康时**仍从启用节点里挑**，宁可让这次登录报代理错误、用户重试，也不静默换成机房 IP。登录响应的 `proxy` 字段回显本次出口（`直连` 或 `代理 <节点名>`），完成时的 `login/poll` 也会回显绑定结果。按负载挑而不是随机挑是刻意的：随机下 10 个新号有相当概率全落在同一条出口上，而它们从此被钉在那里（绑定持久、批量分配又不重排可用节点上的号），「不同账号不同 IP」会悄悄落空——登录是唯一还能「自动摊开」的时机。面板「添加账号」弹窗的「出口」下拉可手动选择：`auto`（缺省，随机可用代理）、`direct`（直连，落盘后写 `direct` 绑定）、`region:<地区键>`（固定地区，同地区绑号最少且未到上限的可用节点）或具体节点 ID（落盘后写该节点的固定绑定）；对应请求体 `{"site":"cn","proxy":"auto|direct|region:<key>|<node id>"}`。`region:<key>` 落盘为 `region` 绑定，节点故障只在本地区内切换；`auto` 落盘为 `fixed + auto`，开启 `rebind_minutes` 后可被自动改绑；手动指定节点不带 `auto`。手动选择优先于 `login_bind_proxy` 开关。

HTTP/HTTPS 使用标准代理传输；`socks5` 在本机解析目标域名，`socks5h` 由代理解析。各节点复用独立连接池，沿用现有 DNS、TLS、响应头超时和流式空闲控制。禁用或删除只关闭空闲连接，在途请求继续完成。

**WARP 节点（`warp://`）**：面板「代理池 → 添加 WARP」调 Cloudflare 匿名注册（`POST https://api.cloudflareclient.com/v0a4005/reg`，流程同 3x-ui）生成 X25519 密钥，并加一条 `warp://<分配的 IPv4>:<私钥 hex>@<endpoint IP>:2408` 节点。隧道在进程内用 `golang.zx2c4.com/wireguard` + netstack 实现，不起 mihomo/Xray 子进程、不需要 tun 权限，出站只走 IPv4，域名由隧道内 1.1.1.1 解析。私钥只存在 `proxy-pool.json` 的节点 URL 的 password 位，面板与接口显示为 `password_set`。测活、地区分组、绑定、改绑与普通节点完全一致。限制：部署机必须能出 UDP 2408；同一私钥只能建一个会话（一节点一份设备，随节点删除/重置关闭）；换出口 = 删除节点后重新添加；`warp://` 只由这个按钮生成，批量导入/订阅解析仍只认 `http`/`https`/`socks5`。代价是引入 wireguard-go 依赖（二进制约 +4MB）。

自动测活默认每 60 秒运行，单次超时 10 秒，最多 8 个节点并发。默认检测 `https://www.workbuddy.cn/`，最终响应为 2xx/3xx 即成功。新增节点与重启后的节点先检测，首次成功后进入候选；连续失败 3 次自动禁用，之后连续成功 2 次恢复。面板可修改 URL、间隔、超时与阈值，也可单独或全部检测。手动禁用优先，检测成功仍保持禁用。业务限流、余额不足等响应不影响测活状态。

`features.proxy_exit_lookup`（缺省 `true`，热生效）打开后，代理健康探测成功时**经该代理**向 `ip-api.com` 查一次出口画像（出口 IP、国家、省级地区、城市、住宅或机房、ISP、ASN），每个节点 6 小时内不重查，面板代理行显示出口信息，出口 IP 变化时打一行日志；账号代理下拉与「添加账号」出口下拉的选项也带上出口 IP 便于按出口选择。出口画像同时用于面板的地区自动分组和按地区自动分配；查不到就空着，归「未知地区」。用途包括排查「同一机房的多个出口一起被降权」和把不同账号分散到不同地区出口。不想让节点访问第三方时显式写 `false`；免费档只有明文 HTTP，代理运营方能看到这次请求。

**订阅/节点变动后的自动修复**：订阅更新常把旧节点整条换掉（URL 变了就是新节点），绑在已删节点上的号会失去出口。进程每分钟检查一次（内部节流 10 分钟），把这些**孤儿绑定**迁到现有节点并打一行日志；绑在**停用**节点上的号不迁——停用是运维的临时决定，自动迁走等于把决定抹掉。

节点、手动启停、账号绑定与测活设置原子保存到 `state_file` 同目录的 `proxy-pool.json`，健康状态仅保存在内存。代理列表、接口响应和错误日志不返回密码；编辑时密码留空保持原值，从 URL 删除用户名可移除认证。被账号或 realm 默认引用的节点禁止删除（HTTP 409），需先解除引用；从面板删除账号时同步清理绑定。

管理接口沿用面板鉴权：

| 方法 | 路径 | 用途 |
|---|---|---|
| GET / POST | `/panel/api/proxies` | 列表与批量添加（`{"lines":"..."}`） |
| POST | `/panel/api/proxies/warp` | 注册一个 Cloudflare WARP 匿名设备并加为节点（返回 `id`） |
| PATCH / DELETE | `/panel/api/proxies/{id}` | 编辑（`name`、`url`、`password`、`enabled`）与删除 |
| POST | `/panel/api/proxies/{id}/check` | 排队检测单个节点 |
| POST | `/panel/api/proxies/check` | 排队检测所有节点 |
| PUT | `/panel/api/proxies/health` | 保存 `url`、`interval_seconds`、`timeout_seconds`、`failure_threshold`、`success_threshold`、`lease_minutes`（0 = 关闭租约）、`max_accounts_per_node`、`preferred_countries`、`max_accounts_per_exit_ip`、`prefer_distinct_exit_ip`、`probe_urls`、`probe_mode`、`max_bindings_per_proxy`（每代理绑号上限，0 = 不限）、`rebind_minutes`（旧式自动绑定连续不可用改绑分钟，0 = 关） |
| PUT | `/panel/api/accounts/{uid}/proxy` | 保存 `{"mode":"random"}`、`{"mode":"direct"}`、`{"mode":"fixed","proxy_id":"..."}` 或 `{"mode":"region","region":"CN|广东"}`（固定地区，响应带当前 `proxy_id`；节点故障只在本地区内切换） |
| PUT | `/panel/api/proxies/realm/{realm}` | 保存 `cn` / `global` 的分区默认出口（`random` / `direct` / `fixed`，不支持 `region`） |
| POST | `/panel/api/proxies/distribute` | 批量分配：`{"realm":"cn"\|"global"\|""","overwrite":false,"uids":[...]}`；返回 `assigned` / `skipped` / `nodes` / `per_node` / `warnings` |
| POST | `/panel/api/proxies/repair` | 手动修复：`{"uids":[...],"realm":"cn"\|"global"\|"","include_unhealthy":true,"include_retired":true,"dry_run":true}`（`dry_run` 默认 `true`，显式 `false` 才落盘）；返回 `moves` / `skipped` / `summary` |

### 订阅内容直接导入

除了逐行 URL，同一个输入框也接受**订阅正文**，自动识别三种形态：

- 明文 URI 列表（一行一个，`#` 开头为注释）；
- 整段 base64 订阅（机场/V2Ray 常见形态）；
- Clash / mihomo 的 YAML 配置全文（只取 `proxies:` 段，`proxy-groups:` 等一概不看）。

`ss` / `vmess` / `vless` / `trojan` / `hysteria2` / `tuic` 等协议**不由本网关解析**——传输层只支持 `http`/`https`/`socks5`。这些节点不会被静默丢弃：导入结果里单列「不支持 N 个」并逐条给出协议名，可操作的做法是在本机另起一个 mihomo 导出 socks5 端口，再把那个 `socks5h://` 地址导入（本机 Clash 的 mixed 端口优先用 `socks5h`，让 Clash 侧解析目标域名；用 `socks5` 时本机会先解析再发 IP，部分节点可能因此探测失败）。

### 订阅自动拉取与自动换线

除手工粘贴，网关也能**自己拉订阅**：面板「代理池」页的「订阅与自动换线」块里填一个订阅地址，网关按 `subscriptions.refresh_hours`（默认 6 小时）重新拉取，把里面的节点同步进池。

- **节点 ID 稳定**：同一条 URL 在多次拉取之间保持同一个节点 ID，绑在它上面的账号不受影响。
- **消失的节点先退役**：订阅里没有了、但还有账号绑着的节点会标成「订阅已下线」（不再选中），等账号迁走后才真正删除。
- **自动换线**：绑定的节点退役、或**持续**（超过 `subscriptions.switch_unhealthy_grace_minutes`，默认 10 分钟）探测不健康时，把账号迁到另一条节点——**同订阅优先**，同订阅没有健康节点才跨订阅；按「最少账号优先」挑。手工停用的节点不触发（那是运维的决定）。
- **退役修复与每日额度解耦**（`subscriptions.repair_retired`，默认 `true`）：节点已从订阅里消失时绑定必然失效，即使 `max_switch_per_day=0` 也会迁走（显式设为 `false` 才退回旧行为）。
- **每账号每日最多换一次**（`subscriptions.max_switch_per_day`，UTC+8 自然日；0 = 关闭自动换线）。额度用完后该号保持 503 到次日零点——防止「探测抖动 → 换 IP → 又抖 → 又换」的连环漂移。不健康换线计入额度；退役修复默认不计入阻塞。
- **大面积故障熔断**：`subscriptions.switch_max_accounts_per_tick`（单轮不健康换线上限，0 = 不限制）与 `subscriptions.switch_min_healthy_nodes`（健康候选下限，0 = 不启用）——超过任一阈值时本轮不执行不健康换线（退役修复不受限），避免宿主代理重启导致全池同时换 IP。
- **手动修复**：面板「订阅与自动换线」块提供「预览修复 / 立即修复」（`POST /panel/api/proxies/repair`，默认 `dry_run:true` 只预览、显式 `false` 才落盘），把绑在退役/已删/持续不健康节点上的号立即迁到健康节点；手工停用节点永远跳过，同订阅优先，遵守容量/国家偏好/同出口 IP 规则。
- **可观测性**：`GET /panel/api/proxies` 的 Snapshot 新增 `auto_switch_enabled`、`switch_summary`（待修复/阻塞分类计数）、`capacity_headroom`（启用且健康节点剩余容量；`-1` = 不限）；`max_switch_per_day` 为 0 时也原样返回（前端据此显示「自动换线：关闭」）。`GET /healthz/proxy` 新增 `bound_unhealthy_accounts`、`switch_blocked_accounts`、`capacity_headroom`。换线被阻塞时经 `alerting` webhook 推送聚合告警（5 分钟节流）。
- **同出口 IP 防护**（可选，需 `features.proxy_exit_lookup` 打开且有新鲜画像）：`max_accounts_per_exit_ip`（单出口 IP 最多账号数，0 = 不启用）与 `prefer_distinct_exit_ip`（换线时排除与旧节点相同出口 IP 的候选）。画像未知/过期时不排除，保持旧行为。
- **多探针健康检查**：`health.probe_urls`（空 = 用 `health.url`）与 `health.probe_mode`（`any` 默认，任一成功即健康 / `all` 全部成功才健康），适合 CN/global 双域部署。
- **按需探测**：fixed 绑定节点不可用时请求路径只做非阻塞标记并唤醒探测循环（10 秒去抖），缩短发现/恢复延迟；错误语义仍是 `no healthy proxy available`，不在请求路径做网络 I/O。
- 注意：机场轮换凭据会把所有节点 URL 换掉，于是每个账号各换一次、当天剩余时间一半账号 503。这是限次规则按设计生效的结果。

**SSRF 防护**（`subscriptions.ssrf_mode`，默认 `strict`）：订阅 URL 是用户填的地址，网关去 GET 它就是 SSRF 面（内网探测、云元数据端点）。两种模式：

- `strict`（默认）：只允许 `subscriptions.ssrf_allow_hosts` 里的主机（裸主机名或 `.后缀`）。**私网 IP 放行**——允许的主机是运维显式担保的，这样局域网自建的 subconverter（如 `192.168.1.10:25500`）才可用；云元数据地址仍拦。
- `lenient`：不要求白名单，但仍拦全部内网 / 回环 / 链路本地 / CGNAT / 元数据地址。

两种模式共同遵守：只允许 http(s)、拒绝 userinfo 与 fragment、**不跟随重定向**（跟一跳就能绕过白名单与 IP 校验）、4 MiB 字节上限、20 秒超时、**拨号前按解析出的真实 IP 再校验一次**（防 DNS rebinding——只在填 URL 时校验主机名挡不住第二次解析）。订阅 URL 含 token，接口只回脱敏形态（`https://host/path/***`），不进日志与错误文本。

仍然可以**手工粘贴**订阅内容（明文 URI / base64 / Clash YAML 三种形态都能识别），不配订阅也能用。

## 额度窗口探针

上游的免费额度窗口按**首次请求**起算。某条「账号 × 模型」的配额打满后，上游 429 会给一个「将在 … 重置」的绝对时刻；到点之后如果没有任何请求进来，新一轮窗口就不会开始，额度一直空转——等下一条真实请求进来，起点才被动落到那一刻，中间那段白扔。

网关原来的处理到「解除冷却」为止（允许请求进来），是**被动**的。`schedule.window_probe_enabled`（默认 `true`）打开后，429 带重置时刻时会登记一条窗口（落 `state.json` 的 `model_windows`，跨重启存活），到点由排程主动发一个最小请求（`max_tokens=16`、单条 user 消息）把新一轮窗口的计时起点钉住。

四种结果的处置：

| 探针结果 | 动作 |
|---|---|
| 2xx | 清掉该 (账号, 模型) 的 6004 冷却，删窗口记录 |
| 429 + 更晚的重置时刻 | 换成上游新给的墙钟，计数归零（确实进入了新一轮等待） |
| 429 + 同样/更早的时刻 | 上游还没放开：计数 +1，15 秒后重试 |
| 其它错误 | 同样重试；连续 20 次（约 5 分钟）放弃，下一次真实 429 会重新登记 |

刻意**不**做主动扫描「还没被限流的配额线」（那是另一种功能：请求量随账号 × 模型数增长，与「已知满了、只等起窗」不是一件事）。账号被停用时探针不发请求，只把记录往后推。

## 🎯 成长任务一键完成（17/18）

官方「成长计划」的 18 个成长任务中，**17 个可在面板上一键纯 API 完成**——无需安装官方客户端、无需人工交互，点一下「一键完成」即自动推进进度、等待异步计分落定并**自动领奖**。剩余任务展示操作指引。

### 任务覆盖与奖励

| 任务 | 奖励 | 一键完成方式 |
|---|---|---|
| `first_buddy` | +300c +8e | 解锁上报 → 同意协议 → 领养第一只 Buddy |
| `create_canvas` | +300c +5e | 设计画布创建事件组（Ardot 遥测） |
| `chat_5` | +100c | 对话活跃上报 ×5（自动补足差额） |
| `Model_chat_GLM5.2` | +100c +5e | glm-5.2 真实对话一次（发一条短消息） |
| `RichMeow_Chat` | +100c +5e +UR Buddy | 桌面端对话事件链（6 事件，含成功回执） |
| `Buddy_App` | +100c +5e | Buddy 应用「发现→进入→授权」事件链 |
| `Buddy_App_QQ` | +50c +5e | 企鹅教师助手进入事件链（与上一条共用） |
| `automation_1` | +100c +5e | 定时任务创建成功事件 |
| `Library_read` | +100c +5e | 资料库阅读点击（web 域上报） |
| `template_5` | +100c +5e | 模板使用事件组 ×5 |
| `playbook_prompt` | +100c +5e | 灵感案例「做同款」发送事件 |
| `expert_5` | +100c +5e | 真实专家召唤+使用链 ×5（专家市场拉真实专家 → 真实对话 → 使用事件） |
| `Expert_team_use_3` | +100c +5e | 专家团召唤+使用链 ×3 |
| `Hp_Appearance` | +100c +5e | 主题设置 + 皮肤生效事件 |
| `Expert_lighthouse` | +100c +5e | 轻量云专家召唤+使用链（真实对话 requestId，**可免费领一个月轻量服务器**） |
| `skill_1` | +100c +5e | 真实对话 + 技能加载事件（skill_info） |

**全新账号一键全做完 ≈ +1950 credits +78 能量**，其中仅数个任务涉及真实对话（`Model_chat_GLM5.2` 一条、`expert_5`/`Expert_team_use_3`/`skill_1` 各数条 fast-model 短对话），其余全部为行为事件上报，零对话消耗。

### 不可自动的 1 个

| 任务 | 原因 |
|---|---|
| `Expert_Philanthropy` | 需真实捐款（服务端领奖时校验捐赠回执，已实测无法绕过） |

### 实现原理（简述）

任务计分走 `/v2/report` 行为上报，但**不同任务认不同客户端指纹**：CLI 指纹（`www.codebuddy.cn`）、桌面指纹（`copilot.tencent.com` + `desktopUAFor` 给出的桌面 UA + `workbuddy-desktop` 事件族）、web 指纹（`www.workbuddy.cn` + Node/axios 形态的 `/v2/report`）。网关为每类任务构造对应指纹的判据事件链（`internal/upstream/desktop.go`）；专家类任务额外要求真实专家 id 与真实对话回执（`internal/upstream/streak.go` 之外的 expert 序列）。上报 200 ≠ 计分——面板在执行后轮询任务进度，达标即自动调用 Web 域领奖接口。

> 两个曾经写错、已按真机抓包纠正的点：桌面 UA 不是硬编码版本号，而是与业务链路同源的 `desktopUAFor`（版本由配置驱动，当前 CN 5.13.2 / GL 5.12.5，内置 CLI 分别为 2.185.0 / 2.181.0）；**`/v2/report` 路径**不带 `x-client-platform`、`Origin`、`Referer` 或任何 `sec-ch-*`——官方 report 是纯 Node 形态的 11 个头，往这里补 Client Hints 反而是破功。别把两处混为一谈：`/console/account`（`profile.go`）与任务领奖端点（`tasks.go`）**确实**带 `x-client-platform: web`，那是另一条链，删了必坏。

> ⚠️ 行为事件按天幂等：重复点「一键完成」不会重复扣资源，已达标的任务自动跳过。
> 补充（issue #174）：**白名单外**的任务只要进度已达标也会入队，以「只领奖」形态执行（不跑任何动作、不消耗对话配额）——避免任务达标但没人 claim、积分卡在 2000/2100/2300 上不去。

### 🧭 任务中心（面板新视图）

「任务中心」视图把散落的任务能力收拢成一处：

- **全账号任务扫描**：一键拉取每个账号未完成且可自动化的成长任务（含小程序口径），列表一目了然
- **执行队列**：把待办按账号排队执行——账号内串行（与单任务/一键完成共用互斥锁），账号间可选并发（1-3）；执行进度实时更新到每个条目。**同一队列也可按排程每日自动跑**（`schedule.growth_hours`，默认 11 点；排程轮次账号间固定串行）
- **活动巡检 / 年报抽奖**（`POST /panel/api/campaign/sweep`，先只读预演、弹确认再执行）：自动发现当期运营活动（内置当期码 `campaign_annual_2026` / `campaign_202612` + 官方 banner 全部候选码），对国内个人号执行浏览任务 `viewed` 打点、已达标免费任务领奖（回读 `claimed_at` 确认入账）、**2026 年度报告隐藏任务**（`annual_report`）事件上报（回读 `completed_at`/`claimed_at` 确认完成，未确认绝不假绿，活动期 2026-12-28 ~ 2027-01-12）以及 **portal 活动转盘抽奖**（按剩余次数抽完、单活动封顶 20 次，12337/12338 繁忙与 12330/12352 协议未同意复用同一 `client_token` 幂等重试）；**付费/开通类任务（`claim_mode=auto`、`mutex_group=paid_once` 或含付费关键词）一律只读跳过**；国际版/企业号/API Key 不参与
- **实时任务卡**（`GET /panel/api/tasks/live`）：进入页面即拉，按所选间隔（关 / 1 / 2 / 5 分钟，默认 2 分钟，选择记在浏览器本地）自动刷新，不需要先点扫描；只有还有待办 / 可领 / 查询失败的账号才列任务，全部领完的只计入汇总。一轮对每个启用账号发一次任务表 GET（国内版小程序口径、国际版默认口径，失败不重试），后端缓存 60 秒（多标签页共用，`fresh=1` 在 15 秒内仍回缓存），同一时刻只跑一轮且在后台进行——请求最多等 25 秒，之后带着上一份快照返回（`refreshing: true`）。页面不在前台（切走视图 / 标签页在后台）不轮询，账号任务弹窗的 30 秒静默刷新同样遵守
- **日志分频道**：运行日志按「任务 / 对话 / 系统」三个频道筛选——对话流量再大，任务结果也不会被冲掉；日志条目带频道徽标与时间
- **错误汇总（按时间窗口）**：运行日志的「错误汇总」页签按 1 小时 / 6 小时 / 24 小时（默认）/ 7 天窗口聚合 WARN/ERR——优先读按天落盘的日志（重启后仍在），落盘未启用时退回内存环并提示覆盖范围。主表按「类型」汇总（次数、较上一窗口、涉及账号/模型数、首次/最近、活跃/已停止、24 桶分布条），点击展开到「账号 × 模型」明细；每条错误带问题域（账号/模型/请求/上游/任务/网关）与级别，`info` 类（客户端中断、续写救援等）折叠在下方独立区块。行内「确认」存服务端 `panel-error-acks.json`（与 state 同目录，跨浏览器一致）：确认后行仍显示（灰显），该错误再次发生自动回到未确认；页签徽标 = 未确认的严重+警告行数。

任务中心扫描会合并小程序口径待办（`Sequential_Tasks_*`，默认列表不可见）。accept 带登记回读：上游有过 200 但没落账的情况，未生效会再试一次。

### 🧱 模型规则（面板新视图）

贵模型（`deepseek-v4-pro`、`kimi-k3.1-pro` 这类）只给少数账号用，其余账号只跑便宜常用模型——否则一个号把自己的额度打穿，整个池子连便宜模型都跟着不可用。逐条点 `model_toggle` 太慢，所以做成「规则」：一条规则是一批模型 + 黑/白模式，挂到账号上即刻生效，改规则内容时所有挂了它的账号一起变。

- **黑名单（deny）**：规则里的模型对该账号不可用；**白名单（allow）**：只有规则里的模型可用。多条 deny 取并集、多条 allow 取并集，**deny 优先**
- 模型名可带 `cn:` / `global:` 前缀区分域；不带前缀＝两个域都命中。一条 allow 规则若在该账号所属域**一个模型都没命中**（典型的跨域误挂），视作没挂，不会把这个号静默封死（规则卡上标 `仅 cn 域` 提示）
- 与 `model_toggle` 手动单点开关叠加（任一为禁即禁），但**都优先于**自动冷却；规则不会自愈，重启后从 `state.json` 的 `model_rules` 恢复
- 规则卡片上的「应用」可一次给一批账号挂/摘同一条规则
- **积分线（`min_credits`，只对黑名单）**：填 N 后这条黑名单只在账号积分**低于** N 时生效——高积分的号照旧能用这些模型。用来治「同一批号有的还剩几千分、有的只剩几百」：把贵模型圈进一条带积分线的黑名单，低分的号自动不跑，余额涨回来自动恢复，不用改规则（issue #309）。余额未知（新号还没跑过余额刷新）按 0 算，也就是照拦。白名单配积分线会被拒绝：那会变成「低分号只能用这几个」，语义不同，请用黑名单圈出贵模型
- **按「N 日内到期」挂/摘规则（issue #409）**：账号表多一列「N 日到期」——列头 `−`/`+` 调 0~365 天（存本机偏好，按东八区自然日，含今天与第 N 天），单元格是这些天内到期批次的 `Σ remain`，悬停看逐日明细（`estimated` 标「推算」）。头部「执行」一键双向同步：N 日内有到期积分的号清空规则去烧快到期积分，没有的号挂满全部规则（已是目标态跳过）。头部「自动」三档：关 / 仅挂载（只给无到期号挂满，绝不去勾）/ 执行（双向）。自动档只在模型规则页每轮 overview 刷新渲染完后跑（切档本身不立即执行），串行请求、失败号 30s 冷却、与手动互斥、运行中切档即时生效（已发出的请求撤不回，运行中切「关」停发后续）。只看 overview 本地快照（零额外上游请求），期限数字随余额刷新漂移；面板关着不自动跑；禁用号也照列（到期列灰显、注「禁用号，快照冻结」，不计入到期汇总，手动/自动同步都不给它发写请求）；表头另有「账号状态」列（禁用 > 暂停 > 冷却/熔断/降权 > 保留积分 > 疑似登录失效 > 可用），列头 `- K` 为可用且无气泡状态里未挂规则的账号数（issue #409）

**错误码**：本域所有可选账号都被规则挡住某个模型时，`/v1/chat/completions` 回 **400 `model_not_allowed`**（不是 503 `no_healthy_account`——规则不会自愈，503 会被客户端当成上游抖动反复重试），`error.gateway_hint` 带 `model_rules: N/M account(s) blocked by model rules`。换模型才有用。

### 连登兑换与抽奖（自动）

成长中心连登档位（连续登录 7/14/28 天）兑换后发放积分 / 能量 / 补签卡 / **抽奖次数**，抽奖次数只能从兑换获得。网关把它挂在每日签到排程末尾自动跑闭环（见[定时任务](#定时任务)）：档位解锁当天自动兑换、有抽奖次数自动抽完，全程无需人工盯。

## 🪟 Windows 桌面使用（托盘 + 静默启动）

发布包用 `-H=windowsgui` 构建，双击 `wb2api.exe` 不再弹出 cmd 窗口；启动后自动用默认浏览器打开控制台，系统托盘右键菜单顶部显示「积分剩余/总额」与「今日消耗积分」（与控制台顶部卡片、用量页「今天」同源），并可「打开控制台」或「退出」（退出走完整优雅停机，池状态先落盘）。桌面日志按天写到 `%APPDATA%\workbuddy2api\wb2api-YYYY-MM-DD.log`（保留最近 7 天），窗口隐藏后仍可排障。

- 账号凭证默认平铺在 `%APPDATA%\workbuddy2api\workbuddy-<uid>.json`；旧 `./auths`、`%APPDATA%\auths` 和 `%APPDATA%\workbuddy2api\auths` 里的账号文件会尝试复制过去（同名文件不覆盖）。**任一旧账号复制失败或目标目录不可写时会保持原 `auth_dir`**，不会把号池切空；确认新目录加载正常后旧副本可自行删除。
- 面板 / 请求 / 任务日志仍与 `state_file` 同目录（默认 `./data/`），不随账号目录搬迁；旧日志文件不会自动迁移。
- 不需要自动打开控制台时设环境变量 `WB2A_NO_BROWSER=1`。
- 需要临时看控制台输出时设 `WB2A_CONSOLE=1`（自行用 `go build` 编译的 exe 才会生效；发布包本身是 GUI 子系统，没有控制台）。
- 自行编译隐藏 cmd：`go build -ldflags="-H=windowsgui" -o wb2api.exe ./cmd/server`。

### 非桌面 / 容器部署影响

- Linux / macOS 无系统托盘，**默认不自动打开浏览器**；需要时显式设 `WB2A_OPEN_BROWSER=1`，无头环境保持默认即可，不会每次启动去执行 `xdg-open`。
- 服务器 / 容器部署**不搬凭证目录**：`auth_dir` 默认仍是程序目录 `./auths`（`%APPDATA%` 那套只在 Windows 生效），`auths/` + `data/` 的挂载与备份习惯不变，升级不需要改路径。
- `login.sh` 默认仍写程序目录 `./auths`，与容器挂载流程一致；若服务端显式设置了 `auth_dir`（包括 Windows 桌面默认目录），给 `login.sh` 设同一个 `WB2A_AUTH_DIR` 指向**容器内实际路径**，不要直接写宿主 `$APPDATA` / `$XDG_CONFIG_HOME` 路径。备份 / 迁移也按实际 `auth_dir` 与 `state_file` 目录进行。
- **默认配置里的 `api_key` 是公开占位符（`test_key`），不是密码**：镜像内 `/app/config.json` 拷自 `config.example.json`，而 `docker-compose.yml` 默认对外监听（`WB2A_LISTEN=0.0.0.0:7863` + 端口映射）。程序现在**拒绝**在非回环监听下用空 `api_key` 或 `test_key` 启动（面板保存配置时同样拦），compose 部署请在 `.env` 里设 `WB2A_API_KEY=<随机串>`（`openssl rand -hex 24`）或改挂载的 `config.json`。曾经用 `test_key` 对外跑过的实例，换 key 之后还要轮换账号凭证（`accounts/export` 导出的 access/refresh token 都在公开 key 后面）。

## 🪟 Windows 常驻运行（开机自启 + 崩溃重启）

二进制**不自带守护**：进程退出后不会自己回来，也没有内置服务（SCM）模式。把面板当本地网关用时（上游客户端写死 `127.0.0.1:<端口>`），进程不在等于该 provider 整体不可用——客户端立刻拿到 `connection refused`，不会重试。所以「开机自启 + 退出即重启」得由系统侧提供，下面两种任选一种。

先确认三件事：`wb2api.exe` 的绝对路径（工作目录就是放 `config.json` 的地方）；配置里 `listen` 默认只绑 `127.0.0.1`，不用额外放通防火墙；手动跑一次能起（首次会自动生成含随机 `api_key` 的 `config.json`），再交给常驻项。

### 方案 A：NSSM（推荐，真正的服务）

NSSM 按「进程退出」拉起，不看退出码——面板无论因何退出都会回来，日志也一起接管：

```powershell
nssm install wb2api-panel 'C:\wb2api\wb2api.exe'
nssm set wb2api-panel AppDirectory 'C:\wb2api'
nssm set wb2api-panel Start SERVICE_AUTO_START
nssm set wb2api-panel AppExit Default Restart
nssm set wb2api-panel AppStdout 'C:\wb2api\service.log'
nssm set wb2api-panel AppStderr 'C:\wb2api\service.log'
nssm start wb2api-panel
```

WinSW 同理（`<startmode>Automatic</startmode>` + `<onfailure action="restart"/>`），不另举例。

### 方案 B：任务计划程序（系统自带，不需要装东西）

管理员 PowerShell 执行，把路径换掉：

```powershell
$exe = 'C:\wb2api\wb2api.exe'
$act = New-ScheduledTaskAction -Execute $exe -WorkingDirectory (Split-Path $exe)
$trg = New-ScheduledTaskTrigger -AtStartup
$set = New-ScheduledTaskSettingsSet -RestartCount 999 -RestartInterval (New-TimeSpan -Minutes 1) `
       -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit ([TimeSpan]::Zero)
Register-ScheduledTask -TaskName 'wb2api-panel' -Action $act -Trigger $trg -Settings $set -RunLevel Highest
Start-ScheduledTask -TaskName 'wb2api-panel'
```

两个坑：
- `-ExecutionTimeLimit 0`：默认任务跑满 3 天会被结束掉，常驻进程必须关掉这个限制；
- 这里的「失败后重启」**只对非零退出码生效**——进程自己正常退出（码 0）或被人 `taskkill` 掉，任务不会重来。所以要做到「任何原因退出都拉起」，用方案 A。

### 更新时的注意事项

「一键更新」的设计是**先停旧进程 → 换二进制 → 起新进程**，中间有几秒端口空窗，这期间的请求会失败一次（客户端一般不重试）。两件事别忘：

1. 常驻项若在旧进程退出后立刻拉起，可能抢在 updater 起新进程之前占住端口——更新完确认只有一个进程在跑：`Get-Process wb2api` 与 `netstat -ano | findstr :7863` 的 PID 要对得上；
2. 更新前后各打一次 `curl http://127.0.0.1:7863/healthz`，确认新进程确实起来了（面板右下角也会显示版本号）。

> 内置服务模式（`wb2api.exe install-service` 走 SCM）没有做：更新重启要连带重写服务控制逻辑，且 CI 只有 Linux 构建机，Windows 服务生命周期没法做回归。用上面两种效果等价。

## 🍎 macOS 菜单栏启动器（第三方，不在本仓库）

macOS 上不用自己拼常驻方案：社区维护了一个菜单栏启动器，常驻图标里能启停 `wb2api`、看账号池健康度、一键更新（下载 → sha256 校验 → 停服 → 原子替换 → 重启，失败回滚），模型清单里能直接复制免费模型的 ID。

- 源码与 Release：[`hardwin2023/workbuddy2api-panel`](https://github.com/hardwin2023/workbuddy2api-panel)（`macapp/` 目录，`swiftc` 直接编译，不需要 Xcode 工程）
- 更新源已指向本仓库的 Release，资产按 `darwin-<arch>.zip` 选取，`checksums` 走 GitHub 每个资产自带的 sha256 `digest`（拿不到就中止，不降级）

**这属于第三方项目，本仓库不构建、不验证它**：我们的 CI 只有 Linux 构建机（`binaries.yml` / `docker-ghcr.yml`），Swift 应用在这里没有回归手段。把它单独放一个仓库 + 这里给个入口，是刻意选择——避免往本仓库塞一份没人能在 CI 上验过的代码。它读的 `/v1/models` 字段（含 `credits` / `promo_*`）由本仓库保证向后兼容：新增字段只增不改，旧客户端读到多少还是多少。

DMG 未公证，首次打开需要右键 →「打开」。

## 🆚 与上游的差异

本分支相对 [上游 master](https://github.com/Sliverkiss/workbuddy2api) 的增量（均已在真实多账号环境验证）：

### 新增

| 能力 | 说明 |
|---|---|
| **Responses 有状态** | `store:true` 归档 + `previous_response_id` 续链回放；进程内 TTL 表（24h/512 条/64MB），重启即丢、不跨副本，链断明确回 `404 previous_response_not_found`。子资源 `GET`/`DELETE`/`cancel`/`input_items`；`cancel` 只取消在途，已完成回 409。默认「每轮带全量 input」的 Codex 形态零变化 |
| **伪流式** | `server.pseudo_stream`（默认关）：先聚合成功再合成 SSE，断流/空完成可在客户端零内容阶段无损换号；代价是首帧等到整段生成完成 |
| **模型路由表** | `models.routes`：有序首命中、`match` 对裸名通配、`target` 可带 `cn:`/`global:` 锁域，`override_catalog` 控制是否劫持目录已有模型。与 `models.aliases` 分工：后者改名并回显原名，前者改道且回显上游实际值 |
| **每账号每日积分预算** | `pool.daily_credit_limit`（默认关）：单账号当日累计实扣 `usage.credit` 到线即让位，CST 自然日切日、持久化跨重启；面板账号行显示「今日已用/上限」 |
| **保留积分软线 / 账号级阈值** | `reserve_credits_soft`：跌破软线只停**新会话**，已绑定会话烧到硬线才换号（保上游账号级前缀缓存）；`reserve_credits_by_uid`：按 uid 覆盖阈值，`0` = 该号清仓 |
| **每账号出站节拍** | `pool.min_dispatch_interval` / `min_dispatch_jitter` / `dispatch_max_wait`（默认关）：同号两次出站的最小间隔 + 随机抖动，避免固定节拍被识别为脚本 |
| **客户端接入页** | 面板「客户端接入」：按 Claude Code / Codex / opencode / dsh / crush / zcode / hermes 生成可粘贴配置片段。**只生成文本、不写盘**（面板可能跑在远端容器里） |
| **会话成本归集** | 请求归档带 conversation key，`GET /panel/api/usage/conversations` 按会话聚合用量与积分（受归档保留期与扫描预算限制，超预算标 `partial`） |
| **真实能力探针** | 面板「测试」改为真实能力探针：带工具、要求模型必须真调一次 `Read` 并回传随机 token，只对名字不对 token 不算通过 |
| **导入导出增强** | 导出支持 `?uids=` 子集与 `?format=zip`（一号一 JSON + `_manifest.tsv`）；导入收 JSON/ZIP、`selectedIndexes` 逐个勾选、`duplicatePolicy=replace\|skip`，落盘前留批次备份可整批回滚 |
| **CN 计费换域** | `cn.billing_fallback`：主 billing 域 401 时按序换备用官方主机（默认空 = 不换；显式配 `billing_base` 时自动关闭，防凭证外发） |
| **11-128 同 body 重发** | 渠道级「请求被拦截，请重新发送」按同号同 body 退避重发（最多 2 次，400ms/800ms）；内容审核类 11-128 靠文案区分、不重发 |
| **Web 控制台** | `internal/panel`，前端 go:embed 单文件进二进制，零外部依赖。账号池可视化（健康色条 / 积分量条 / 冷却倒计时）、积分到期分布、单号运维、批量任务、日志查看、明暗主题 |
| **请求指标与脱敏日志** | 面板展示完成成功率 / HTTP 成功率 / 平均耗时 / 最近请求，响应带 `X-Request-Id`；JSONL 只归档请求元数据，不写提示词、响应正文或凭证。请求记录表带**调用来源**（客户端 IP / User-Agent，按 `logging.request_client_info` 可关），支持按 IP / UA / 模型 / 账号 / 请求 ID 与结果筛选 |
| **浏览器内 OAuth 添加账号** | 面板「添加账号」按钮完成设备授权 → 凭证落盘 → **热加载进池（免重启）**，替代命令行 `login.sh` 流程 |
| **在线配置编辑（热生效）** | 面板直接改 `config.json`：API 密钥 / `soft_rate` / 脱敏开关 / 池参数 / 任务排程**立即生效**；装配期字段（listen 等）保存后提示需重启。写入采用深合并 + 原子替换，保留未知键 |
| **模型窗口额度避让** | `pool.model_quota_skip_percent`（issue #305）：上游在每条响应的 `usage.quota` 里给出该 (账号, 模型) 24h 窗口的**已用百分比**与重置时刻（只对免费/促销档模型下发，付费档没有该字段）。配成 N（1~100）后，百分比达到 N% 就把这个组合停车到窗口重置，不用先撞一次 6004。`0` = 关闭（默认，行为与旧版一致）。停车走 6004 同一张模型冷却表：选号跳过、面板「模型锁」可见、到点自动恢复；全池都被停时客户端拿 `429 insufficient_quota` + `gateway_hint: model_quota_window`。代价：百分比是整数粒度（1% 一步），阈值以下仍会烧到接近耗尽；`shared_models` 非空（多模型共享一个窗口）时只停当前这个模型 |
| **延迟感知选号** | 账号级 TTFB（首字节等待）EWMA 以**乘性**因子进入选号权重（`internal/pool/latency.go`）：`factor = 1/(1+ewma/ref)`，`ref` 取**本批候选里 EWMA 的中位数**——全员一起变慢时比值不变、不降权，只有单号慢才降；下限 0.15（慢号仍参与兜底，也仍有流量自证变快）；临期号豁免（积分过期是确定性损失，响应慢只是体验问题）；无样本账号 1.0（不奖不罚，否则新号永远选不到）。只喂**流式**成功的首字节耗时——非流式的「TTFB」实为全部生成耗时，量纲不同不能混。`/status` 透出 `latency_ewma` 便于核对。代价：EWMA 按**账号**聚合不分模型，长思考模型会连带压低这个号在其它模型上的权重 |
| **入站 IP 黑名单** | `security.ip_blacklist`（issue #244）：单个 IP 或 CIDR 列表，命中即在入口回 `403 ip_blocked`，不选号、不写请求日志（扫描流量不再刷面板）。面板「日志」页可改，保存即热生效。判定用的客户端 IP 只在**直连对端是回环/私网**时采信 `X-Forwarded-For` 首段（Caddy 同机反代、Docker 桥接都属这类），否则用 TCP 对端地址——否则拉黑能被一行 header 绕过，也能被反过来栽赃。`/healthz` 与 `/panel/` 豁免：坏规则不会让探活失败触发重启，也不会把运维关在面板外 |
| **付费变体可见（面板 + `/v1/models`）** | 上游 `/v3/config` 的 `ModelRateLimitCap.lines` 声明「免费模型 → 付费变体」对（国际版 `deepseek-v4.1-flash → deepseek-v4.1-flash-sg`、国内 `hy3 → hy3-x`）。官方客户端把它并进免费那一行，免费额度撞顶后按积分继续跑；此前网关两侧都不提它，用户只能靠试（issue #144 → #310）。现在面板「模型与档位」单列该条目、标「付费变体」并指回免费 id，`/v1/models` 也列（`name` 带「（付费）」后缀，`paid_variant_of` 指回免费 id），客户端下拉里就能选到。**它不进 auto/preset 候选链**，`models.allowed` / `models.hidden` 同样按名字生效。网关**不会自动改道**到付费变体：那等于替你花积分 |
| **积分任务体系** | 任务列表 / 接受 / 领取接口 + 面板弹窗；「一键完成」覆盖 **25 个任务**（对话 / 领养 / 桌面行为链 / 模板 / 灵感案例 / 专家召唤 / 技能尝鲜 / 主题 / 资料库等），推进进度、等待异步计分落定后**自动领奖**，纯 API 零客户端依赖 |
| **模型繁忙度（面板）** | 「模型与档位」列出官方 `/v2/chat/busy` 的实时繁忙度（idle/normal/busy/congested/unavailable），只在 `繁忙 / 拥堵 / 不可用` 时挂色标——它解释了 chat 侧偶发的 429 / 6021 queue.full。**只读观测**：不参与选号；服务端偶发对整批回 `unknown`（实测同批重查可在 idle/unknown 间跳），故取不到就不标；同页每行另有**网关档位**下拉（首项＝模型支持的最高档，其余为具体档与 `off`；写入 `thinking.model_defaults` 精确键、保存即热生效，策略关闭时整体禁用并显示生效档）与**下游可见**开关（与 `models.hidden` 同一份黑名单：关掉的模型从 `/v1/models` 隐藏、点名调用被拒，行尾置灰并排到列表末尾） |
| **联网检索（官方 agenttool）** | `POST /v1/search` 透传官方 `{base}/agenttool/v1/search`（`{query,max_results}` → `{results[].title/url/snippet/date,total_results}`，查询免费；对 DSH（DeepSeek Harness，按 UA 含 `deepseek-harness` 识别）额外启用 DeepSeek Search API 兼容：接受 `count` 作为条数，`date` 缺失时补 `null`、`title`/`snippet` 缺失时补空串；其余客户端保持上游原文逐字节透传）；同一 base 还提供 `POST /v1/fetch`（`{"url":"https://…"}` → `{"content":"<markdown>"}`，透传官方 `agenttool/v1/webfetch`）。另提供 DeepSeek **官方形状的别名** `POST /v1/tools/search`、`POST /v1/tools/fetch`（官方文档的端点是 `{base}/v1/tools/search` 与 `/v1/tools/fetch`；**别名一律走 DeepSeek 兼容形状、不看 UA**，因为路径本身就是「我要官方 schema」的声明——`dsh-free-search` 这类客户端会把填的 `.../v1` 强制改写成 `.../v1/tools/search`，靠配置绕不开）。DeepSeek 官方的 `need_content` / `ori_question` / `localization` 三个字段**当前被忽略**：上游 snippet 接口没有正文开关，`need_content:true` 不报错但响应里不会有整页正文（`content` 缺省为空）；需要正文请用 `"deep":true` 走综述式检索；加 `"deep":true` 则改走官方**综述式**检索 `agentic_search`（服务端多轮检索 + 抓页 + 带引用综述，回 `done` 帧原文：`synthesis.content` + `results` 整页正文 + `statuses` + `partial` 降级标记）——实测单次 18~66s、prompt ~48K tokens，故默认走 snippet 快路径（~1s）。另在 `/v1/messages` 与 `/v1/responses` 上落地服务端联网工具：客户端（Claude Code / Codex）只声明 `{"type":"web_search_20250305","name":"web_search"}`（或 Responses 的托管 `{"type":"web_search"}`），网关侧先让模型自己写检索词（探测）、执行检索、把结果注入上下文，再走既有流式管道出答案。Anthropic 侧按协议回报 `server_tool_use` + `web_search_tool_result` 块（含来源 URL，且**不**降级成客户端可执行的 `tool_use`）；没声明该工具的请求零额外开销；检索失败如实告知模型（不静默当成「网上没有」），联网不可用则降级为普通对话。这条服务端执行每轮先多打一次非流式上游（模型不需要搜索时等于双跑一遍、积分翻倍、首字被探测轮整段拖住），设 `features.hosted_web_search_enabled=false` 可整条关掉（不探测不检索不注入，直接按普通对话跑，热生效；issue #396） |
| **嵌入（OpenAI 兼容）** | `POST /v1/embeddings`（`{model:"bge-m3", input}` → `data[].embedding`）。上游嵌入与对话是两套注册表，`bge-m3` 不在 `/v1/models` 目录里——搜不到不代表没有。开关 `features.embeddings_enabled`，**默认关闭**（关着回 403 `embeddings_disabled`，不是 404）；未知模型上游回 11351，本端映射成 404 `model_not_found`；**单条 `input` 上限约 8192 token**（bge-m3 的 `max_position_embeddings`），超了上游回 11353（包在 500 壳里、实为 TEI 413），本端钳成 400 `input_too_large` 且不换号——只限单条，没有单独的条数/总量上限（仍受 8 MiB 请求体上限约束）；同一个 token 预算对应 8189（重复单字）~2.8 万（英文）字符，别按字符数截断 |
| **语音合成 / 语音识别（官方 audio 端点）** | `POST /v1/audio/speech`（OpenAI 形状：`{input, voice?, response_format?}` → `audio/wav`，24kHz 单声道）与 `POST /v1/audio/transcriptions`（multipart，字段 `file` 或 `audio` → `{text}`）。上游是官方独立端点（`{chatBase}/v2/audio/speech` 的 SSE+PCM、`{chatBase}/agenttool/v1/asr` 的 multipart），**不在 `/v1/models` 目录里**。开关 `features.tts_enabled` / `features.asr_enabled`，**默认关闭**（关着回 403 而不是 404）；协议来自官方桌面端包内 `main/server.js` 的静态反查，已于 2026-11-20 用真号跑通 TTS→ASR 闭环（未抓包对照）。只出 `wav` / `pcm`：上游只产 PCM，声称 mp3 等于撒谎；`voice` **只有 `f191_female_cn_tts2.5_flash` 一个可用**（省略即用它），传 OpenAI 音色名（`alloy` 等）上游回 500 + code 10000 `get voice config failed`，网关按请求级错误直接透传并提示省掉 `voice`；`/v1/audio/transcriptions` 的音频上限 **3MB**（上游硬限，超过回 413 `audio_too_large`），音频必须是 WAV/WebM 等带容器头的格式——裸 PCM 上游回 502 + code 15053 `ASR recognition failed`，网关按请求级透传并提示换容器；`response_format` 认 `json`（默认）/ `text`，`srt` / `vtt` / `verbose_json` 上游没有时间戳故回 400 |
| **托管出图（Responses `image_generation`）** | 客户端（Codex / ChatGPT 那套用法）只声明 `{"type":"image_generation"}`，网关侧先让模型**自己写提示词**（探测），再走本网关的出图管道（选号 / 白名单 / 记账与 `/v1/images/generations` 同口径），成品以 `image_generation_call` 输出项交付：`result` 是 base64，非流式插在 `output` 首位、流式在 `response.created` 之后补 `output_item.added/done`。单请求只出一张（与 `n>1` 拒绝同口径）；出图失败照样回到文本回答，但注入的是「出图接口不可用」，模型不能假装已生成。没声明该工具的请求零额外开销 |
| **成长任务队列每日排程** | `schedule.growth_hours`（默认 `[11]`）+ `schedule.growth_enabled`：面板任务中心的执行队列按排程每日自动跑一遍（扫描待办 → accept → 动作 → 达标领奖），与手动入口共用同一队列与账号锁；`POST /admin/tasks/growth/run` 可手动补跑 |
| **国际版每日签到（已取代每日活跃奖励）** | 国际版原「每日 30 积分活跃奖励」已由官方取消、改由**每日签到**发放（2026-12-16 起开放，每日 25 积分基础 + 累计 3/7/14 天阶梯，上游 issue #434 同口径）。调度器对 `global` 个人号先查 `checkin-activity-status`，仅在活动开放且当日未签时调 `daily-checkin`（活动未开启记 `inactive`、零写请求），签到后立即刷新余额与到期桶，并写入 `taskhist` 签到记录。**自动活跃上报（`/v2/report`）与网页会话腿不再对国际版执行**（避免无收益的风控暴露），国内版个人号的活跃上报照常；旧配置 `schedule.web_activity_enabled` 在配置文件中保留原值兼容（面板已改为纯说明文字、不提供可勾选假开关），自动排程不再消费 |
| **首启自动生成配置** | 目录下无 `config.json` 时自动生成推荐配置（含 `crypto/rand` 随机 `api_key`），双击即开：无 cmd 窗口，自动打开控制台，托盘可「打开控制台 / 退出」 |
| **升级自动补齐新配置项** | 启动时若 `config.json` 缺当前版本才有的键（例：`pool.quota_scan_enabled`），按默认值补写进文件并在日志点名补了哪些——缺键在运行时本来就是默认值（`Load` 先铺默认再解析），补写只为让升级后的开关在文件里看得见（issue #341）。**只加缺的键**：已有值（`UseNumber` 保原字面量）与手写未知键一个字节不动，写盘走原子替换并留 `config.json.bak`；什么都不缺时不重写文件 |
| **粘性会话键优先级与回退** | `X-BuddyHub-Session-ID` 头（其次 `X-Conversation-ID`/`conversation-id` 头提示）> `metadata.conversation_id`/`conversationId`、顶层 `conversation_id`/`conversationId` > `session_id`（含 `metadata`）> `thread_id`（含 `metadata`）> `user_id`/`user` 中 `_session_` 会话段（Claude Code `metadata.user_id` 形态，含 `/v1/messages` 转换后 `user` 字段；`us-` 前缀）> `prompt_cache_key` > `system + 首条 user` 内容哈希派生（`d-` 前缀）。纯 `user_id`（无 `_session_` 段）不派生粘性键（anti-monopoly，防同一用户多段并行对话被钉死单号），仍按派生缓存槽共享前缀缓存 |
| **余额后台刷新** | `schedule.balance_refresh_minutes`（默认 5）周期查余额并更新池，积分冷却（余额耗尽）账号余额恢复自动解冻。**两次余额刷新之间 `credits_expiry_buckets` 是本地估算**：按 FEFO（最早到期日先扣）本地预扣（跳过精确到期时刻已过的桶），上游实际扣包顺序不同时桶分布可能漂移，下一次余额刷新整体纠回。此外在「积分构成」页刷新（`GET /panel/api/packages?refresh=1`）成功拉到普通 CN 个人号的真实包列表时，会**顺手把池内到期桶纠回**（不覆写池内总余额、不额外打上游），`deductExpiryLocked` 与快照展示都会剔除精确时刻已过期的桶；面板「积分到期提醒」页脚同时展示后台刷新节奏（含空闲号间隔）与最旧账号桶的上游同步时刻。非 429 余额查询失败的号清掉本次到期记账，下一轮刷新周期立即重试（不再空等空闲号 3 倍周期，另有短退避下限防极短间隔连打；429 仍走域级退避）（上游 issue #409 / #450） |
| **模型降级路由（6004）** | `pool.model_fallback`：`{"deepseek-v4.1-flash":"deepseek-v4-flash"}`。上游 `6004`「该模型使用量超限」是**模型级**限流（实测见过 8 小时窗口），此时账号健康、等价模型可用——配了表就**同账号改道等价模型**继续服务。仅 `6004` 触发（`11102`/`11101`/普通 429/5xx 不降级）；冷却仍记在原模型名下（记成等价模型会把好的也冷却，降级白做）；不写持久状态，到期自动回原模型；全池该模型冷却（选号返回空）时也先试降级再报 503。例外：`deepseek-v4.1-flash → deepseek-v4-flash` 这一对多一道门 —— 单个账号 6004 只换号不降级，本域账号**全部**处于该模型的 6004 冷却中才切 v4（降级不消耗换号次数）；否则一个号的额度用尽就会把别的号还留着的 v4.1 额度提前换成 v4。本地限流映射页的降级链（`pool.model_limits`）**不**受这道门控。缺省空 = 不降级。`model_fallback` 目标与策略链只在**本域**内生效：显式跨域前缀（如 CN 请求链里写 `global:x`）按 H-5 跳过（策略链会继续试后续同域环，`model_fallback` 直接不降级），绝不剥前缀把跨域模型名发到原域主机。本地配额 `on_hit=degrade` 的链若被白/黑名单、跨域限制或跳数上限截断、或降到的目标本身也是 `hold`/超额，返回 **429 `model_limit_hold` + `Retry-After`** 而不会把超额请求发给上游。面板在限流提示里标注「⤳ 已路由至 <等价模型>」（跨域目标不标，与实际改道一致），否则用户看到「v4.1 限流」会以为服务断了。另附 `POST /panel/api/accounts/{uid}/model_toggle`：**手动**关闭某 (账号, 模型) 组合（永久语义、仅手动解，且优先于一切自动冷却——否则「我关了它，一次自动恢复又开了」） |
| **余额趋势视图** | `internal/balance` 每 30 分钟在余额刷新之后顺手记一个水位（不额外打上游，按账号节流），落盘 `data/balance_history.json`（近 30 天原始点 + 365 天日粒度，点数超 20 万自动折叠）。面板「余额趋势」：多账号水位折线（cn/global 分域，两域积分不同源、不做跨域总计）、每日变化柱状图（不完整日淡化）、按账号明细（当前 / 最低 / 最高 / 净变化 / 今日消耗 / 今日到账 / 本月消耗 / 本月到账 / 采样点数）。**消耗与到账是下界估计**：按相邻采样差值分正负累加，30 分钟间隔远粗于真实事件密度（实测 6 小时 2127 次请求 vs 14 个采样点），同一窗口内的消耗与到账会被合并成净差，UI 显式标注、不做成精确值的样子。折叠点随点保存当日首值 / 消耗 / 到账，否则历史日这三项会静默归零（不报错、无空值，只是给出错的 0） |
| **补领清扫** | `schedule.task_sweep_enabled`（默认开）/ `task_sweep_minutes`（默认 15）：周期 accept 待接受的、claim 已达标未领的（不跑行为链路），兜住新号自动跑当时未达标与 `autoActions` 白名单外的任务 |
| **保留积分** | `pool.reserve_credits`（缺省 10）设最低余额：余额**已知**且低于该值的账号停止接单，面板账号行显示「保留积分」标记，避免余额被用到 0 触发上游提醒短信；仍留在池中照常签到/猫猫旅行，充值后自动恢复。`0` = 关闭。另可配 `pool.reserve_credits_soft`（缺省 0 = 关闭）：跌破**软线**只停新会话，已绑定的会话继续烧到 `reserve_credits` 才换号——上游前缀缓存按账号算，会话在临界点被换号要整段重算（上游 #102）。配了 `reserve_credits_by_uid` 的号不受软线约束（「清仓号」照旧烧到底）。**预估扣费 + 在途占用**：选号按「余额 − 在途预估占用 − 本次请求预估扣费」判保留积分与积分保底（预估 = 输入估算 token + 输出预算 × 该号实测单价/目录倍率；输入估算含图片每张 1600 token），选中即在同一把锁内占住本次预估（`credits_held`），请求结束退回；聊天/出图/视频/粘性路径同一机制，并发多笔大请求不会都按同一份旧余额放行把余额打到 0 |
| **积分保底** | `pool.credit_floor`（默认 0 = 关闭；示例配置 100）：余额低于该值且模型收费（本地实测台账或目录倍率兜底）不再接单；同样按「余额 − 在途预估 − 本次预估扣费」判，一笔大请求不会打穿保底线 |
| **用量页积分历史** | 用量视图新增「积分与 token 按小时」表：每小时列出请求数 / prompt / completion / 合计 token / **扣费积分** / 兑换率（1 积分换多少 token，倒序，最近一小时在最上面），卡片另给窗口内积分合计与兑换率。积分取上游末帧 `usage.credit`，**未观测到的请求不计**（「没测到」≠「没花钱」）；随小时桶一起折叠进日桶，保留 90 天；另给窗口内**总积分**卡片（`usage.credit` 求和，无样本时显示 —） |
| **模型能力透出** | `/v1/models` 附带 `context_length` / `max_output_tokens`（并同步给出 `maxInputTokens` / `max_input_tokens` 与 `maxOutputTokens` 同值别名，兼容读取 camelCase 的自定义模型客户端）/ 工具·视觉·思考能力标记 / 积分倍率等上游真实字段，并声明 `reasoning_supported_efforts` / `reasoning_default_effort`：默认档按 `thinking.*` 策略写成网关**实际生效档**（策略关闭时忠于上游），`can_disable_thinking` 的模型在档位表里追加 `off`，目录只给固定档的模型声明为单档 |
| **models.dev 形状能力声明** | 上一条之外，`/v1/models` 每条再**追加**一组 models.dev 词表字段，给只认这套词的客户端（magpie 等）读：`modalities`（`input` 按 `supports_images` 给 `["text"]` 或 `["text","image"]`；`output` 对话模型恒 `["text"]`、出图模型 `["image"]`）、`limit`（`context`/`output` 直接搬同一轮的 `context_length`/`max_output_tokens`，缺哪个省哪个，**不拿 1M/131072 兜底**）、`tool_call`、`reasoning`、`reasoning_options`（档位取 `reasoning_supported_efforts` 去掉 `off`；有 `off` 或 `can_disable_thinking` 时补 `{"type":"toggle"}`）。**纯追加**：既有键一个字节都不改（`cn:` 前缀、`object`、`created`、`owned_by` 照旧），无数据源的字段（`cost`/`attachment`/`structured_output`/`knowledge`/`release_date`）一律不写——客户端按「字段在不在」判能力，编造比缺失更糟。另加 `supported_reasoning_levels`（`[{"effort":"low"},…]`）：**这是本组里唯一不属于 models.dev 词表的键**，因为 magpie 解析厂商列表时只认它（`internal/catalog/live.go:704` 的 `liveModel.Levels`），「关闭思考」按其 `EffortRank` 写成 `none` 而不是 `off`，出图与无档位模型整键不写。不认这些键的客户端按 JSON 惯例忽略。面板自己的 `/panel/api/models` 不受影响，仍是网关形状 |
| **Codex 原生模型目录（issue #406）** | `GET /codex/models`（Bearer，同 `api_key`）：返回 Codex 的 `ModelsResponse` 形状 `{"models":[...]}`，供 Codex 桌面端 `model_catalog_url` 直接拉取（Codex 拒绝重定向、且不是 `/v1/models` 的 `{"object":"list","data":[...]}` 形状）。每条由同一份 `modelList()` 投影：`slug` 保留 `cn:` / `global:` 前缀，隐藏/白名单/整体不可用模型已在那层过滤，出图与视频条目剔除；`context_window` 只在有 `context_length` 时写，`input_modalities` 只看 `supports_images`，思考档位取 `reasoning_supported_efforts`（`off` 折成 Codex 的 `none`）。`client_version` 查询参数只做档位兼容：缺省或 `< 0.138.0` 时过滤到各版本通用的 `none/minimal/low/medium/high/xhigh`，否则保留自定义档（如 `max`）。按 `rust-v0.140.0`~`rust-v0.162.1` 的 `ModelInfo` 带齐必填字段（`shell_type: shell_command`、`support_verbosity: false`、`truncation_policy`、`base_instructions` 及旧版要求的 `supports_reasoning_summaries` / `supports_parallel_tool_calls`）；不声明 `web_search` / `apply_patch` 等服务端工具，也不编造上下文。`/v1/models` 与 `/v1/responses` 不受影响 |
| **安全加固** | 常量时间密钥比较（`internal/httpauth`）、CSP 与安全响应头、UID 白名单防路径穿越、前端属性转义修复 |
| **14024 模型池限额按模型隔离** | 上游业务码 `14024`（`UsageLimitExceededModelPool`，模型池用量限额）不论 HTTP 状态码（429/403/200 信封）一律归模型级软限流：只冷却 `(账号, 模型)`，同账号其它模型照常可选，带「将在 … 重置」文案时对齐墙钟；全池该模型配额锁满时回 429 且 `error.code` 如实透出 `14024`（不谎报成 6004）；积分构成查询跳过已禁用账号（暂停但未禁用照常查） |
| **流式工具名与收尾去重** | 流式 `tool_calls` 首片或中间片下发空串占位 `"name":""` 一律剔除（防客户端 `name ?? prev` 把已收到的真实工具名覆盖成空串），不污染首现标记、后到的真实 `name` 正常透传；上游在 `finish_reason` 之后又推 `choices:[]` 的重复 usage 帧时不再往 `tail` 回放空尾帧、同值 usage 不重复累加 `completion_tokens`，客户端稳定只收到一条终态（`finish_reason` 与合计 `usage` 同帧）+ 恰好一条 `[DONE]` |
| **OAuth 登录状态机与凭证安全** | `auth/token` 一旦签发 `accessToken` 即缓存在登录会话内，取账号遇 `12151`（账号落库中）或短暂失败时下一轮 poll 只重试取账号、绝不重取 `/auth/token` 丢弃已签发凭证；落盘入池后立即摘除 state，过期超过 `loginTTL`（15 分钟）的 state 在 poll 入口即回收并回 `410`；前端连续加号时打开新弹窗会清除上一个号留下的延时 `closeAdd` timer（不再把新弹窗误关、停掉新登录轮询）；`refresh` 请求禁止跟随 3xx 重定向，防 `X-Refresh-Token` 泄漏给跳转目标；外部独立脚本 `scripts/device-token/generate.cjs` 对齐内置供给器（`configure` 第 4 参 `false` 关钥匙串、`includesOutdatedMessage: true`、macOS/Windows 现场编译宿主消息泵防 CFRunLoop 回调超时、20s 编译超时无泵回落、进程级超时看门狗不 `unref` 防悬挂假绿退出） |
| **入站请求体上限（OOM 护栏）** | `server.max_payload_bytes`（默认 64 MiB，允许 8–512 MiB）：读体是 `io.ReadAll` 无界的，一次几百 MB 的上传就能把网关连同伴生面板一起 OOM。超限**先排空有限字节再回** `413 payload_too_large`（不排空则 net/http 关连接，客户端只看到 connection reset）；OpenAI / Anthropic 两种入口各回各自形状。上限刻意远高于真实会话（多图长会话实测几 MB 量级），**不做大请求预拦截**——8 MiB 那种紧上限曾因多图长会话被移除 |
| **11140 风控连坐保护** | 11140 的两种形态都认（英文 `request illegal` / 中文「账号存在异常行为，已被限制使用」与 `unusual activity`；**code + 文案必须同时成立**，否则会把同 code 的模型级限流误判成账号终态）。命中**就地停手、不换号**——原来的「禁用该号 + 立刻换下一个」会让一个请求顺着轮转把整池账号逐个送进风控；同一域 15 分钟窗内不同账号数 ≥ `max(2, 本域可用号数/10)` → 暂停该域派发（首次 30s 起翻倍退避，封顶 `min(10min, upstream.restriction_hold_seconds)`；0 = 只停手不暂停；平静 30 分钟清零），期间 `503 account_restricted_hold` + `Retry-After`。**覆盖 chat 与出图/出视频/miora/检索/抓取/语音/向量/3D 等全部换号端点**（命中 11140 就地停手，不再单请求连换 3 号扫池）；出图/视频同时受 `max_in_flight` 在途名额约束（仅因名额满未发上游时回 `429 pool_busy` + `Retry-After`，真无号回 `503 no_account`） |
| **401 失效潮保护** | token 确认作废（网关 401 经 refresh 求证判死、或 12153 带 `revoked` / `refresh_token_expired` 明确吊销铁证直禁、或预刷新 RT 判死且 AT 不可用直禁）后，本域**首个死号即暂停该域派发 1 小时**并立即停止当前请求的换号轮转——否则轮转会顺着池子把一个个号都送去 401、各自累计 session dead 直至整池禁用（裸 `invalid_grant` 不作一击永禁铁证，仍走 refresh 求证）。暂停到期后、平静窗口（1 小时）内另一个号也确认作废 → 翻倍（1h → 2h → 4h 封顶）；同号反复命中不重复触发；本域可用号 ≤1 不触发。暂停期间该域请求快速失败（`503 realm_auth_hold` + `Retry-After`）。与 11140 连坐同经选号闸生效，覆盖 chat / images / search / fetch / videos / 3D / embeddings 与粘性路径 |
| **派发暂停可观测与手动恢复** | `GET /status` 与 `GET /panel/api/overview` 的 `holds` 列出生效中的域级暂停（域 / 类型 / 连续触发次数 / 解除时间 / 剩余时长）；面板「派发暂停」卡片逐行给「恢复派发」按钮（`POST /panel/api/holds/release`，`kind` 为 `gateway401` / `restriction` / 省略 = 两类都解）。只清网关侧暂停，不动任何账号的禁用/冷却——那各自在账号行有入口 |
| **两道连坐闸的独立开关** | `upstream.auth_hold_enabled`（401 失效潮连坐）与 `upstream.restriction_hold_enabled`（11140 风控连坐）**默认都开启**，`*bool`（JSON 缺键 = 开启）；11140 的暂停时长 `upstream.restriction_hold_seconds` 也可调。三者在面板「配置 → 上游与高级」里改，保存即**热生效**（不重启）。关掉 11140 连坐只关「暂停整域派发」——**命中即停手始终生效**。暂停状态不持久化，重启清零 |
| **领养前置修复** | 上游 `travelAdopt` 缺 report 前置导致领养恒失败于 `first_buddy task not completed yet`；本分支修正后实测 +300 到账（3/3 账号） |
| **原生工具调用标记还原** | 上游（DeepSeek 系）的工具调用原生语法是带全角竖线的标记文本，**仅在请求声明了 `tools` 时**才被上游解析成结构化 `tool_calls`。实测 `tools` 声明在中转环节（Responses → chat/completions 等）丢失是常态，此时模型仍想调工具，标记就以纯文本落进 `content`——Codex 这类只执行结构化 `function_call` 的客户端会把它当普通正文写进会话历史，回合直接结束、工具一次都没跑。网关在出站响应里识别并还原成 `tool_calls`（流式与非流式都覆盖，见下文） |
| **零输出守卫** | 上游「收下请求却零输出」（HTTP 200 + `finish_reason=length` + 正文/思考/工具全空，典型成因：输入越过模型**真实**窗口，声明的 `context_length` 被虚报）此前被当成一次成功：客户端拿到空正文，网关零日志零计数，下一次照旧挑同一个号撞同一面墙。现在流式在**写出第一个字节之前**判出来（首帧否决窗口延长到首个**可见输出**帧，role 帧不提交响应头）→ 换号重发一次，客户端完全无痕；非流式在聚合体上判定，同样重发一次。全池都撞则如实回 `502 zero_output_length` + 可行动 hint（缩短输入 / 调大 `max_tokens`），**不罚账号、不冷却**（这是请求形态问题，不是账号健康问题） |
| **Responses 有状态（`store` / `previous_response_id`）** | `POST /v1/responses` 支持 `store:true` 落库与 `previous_response_id` 续链回放：只有显式 `store:true`（或带 `previous_response_id`）才存档，默认「每轮带全量 input」的 Codex 形态**零行为变化**。档案是**进程内 TTL 表**（24h / 512 条 / 64MB，单条 4MB 不落库、回放上限 8MB、链深 64），**重启即丢、不跨副本**——多副本部署时链断会明确回 `404 previous_response_not_found`（文案写明 TTL/副本原因），绝不静默当新会话。配套子资源：`GET` / `DELETE /v1/responses/{id}`、`POST /v1/responses/{id}/cancel`（只取消在途；已完成回 409 `response_not_cancellable`）、`GET /v1/responses/{id}/input_items`。回给客户端的 id 是网关自己生成的 `resp_<24hex>`（上游 id 跨账号轮转会重复）。 |
| **伪流式 `server.pseudo_stream`（默认关）** | 流式请求先把上游完整聚合成非流式体，成功后再合成 SSE 下发。代价是首个内容帧要等整段生成完成（配合 `server.head_keepalive` 喂活连接，聚合期间只发 SSE 注释帧）；收益是**断流/空完成发生在客户端零内容阶段，可以无损换号重试**（普通透传路径一旦写出字节就改不了状态码）。聚合失败 / 空完成（零正文零推理零工具 + `finish_reason=stop`）都按账号轮转换号，客户端只看到注释帧。 |
| **整体不可用模型提升** | 11102「该后端无此模型」原是逐账号负缓存：模型整体下架时每个号都要白撞一次，期间 `/v1/models` 照旧列出它。现在同一 realm 有 **≥2 个不同账号**都被上游明确回 11102 → 记为整体不可用（**只凭上游阳性证据，绝不从「远端目录里没有」反推**；11158「号型不允许」是账号权限差异，不参与提升）→ `/v1/models` 不再列出、点名调用在打上游之前 `400 model_unavailable` 指去换模型；面板「整体不可用模型」单列一张表（与「模型锁池」分清：那是限流等就有，这是等不到），给命中账号数 / 复检时刻 / 上游原话 + 逐条与一键恢复（恢复同时清掉各号的 11102 负缓存，否则「恢复了但请求永远挑不到号」）。24h 自动复检，随 `state.json` 持久化 |
| **账号备份 / 迁移（未实现，待做设计）** | 面板「添加账号 → 备份 / 迁移」：导出为自包含快照（凭据原文 + 备注 + realm + 企业 id + device token），支持**逐个勾选**子集；可选口令加密，**加密在浏览器侧完成**（PBKDF2-SHA256 200k + AES-GCM），口令与明文都不经过网关落盘与日志。导入两种模式取**白名单**（未知值一律 400，不静默回落）：`merge` **只增加**——池中已有的 uid 一个字节都不写（从别人的老备份导入不会用陈旧 token 打断本机活跃号）；`replace` 覆盖/新增，但**快照外的账号一律保留**（刻意不提供「整体替换」，删凭证不可逆）。判重三层：池内 uid → 文件内重复 uid → 规范化（trim + 小写）后重复。备份**不含**本机配置、模型黑名单、保留积分阈值、排程与告警设置，导出文件里用 `note` 写清这条。**当前 main 上没有这个实现**（全树无 PBKDF2 / AES-GCM / `crypto.subtle`，账号导入只有 cockpit 格式一条路），别按这行去面板里找按钮。**已落地的版本**：面板「账号池 → 导出账号」= `GET /panel/api/accounts/export`，输出明文 JSON `{"accounts":[…]}`（凭据原文 + nickname/domain/realm/enterprise_id/expires_at + group/remark，**不含**暂停/禁用这类运行态），`?uids=a,b` 只导子集、`?format=zip` 打成一号一 JSON 加 `_manifest.tsv`；与导入同形，导出的文件直接喂回 `POST /panel/api/import/cockpit` 就能搬到另一台。导入收 JSON 或 ZIP（内存解包）、`selectedIndexes` 逐个勾选、`duplicatePolicy=replace|skip`，落盘前在 `auth_dir` 同级留批次备份，`GET /panel/api/accounts/transfer/backups` 列出、`POST /panel/api/accounts/transfer/rollback` 按 `backup_id` 整批还原（冷却剩余时间与熔断计数不还原）；仍没有口令加密，也没有浏览器侧 PBKDF2/AES-GCM（issue #287 的加密部分照上面那行做设计）。要加密快照或子集导出仍按上面那行做设计；眼下迁移账号按实际 `auth_dir` 与 `state_file` 目录搬迁（传统部署仍是 `auths/` + `data/`；Windows 桌面默认在 %APPDATA%\workbuddy2api），见「账号管理」与「凭据管理（auths）」两节
| **生图 / 改图端点** | `POST /v1/images/generations`、`POST /v1/images/edits`：目录里的 image 模型（含 miora 目录模型）单列进 `/v1/models`（`image_generation=true`）。`miora_media_enabled` 默认开启：未传 `model` 走 miora 的 `default_model`，显式 miora 模型走 miora，显式旧模型与带 `mask` 改图走旧 `/v2/images`；回执 OpenAI 形状（含 `usage.credit`，miora 真 0 积分如实写 `0`），不转存字节 |
| **出视频端点** | `POST /v1/videos/generations`（旧通道 `/v2/videos/*` 或 miora `/miora/v1/tasks` 提交与 `batch-get` 查询，按路由规则分流，两者互不回退重提）+ `GET /v1/videos/{task_id}` + `POST /v1/videos/tasks`。缺省异步秒回 `task_id`（实测 minimax 4s ≈124s、kling 4s ≈473s 出片，所以缺省不等），`wait=true` 才阻塞到出片；任务→账号台账进程内保存，带「已记账」标记与用量快照——重复查询既不重复记账、也不丢 `usage`（上游只回一次） |
| **生 3D 端点（默认关闭）** | `POST /v1/3d/generations`、`POST /v1/3d/tasks`、`GET /v1/3d/{job_id}`（上游 `agenttool/v1/tcproxy`，TC3 签名）。凭证默认**自动签发**（`features.three_d_auto_token`，默认 true：账号 access token → 官方 `/v2/api-keys` 换 `ck_t_`，按账号缓存、拒绝自动重签；协议自官方客户端 5.9.3 提取并于 2026-11-14 真机验证），`features.three_d_temp_tokens` 作手工覆盖，开关默认关闭（`features.three_d_enabled`）；缺凭证回 503、关着回 403，都不打上游。任务→账号台账与视频同构（`wait` 最长 600s、有界探测自愈、记账只一次、用量快照）。**已做真实上游联通验证**（提交/DONE/计费/下载全链路） |
| **水印裁切（可选）** | `POST /v1/images/strip-watermark` + MCP 工具 `strip_watermark`：把成品图底部的整条纯白留白裁掉，右下角「AI生成」水印随之消失（实测水印 111×51px、贴边 10px；白底上像素级不可见）。默认关闭（`features.watermark_strip_enabled`），纯 stdlib 实现（`internal/media`，逐行标准差找内容/留白分界），只做裁剪不做 inpainting，留白不足回 422 并给实测数字；图片地址限上游产物域，避免 SSRF |
| **MCP 端点** | `POST /mcp`：JSON-RPC 2.0 纯 POST 形态（无 SSE、无 session），`initialize` / `ping` / `tools/list` / `tools/call` 齐全，工具 `list_generation_models`、`generate_image`、`edit_image`、`generate_video`、`get_video_task`（另有条件出现的 `generate_3d` / `get_3d_task` / `strip_watermark`，随各自开关）。工具调用复用网关自己的 HTTP handler，换号/错误策略/记账/请求日志与 REST 同一路径 |
| **6020/6021 排队请求内等待** | 上游 6020 给出 `retry_after` 时，先在原账号按该口径等待一轮再试（上限 `features.busy_wait_seconds`，默认 60 秒，最大 600；负数关闭等待）。等待不算换号、不罚账号，客户端取消立即停。仍排队回 429 + `Retry-After`；首帧保活已提交时以 `rate_limit_error` SSE 帧返回并带 `retry_after`。设 `features.busy_retry=false` 可恢复立即交回客户端的旧行为 |
| **预告式收尾救援（可关）** | 模型把话停在半句上（「……：」或「我将…」）却回 `finish_reason=stop` 时，网关补发一次续写，把剩余内容接上去（issue #245 的长会话断写）；`toolonly` 安全续写则在工具结果后只写短句就停时尝试补出一次 `tool_calls`。代价是每救一次就多打一次上游、重付一遍整段 prompt；这两条救援往对话里追加的是 **role=user** 的合成指令，使用中性文案不暴露项目或网关名称。面板概况卡片显示**今日救援次数**；设 `features.narration_enabled=false` / `features.toolonly_enabled=false` 可分别整条关掉（均热生效，关后行为回到「模型说停就停」）；声明了 `SendToUser` 显式外发工具的 Agent 会话会自动豁免 `narration`、`toolonly` 与仅思考静默兜底。调试「为什么没救」用 `WB2API_RESCUE_TRACE=1`（只记枚举码，见 `references/rescue-gate-matrix.md`） |
| **嵌入端点（实验）** | `POST /v1/embeddings`：OpenAI 兼容嵌入，默认关闭（`features.embeddings_enabled`）。上游 `POST /v2/embeddings` 与对话是两套注册表，实测只有 `bge-m3`（1024 维）；`11351` 映射成 404 `model_not_found`，回程补 `object`/`index`，条数不符 502。关闭时回 403 `embeddings_disabled`。单条 `input` 上限约 8192 token（bge-m3 `max_position_embeddings`）：超了上游回 11353/TEI 413，本端回 400 `input_too_large` 且不换号；只限单条，没有单独的条数/总量上限（仍受 8 MiB 请求体上限约束），别按字符数截断 |
| **补签卡每轮上限** | `schedule.makeup_cards_per_round`（默认 `0` = 不限，保持既有行为）。补签会改账号历史，保守部署设 `1` 即每轮只补一张，剩余漏签下一轮继续；面板保存后热生效 |
| **出站客户端指纹跟版官方分发包** | 内置版本常量对齐官方最新分发包：**CN 5.13.2**（commit `396a5079…`）/ **GL 5.12.5**（commit `fa32a818…`），内置 CLI 分别为 **2.185.0** / **2.181.0**（两包已不同步，按 realm 分别取默认）。出站 `User-Agent`、`X-Client-Version`、`X-IDE-Version`、授权链接 `version=` 与 `/v2/report` 桌面三元组均跟随；`upstream.client_version` / `upstream.cli_version` 可整体覆盖（全局单值，不区分 CN/GL）。版本号来自官方更新接口与安装包 `install-manifest.json` / `cli/product.json` / `cli/package.json` 静态核对，未改协议或逻辑。**12-16 动态抓包补全**：`/v3/config` 两域均发三段 RPC UA + `X-Requested-With: XMLHttpRequest`；签到族 UA 为 Electron 全串（CN `WorkBuddy/<ver>` / GL `WorkBuddyAI/<ver> workbuddy-ai/<ver>` + Chrome/Electron 后缀）；billing 资源包三条路径（summary / paid / free）带 `Accept-Language`（CN `zh` / GL `en`） |
| **积分包计量单位过滤** | 余额聚合只统计积分包：`CapacityUnit` 为 `credit`/`credits`/空 才计入，`point`（如「15000 体验版资源点包」）不计入余额、总额与到期桶（CN `CreditPackages`/`UserResourceSnapshot`、global summary 与 paid/free 明细、`cmd/credit` 同口径，上游 #394/#395，issue #392/#390） |
| **国际版签到启用** | 2026-12-16 起 GL 签到活动已开放（每日 25 积分基础 + 累计阶梯奖励）：面板单号签到不再按 realm 跳过，GL 走 `CheckinReceipt` 链路；排程 `checkinGlobal` 先查 `checkin-activity-status` 再按需领取，签到/已签后顺手刷新余额与到期桶并落 `taskhist`；`ErrHardCredit` 提示不再写「global 无签到活动」（上游 issue #391 / #434） |
| **媒体派发保留线** | 出图/出视频派发前按「余额 − 本次预估 ≥ 保留线」选号（`PickExcludingForRealmCost` / `mediaReserveBlocked`）：出图预估上界 7.3（实测最贵 7.26/张）、视频 26/s（实测 kling 4s 实扣 102.86）；免费档、余额未知、保留线 0 一律放行；兜底选号同样受此闸约束 |
| **媒体模型自动下线** | 出图/视频实测 14401/11102（本域无此路由）后 `MarkModelGone`，TTL 30 分钟内从 `/v1/models` 与媒体单列隐藏（按 realm 隔离，过期自动恢复）；global 企业端点窄表没有 tags 时用 `knownMediaModel` 兜底剔除媒体模型，避免已下架模型混进对话名单 |
| **出站请求体清理与诊断** | chat 出站体剔除客户端侧字段 `store` / `prompt_cache_retention`（保留客户端 `cache_retention`，缺失时按官方默认补 `"long"`）；缺 `reasoning_summary` 且开启思考时补 `"auto"`（显式 `thinking.type=disabled` 或 `off` 不补）；补 `extra_vars.harnessMetadata`（含 `harnessVersion`）；出站序列化统一不转义 HTML（`<`/`>`/`&` 原样保留，对齐官方 `JSON.stringify`）；流式异常 `finish_reason` 名单补 `error` / `network_error`，非流式/伪流式聚合同样识别异常 `finish_reason`，流尾工具调用参数半截 JSON 记 `OutcomeInterrupted`（不再一律记 success）；无业务码的裸 HTTP 500 只换号不 `NoteError`；`doJSONRaw` 4xx/5xx 错误信息附带 `WWW-Authenticate` 头；`upstream.model_idle_timeout_seconds` 支持按 `model` 或 `model\|effort` 覆盖流中空闲超时 |
| **上游 5.13.x 头族与 X-Device-Token（2026-12-27 二次融合）** | 跟版官方 CN 5.13.2 / 国际 GL 5.13.4（内置 CLI 均为 2.185.0），chat UA 两版统一驼峰两段，RPC 族补 `X-Auth-Method` / `X-Userinfo` / `X-Agent-Core` / `X-Feature-Module` 与 8 段 `baggage`；同一账号 5 秒窗口内的并发网关 401 只 refresh 求证一次（与本地 401 失效潮分域暂停 `hold401` 互补）。`X-Device-Token` 解析优先级：**按号内存推送 > `device_token_file`（单文件或按号目录 `<dir>/<uid>.txt`，5 秒热读缓存，目录缺号严格不回退）> 全局内存推送（含可选内置官方 turing-sdk 供给器，默认关）> 账号凭证 `device_token` > 全局静态 `device_token`**；GL/国际版默认不发（`upstream.device_token_intl=true` 才发）；单令牌默认上限 **128 KiB**（131072 字节，与 hub v2.9.2 对齐），可由 `upstream.device_token_max_len`（合法 1024..1048576，填 0 恢复默认，env `WB2A_DEVICE_TOKEN_MAX_LEN`）调整，推送请求体上限自动跟随（令牌上限 + 8 KiB 信封余量）；`device_token` / `device_token_file` / `device_token_intl` / `device_token_sdk_dir` / `device_token_node` / `device_token_max_len` / `device_token_max_age` 保存均热生效。令牌文件除纯文本外兼容 `{"token":"v3:..."}` JSON 信封（非法 JSON 或 `token` 为空严格报错，绝不把 JSON 原文当头值发出）；新增 `upstream.device_token_max_age`（默认 `"0"` 关闭，建议 `"5m"`，env `WB2A_DEVICE_TOKEN_MAX_AGE`）：开启后按 v3 首段内嵌签发时刻（`0x00` 在线态第 1..8 字节大端毫秒）或无内嵌时刻退回来源 mtime/推送时刻判超龄，`0x01` 离线降级载荷一并停发，**超龄即停发且绝不回落更低优先级来源**，面板按号诊断同源显示 `source=expired` 与 `issued_at`/`downgraded`/`expired`；实验性 `upstream.client_platform`（默认空 = Windows 5.13.x，`linux` = CN 5.11.8 / CLI 2.176.0 身份，仅 CN 生效：不发 X-Device-Token 改发 `X-Device-Token-Error`，面板按号诊断同源显示 `linux_platform`，需重启；登录三端点的 `version` / UA / `X-Client-Version` / `X-Client-Platform` 同步切到 5.11.8 / `linux`；登录三端点带 `X-Client-*` 三件套，未鉴权的 `auth/state`/`auth/token` 带 `X-No-Tenant-Id` 与 `auth/state` 持久 `X-Device-Id`/`X-Device-Name`/可选真实 `qimei36` 设备画像头，`login/account` 同带 `X-Device-Token`；官方 Linux 桌面端安装包下载地址见 [docs/Workbuddy-Linux下载地址.md](docs/Workbuddy-Linux下载地址.md)） |
| **设备令牌面板状态与按号来源诊断** | 「上游与高级」可直接改上述非密钥配置、查看全局令牌脱敏状态（前缀/长度/就绪/是否超 5 分钟未更新/供给器状态）、推送或清除全局**内存令牌**（不落盘、不回显完整值）、按 uid 查询「该号本次会不会发 X-Device-Token、命中哪一层来源、为什么」（与出站解析共用同一 Go 判据 `resolveDeviceTokenDetail`）；另有按号推送 REST API `PUT/DELETE /panel/api/accounts/{uid}/device_token` |
| **出站 chat 体 gzip 兜底** | 出站 chat body ≥1 KiB 默认 `Content-Encoding: gzip`（对齐 5.9.3 真机，省上传带宽）；若上游返回 415/406、或 400/422 且文案提到 gzip/Content-Encoding、或 400 的 11-128 渠道校验拦截，**同路径同账号立即用未压缩明文重发一次**（最多一次，不消耗换号预算、不触发 11-128 等待退避、不罚号、不解绑粘性）。去压缩重发成功才记忆该 endpoint 30 分钟内直接发明文（避免白撞）；去压缩也失败则不写记忆，返回第二次结果走原有错误分类（对照 workbuddy-manager #303，测试 `gzip_fallback_test.go` / `gzip_fallback_e2e_test.go`） |
| **积分构成查询提速** | `/panel/api/packages` 并发 3→8、加 90s 服务端短缓存（缓存键含账号列表与凭据快照，增删号/重登换 token 即失效；`?refresh=1` 绕过；`packagesFetchMu` 串行化取数）；前端 `packages` 单独放宽到 120s 超时，首次进入可命中服务端缓存 |
| **主题三态与状态筛选口径** | 主题按钮三态循环（跟随系统 → 浅色 → 深色 → 自动删键回跟随系统），监听 `MediaQueryList` 在 auto 档实时跟随系统；账号池状态下拉由 `accStateOf` 归类：服务端非 ok 的 `auth_state` 原样保留（待重登/上游封禁/其它禁用/续期失效/疑似登录失效），仅 `ok` 且暂停选号单列「已暂停选号」；分组筛选加空池守卫（上游 #389/#381/#384 + `25d2f84` 修正） |

| **积分到期主动提醒** | 余额刷新后检查未来 3 天内的到期批次（D-3~D-1），每天 9 点后最多提醒 3 次/批，同一天不重复发；记账落盘 `credit-reminders.json`（与 state.json 同目录）重启不重发；经 `sch.SetNotifier(mon.Notify)` 走 alerting webhook（未启用告警时只写日志） |
| **额度池使用率告警** | `alerting.pool_pct_threshold`（0=关，如 0.9）+ `alerting.pool_pct_models`（逗号分隔模型全名，空=全部）+ `WB2A_ALERTING_POOL_PCT_*` env：取 model_limits 的 `pool.pct` 最大行，边沿触发 + 恢复通知；飞书 / Lark 群机器人 webhook 自动转 text 消息格式 |
| **429 绝对恢复时刻头** | 429 响应除 `Retry-After` 外带 `X-RateLimit-Reset`（epoch 秒）与 `X-RateLimit-Reset-At`（ISO-8601 UTC）；拿不到确定时刻不发，不拿 now+猜测凑数 |
| **refresh 频控不计死** | refresh 返回 12153 + 频控文案（「刷新太频繁」/rate limit 等）时视为瞬时拒绝：保活/余额 401 求证/请求预刷新/网关 401 求证四处都不计 session dead；频控失败后 5 分钟单账号重试一次 |
| **11-128 通道风控同号重发** | 上游 11-128「blocked by security policy」类拦截先等 1.6s 同号同 body 重发一次，仍拦再走内容 rescue 链；不换号不罚号 |
| **11115 prompt 裁剪重试** | 上游 11115「prompt is too long」先按估算 token 裁掉一半历史（只丢整轮，tool 配对不切坏）同号重试一次，仍超限才透传 400 原文 |
| **prompt.token_budget 出站预算裁剪** | `prompt.token_budget`（默认 0 = 关闭，面板「配置 → 输入 token 预算」可改，保存即热生效）：出站前按估算 token 从最老的整轮开始丢历史，直到估算输入落进「预算 − 输出预留」（预留取 `max_tokens`，钳 1..32768，未声明默认 8192）；先按 `keep_recent_rounds` 裁轮数再按预算兜底，只丢整轮、system 全留、tool 配对不切开；上限 2,000,000，负数/超限拒绝 |
| **/v1/messages 顶层 effort** | `effort`（effort beta，与 `thinking.type=adaptive` 同发不拒绝）：档位优先级 `output_config.effort` → 顶层 `effort`（trim+小写）→ `thinking.budget_tokens` 折回；非字符串/空串 400 |
| **cch= 计费头清洗** | 出站脱敏把 `cch=...;` 与 `cc_*=` 同口径剥离（大小写不敏感、允许空值 `cch=;`），减少 Claude Code 类客户端 11-128 渠道拦截 |
| **Responses 裸字符串思考段** | `reasoning.summary` / `content` 数组里的裸字符串元素回放时保留（此前只取 map 的 text） |
| **SSE 顶层 credit 采集** | 流式/聚合同时观察 chunk 顶层 `credit`（不在 `usage` 内）：取最大合法值、非法值覆盖先前值，与 `usage.credit` 取大值、无 usage 时补建并标 `credit_source=upstream_response`；续写跨段并入记账与客户端可见 usage |
| **refreshToken 一次性重放防护** | 刷新成功立即原子落盘（不依赖调用方）；12153 时回读磁盘，磁盘 RT 已被另一进程轮换则采纳重试一次（单调到期守卫，不倒退）；仅发包前失败（DNS/拨号/TLS 握手）与 429 视为可安全重试（`IsSafeRefreshRetry`，保活 5 分钟重试），已写出后的 5xx/超时不重放旧 RT |
| **出站工具列表整理** | 工具名不匹配 `^[A-Za-z0-9_-]{1,64}$` 或重名的丢弃、裸服务端工具声明丢弃、旧 `functions` 迁移为 `tools`；全丢时连 `tools`/`tool_choice` 一起删 |
| **账号导出补 device_token** | `/panel/api/accounts/export` 与 cockpit 导入往返带 `device_token`（X-Device-Token 头），换实例迁移不丢设备风控头 |
| **glm-5.4 元数据** | effort 兜底表补 `glm-5.4`（low/high/max，默认 high），上下文兜底表补 1M/131072；GLM 思考字段（`clear_thinking`/`adaptive`/`enable_thinking`/空串 `reasoning_effort`）透传 |
| **清空更新代理/镜像前缀** | 配置页「更新代理」「资产下载镜像前缀」留空保存即清掉（`CLEARABLE_CFG` 加入两字段，issue #399） |
| **降级换模型后重解析会话粘性** | 全池原模型 6004 → 降级到备用模型后按新模型重解析 `ResolveForModel` 的粘性绑定（此前 stickyUID 置空 → 降级模型每轮加权随机选号、实测 423 请求切号 278 次）；同号重试路径保持原粘性语义（issue #407，上游 `b973708`） |
| **请求内换号优先回暖号** | 当前粘性号在请求中途失败降级后，下一跳先从本会话的 MRU 暖号列表里挑尚未试过、未被本地配额排除的暖号（按最近使用顺序，`CandidatesForModel` + 池 `PickByUIDForModelTokensHold` 的续会话口径校验），MRU 全不可用才回落池普通轮换。此前 `demoteSticky` 清空 `stickyUID` 后直接进加权随机，常常绕开手里还热着前缀缓存的号落到冷号上；不额外发预热请求、不多花积分（测试 `sticky_failover_mru_test.go`） |
| **模型规则页账号状态列 + 剔除禁用号** | 账号表新增「账号状态」列（禁用 > 暂停 > 冷却/熔断/降权 > 保留积分 > 疑似登录失效 > 可用 + 今日额度已满/不可续期/模型限流小标），列头显示可用未挂规则计数 K；`disabled` 号从到期汇总、手动/自动同步中剔除（不发写请求），到期列灰显并注「禁用号，快照冻结」（issue #409，上游 `409d86f`） |
| **RE2 不支持 pattern 丢弃** | 工具 `pattern` 一律先 `regexp.Compile` 校验（不再只在含 `\u` 时编译）：前瞻 `(?=...)`、反向引用 `\1` 等 Go RE2 编不过的 pattern 直接丢弃该字段，不再原样出站触发 11133/11129 拒整包（hub v2.8.2） |
| **出站历史截断 tool_calls 成对剔除** | 历史里 `arguments` 是半截 JSON 的 tool_call（客户端断流后写回的残缺调用）与对应 tool 结果成对剔除；合法 JSON / 空串不动（hub v2.8.2） |
| **签到 1002/1003 非故障语义** | `daily-checkin` 回 `code 1002`（无资格）/ `1003`（活动结束）时 `CheckinReceipt.Inactive=true`：调度器打 INFO、taskhist 记 `inactive`（非 failed）、不排补签、不标今日已签；面板 `checkin_state=inactive`（非错误配色、不填 `checkin_error`）；补签入队显式排除「活动已结束」哨兵（dsh-checkin-all / SignDock） |
| **刷新响应 snake_case + JWT exp 兜底** | refresh 响应同时认 `access_token`/`refresh_token`/`expires_in`（camelCase 优先）；缺 `expiresIn` 时解码新 token 的 JWT `exp` 反推剩余秒数（仍受 10 年上限与「过期/脏值保留旧 ExpiresAt」约束）（workbuddy-checkin） |
| **checkin-activity-status 多键兼容** | 活动状态解析对字段名归一（去下划线/连字符小写）：兼容 camelCase、`is_active`/`enabled`/`checked_in` 等别名、字符串布尔（`"true"`/`"1"`/`"已签到"`）与嵌套 `result`/`data`；认不出的字段保持零值（fail-open） |
| **签到触发互斥 + 后台任务 recover** | `Scheduler.checkinRunning` 闸让排程 `runCheckin` 与面板手动 `RunCheckinNow` 互斥（已在跑时跳过本次触发）；`runBatch` 每类任务 goroutine 与面板手动全量任务 goroutine 加 `recover`（打 ERR + 堆栈，一个坏任务不带走整个进程/定时循环，`batchRunning` 闸仍归还）（SignDock） |
| **断流收尾补 error 帧（#418）** | 上游流无 finish_reason、无 [DONE] 就断且网关续写/盲重试接不上时，补 `{"error":{"code":"upstream_stream_interrupted",...}}` 帧（不再是 `finish_reason=length`——那是「输出撞上限」语义，Agent 客户端会当正常结束不重试）；responses 折成 `response.failed`、messages 折成 `event: error`；上游真给过 `length` 的收尾照旧回放；非流式聚合仍用 `length` 标截断 |
| **到期积分两层选号（1~7 日硬路由 + 软轮转）** | 第一层硬路由 `pool.expiring_today_first`（默认关，热生效）：窗口 `expiring_first_days`（默认 **7** 天，范围 1..7 越界夹紧）内按日均紧急度 U 排序、总额 S ≥ `expiring_first_min_total`（默认 100）入场，锁定目标烧到窗口内 S=0 或不可用才换下一个（H 只作入场门槛）；允许烧穿保留/保底/媒体保留线，禁用/暂停/冷却/模型规则/在途/当日预算仍生效；默认 `expiring_first_bypass_sticky=false`（已绑定旧会话保持粘性、只硬路由新会话，开启后所有请求都切目标）。第二层 `prefer_expiring` 在 `expiring_soon`（默认 720h）内按 `max(金额, 时间)` 1.5~20 倍普通加权（不覆盖优先级/策略/粘性） |
| **首条 tool 结果前 system/developer 插入消息后移（#419）** | 工具配对整理里，插在首条 tool 结果之前的 system/developer 消息同样后移到配对之后，避免上游把工具结果当非法历史 |
| **跟随上游限流行标「不拦截」（#420）** | 模型限流映射页对「跟随上游」的限流行标「不拦截」，与手动限流行区分开 |
| **OpenCode 2.x 模板（#417）** | 客户端接入页 OpenCode 模板切到 2.x 的 providers / package / settings 语法 |
| **配置页语音合成/识别开关（#414）** | 「配置 → 功能」补 `features.tts_enabled` / `features.asr_enabled` 勾选框 |
| **积分到期分布：账号 × 剩余天数矩阵** | 「积分构成」页到期分布改为账号 × 剩余天数的热力矩阵（格值按最大格归一化、右侧合计列、底部逐日合计行），配「7 天内到期 / 30 天内到期 / 合计积分」药丸与可点图例（图例即筛选：点账号从统计剔除/恢复）；账号池页到期快照仍为分档列表 |
| **落盘写侧互斥 / 坏文件降级 / 失败恢复 dirty** | `balance` / `quotascan` / `usage` 的 flush 加串行锁（快照→写盘→rename 整段，旧快照不再盖新快照）；`balance`/`quotascan`/`ratelimit`/`taskjobs` 读取走 `safefile.Read`（坏主文件回退 `.bak`）；写失败恢复 dirty 下轮重试；`ratelimit` Upsert/Save 串行化（并发改策略不丢覆盖项）；坏 `task-jobs.json` 不阻断启动 |
| **首片无 name 的工具调用不丢 name** | `stripToolCallNames` 只在真正透传非空 name 后才记 seen：上游首片只有 id+arguments、name 后到时不删；messages 适配器给 tool_use 加参数缓冲，name 到达前收到的 arguments 开块时整段补发 `input_json_delta` |
| **入站体超限统一 413 `payload_too_large`** | `/v1/search`、`/v1/fetch`、`/v1/audio/speech`（1 MiB）、`/v1/videos/generations`（4 MiB）、`/mcp`（12 MiB）由静默截断改 `LimitReader(limit+1)` 判超限回 413；watermark multipart 解析前 `MaxBytesReader` 钳体（超限 413，不先落盘） |
| **面板跨站写闸 + API no-store** | 非 GET/HEAD 请求遇浏览器跨站证据（`Sec-Fetch-Site: cross-site` / `Origin: null` / Origin 或 Referer 与 Host 不符）回 403 `cross_site_request_blocked`（`Sec-Fetch-Site` 存在时以它为准，nginx 改写 Host 不误拦同源；脚本不带这些头照常）；面板所有响应统一 `Cache-Control: no-store` |
| **三处静默不生效修复** | `transferRollback` 回滚已执行但 manifest 标记落盘失败时响应带 `warning`；`panel.poll_interval_sec` 加入 `restartRequiredFields`（UI 可改但仅装配期读取）；模型页 `mdLocks` 改请求 `/panel/api/overview`（此前打不存在的 `/panel/api/status` 恒 404） |
| **示例配置全覆盖** | `config.example.json` 补齐 26 个缺失 Config 键（`server.head_keepalive`、`pool.reserve_credits_by_realm`、`models.aliases`、整段 `alerting` 等）+ `TestConfigExampleCoversAllConfigKeys` 覆盖守护测试 |
| **模型行内「测」弹框修复** | 「模型与档位」行内「测」弹出的账号选择框原先 `cell.insertBefore(box, btn)` 抛 `NotFoundError`（按钮包在 `<div>` 里不是 `td` 直接子节点，点「测」无反应）；改为插到 `btn.parentNode`（issue #334 回归） |
| **配置页档位降级提示按当前下拉重算** | 「默认网关档位」下拉改动未保存时，降级提示用模型 `supported_efforts` + 已保存 `thinking.model_defaults` 在本地按 `ResolveGatewayEffort` 同规则重算（此前拿后端按已保存策略算的 `gateway_effort_wanted` 对比，未保存时提示为空/误报） |

| **面板路径可配置 panel.path（上游 22afd9d）** | `panel.path`（默认 `/panel`）：面板对外挂载前缀可改（x-ui 风格隐藏入口，如 `/secret-x`）；`NormalizePanelPath` 只允许 `[A-Za-z0-9_-]` 片段、拒绝根路径与保留顶层路由（`v1/v2/admin/healthz/metrics/status/mcp/messages/codex`），非法值保存即 400；`panelAt` 把外部前缀改写成内部 `/panel/*`（面板内部路由/鉴权一处不改），`isPanelPath` 让自定义路径同样豁免跨站写闸与 IP 黑名单；**根路径 `/` 不再 302 跳转到面板，改 404**；`app.js` 全部 fetch 改相对路径 `api/...` 以适配任意前缀。**改了需重启**（仅启动装配期注册 mux，已列 `restartRequiredFields`）；面板配置页无此输入框，改 `config.json` 或 `POST /panel/api/config`。隐藏入口不等于凭据，鉴权不变 |
| **模型 ID 复制按钮（上游 PR #425）** | 「模型与档位」每行模型 ID 后加复制图标 `button.mid-copy[data-copy-id]`（`copyText`：安全上下文走 clipboard API，远程 http 面板降级 `execCommand`），成功 toast `已复制模型 ID：<id>`，失败 `复制失败，请手动选择模型 ID：<id>`；不干扰行内「测」按钮 |
| **限流重置文案显式偏移优先（对照 3304711297 #63）** | `ParseRateReset`（429/6004「将在 … 重置」）改为显式时区偏移优先：英文形态允许 `T` 分隔/小数秒/`Z`/`±HH:MM`/`±HHMM`/`UTC±N` 后缀，按偏移换算绝对时刻；无偏移仍按 UTC+8 墙钟（与 12-22 的 `parsePackageEndTime` 同口径） |
| **吐字速率折线空档淡虚线（上游 942bfe1）** | 用量页「吐字速率」折线在无样本空档（该小时无非流式请求，AvgTPS=0）两侧有效点之间画淡虚线（`<line class="speedgap">`，不冒充 0 tok/s），图注追加「空档 N 段（虚线 = 该小时无非流式速率样本）」并同步 title |
