# AGENTS 参考资料：项目结构速查 + 文件分类 + 账号文件命名

> 本文件从 `AGENTS.md` 拆出（2026-12-24），避免规则真源过长。**改目录结构 / 文件归属 / 账号文件命名时读这里**；规则类约束仍以 `AGENTS.md` 为准。

## 项目结构速查

### 命令入口

- `cmd/server` — 主服务入口（网关 + 面板一体单二进制）
- `cmd/login` / `cmd/signin` / `cmd/credit` / `cmd/trial` — 独立小工具命令（登录、签到、查积分、试用）

### 核心包（internal/）

- `internal/server` — HTTP 服务与路由（OpenAI / Anthropic 兼容端点）。含 MCP 端点 `mcp.go`（`POST /mcp`，JSON-RPC 2.0 纯 POST，工具复用网关自己的 handler）、3D 端点 `three_d.go`、11140 风控连坐 `restrict.go`、401 失效潮连坐 `hold401.go`（`HoldView` / `HoldsSnapshot` / `ReleaseHold` / `SetHolds` 都在这两个文件里）、首帧保活 `headkeepalive.go`、裸名域偏好 `realmroute.go`（`models.bare_realm` 与 `models.routes` 的纯判定）、选号失败归因 `noselect.go`（域级闸优先于一切按号归因）、**`responses.go` 的 `responses_store` 段落（有状态 `/v1/responses`：`responsesStore` 进程内 TTL 表 + `expandPreviousResponse` 回放 + 四个子资源端点，常量集中在 `responsesStoreTTL` / `responsesChainMaxDepth` 附近）**、**`shape.go`（大请求体图片整形，`WB2A_SHAPE_MAX_BYTES` 开启，默认零分配直通）**、**`advisory.go`（11-128 同 body 重发与坏图同号修复预算）**、**`inboundlimiter.go`（默认关闭的入站 chat 令牌桶与并发闸，保存热更新、释放幂等）**、**`listing.go`（`/v1/models` 的 reasoning 档位声明修正）**
- `internal/upstream` — 上游 API 适配、连接复用、TLS 指纹（`testdata/` 有钉行为的测试）。`three_d*.go`（3D + TC3 签名与临时云凭证签发）、`campaign.go`（运营活动）、`sse_frame_split.go`（逐帧拆分）、`checkin_receipt.go`（签到回执，`State` 与 `Inactive` 同步维护，见踩坑 54）、`device_token.go`（X-Device-Token 五层解析 `resolveDeviceTokenDetail` 唯一权威 + 实例级 `device_token_max_len` 上限默认 128 KiB + 实例级 `device_token_max_age` 超龄/离线降级硬过滤，默认 `"0"` 关；`ParseDeviceTokenContent` 兼容 `{"token":...}` JSON；推送 body 上限在 `internal/panel/device_token.go` 动态跟随）、`billing_flex.go`（CN 积分包小数/`*Precise`/多形态时间解析与 `fetchCNPackagesAll` 分页补齐，供 `CreditPackages` 与 `UserResourceSnapshot` 同源共用；补拉页统一瞬时重试与硬截断告警）、`campaign_portal.go`（活动协议 / 年报隐藏任务上报 / 转盘抽奖与业务码分类）、`sse.go`（`Aggregate` 聚合、`StreamHint` 透传、`mergeToolCallDelta` / `normalizeStreamToolCallIDs` 工具调用 id/type/name 稳定化；`stripToolCallNames` 保持只收敛 name 的既有契约；单帧 `application/json` chat.completion 的识别与失败终态处理）、`reasoning_echo.go`（DeepSeek 思考回显剥离与 `reasoningOf` 字段别名归一）、`bad_image.go`（仅按实际上游索引剥离坏图块，绝不猜删；复用 `rawElements` 原始 JSON 区间工具）、`desktop.go`（桌面端 UA / 上报，`desktopUAFor` 在 linux 身份下走 5.11.8 / CLI 2.176.0）、**`connpool.go`（出站连接池按账号凭据隔离，默认开：同一 TCP/TLS 上不出现两个 Authorization）**、`verify.go` 的 `RefreshDeadKind`（refresh 失败按原文归成 revoked/expired/12153/gateway401）；`device_token_pump.go`（PR #459 内置供给器按需编译的 Win32/CFRunLoop 宿主消息泵，无编译器回落直连 SDK；`checkDomesticSDKVariant` 在 `device_token_feeder.go` 校验国内版标记并关闭钥匙串写入）；`client.go` `isSessionDeadBody` 与 `transport.go` `shouldRetryStaleReusedConn`（12153 精确判据与复用陈旧空闲连接单次重拨判据）；`client.go` `Classify`（14003 无正文频控归 `ErrSoftRate`，`hasBusinessCode` 支持 `code`/`errorCode`/`errCode`/`error_code` 精确键）、`ParseRateReset`（结构化 resetAt + 时区变体，限流上下文门槛）
- `internal/pool` — 账号池轮转、熔断与冷却、会话粘性。`SetBreaker(threshold, cooldown, cooldownMax)` 注入熔断参数（非正值保留默认）；`model_cooldowns` 持久化到 `state.json` 跨重启。**`transition.go` 是账号状态机唯一权威（见「账号风控语义」）；`modelrules.go` 是模型规则（deny 优先于 allow 与自动冷却）**。`SetRealmHold(fn)` 注入域级派发闸（`realmHeldLocked` 在 `pick` / `PickByUIDForModel` 最前面判，命中即返回 nil）——新增端点只要走这两个选号入口就自动受闸，不必各自接线。**`reserveBlocked(e, modelFree, continuation)` 与 `selectable(e, now, model, continuation)` 的 `continuation` 参数**：`true` = 该号已在服务当前会话，按硬线 `reserve_credits` 判；`false` = 新会话，按软线 `reserve_credits_soft` 判（软线只停新会话，保上游前缀缓存）。**`dailyCapped(e, now)`**（`pool.daily_credit_limit`，CST 切日）在 `selectable` 与 `pickEarliestExpiryLocked` 兜底路径都要判，漏一处就漏掉一条选号路径。`recomputeRulesLocked` 展开规则必须走 `recomputeEntryRulesLocked(e)` 单账号实现，凡换 `e.a` 凭证的路径（`upsertLocked`、`Reconcile` 采纳新域凭证）都要重算该号规则快查表（上游 issue #451）；`SetExpiryBucketsFromPackages` 只写到期桶相关字段、不动 `e.credits`；`demand.go`（PR #448 到期积分两层选号：第一层 `expiring_first_days`/`expiring_first_min_total`/`expiring_first_bypass_sticky` 硬路由锁到 S=0，第二层 `prefer_expiring` 1.5~20 倍加权）
- `internal/panel` — Web 管理面板（账号、配置、签到/成长任务入口、锁池表与降级标注）。`reload.go`（账号目录热重载，七道护栏）、`tasklive.go`（实时任务卡）、`modelrules.go`、`campaign.go`、`campaign_sweep.go`（活动巡检：预演/确认执行、年报上报回读确认、免费任务领奖、转盘抽奖幂等，`POST /panel/api/campaign/sweep`）、`import.go`（cockpit 导入导出：JSON/ZIP、逐个子集、批次备份回滚）、**`agentconfig.go`（「客户端接入」页后端，委托 `internal/agentcfg`）**、`app.js`（前端逻辑全在这里，Go 编译器不检查它）
- `internal/agentcfg` — 把网关渲染成常见 AI 客户端可直接使用的配置片段（Claude Code / Codex / opencode / dsh / crush / zcode / hermes）。**只做文本生成：不读、不写任何文件，也不访问网络**——面板常部署在远端或容器里，让 HTTP 请求按参数决定写哪个文件等于把面板变成任意文件写入入口。要加新客户端只改这里的 `CLIENTS` 表
- `internal/scheduler` — 定时签到 / 活跃 / 旅行 / 保活。`checkin_retry.go`（补签退避，CN 走 `checkinOne`、GL 分发回 `checkinGlobal`，判据同源）、`checkin_global.go`（国际版每日签到：先查活动状态、active 且未签才领、写 `taskhist`、瞬时失败入补签队列；国际版每日活跃奖励已取消，`runActivity` 只对 CN 个人号上报）、`windowprobe.go`（额度窗口探针）、`quotascan_probe.go`（主动额度扫描的调度接线）。**任务历史与配额扫描都经这里写**：`Tasks *taskhist.Store` 与 `QuotaScan *quotascan.Recorder` 为 nil 时静默跳过，别假设它们一定装配了。
- `internal/auth` / `internal/httpauth` — 鉴权（面板路由「默认拒绝」，见踩坑 4）。**`Auth` 的字段读写必须走加锁访问器**（`NicknameValue()` / `ExpiresAtValue()` / `AccessTokenValue()` / `DomainValue()` / `RefreshTokenValue()`）：`a.mu` 与 `p.mu` 是两层锁，只持 `p.mu` 时直读 `a.Nickname` 这类 string 字段可能撕裂（2026-12-03 实测，见「合并上游更新」的语义冲突清单）。
- `internal/session` — 会话粘性路由：同一会话（conversationId / metadata 键）尽量绑定同一账号，支持从 Redis 恢复绑定（fast-path RLock / 双段分配 / TTL / 持久化）。**绑定已从单值改为 MRU 候选列表**（`history_depth` 默认 3）：降级只把号后移（`Demote`）而不解绑，保留暖号以便复用上游 prompt 缓存；`max_messages` 可让超长请求不参与粘性。`persist.go` 负责本地 JSON 落盘与重启恢复（`Config.PersistPath` 由 `main` 注入 `stateSibling(state_file, "session-sticky.json")`，空路径 = 不落盘；`persistDirtyAt` + `PersistMaxWait` 防持续流量去抖饥饿，`persistWrite` 串行锁防旧快照晚写覆盖，`StopGC` 首次冲盘幂等）。
- `internal/livecfg` — 热配置
- `internal/taskhist` — **账号每日任务的结构化历史**（一行一次真实尝试，落盘可查）。三个硬约束：只记运维元数据不记凭证、写盘失败不能拖垮签到主流程、门控跳过与纯读轮询不入表。`Open` 返回 nil 时各调用点静默跳过。
- `internal/quotascan` — **上游模型额度的主动扫描**（真计费请求，**默认关闭**，`quota_scan_*`）。与 `windowprobe` 的分工：探针管「已知满了、等开窗」，扫描管「不知道满没满、打一枪」。
- `internal/jsonscan` — 零分配 JSON 局部扫描（如 `CountMessages` 数顶层 messages 数组，超限即停）
- `internal/proxypool` — 代理池。查表顺序 **账号绑定 > realm 默认 > 随机池 > 直连**（`selectLocked`）；全停用时回落直连（见踩坑 5）。
  - `lease.go` — **账号级出口租约**：`random` 绑定的号在 `lease_minutes`（缺键 = 30 分钟）内固定走同一条节点，到期按「被租账号数最少」重挑并尽量避开原节点。节点停用/删除/探测失败/分区默认改动都会立刻失效指向它的租约。租约只存内存，重启重挑。
  - `distribute.go` — **批量分配出口**（`Distribute`）与**孤儿绑定自动修复**（`AutoRepair`）。分配按「该节点已绑账号数最少」+ UID 排序（同输入同结果）；候选集只看**启用**、不看瞬时探测健康（见踩坑 17）。`overwrite` 的语义是**修复**：只改绑在已删/停用节点上的号，已绑在启用节点上的号重跑不动（见踩坑 14）。`AutoRepair` 每分钟被 `cmd/server/main.go` 调一次、内部节流 10 分钟，只迁「绑到已删节点」的孤儿（停用不迁）。
  - **启动校验必须容忍孤儿绑定**：订阅更新会把节点整条换掉，落盘的 `fixed` 绑定必然悬空。`New()` 只拒「配置本身写坏」（fixed 缺 proxy_id / random 带 proxy_id / mode 拼错），悬空绑定留给 `AutoRepair`（见踩坑 20）。
  - `ssrf.go` — **订阅拉取的出站守卫**（strict / lenient 两模式）。`ipForbidden` 是分类器（`Unmap()` 防 IPv4-mapped 绕过；`IsPrivate` 不含 CGNAT，所以另有 `blockedPrefixes` 含 `100.64/10`；元数据地址 `169.254.169.254` / `100.100.100.200` / `fd00::ec2::254` 两模式都拒）。**真正的 rebinding 防线在 `DialContext`**：重新解析、逐个校验、按校验过的 IP 字面量拨号——只在 `validateURL` 校验主机名挡不住第二次解析。`CheckRedirect` 一律 `ErrUseLastResponse`。
  - `subscriptions.go` — **订阅拉取与节点同步**。`RunSubscriptions` 1 分钟 ticker + 按 `LastFetchAt + refresh_hours` 判到期；**网络 I/O 在锁外**（持 `m.mu` 拉 20 秒会卡死整个网关）。合并按归一化 URL：命中则**ID 不变**（绑定存活）；消失且无引用 → 删；消失但有绑定 → `Retired=true, Enabled=false`（**绝不删**——删了会变孤儿，`AutoRepair` 迁孤儿不限次、不看订阅，会静默绕开每日额度）。新 URL 必须**全局**去重（`New()` 拒绝重复 URL，重复会让进程起不来）。`maskSubURL` 是脱敏出口，原始 URL 不进任何响应/日志/错误串。
  - `switchrepair.go` — **每日限次的出口迁移**（`RepairSwitches`，挂在 main 的 1 分钟 ticker）。触发条件只有「节点已退役」或「unhealthy 且持续超过 `switchUnhealthyGrace`（10 分钟）」；手工停用不触发。目标**同订阅优先**，同负载按 ID 排序。每账号每 UTC+8 自然日最多 `MaxSwitchPerDay` 次（0 = 关闭），记账落盘跨重启存活；**换不成（无候选）不扣额度**。realm 默认出口同样会迁但不受额度约束（realm 不是账号）。**换线不在 `selectLocked` 里做**——那是请求路径且持全局锁，换绑定要写盘 fsync。
  - `warp.go` — **Cloudflare WARP 节点（`warp://`）**：`AddWarp` 走 Cloudflare 匿名注册 `/v0a4005/reg` 生成 X25519 密钥，节点 URL 形如 `warp://<分配的 IPv4>:<私钥 hex>@<endpoint IP>:2408`；隧道在进程内用 `golang.zx2c4.com/wireguard` + netstack 实现，出站统一 tcp4（域名交给隧道内 1.1.1.1 解析），每节点惰性一份设备，`reset`/`Close` 时关闭；`transportLocked` 的 warp 分支复用本地 `handshake`（`SetTLSOver` 指纹）；Snapshot 把私钥从 URL 剥成 `password_set`。`warp://` 只由面板 `POST /panel/api/proxies/warp` 或「添加 WARP」按钮生成，批量导入/订阅解析仍只认 http/https/socks5/socks5h。
- `internal/safefile` — 原子写文件：tmp + fsync + rename，防止掉电留下长度正确但内容全 0 的文件；`.bak` 保留替换前有效内容。**读取时剥 UTF-8 BOM**（Windows 记事本保存的 JSON 会带 `﻿`，否则 `json.Unmarshal` 直接报错）
- `internal/cst` — 固定 UTC+8：上游「自然日」的唯一定义（额度、签到、每日活跃、积分到期都按北京时间切日；网关可能跑在任意时区）。
- `internal/loginsite` — 官方登录站点表与设备授权协议常量（对齐 CodeBuddy CLI 的 product.json 域表与 auth 码表），设备授权链路有多个调用方。`device_report.go` 提供 CN `auth/state` 的设备画像头（持久稳定 `X-Device-Id`、本机主机名编码 `X-Device-Name`、真实 `qimei36` 的 `X-Device-Id-List`）；`AsLinuxClient()` 供 `client_platform=linux` 时登录链路版本与 `X-Client-*` 同步；`HeadersForState` / `HeadersForToken` / `HeadersForAccount` 在 Linux 身份下均不发 `X-Device-Token`，统一补与运行期共用的 `LinuxDeviceTokenError`。
- `internal/prompt` — 网关自有系统提示词：内置默认 + 文件覆盖 + 降级中性提示词。
- `internal/ratelimit` — 模型限流映射与分类汇总别名的处理。`events.go` 是**真实限流事件账本**（6004 / 429 触发时冻结窗口累计，5 分钟同 key 合并、上限 300 条、落盘 `limit_events.json`）：来源五类（`upstream_6004` / `upstream_429` / `local_quota` / `local_hold` / `pool_credit`），`SetAccountQuota` 是「建议配额」的后端入口。**`CreditSamples=0` 表示没观测到积分样本，面板必须显示「—」而不是 0**。
- `internal/media` — 上游产出图片的本地后处理（目前只有「裁掉右下角水印」，默认关闭）。
- `internal/debugcap` — 一次性取证落盘（JSONL）。**默认完全不启用**：不设 `WB2API_CAPTURE_DIR` 就没有任何 IO。
- `internal/probe` — 真机测量工具（如跨账号前缀缓存是否共享、issue #169 的测量）。
- `internal/redisstore` — Redis 存储
- `internal/usage` / `internal/balance` / `internal/credithist` — 用量与积分（`internal/usage/deepseek_ref.go`：PR #444 DeepSeek 官网价折算参考）
- `internal/alert` / `internal/reqlog` / `internal/logfmt` — 告警、请求日志（`logfmt.Truncate` 按字节安全截断，中文不会被切坏）
- `internal/updater` — 自更新

### 脚本与 CI

- `scripts/` — Python 辅助脚本，按前缀分类（**新增脚本沿用这些前缀，别再引入新的命名风格**）：
  - `autobot.py` / `acp_run.py` / `autobot_test.py` — AutoBot 流水线与 ACP 会话；`autobot_test.py` 是分片预算自检，CI 里 3 秒跑完
  - `probe_active.py` / `probe_max_tokens.py` — 上游探针（活跃上报 / 最大 token）
  - `task_*.py` — 一次性积分任务（`task_common.py` 是共享库，含 `time.sleep(gap)` 节流）
  - `cache_audit.py` — 按输入大小审计上游前缀缓存命中率
  - `device-token/`（子目录，放 `.cjs` 供给脚本）：`generate.cjs`（本机官方 SDK 生成并写文件/推送）、`generate-macos-inspector.cjs`（PR #455 macOS 官方客户端 Inspector 取令牌）、`README.md`
- `.github/workflows/` — `autobot.yml`（每日差异分析，已停每日定时、只留手动触发）、`binaries.yml`（`v*` 标签触发构建发布）、`docker-ghcr.yml`
- 根目录 `AutoBot.yml` — AutoBot 流水线配置（第 132 行起「硬禁项」段：给执行者的线，不是软约束）
- `internal/upstream/testdata/` — 真实上游响应头样本（official_*_head.txt 等），钉解析行为的测试素材
- `internal/scheduler/` — 定时任务核心：`growth.go`（成长任务，阶段 0 快照跳过已完成项）、`scheduler.go`（签到/保活调度）、`enterprise_gate_test.go`（企业版分支判据测试，判据同源的执行端）

### 文件分类与仓库整洁

| 类别 | 应该放哪 | 禁止 |
|---|---|---|
| 命令入口 | `cmd/<name>/`（server / login / signin / credit / trial） | 在根目录新建 `.go` |
| 业务代码 | `internal/<领域>/`，与现有包同域；测试用同包 `xxx_test.go` | 跨域新建平行包、把测试塞进 `testdata/` |
| 辅助脚本 | `scripts/`，沿用既有前缀与布局（`autobot.py` 主脚本 / `autobot_*` 辅助测试 / `acp_` / `probe_` / `task_` / `cache_`；`scripts/device-token/` 放设备令牌供给脚本与说明） | 另起命名风格、把一次性脚本留在根目录 |
| 工作流 | `.github/workflows/` | 在别处放 workflow 期望被 CI 发现 |
| 钉行为的样本数据 | 所属包的 `testdata/`（如 `internal/upstream/testdata/`） | 提交真实账号响应里的凭证/正文 |
| 项目文档 | 根目录只留 `README.md`（定位 + 快速开始 + 入口）与 `AGENTS.md`（AI 协作唯一真源，`CLAUDE.md` 仅 `@AGENTS.md` 导入）；体量大的从属材料放 `references/AGENTS-*.md` | 在根目录堆 `NOTES.md` / `TODO.md` / 临时分析稿 |
| 一次性验证脚本、容器内产物 | **容器 `/tmp`**（脚本走 stdin 传入，源码 `:ro` 挂载），不落工作区 | 把冒烟脚本/输出提交进仓库 |
| 运行态与浏览器产物 | `.omc/`、`.idea/`、`.remember/`、`.playwright-mcp/`、`auths/`、`data/`、`config.json` 等**已被 `.gitignore` 覆盖的运行目录** | 入库；Playwright 快照含面板表单明文（踩坑 13） |
| 本机真实授权与解包产物 | 只放独立 `%TEMP%` 测试目录；授权 ZIP 保留在被 `.gitignore` 的 `*.zip` 覆盖的位置，提交前另行确认未跟踪 | 上传 GitHub/外部服务、进入 Docker context/浏览器 E2E/日志/报告；把「ZIP 被忽略」误当解包内容也安全 |

收尾自检（一轮改动结束时跑，几秒钟）：

```bash
git status --short                 # 只应出现本轮真要提交的文件
git ls-files --others --exclude-standard   # 未跟踪文件：空才算干净
```

发现临时产物时**先看清是什么再处理**：「整理」不等于必须挪动东西，也不允许把历史备份回搬进工作区（见「通用协作与交付纪律」）；`.omc/` 下的计划稿/截图/OMC state 属被忽略的运行态素材，保留不入库。移动源码只会制造巨大 diff 并打断上游合并——真正要管的是**新产生的文件落在哪**。

**最近复查（2027-01-01 收尾）**：批次⑤新增 4 个 Go 文件（`bad_image.go` / `inboundlimiter.go` 及各自测试），当前基线为 **1075 个跟踪文件、734 个 `*_test.go`、34 个测试目录、92 个 `TestAppJS*`**；根目录仍为 **16 个受跟踪文件**，无未跟踪文件或嵌套 `.omc/`。新增实现均落在既有 `internal/upstream` 与 `internal/server`，未新增顶层目录、平行包或仓库内临时脚本；`config.example.json` / 面板 CFG_MAP / 启动与热更新链路已同步。一次性 E2E 资产、REST 客户端与验证脚本只放 `%TEMP%` / 容器 `/tmp`，不入库。用户提供的 `wb-accounts-export.zip` 由 `*.zip` 忽略且未跟踪；真实授权及解包内容按上表独立本机目录管理，绝不进入测试快照、Docker context 或提交。

历史复查要点：2026-12-18 把根目录忽略计划稿移进 `.omc/plans/`、删 `scripts/__pycache__/`；2026-12-19 `.omc/artifacts/workbuddy-5.13.2`（1.8G 解包产物）按「先看清再处理」保留（客户端指纹跟版的静态取证素材）；2026-12-22 删宿主机临时目录 `wb-smoke5`/`wb-smoke5-src`/`wb-ref` 与容器 `wb-smoke5`；`.omc/plans/` 计划稿均被 `.gitignore` 覆盖、不入库。

### 账号文件命名约定（热重载的硬前提）

`internal/auth` 只认**文件名匹配 `workbuddy*.json`** 的账号文件（`auth.LoadDirReport` 里 `filepath.Match("workbuddy*.json", ...)`）。其余名字**会被静默忽略**：账号目录热重载会报告 `files:0` 并「成功」返回，看起来一切正常但一个号都没加载。外部脚本往 `auths/` 同步账号时必须遵守这个命名；排查「号导入后没进池」先看文件名。
