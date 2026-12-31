# AGENTS.md — 本项目 AI 协作规则的唯一真源

本项目是 WorkBuddy2API Panel：把腾讯 CodeBuddy 账号变成 OpenAI 兼容 API 的多账号网关（Go 单二进制 + Web 管理面板）。本文件供 AI 编码代理参考；`CLAUDE.md` 仅通过 `@AGENTS.md` 导入本文件。

## 使用导航

| 要做的事 | 先读这里 |
|---|---|
| 了解目录、入口和模块职责 | `references/AGENTS-structure.md`（项目结构速查 / 文件分类 / 账号文件命名） |
| 文件该放哪、临时产物怎么归档 | `references/AGENTS-structure.md` →「文件分类与仓库整洁」 |
| 改签到 / 成长任务 / 账号类型分支 | 「面板与引擎判据同源」+ `references/AGENTS-pitfalls.md` 按关键词检索 |
| 提交、开 PR、处理 issue | 「Git / GitHub 协作规则」 |
| 改 AutoBot 流水线 | 「AutoBot 协作规则」及 `AutoBot.yml` / `.github/workflows/autobot.yml` |
| 发版本 | 「版本发布」（命名参考上游 releases：`v<上海日期>.<上海时分>` 不补零、标签=标题；每次 Release 必须有 history 正文写清本次具体做了什么；禁打 v1.x） |
| 改冷却 / 熔断 / 封禁判据 | 「账号风控语义」+ `internal/pool/transition.go`（状态机唯一权威） |
| 查历史缺陷教训 | `references/AGENTS-pitfalls.md`（按编号/函数/错误文本检索，编号不因整理重排） |
| 合并上游更新 | 「Git / GitHub 协作规则」→「合并上游更新」（含语义冲突核查清单） |
| 参考了哪些外部实现、各自贡献了什么 | 「参考上游与借鉴来源」（`misakano7545/workbuddy2api-panel` 与 `niyouqianma/workbuddy2api-hub`） |
| 验证 / 起服务 / 跑测试 / 浏览器冒烟 / 远端部署 | `references/AGENTS-verification.md`（Docker、node、GOPROXY、Playwright/agent-browser 的具体命令与坑） |
| 查某轮改了什么 / 验收数字 / 参考仓巡查结论 | `references/AGENTS-progress.md`（进度记录，最新轮在最前） |

> **当前基线**：Go 1.26.12（`wb-gonode:1.26`），全部包跑 `go build ./...` + `go test ./...`（2026-12-31 上游 issue/参考仓多智能体融合与借鉴批次③实测：**720** 个 `*_test.go`、**34** 个测试目录、**1059** 个跟踪文件（本批次新增 18 个测试文件与 4 个实现文件）、**92** 个 `TestAppJS*`；以后写新文件后按 `git ls-files '*_test.go' | wc -l` 与 `git ls-files '*_test.go' | xargs -n1 dirname | sort -u | wc -l` 更新，别沿用过时数字）。执行事实以当前代码为准；历史记录用于追溯，不用旧结果替代本轮验收。

## 参考资料（references/）

本文件只放**长期生效的规则**（红线、Git 协作、交付纪律、风控语义、判据同源、版本发布、用户偏好）。体量大、按需查阅的材料拆到 `references/`，**不要每次会话全读**，按上表命中再打开：

| 文件 | 内容 | 什么时候读 |
|---|---|---|
| `references/AGENTS-structure.md` | 项目结构速查（命令入口 / 核心包 / 脚本与 CI）、文件分类与仓库整洁、账号文件命名约定 | 找目录、判断文件该放哪、改账号文件命名 |
| `references/AGENTS-verification.md` | 验证与验收（Docker 测试、起真实二进制冒烟、浏览器 E2E、协议验收、远端部署与 QwenPaw 通道） | 跑测试、起服务、做浏览器冒烟、远端部署 |
| `references/AGENTS-pitfalls.md` | 踩过的坑 1–71（编号稳定，不重排，新增从 72 起） | 排查 / 回写历史缺陷教训 |
| `references/AGENTS-progress.md` | 进度记录（各轮改动 / 合并 / 验收记录，最新轮在最前） | 追溯某轮改了什么、验收数字、参考仓巡查结论 |

> 这些文件都是 `AGENTS.md` 的从属材料：与 `AGENTS.md` 冲突时以 `AGENTS.md` 为准；改 `AGENTS.md` 的规则时记得同步检查对应 references 文件。

## 上游边界（红线）

- 本仓库只向 `origin`（`HeWenbin-bobo/workbuddy2api-panel-latest`）推送。
- **不能向参考上游 `misakano7545/workbuddy2api-panel`、`niyouqianma/workbuddy2api-hub`（以及链路中其他上游/参考仓库）推送、开 PR 或做任何写操作**；对它们只可读（clone/fetch/阅读代码、比对差异）。
- AutoBot 等自动化流水线也只允许读上游、只在本仓开 PR。

## 参考上游与借鉴来源

本仓「融合百家所长」：以 `misakano7545/workbuddy2api-panel` 为直接上游定期合并/选择性吸收，同时把 `niyouqianma/workbuddy2api-hub`（原 `ardeyouxipianyi/workbuddy2api-hub`，已 404 迁仓，见 `AutoBot.yml` 注释）作为**行为与缺陷教训的对照来源**——只读参考、按需吸收，**不**整仓 merge、不推送、不开 PR。

| 来源 | 角色 | 怎么用 |
|---|---|---|
| `misakano7545/workbuddy2api-panel` | 直接上游（`git remote upstream`） | 按「合并上游更新」流程合入或逐项 cherry-pick；语义冲突按核查清单逐条核 |
| `niyouqianma/workbuddy2api-hub` | 行为/教训对照上游（不在 git remote 里，AutoBot 与人工只读 clone） | 吸收具体行为、协议细节、生产事故教训与阈值口径；单点对照后按本仓架构重写（不整仓移植） |

**已从 `niyouqianma/workbuddy2api-hub` 吸收/对照过的能力**（改相关模块前先看对应文件的来源注释，避免重复造轮子或把已吸收的又改回去）：

- 出口归属情报 `internal/proxypool/intel.go`（借鉴 hub `wb_ipintel.py`）与订阅输入侧归一化 `internal/proxypool/subscription.go`（`wb_subbridge.py` 输入侧）。
- 额度窗口探针 `internal/scheduler/windowprobe.go` + `internal/pool/window.go`（`wb_window_probe.py`）；出口级瞬时失败计数 `internal/pool/egress.go`（`wb_egress.py`）。
- 11140 风控连坐保护 `internal/server/restrict.go` / `internal/upstream/restrict.go`（hub #422：一次任务 7 个号全封）；入站请求体上限 `internal/server/bodylimit.go`（`WB_MAX_PAYLOAD_BYTES`、hub #799/#818）。
- 签到幂等拒绝判据 `internal/upstream/checkin_receipt.go`（hub #875：1288 条记录里 250 条幂等拒绝）；`internal/panel/panel.go` 的 `checkin_done` 文案同源。
- 工具调用配对三修 `internal/upstream/tool_pairing.go`（hub #26 / PR #3）；脱敏表与自述句 `internal/upstream/sanitize.go`（hub #533/#537/#539/#574/#677/#678）；思考内容镜像 `internal/upstream/reasoning_mirror.go`（hub 5546063）。
- BOM 配置容错 `internal/safefile`（hub #62）；探测超时默认 30s `internal/proxypool/pool.go`（hub #63）；面板轮询指纹跳过 `internal/panel/app.js`（hub 轮询指纹跳过）。
- 慢上传可见性 / 在途名额释放 `internal/server/bodylimit.go` + `slotlease_test.go`（hub #813/#818）；`responses.go` 续读缩进对齐 hub 同名修复；流式 Clash YAML 订阅解析（hub PR #858 同类缺陷）。
- 媒体保留线 / 出站字段清理 / 异常收尾 / 裸 500 不 `NoteError` / `WWW-Authenticate` 诊断头等 12-16 批次（提交 `3cd9f52`）。
- 12-17 融合批次：托管 web_search 开关 `features.hosted_web_search_enabled`（上游 `13f2f63` / #396）、事件页 off 说明与推理筛选（`cc8fb0c` / #393）、到期提醒三档（PR #385）、账号池多选批量暂停/恢复（PR #386 + `b242c71` 列序）、出站 prompt 双向脱敏（`a3123b8` / #378，`internal/upstream/redact.go`）；对照 hub #163 补 `/v1/responses` 标准历史项兼容（`function` role、`reasoning_text`/`refusal`）；对照 hub #158 给 `NoteModelCost` 加单次 credit 异常值上限（>5000 忽略）。**B1 调研结论（不改代码）**：`3304711297/workbuddy2api` 的 12 项审计缺陷对本仓无新增可移植项（B-02 分域连坐已按 realm 实现、B-03 11140 rate-limiting 已落 softRate、B-04/B-06 对应机制本仓不存在或已用 `time.Time` 统一）；`bluechonk/modelmux` #472 的「连接层失败不计账号连败」本仓已由 `egress.go` 出口级归因覆盖；其「睡眠唤醒跳一轮」只对本地常驻桌面进程有意义，本仓余额刷新 ticker 在服务端/容器部署下不适用（仅 Windows 桌面场景可后续考虑）。
- 12-25 批次：对照 `smart-open/TraeWorkAssistant`（3.9.14/3.9.15，issue #289 / #299）吸收两项——全池模型限流 429 补标准 `Retry-After`（`internal/server/handler.go` 的 `modelBlockAllSoftRate` 分支，封顶 `maxRetryAfterSec`，测试 `TestSoftRateModelBlock429CarriesRetryAfter`）；上游 400 + code 4001 `param is invalid` 归请求级参数错误（`internal/upstream/client.go` Classify 400 分支 `hasBusinessCode(body,"4001") → ErrBadParams` + `hint.go` `frameRequestCodes` 加 `4001`，测试 `bad_params_4001_test.go`）。未搬 TraeWorkAssistant #299 的「空/缺 messages 本地 400」（本仓 87 处测试用 `"messages":[]` 夹具，且上游 4001/11133 已有 fail-fast 兜底）。上游 12-25 的 `11b661c` 代理池 WARP 节点（`warp://`，wireguard-go 隧道，`internal/proxypool/warp.go`）已随 merge 合入。
- 12-27 批次（在 `fix/sticky-mru-failover` 分支，随上游 `364e667` 合入一并吸收）：
  - yreidev `068ee51` 残余点：响应头前客户端断连 / 伪流式聚合客户端取消不再 `Demote` 粘性绑定（改 `failKeepBinding`），测试 `cancel_keep_sticky_test.go`。
  - hub `9ac1ad8` 补充上游 `payload_extras.go`：显式 `thinking.type=disabled` 或 `off`/`disabled`/`disable` 时不注入 `reasoning_summary`（保留上游官方抓包 `reasoning_effort:"none"` 仍带 summary 的口径），测试 `borrowed_fixes_test.go`。
  - CLIProxyAPI `f0e334a` 子集：`normalizeToolParameters` / `normalizeSchemaTree` 的 `type` 支持 `"OBJECT"`/`"STRING"` 等大小写归一为小写，防 Protobuf/Gemini 风格工具 schema 撞 11129。
  - yreidev `fd352dc`：出站 chat body 统一 `marshalJSONNoEscape`（`SetEscapeHTML(false)`），不再把 `<`/`>`/`&` 撑成 6 字节 `\uXXXX`，对齐官方 `JSON.stringify`。
  - 对照后明确不吸收：hub `9ac1ad8` 跳过 `task_type=auto` 的 accept（本仓 `tasksweep` 本来就不跑行为链任务，在 autotask 跳过 accept 会卡死 `first_buddy` 前置解锁）；yreidev `9821e4a` 换号按账号重派生显式 `conversationId`/轮级/trace ID（反转本仓 issue #35 刻意保留的「换号同一轮级聚合 ID」契约，且对方未做真机在线回归）；`stripToolCallNames` `lastKey` 改造（会动既有签名与契约测试，收益不明确）。

- 12-27 批次②（在新分支 `feat/upstream-fusion-2026-12-27b`，合入上游 `364e667..4ea2c16` 共 3 个提交 + 参考仓借鉴 3 项）：
  - **上游合并内容**：`06bc73e`/`f3da05d`/`4ea2c16`——X-Device-Token 解析优先级重构为「按号内存推送 > `device_token_file`（单文件或按号目录 `<dir>/<uid>.txt`，5 秒热读缓存，目录缺号严格不回退）> 全局内存推送（含内置可选 turing-sdk 供给器）> 账号凭证 > 全局静态兜底」；GL（国际版）默认不发 `X-Device-Token`（`upstream.device_token_intl=true` 才发，防多号共用令牌被关联）；新增内存推送 REST API（`GET/PUT/DELETE /panel/api/device_token`、`POST .../refresh`、按号 `PUT/DELETE .../device_token`）与 `device_token_intl` / `device_token_sdk_dir` / `device_token_node` 三个热生效配置键（`device_token`/`device_token_file` 也移出重启清单改热生效）；内置供给器默认关（`device_token_sdk_dir` 空即不拉起子进程），调用用户本机自备官方 SDK 而非伪造令牌。文本冲突 2 处（`config.example.json` 与 `client.go` 字段注释块），均取上游新结构 + 同步本地注释口径，并同步 `headers.go`「X-Device-Token 两侧都发」旧注释为「CN 默认发、GL 默认由 intl 开关决定」。
  - **吸收 3 项**（按本仓 Go 架构实现并补测试）：
    - yreidev `1d0b6bdd`（对照 hub v2.9.2 `22bfa87b`）：设备令牌上限 **4 KiB → 64 KiB（65536 字节）**、推送请求体 **16 KiB → 128 KiB**——上游刚改的 4 KiB 仍会被部分桌面版本数十 KiB 的完整特征块拒收；全链路同步 `DeviceTokenMaxLen`、`deviceTokenBodyMax`、`scripts/device-token/generate.cjs` 的 `MAX_LEN` 与 README/`config.example.json` 注释，旧测试写死 5000/20KiB 的超限夹具改为相对常量构造。（注：64 KiB 为 12-27 当时口径；12-28 起升级为 `device_token_max_len` 可配、默认 **128 KiB** 对齐 hub v2.9.2 实际值，见下方「12-28 批次」。）
    - 对照 hub `wb_classic_limits.py` `is_channel_rejection`：`IsChannelBlockedBody` 补数字码 **11128** 识别（原只查子串 `"11-128"`，导致 `{"code":11128,"msg":"unapproved channel"}` 归 `ErrContentBlocked` 后不同号重发一次）；用 JSON 精确比较 `hasBusinessCode` 而非 `HasCodeMarker` 子串，防 `111280` 误匹配（见踩坑 52）。
    - 对照 hub `5fa8e3c0`（按号设备令牌来源诊断）并补齐上游前端零入口缺口：把优先级判定抽成唯一权威 `resolveDeviceTokenDetail`（`resolveDeviceToken` 与 `ExplainDeviceToken` 共用，**判据同源**，中文原因也由 Go 侧产出，面板不写第二份判据），新增 `GET /panel/api/accounts/{uid}/device_token_status`（只回 `source`/`ready`/`allowed`/`token_prefix`/`token_len`/`reason`，绝不回完整 token，`auth.DeviceTokenValue()` 加锁读取）；面板「上游与高级」补 4 个非密钥热生效配置控件（`device_token_file`/`device_token_intl`/`device_token_sdk_dir`/`device_token_node` 走 `CFG_MAP`，自动支持环境变量托管禁用；`device_token` 静态敏感值遵循面板 secret 不进通用表单惯例，改走内存推送）、全局状态卡（含清缓存重读 `POST .../refresh`、全局内存令牌推送/清除）、按号来源诊断（含 uid datalist 自动补全）。规则「命名参考上游 releases + 每次 Release 必须有 history + 每次 commit 详细 body + workflow 中 `--title "v${VERSION}"`」由 `cmd/server/agents_rules_test.go` 钉住执行端。
  - **对照后明确不吸收**：
    - yreidev `b6e72e04`（请求记录 `errMsg` 记断流/空正文根因）：本仓 `reqlog.Event` 没有 `errMsg` 文本列（记 `outcome`/`status`/`finishReason` 且 `hint` 已有 `no_pick{...}` 成因拆解），硬加需改 reqlog 结构、归档与前端表格列，不值得为它扩 schema。
    - yreidev `b941b987` / `5287bcae`（多文件导入只取首项）：本仓 `import.go` 已遍历 `r.MultipartForm.File["file"]` 全部文件且 `decodeCockpitAccounts` 支持数组及 `accounts`/`data`/`list` 等多组包装键，缺陷不存在。
    - hub `abb19ff7`（代理启用槽位按 uid 预留计数）：本仓代理池没有「按 uid 启用槽位 cap」模型（节点池 + `lease.go` 出口租约），不适用。
    - 3304711297 `d2266e33` 的三项子项：① schema `pattern` RE2 兼容——本仓 `payload.go` 已用 Go 原生 RE2（`re2Pattern` 即 `regexp.Compile`）编译校验并转换 `\uXXXX`→`\x{...}`、剔除 NUL 码位（issue #276/#333），比手撸 lookahead 状态机更彻底；② 5xx refresh 防误杀——本仓 `client.go` refresh 判死明确排除 HTTP 5xx；③ 断流 `code=upstream_stream_interrupted`——本仓流式/伪流式/Responses 早已统一发此 code 并有测试钉住。
    - TraeWorkAssistant `b196166d`（粘性让位候选按模型冷却过滤）：本仓 `CandidatesForModel` 暖号与粘性路径都经 `PickByUIDForModelTokensHold` → `selectableWithCost(..., model, ...)` 按模型过滤，已覆盖。
    - 3304711297 `ca976e78`（Responses namespace 工具展开还原）：本仓 `responses.go` 已有 namespace 展开/扁平名映射（`flatName`、`etype == "namespace"`），无对应缺陷。
    - yreidev `9d3b7cd5`/`747b7eff`、hub `22bfa87b` 的「会话定时心跳主动上报」：网关侧默认定时向官方上报会话心跳会扩大非桌面客户端的风控暴露面，本仓已有按需 `probe_ban` 探活与 refresh 保活，不引入主动定时心跳。
    - modelmux `99969192`（模型偏好不被渠道冷却丢弃）：本仓 `models.routes` 路由与渠道×模型池耦合方式不同，无对应「整渠道冷却顺延到其它家」路径。
  - **设备令牌合并注意**：上游再改 `resolveDeviceToken` 时必须同步改 `resolveDeviceTokenDetail`（本仓两者合一，detail 是唯一实现，别在上游合入时又把裸 `resolveDeviceToken` 复活成两份判据）；`GL` 默认不发 `X-Device-Token` 是上游 `device_token_intl` 默认 false 的设计（避免多号关联），别当成「RPC 全链路两侧都发」的旧注释改回去。

- 12-28 批次（在新分支 `feat/upstream-fusion-2026-12-28`；`upstream/main` 仍为 `4ea2c16`（已全在本仓，0 个新提交，上游仅新发指向 `4ea2c16` 的标签 `v2026.12.27.2326`），改为吸收上游**未合入 main 的开放 PR / 新 issue 修复**与参考仓新提交）：
  - **上游开放 PR 吸收 5 项**：① PR #452（`b310969`，issue #451）抽 `recomputeEntryRulesLocked` 并在 `upsertLocked`（含 parked 复活）与 `Reconcile`（`AdoptNewer` 换域）重算规则快查表，修 global 号重启沿用 cn 白名单导致 `model_not_allowed`；② PR #446（`06bb658`，issue #445）`tokensPerSecond` 增加 `maxPlausibleTPS=600` 与 `maxTTFBGenRatio=20` 生成窗口可信度守卫；③ PR #449 思路改造吸收为「设备令牌上限可配 `upstream.device_token_max_len`（env `WB2A_DEVICE_TOKEN_MAX_LEN`，1024..1048576，0=恢复默认），推送 body 上限 = 令牌上限 + 8 KiB 动态跟随」——**不搬其包级可变变量 `DeviceTokenMaxLen`**（有 `-race` 竞争），改为存在 `Client.deviceTokenMaxLen` 由 `dtCfgMu` 保护、全链路按 `DeviceTokenMaxLenValue()` 同源读取，且**默认上限直接对齐 hub v2.9.2（PR #268）实际值 128 KiB（131072）**（纠正 12-27 注释误把 hub v2.9.2 写成 64 KiB），顺带修掉上轮 `scripts/device-token/README.md` 的「664 KiB」笔误；④ PR #444 `c19e3f8`「测」选择框改 `document.body` 下 `position:fixed` 浮层（防横向滚动挤出视口，再点同按钮收起）；⑤ PR #453 中 3 项：`e12ac41`/`47c2e8e` 命中率曲线右轴 <50% 自适应降 0 与空档 `.hitgap` 虚线，`4ecb9e1` 会话粘性本地 JSON 落盘（`internal/session/persist.go`，`safefile.Write` 原子写 + 复用 Timer 2s 去抖 + 15s 最大等待防持续流量饥饿 + `persistWrite` 写盘串行锁防旧快照晚写覆盖 + `StopGC` 首次冲盘幂等 + 与 Upstash 共存合并 MRU 尾候选，`stateSibling` 路径 `session-sticky.json`，只存 key/uids/model/时间戳）。
  - **上游新 issue 真缺陷修复（issue #450）**：① `deductExpiryLocked` 与 `statusOf` 都跳过/剔除精确到期时刻 `ExpireAt` 已过的桶（不再拿作废桶抵消费、不显示已过期桶为「今天到期」）；② `GET /panel/api/packages` 拉到普通 CN 个人号真实包后调 `SetExpiryBucketsFromPackages` 顺手纠回池内到期桶（不动 `e.credits`/`creditsTotal`，失败号/global 号/企业号不写，避免空桶误清）；③ 余额刷新失败非 429 按 2 分钟短退避（`balanceRetryAt`，不干扰 429 域级退避），`lastBalanceRefresh` 只在 `queried > 0` 时更新，池透出 `credits_updated_at` 与 overview `balance_oldest_synced_at`，到期提醒页脚展示空闲号间隔与最旧账号桶同步时刻。
  - **上游 E2E 新抓出的本仓真缺陷（踩坑 54）**：`classifyCheckin` 在 `IsAlreadyCheckin` 分支把 `State` 改为 `already` 时同步清 `Inactive=false`（上游 1002 + 「今天已签到」文案不再被面板覆盖成 `inactive`）；「国际版网页会话腿」移出 `cfgForm` 与 `CFG_MAP` 改纯 `<div class="hint">` 说明（旧配置键在 Go/`config.example.json` 与磁盘 `mergeConfigMaps` 中原样保留，`TestConfigFormMatchesCFGMap` 一一对应通过；初版给它加 disabled 会被配置回填 `el.disabled = managed.includes(...)` 清掉，且即便禁用也是可被误读的假开关）。
  - **参考仓吸收 4 项**：① ithtelab/workbuddy-manager `89e7d92`（0081 补丁 / #547）工具调用身份字段稳定——`mergeToolCallDelta` 的 id/type/name 只取首个非空白值，`StreamHint` 新增 `normalizeStreamToolCallIDs`（首片缺 id 补 `call_wb_`、缺 type 补 `function`，后续分片删 `id` 与空白 `type`，防客户端累加或清空 call_id），`Aggregate` 收尾 `ensureToolCallIDs`；**`stripToolCallNames` 签名与「只动 name」契约保持不变**；② niyouqianma/workbuddy2api-hub `fe19457` + 上游 issue #434 + CangShui v1.14.51 国际版规则变更——国际版原每日 30 积分活跃奖励已取消、改发每日签到（25 积分基础 + 阶梯），`runActivity` 不再对 global 发 `/v2/report` 或自动建网页会话腿（`web_activity_enabled` 保留配置键兼容、UI 标「已停用」），`checkinGlobal` 补 `taskhist` 台账，`runCheckin` 中 global 签到后顺流刷新余额与到期桶（对照 hub `70f580e`）；③ hub `22bfa87`（PR #268）设备令牌 128 KiB 默认上限（同上）。
  - **对照后明确不吸收（本轮巡查）**：yreidev `3e2d2bb`/`63e2824` 刷新后仍 401 防抖与空窗守卫（本仓 `RefreshToken` 已有按 UID 单飞 + `renewed` 结果复用窗 + 网关 401 已由 `gateway401` 合并后走 `VerifySessionByRefresh`，refresh 成功只进 60s 软冷却，不会每次请求连换 RT）；yreidev `d9f4122` 看门狗掐流哨兵（本仓 `continueReader.clientGone()` 已只看客户端请求 `ctx` 区分看门狗，非流式看门狗超时按上游断流换号重试属既有语义）；yreidev `9821e4a`/`5b6a85b` 换号重派生显式 `prompt_cache_key`/会话 ID（维持 issue #35 轮级聚合契约）；上游 PR #448 到期积分两层选号（1515 行大改，改动 `pick`/`demand` 核心调度且仍 open 未合入，风险高于收益）；上游 PR #444 DeepSeek 官网价折算卡与 PR #453 跨域借调 `realm_pool_join`/`max_share`（本仓未合入上游对应跨域借调主干，PR 尚 open 且改动面数千行）；上游 PR #436 meta 默认/免费模型（PR 被上游关闭未合并，本仓 `clientpick` 已有速度预设与付费变体单列口径）；TraeWorkAssistant #317 CodeArts 护栏拒答与 #316 CodeArts vault 落库锁（CodeArts 专属，本仓无 CodeArts 通道；本仓 `persistRefreshed` 已有 `SaveAtomicRetry` 退避重试 + 失败打 ERR 留痕）；CLIProxyAPI `3fd0027`（Gemini thought signature 专属）；International 主动会话心跳（沿用 12-27 结论：扩大风控暴露面，不引入定时上报）。

- 12-29 批次（在新分支 `feat/upstream-fusion-2026-12-29`；合入 `upstream/main` `4ea2c16..bca97c3` 共 22 个提交 + 上游开放 PR 3 项 + 参考仓借鉴 4 组）：
  - **上游合并正式入主干的新能力**：PR #448 到期积分两层选号（`internal/pool/demand.go`：第一层窗口默认 `expiring_first_days=7`、总额 S ≥ `expiring_first_min_total=100` 入场、按 U 排序锁定烧到 S=0 才换号；默认 `expiring_first_bypass_sticky=false` 只硬路由新会话，经 `session.HasBindingForModel` 区分新旧绑定；第二层 `prefer_expiring` 按 `max(金额, 时间)` 1.5~20 倍普通加权）；PR #444 剩余部分（DeepSeek 官网价折算 `internal/usage/deepseek_ref.go`、`/status` `credits.today_used`/`today_used_by_realm`、用量页官网价/1 亿 Token 卡片、按小时表移至用量页底部、KPI ≤1500px 改 4 列与 Bento ≤1220px 排版修复）；PR #454（refresh 先 `applyRefresh` 写回共享账号 + 本仓 `persistRefreshed` 落盘后再 `finish` 唤醒等待者；已轮换 RT 在 `force=true` 宽限窗内也复用不再重放，与本仓跨进程磁盘 RT 采纳重试共存）；实验性 `upstream.client_platform`（`"linux"` = CN 5.11.8 / CLI 2.176.0 身份，仅 CN 号，`X-Device-Token-Error` 替代设备令牌，需重启）；#458（`insecureKeyError` 非回环+空/`test_key` 拒绝 Load/saveConfig、compose 透传 `WB2A_API_KEY`、导出凭证加确认）。
  - **上轮本地已先行实现同一上游 PR 的合并取舍**：#452（规则跨域重算）、#446（TPS 守卫）、#449（`device_token_max_len` 可配）、#450（到期桶回写/精确过期剔除）、`c19e3f8`（「测」浮层）上轮已按本仓架构先行合入。文本冲突一律保留本仓实现骨架并吸收上游新增测试：① 设备令牌上限继续用 `dtCfgMu` 保护的实例级 `Client.deviceTokenMaxLen`（默认 **131072 = 128 KiB**），**拒绝**上游 PR #449 的包级可变变量 `var DeviceTokenMaxLen`（有 `-race` 竞争）；`TestDeviceTokenPushLargeToken` 改为按实例上限热调断言（默认 128 KiB 下 80KB 令牌直接接受，调回 64 KiB 后拒绝）；② 弱 key 判据收敛到单一 `insecureKeyError`（`config.go`），并入本仓 `WB2A_ALLOW_INSECURE_LISTEN=1` 显式逃生门，`Load` / `saveConfig` / `main` 三处共用（删掉旧 `insecureKeyWarning` 平行判据）；③ 删除上游重复带入的 5 个同名 `device_token_*` 配置控件；④ 顺带修正三处判据漂移：`client_platform=linux` 在 `resolveDeviceTokenDetail` 中返回 `source="linux_platform"` 且 `Allowed=false`（与 `injectDeviceToken` 实际不发令牌严格同源）；`restartRequiredFields` 去掉已热生效的 `upstream.restriction_hold_seconds`；`config.example.json` 的 `expiring_soon` 改为 `"720h"` 对齐 `Default()`，面板 `device_token_max_len` hint 改回 128 KiB。语义冲突核查通过：号池分区 6 词 0 命中、`SetRealmHold`/`hold401`/`AutoRepair`/`Distribute`/`lease.go` 完好、`resolveDeviceTokenDetail` 唯一实现、新增 `a.Nickname` 直读已改 `NicknameValue()`。
  - **上游开放 PR（未合入上游 main）吸收 3 项**：
    - PR #460：`golang.org/x/net` `v0.52.0 → v0.64.0`（连带 `x/sys v0.50.0`、`x/crypto v0.60.0`），修 `GO-2026-6860`（`x/net/html` 相邻文本节点合并 O(n²) 二次复杂度 DoS，0.62.0 起修复）。
    - PR #459：内置供给器宿主消息泵与加载防护——新增 `device_token_pump.go`（按需编译 Win32 消息队列 / macOS `CFRunLoop` 的极小 N-API pump，无编译器自动回落直连 SDK；本仓另给编译器调用加 20s `context.WithTimeout` 防卡死）与 `checkDomesticSDKVariant`（`turing-sdk-variant.json` 严格校验 `variant=="domestic"`、拒绝重复键掩盖国际版组件）；辅助脚本 `configure(..., false)` / `TURING_KEYCHAIN_STORAGE=0` 关闭系统钥匙串写入（不改写用户桌面端凭据）、`TURING_OUT_FILE` 原子落盘收割（Wine CRT 析构异常退出兜底）、Windows 子进程最小化环境变量（不透传宿主 `NODE_OPTIONS`/凭据）。修上游自带测试 `TestDeviceTokenOutFileHarvestNode` 在非 Windows 下 `fork/exec` 无执行位 `0o600` 脚本必失败的夹具缺陷（非 Windows 改经 `0o755` sh wrapper 调 node）。
    - PR #455：新增 `scripts/device-token/generate-macos-inspector.cjs`（macOS 运行中官方 `WorkBuddy.app` 经回环 `127.0.0.1:9229` Node Inspector 调用官方已加载 `turing-sdk` 模块生成令牌，不伪造、不下载 SDK，需要 Node 22+）；`MAX_LEN` 同步为默认 131072（支持 `DEVICE_TOKEN_MAX_LEN` 覆盖），`scripts/device-token/README.md` 补 macOS 节。
  - **参考仓借鉴 4 组**（按本仓 Go 架构实现并补回归测试，4 组核心逻辑均通过「回退旧实现新测试必红、恢复后全绿」变异验证）：
    - yreidev `2d2190e`（#44，国际版 12–30s 间隔请求 `use of closed network connection` 503）：`ChatStreamContext` 的 `sendOnce` 增加最多一次陈旧空闲连接原地重拨——基于 `httptrace`（`GotConn.Reused` / `WroteRequest` / `GotFirstResponseByte`）与 `shouldRetryStaleReusedConn` 判据（必须 `reused=true`、未收首字节、非取消/超时/代理错误；未完整写出或 2s 内立即对端关闭才允许，防非幂等 POST 重复扣费），重拨前 `roundTripCloseIdle` + 本仓 `CloseIdleFor(a)` 只回收该账号连接池（不连累其它号），每次 attempt 重新构造 `req`/`bytes.NewReader` 保证 body 完整；`idleConnTimeout` 从 30s 收紧到 10s。测试 `internal/upstream/stale_conn_retry_test.go`。
    - justin0406/workbuddy2api-hub `bbdc326`（12153 分层防误杀）：① `isSessionDeadBody` 取代裸 `strings.Contains(body,"12153")`——只认结构化 `code=12153`（`hasBusinessCode` 精确匹配）、`Offline user session not found`、HTTP 401 内 `12153`、`12153:`、`code=12153`（防 requestId/参数值里的数字串把请求判成 session dead）；② `FrameKind` 补认 `error.code=12153`（SSE 帧 code 在 `error.code` 不在 message）；③ `handler.go` `applyErrorPolicy` 的 `ErrSessionDead` 分支统一先 `VerifySessionByRefresh` 求证（除 `revoked`/`invalid_grant`/`refresh_token_expired` 铁证仍直接 `Disable`）：经 `gw401` 5s 合并窗合并并发波，Alive → 落盘+`ClearSessionDead`+软冷却，Inconclusive → 只软冷却退避不记死，Dead（或无 RT 可求证）→ `NoteSessionDeadWith` 连续阈值（默认 3 次）才禁用，并只在 refresh 判死时记 `hold401` 连坐——把原先业务 12153「一击即禁」与 AGENTS.md「12153 需连续 3 次才禁用」的漂移拉齐。测试 `session_dead_classify_test.go`（upstream）、`session_dead_guard_test.go`（server），`TestChatSessionDeadDisables` 同步为达阈禁用断言。
    - justin0406 `f256e9f` + Ka9e12/workbuddy-api-proxy `4968542`（签到安全风控拦截）：新增 `IsCheckinSecurityBlocked` / `IsCheckinSecurityBlockedMsg`（匹配 `blocked for security` / `security reasons` / `安全原因…拦截` / `签到…风控拦截`），在 `isTransientBillingErr`（内联重试 `retryBillingTransient`、排程补签入队 `runCheckin`、补签循环续排 `checkin_retry.go` 三处共用的唯一判据）首行排除——即使包在 HTTP 500/503 + code 10000/10001 里也不再 2s/4s 重试或 10m/40m 补签撞风控。签到链路本身不走 `Disable` 且 `Classify` 不会把无 `request illegal` 的签到 `check-in blocked` 判成账号风控，故无 Ka9e12 的签到误禁用问题。测试 `internal/upstream/checkin_security_test.go`。
    - DingTom23/opencode-workbuddy-auth-dsh `e9fd35a`（Turing 令牌寿命上限）：官方 SDK 常量 `DEFAULT_REFRESH_INTERVAL_MS = 300000` 表明 `v3:` 令牌上游寿命约 **5 分钟**，本仓内置供给器虽每 4 分钟刷新，但写入槽位的 `deviceTokenFeederPushTTL` 原为 **15 分钟**——供给器停掉或持续失败后会在第 5~15 分钟继续给所有 CN 号发**已过期令牌**。收紧 `deviceTokenFeederPushTTL = 5 * time.Minute` 并补 `TestDeviceTokenFeederPushTTLFiveMinuteCap`（快进到 5m5s 槽位必须已失效）。另核对本仓 `BillingHeaders` 已注入设备令牌（签到带令牌无缺口）。
  - **本轮浏览器全细节 E2E 抓出并修复的本仓真缺陷（踩坑 59）**：「测」按钮选择浮层的开关判断原来放在 `await api('overview')` 之后——未经账号池页直接进模型页时 `lastAccountsList` 为空触发网络请求，连点两次会因两次回调乱序/先后 append 而叠两个浮层或互相抵消「点了没反应」，外部点击已关闭浮层后迟到的 `overview` 响应还会把浮层**幽灵重新弹出**。修复：开关判断移到任何 `await` 之前同步执行；引入递增序号作废在途旧回调（存在 `mdBody` 元素私有属性 `bodyEl._pickSeq` 上，不用外部 `let` 变量，保证前端测试任意字符串切片跑 `vm` 都有定义）；账号列表优先读同步缓存 `overviewData.accounts`/`lastAccountsList`；外部关闭/滚动/取消同步递增序号作废在途回调；外部 `pointerdown` 关闭监听改为 `click` 内**同步立即注册**（去掉 `setTimeout(0)`——用户复测重跑时压测抓到打开后立即点外部 40/40 穿透，根因是 `click` 创建浮层时本次 `pointerdown` 早已结束，延时注册纯属多余窗口还会被浏览器输入任务抢跑；同步注册后 80 轮压力测试 0 失败）。回归测试 `TestAppJSModelTestPickerAsyncRace`（含「创建后立即外部 pointerdown 不延时须关闭」场景 3，已验证旧代码 RED、修复后 GREEN），并随全量 `TestAppJS*`（87 个）通过。
  - **UI/文档顺手对齐**：添加账号弹窗「浏览器登录」补 issue #438 对照提示（未配置 X-Device-Token 来源时不要重登仍健康的 CN 号，新会话可能首次 chat 后数秒内被吊销）；`config.go` 与面板 `restriction_hold_seconds` hint 改为真实语义（它是暂停上限封顶值，实际从 30s 起翻倍封顶 `min(10min, 配置)`，默认 1800 不是「每次停 30 分钟」）；README 连坐公式与两层选号描述同步代码现状。
  - **对照后明确不吸收（本轮巡查）**：yreidev `88dda8f` 线序/macOS 硬件画像/默认 gzip 大改（作者自注未经线上 beta 与 MITM 复核，冲击官方头对拍契约；按号隔离连接池本仓 `connpool.go` 已有）与 `01f39c3` `models.visible_mode`（本仓 `models.hidden`/`models.allowed` 已覆盖列表显隐与白名单）；`dtPerUIDSticky` 按号模式粘滞回退锁（会让本仓面板 `DELETE /device_token` 清除全局后仍退不出按号拦截、与既有契约和 UI 冲突）；hub `b6318da` Anthropic/Responses 帧级 `restore_sse_frame`（本仓 `/v1/messages`、`/v1/responses` 复用 `chatCompletions` 的 OpenAI chat 流，`streamRestore` 在转协议前已还原跨帧占位符，无需叠第二层）与 `cch` 粘连正文剥离（本仓 `sanitizeKvRe` 已循环剥离 `cc_*`/`cch=` 键值对）；HonorC05 `fca600c` 补登日期过滤（本仓 `streak_extras.go` `HeatmapBrokenDates` 早已从 heatmap 排除 `makeup_dates` 实现且更严）；3304711297 `50d21b8` 非字符串 `reasoning` 不覆盖（与本仓 issue #165 对齐官方 `"string"!=typeof` 归一契约冲突）；ithtelab `1cd7225`（本仓 `anthropicModelList` 形态契约已定）；上游 PR #453 剩余跨域借调/日历 K 线大改与 PR #456 多下游 API Key（「多密钥」属本仓不做清单）；各类定时会话心跳上报（沿用不扩大风控暴露面结论）。

- 12-30 批次（在新分支 `feat/upstream-fusion-2026-12-30`；合入 `upstream/main` `bca97c3..a972061` 共 17 个提交，其中 #455/#459/#460 为上轮预吸收项，PR #466 下游 API 密钥合入后被上游 revert `a972061` 明确不做、PR #465 官方价费用换算被上游按「不内置对外计费」边界关闭故均未吸收；开放 PR 巡查 #453/#345 维持不吸收结论）：
  - **上游正式合入吸收**：① PR #464——`reqlog` 归档分片列举后被 prune/轮转删除（`os.IsNotExist`）跳过不整页 500；429 软限流纳入签到延后补签 `checkinRetryable`（本仓收敛唯一判据并加排他：显式排除 `errCheckinActivityClosed` 哨兵与 `IsCheckinSecurityBlocked` 安全风控拦截，防止普通 `errors.New` 被 `isTransientBillingErr` 放行、或 429 补签绕过风控禁重试；CN `runCheckin`、global `checkinGlobal` 与 `checkinRetryLoop` 三处共用）；`14024 UsageLimitExceededModelPool` 归 `ErrSoftRate` + `IsModelRateLimit` 只冷却 `(账号,模型)`，搜索 `agentTool` 200 信封改传完整 `raw` 给 `Classify`；本仓额外补 `modelQuotaCode` 识别并如实透传 `14024`（不谎报 6004，用导出的 `HasBusinessCode` 精确码防尾号误配）；② PR #463（issue #461）`/panel/api/packages` 跳过 `Disabled` 账号（保留本仓 `packagesKeyFor` 短缓存与 `collectPackages` 到期桶回写骨架，过滤放在算缓存 key 前）；③ #462（`5774df6`）`client_platform=linux` 登录链路 `AsLinuxClient`（version=5.11.8、UA `WorkBuddy/5.11.8 WorkBuddy/5.11.8 CLI/2.176.0`），本仓同步让 `EndpointHeaders` 的 `X-Client-Version` / `X-Client-Platform` 在 Linux 身份下取 `5.11.8` / `linux`（不只改 UA 不改身份头）。
  - **预吸收项合并取舍（踩坑 56 同族）**：保留本仓 `device_token_pump.go` 20s 编译超时（上游未加）与非 Windows `0o755` sh wrapper 转发 `"$@"` 测试包装；保留 `deviceTokenFeederPushTTL = 5 * time.Minute`（上游仍是 15m，拒绝回退）与实例级 `deviceTokenMaxLen` 默认 131072；保留 `generate-macos-inspector.cjs` 默认 `MAX_LEN=131072`（可 env 覆盖），README 合入上游 `909a2fa`「取完令牌建议重启官方 WorkBuddy 关闭 9229 调试端口」安全提示。
  - **#464 `X-Device-*` hunk 取证修正（上游维护者本人指出）**：上游 #464 合入后在 PR 评论承认缺抓包原文、质疑「每次随机 UUID」与「写死 `MacBook%20Pro`」，倾向回退该 hunk。本仓交叉核实官方 5.13.2 HTTP Toolkit 真机抓包（magicapple123/workbuddy-shift #159）与多仓源码后**修正而非简单回退**：新建 `internal/loginsite/device_report.go` 统一提供持久稳定 `StableLoginDeviceID()`（env > 官方 `~/.workbuddy/device-id` > 本机配置目录 `login-device-id` 文件原子落盘，不每次变设备）、`X-Device-Name` 取本机真实 `os.Hostname()` 截 64 字符 `PathEscape`（官方 `server.js` `encodeDeviceNameHeader` 就是百分比编码，`%20` 本身没错，错在写死 Mac）、`X-Device-Id-List` 仅在环境变量或 `~/.workbuddy/qimei-cache.json` 取到真实合法 `qimei36` 时发（env 设 `off` 可显式关闭，绝不编造），只发在 CN `auth/state`；补登录三端点 `X-Client-Version`/`X-Client-Platform`/`X-Client-Product` 身份三件套、未鉴权的 `auth/state`/`auth/token` 补第 5 个哨兵 `X-No-Tenant-Id: true`（已带 Bearer 的 `login/account` 不发）、`login/account` 也带 `X-Device-Token`（账号上下文从 `accountHeaders` 同源注入）。
  - **参考仓吸收（全部按本仓 Go/JS 架构重写 + 回归测试 + 隔离容器变异验证旧实现必红）**：
    - **12153 域级止损接入现有 `hold401`（不建平行门、不另调 `SetRealmHold`）**：调研 jin66god `915563a5` / justinhub `c2ebe0b6` / yreidev `6e26fed3`（AGPL，只取行为契约不复制代码）后发现它们的 60s/2号/2m 平行门在本仓会与 `hold401`（首号 1h）双重触发、状态码分裂，且 jin66god 测活豁免在暂停期不可达、justinhub 把 3D 归属探测误接成拆闸；改为把本仓 `hold401` 原本漏接的两条「铁证 `revoked`/`refresh_token_expired` 直禁」和「预刷新 RT 判死且 AT 不可用直禁」统一喂进同一 `hold401`，并在触发后 `chatCompletions` 立即 `break` 停手、末端回 `503 realm_auth_hold` + `Retry-After`（共享 `auth_hold_enabled` 开关与面板 `gateway401` 恢复入口）。
    - **设备令牌文件 JSON 兼容 + `upstream.device_token_max_age` 超期硬作废**（justinhub `2f69295b` 严格版 + `37213ba5` 超龄解析，按本仓 `dtCfgMu` 实例级实现）：`ParseDeviceTokenContent` 支持纯文本与 `{"token":"..."}`（`{...}` 开头但非合法 JSON / `token` 空 / 错键一律报错，防 `{"foo":"bar"}` 通过可见 ASCII 校验被当 token 发出），`readDeviceTokenFile` 与 `loginDeviceTokenMax` 共用；v3 首段解析 `ParseDeviceTokenHeader`（`0x00` 在线态 1..8 字节大端 ms 限定 `[2020,2100)`、`0x01` 且 `len>=273` 判离线降级），`device_token_max_age`（Go duration 字符串默认 `"0"` 关、env `WB2A_DEVICE_TOKEN_MAX_AGE`、热生效不进 `restartRequiredFields`）开启后超龄或离线降级即停发且**不回落更低优先级来源**；`resolveDeviceTokenDetail` 唯一实现保证面板 `ExplainDeviceToken`（新增 `issued_at`/`downgraded`/`expired` 字段）与出站严格同源；五段配置 + 面板控件/CFG_MAP + `config.example.json` + 测试全部齐全。
    - **独立脚本 `scripts/device-token/generate.cjs` 补宿主消息泵与参数对齐**（justinhub `428b4fa6`）：JS 内嵌与 Go 同源的 CF/Win 泵 C 源码现场编译（20s 超时，含 `x86_64-w64-mingw32-gcc` Wine 分支，失败自动无泵回落）+ 15ms `unref` 定时推泵用完删临时目录；`configure` 补第 4 参 `false` 关钥匙串；**`includesOutdatedMessage` 经全仓对照裁决：12 处参考仓为 `true`（仅 todsh/switch2api/原 generate.cjs 为 `false` 且证据链互相矛盾），与内置供给器保持一致为 `true`**；补进程级超时看门狗——**不能 `unref`**（`await` 永不 settle 的 Promise 时若只剩 unref timer，Node 会以 `exit 0` 假绿退出，测试首轮当场抓到并修正）。
    - **流式工具空 `name` 与续写尾随重复 usage 去重**：`stripToolCallNames` 无条件剔除空串 `name` 且不置 `seen`（w3304 `902509fe` / hub #276）；**E2E 抓出并修复本仓续写层真缺陷**（`continue.go`）：上游 `stop`（已带 usage）后再发 `choices:[]` 纯 usage 帧时，原代码先 `delete(obj,"usage")` 却因 `r.finish` 已置位在 `hasUsage` 过滤之前把整帧入 `tail` 回放，导致客户端收到 `finish+usage` 后又多收一条重复 usage / 空 delta 尾帧（且 `completion_tokens` 被相加翻倍 12→24）；修为 `hasUsage` 过滤前移至 `r.finish` 分支之前 + `lastUsage` 同值尾随重复去重（跨段 `lastUsage=nil` 重置，不破坏「单段多帧不同增量 usage 累加」的既有计费契约）。
    - **登录状态机加固**（yreidev 状态机 + cangshui `5da33588` 幂等判据）：`loginSession.tok` 缓存已签发 token，`login/account` 遇 `12151` 下轮 poll 只重试取账号不重取 `/auth/token`（旧代码丢弃已到手 RT/AT）；`loginPoll` 补 `time.Since(sess.created) > loginTTL` → `410` 检查（兑现既有注释与前端契约）；落盘入池后立即 `delete(p.logins, state)` 再跑签到/余额副作用；登录/导入的裸 `DailyCheckin` 改为先查 `Pool.CheckinDoneToday` + `IsAlreadyCheckin` 幂等归类（重复导入/重登不再刷「已签到」错误日志或盲发写请求）。**不引入 `/auth/sessions/heartbeat` 定时心跳**（沿用 12-27 扩大风控暴露面的否决结论，yreidev 自己亦注明无 X-Device-Token 时缓解率未确认）。
    - **OAuth 登录新弹窗 timer 竞态修复（E2E 抓出的本仓真缺陷）**：`pollLogin` 成功后用 `setTimeout(closeAdd, 1600)` 延时关窗，用户在 1.6s 内点「+」开下一个号的弹窗会被旧 timer 关掉并 `stopPoll()` 停掉新登录轮询（E2E 连续加 CN/GL 号实测卡住根因）；修为 timer 句柄存 `DOM._closeTimer` 私有属性，`openAdd` 与 `closeAdd` 开头清除（避开前端 `vm` 切片测试对外部 `let` / `clearTimeout` 沙箱桩的依赖），`TestAppJSAddModalCloseTimerRace` RED/GREEN 验证。
    - **refresh 防 3xx 重定向、错误单行化与令牌脱敏**（niyouhub PR #277 `_NoRefreshRedirect` + jin66god `dba55638` + niyouhub feeder `_sanitize_error`）：`Client.do` 对 `/plugin/auth/token/refresh` 路径用浅拷贝 `http.Client`（复用原 Transport 不破坏连接池与 uTLS，不改 `Connection: keep-alive` 抓包头）设 `CheckRedirect = ErrUseLastResponse` 防 `X-Refresh-Token` 被带给跳转目标；`logfmt.OneLine` / `TruncateOneLine` 折叠多行 HTML 错误页，包内 `truncate` 统一走它（均在 `Classify` 之后，不影响分类）；`device_token_feeder.go` `recordErr` 先经 `redactDeviceTokenSecret` 脱敏 `v3:` 令牌串再写 `lastErr` 与日志。
    - **reasoning-only `stop` 救援补齐**（dsh-connect #574 `64ce58f1`）：`emptiedByThinking` 与 `tryStarvedRetry` 的正文判空改 `strings.TrimSpace`（纯空格/换行不再漏救）；非流式新增 `nonStreamStarvedReasoningOnly`（`finish=stop` + 有 `reasoning_content`/`reasoning` + `content` trim 空 + 无 `tool_calls` + 未声明外发工具），与 `length` 截断共用同一条关思考同账号救援路径。
    - **积分包小数/精度/分页健壮性**（ithtelab/workbuddy-manager #622 思想级吸收，**不搬其 `CycleEndTime` vs `DeductionEndTime` 优先级翻转**——与本仓 10-03 真机结论及 `TestDeductionEndTimePreferredOverCycleEnd` 冲突）：新增 `billing_flex.go`（`flexInt` 兼容字符串数字、`flexText` 兼容 epoch 数字/字符串时间、`flexFloat` 容量优先读 `*Precise` 四舍五入、按 `TotalCount` 自动补拉分页上限 5 页），`CreditPackages` 与 `UserResourceSnapshot` CN 段统一走同一 `fetchCNPackagesAll` + `remainUsedSize` 消除两边口径分叉；`enterpriseResource` 改为先减 `limitF - used` 再四舍五入（旧「先把 used 四舍五入再相减」会把剩 0.4 分的号算成 0 不解冻）；`parsePackageEndTime` 补 10/13 位 epoch 秒/毫秒解析（拒绝短占位数字）。
    - **活动中心巡检与 2026 年报隐藏任务 / 转盘抽奖**（L0NE-6/WorkBuddy-Daily v70 `869a7ed6` + v71 `5d8739ad` 按本仓契约重写）：上游新增 `campaign_portal.go`（`agreement` / `tasks/report` / `lottery` 专用 `mobile` 平台头、错误码 12330/12352 协议、12331 结束、12332 次数不足、12333 已领、12334/12354 无权限、12337/12338 繁忙分类），`CampaignTaskReady` 补 `CompletedAt != ""` 判完成，`CampaignTasks` 兼容扁平 `data.in_period`；面板新增 `POST /panel/api/campaign/sweep`（`uids` 必填防误全池、`campaignEligible` 同源资格闸、`dry_run` 预演）与任务中心「活动巡检 / 年报抽奖」按钮（先只读预演 → `confirm` 确认 → 执行并以 `textContent` 渲染结果）：合并内置码 + banner 全量候选码，免费任务 `viewed` + `CampaignClaimVerified` 回读确认，年报隐藏任务回读 `progress` 的 `completed_at/claimed_at`（**POST 200 未确认绝不记 `Reported`**，保留本仓 `docs/campaign-probe.md` 反假绿传统），抽奖 `client_token` 幂等重试 + 单活动 20 次封顶。
    - **签到补签 429 排他判据**：上游 #464 `checkinRetryable` 纳入 `ErrSoftRate`，但本仓把排程补签循环与 `runCheckin`（CN/global 两分支）统一收敛到 `checkinRetryable` 并在其中排除 `errCheckinActivityClosed` 与 `IsCheckinSecurityBlocked`（修复上游把 429 直接加进判据后，本仓安全风控拦截即使套 429 外壳也会进 10m/40m 补签的问题）。
  - **对照后明确不吸收（本轮巡查）**：上游 PR #466（下游 API 密钥 `internal/apikey`）与 PR #465（官方价人民币费用换算 `internal/pricing`）——上游维护者已在 PR 评论明确按 README WARNING「反对对外中转/售卖额度」边界 revert / 关闭，本仓同样不引入；上游 #464 `auth/state` 写死 `MacBook%20Pro` 与每次随机 `X-Device-Id` 原实现（改为持久稳定 ID + 真实主机名）；`client_platform=linux` 一刀切 gzip 阈值/`X-Client-Platform-Version` 猜测值（保留本仓真机抓包口径）；「企业号一律不发 `X-Device-Token`」（jin66god/justinhub 仅断言式注释无桌面真机抓包，VSCode 插件规则不能直推桌面，且与本仓 `resolveDeviceTokenDetail` 同源与抓包冲突）；`includesOutdatedMessage` 改为 `false`（社区 13 处对照 12 处为 `true`，todsh 单独主张无独立对照实验支撑）；`yreidev` AGPL 代码文本（含 `session_dead_gate.go`，仅借行为契约自行实现，MIT 仓库不混入 AGPL）；`yreidev` 单号粘性上限硬 503 拒绝与 `checkin_spread` 跨小时重排游标改动（本仓 `spread.go` 确定性偏移已覆盖单时点错峰，跨小时重排对本仓排程游标侵入大）；`w3304` DeepSeek 1214 短 system padding（需加 ~270 token 破坏前缀缓存且来源无官方说明，默认关闭类强塞提示词不进核心链路）、`cb109187` 跨区模型归属/缓存快照/资格三修复（本仓 `cn:`/`global:` 前缀域隔离 + `pick` 按 `realmOK` 过滤 + 锁内整体替换目录缓存均已无此缺陷）；`todsh` chat `X-Private-Data:true`/`X-Feature-Module:""`/chat `X-Requested-With`/`X-Stainless-Timeout`/把 `X-Custom-Channel-Id` 放回 chat（与本仓 5.13.2 真机抓包 `official_chat_head.txt` 逐项冲突，且 `1f3bfc` 自己已撤回部分）；`zhengyu` `8aa0491e` 11140 换号重试与粗 `code:11140` 子串判封（与本仓 `restrict.go` 防设备连坐「就地停手 + 精确 code+文案判据」冲突）；`wbdaily` v69「POST 5xx 不重试」与 Actions 时间预算（本仓 5xx 内联 2s/4s 重试由实测线上 500+10001 场景支撑）；`dsh-connect` miora `/miora/v1` 生图新平台迁移（本仓默认 `cn:hunyuan-image-alpha` 走 `/v2/images` 仍可用未报 14401，miora 迁移需引入能力表/尺寸约束/预签名上传/取消协议整套新子系统且 `imageRouteRealm` 域映射要重设计，改动面大、无失败复现，本轮记录为后续候选不硬塞）；`signin88` 企业号去企业头签到（本仓 `enterpriseId` 非空时余额走企业计费口径，放开签到会引入「个人签到到账 vs 企业额度查询」两套余额口径失配风险，未做真机验证前不改门控）；`HonorC05` 补登（本仓 `HeatmapBrokenDates` + `makeupMissed` 已有且更严，多 `launch_date` 保护与服务端日期）；`ithtelab` `CycleEndTime` 优先级翻转（见上）；`shift` OAuth 轮询单飞（作者自己因非根因主动撤回，本仓已有 `processing` 单飞且已修 token 缓存）；`buddy_visible` 过滤（本仓 `travelOne` 用 `BuddyInfo` 判有无猫，无该缺陷）；`signin88` 锁文件 PermissionError 重试（本仓单进程 `safefile` 无 `.registry.lock`）。


- **12-31 批次**（在 miora 分支 `docs/miora-integration-discussion` 上继续融合与借鉴；上游 `main` 自 `a972061` 无新提交（`HEAD...upstream/main` 领先 121 / 落后 0，最新 Release 仍为 `v2026.12.28.2309` 已含），开放 PR 仅 #453（12-30 14:04 更新）、#468、#345；改用 4 路并行只读调研覆盖上游 PR/issue、核心网关仓、签到/活动/miora/设备令牌生态与 GitHub 广域新仓/活跃 fork——因本机无 `gh` 二进制，在 `%TEMP%` 用 git credential 内存读 token 写只读 REST 兼容 shim（不打印不落盘 token），全程只读未向任何上游/参考仓写操作）：
  - **上游新 issue/PR 真缺陷按本仓架构修复（本仓全部同构复现，均先 RED 后 GREEN）**：
    - **#467 / PR #468（11140 连坐漏接媒体与非 chat 换号循环 + 在途名额形同虚设）**：本仓 `noteRestriction` 原先只在 chat 三处调用，legacy `images()`/`imageGenerate()`/`videos()` 与 miora 两个循环都只 `applyErrorPolicy` 后换号，单请求 0.00s 连禁 3 个号且 `h.restrict` 计不上数；`Pool.Acquire/Release` 也只有 chat 调，`max_in_flight` 对媒体完全无效（测试中实测峰值并发 5/4 倍于配置）。落地：全部非 chat 换号循环（images/imagesGenerate/videos/miora 两循环/search/searchtool 两处/fetch/audio 两处/embeddings/three_d）统一接 `noteRestriction`（命中即停手，开关只控域暂停不控停手）与域暂停检查；新增 `internal/server/media_slot.go` 按 `busyWaitCap` 截止 + `slotPoll` 50ms 退避轮询名额（**按时间预算而非「只等一次」**，免疫多请求同醒抢 CAS 的惊群），名额只覆盖上游出图/出图全程与视频提交阶段（**不覆盖异步视频轮询**，防长任务占满名额饿死 chat），未发出上游仅因名额满时回 **429 `pool_busy` + `Retry-After`**（真无号仍 503 `no_account`）；`NewHandler` 内接线 `cfg.Pool.SetRealmHold(h.HoldsActive)`（main.go 同方法值幂等覆盖），消除嵌入方/测试漏接线；`chat` 11140 快速失败抽共用 `restrictionHoldHTTP`。
    - **`Error.RawBody()` 供 11140 原始报文判据**：`upstream.Error.Msg` 是格式化并截断到 160~200 字符的摘要，直接喂 `IsAccountRestriction`（要求 `code:11140` + `request illegal` 双成立）会因缺 JSON code 或截断漏判。给 `Error` 加 `Raw` 与 `RawBody()`（构造点统一填未截断原始体，未填回落 `Msg`），`noteRestriction` 判据本身一字不改，所有媒体/非 chat 调用传 `ue.RawBody()`。
    - **#471（国际版到期桶 `(PackageCode, end)` 归并吞批）**：国际版签到包同码同 `DeductionEndTime`（当天 23:59:59）多批被压成剩余最大的一条（21 批 376 分只显示 124，连带 `credits_expiring`、两层到期选号 `S` 与 `D` 失真）。`packageDetail` 加 `CreateTime flexInt`（兼容数字/字符串），`cycleKey` 改为 `{code, end, created}`：同批跨 paid/free 重复 `CreateTime` 相同仍去重（保留 #200），缺 `CreateTime` 回落 0 保持旧夹具行为。`globalPackageDetails` `PageSize=200` 无需改分页。
    - **`probe_ban` 余额 200 假绿修正 + 登录 OAuth 加固**：`probe_ban` 改两级口径（见「账号风控语义」）；`loginSession` 缓存发起时解析的 `deviceToken`，`auth/state`/`auth/token`/`login/account`/落盘四腿经 `sessLoginDeviceToken` 共用（非空锁定不漂移，空会话允许补票），**不吸收** hub PR #290 的「目录无 `default.txt` 借别的 `<uid>.txt` 给新登录用」（跨号共用设备令牌关联，违反本仓缺号严格不回退红线）；前端 `pollLogin` 加 `stateAtStart !== loginState` 归属守卫（`try/finally` 释放 `pollLogin._inFlight` 在飞去重，函数属性不声明顶层 `let` 兼容 `TestAppJS` vm 切片）+ 90s 等待文案补「手机端提示请返回客户端重新发起登录」场景。
  - **参考仓/活跃 fork 吸收（均按本仓 Go/JS 独立实现并补测试）**：
    - `jin66god` `149a3f8` 思路（MIT）：跨域 `realm=""` 选号时 `floorBlockedForRealmModel` / `projectedFloorBlocked` 误用 CN 倍率判积分保底——抽 `rateRealmForEntry(e, realm)`（`realm==""` 回落 `e.a.Realm()`）供它与 `projectedFloorBlocked`、`requestCostEstimateLocked` 三处同源调用（miora 裸模型跨域选号直接受益）。
    - `niyouqianma/workbuddy2api-hub` PR #282（MIT，身份守卫与刷新死措辞）+ 预刷新判死退避（XIN-123 `593eeb78` 思路收窄，MIT）：① `auth.SubjectOfToken` 复用 `jwtClaim` 解 `sub`，`applyRefresh` 在 `sub != a.UID` 时拒绝写入并返回**普通 error**（非 `ErrSessionDead`，`VerifySessionByRefresh` 归 `VerifyInconclusive` 不喂 `hold401`；`refresh` 内同步 `res.err` 防 `renewed` 缓存串号回执且不 `persistRefreshed`）；② `RefreshTokenIfNeeded`（`force=false`）对 `ErrSessionDead` 失败缓存 **30min** 退避（键含 RT 快照、RT 换即失效，复用 `applyRefresh` 并发保护），`force=true` 求证绝不读写、瞬时 5xx/网络错/429 不缓存；③ `doRefresh` 拆 `doRefreshInner` + 包装调 `classifyRefreshFailure`（只在 refresh 端点对 `refresh token is expired`/`invalid refresh token`/`session is not active` 等高置信词判 `ErrSessionDead`，排除频控/429/5xx，**不污染 chat 的 `Classify`**），修「死 RT 每轮保活无限重刷」。
    - >2 MiB 大包边缘 TCP RST 单次只读余额探针（yreidev `0fe04276`，**AGPL-3.0 仅提炼阈值与行为契约独立编写，零代码文本搬运**）：`ChatStreamContext` `sendOnce` 在 stale 重拨后，对线上字节 `len(outBody) > 2<<20`、未收首字节、非超时/取消/代理错且为 reset/broken pipe/EOF 类错误，单次请求最多做一次只读 `billingJSONRaw` summary 探针（走账号代理 `c.do`，无裸 `HTTP` 直连）；探针同回 401 才升级为标准 401 `*Error` 交上层 `VerifySessionByRefresh` 求证与 `hold401`，非 401 保持原网络错语义。
    - `kimi-k3.1-pro` / `-highspeed` 纯工具 assistant 空 `content` 撞 11133（`magpie-community/plugins` MIT，DSH/Claude Code 实测）：出站前 `fixKimiK31ProToolContent` 对 `^kimi-k3\.1-pro(?:-|$)` 且 `role=assistant` 带非空 `tool_calls`、`content` 为 nil/缺省/`""`/空数组或全空 text 段时补 `" "`（在 `guardEmptyTextParts` 后；本仓 Anthropic `/v1/messages` 纯 `tool_use` 适配器正产 `""`）；`kimi-k3`/`kimi-k3-1`/`deepseek` 不受影响。
    - `hy4flash`/`hy4flash-free` `no_think` 关思考映射（lihongjing fork `a30b671` 思路 MIT）：`translateThinkingOff` 独立于 `policy.Enabled`（协议翻译非档位策略，且尊重 `override_scope=all` 已改写正档），清单内模型关思考（`off`/`none`/`disabled`/`no_think`/`thinking.disabled`）写 snake `reasoning_effort="no_think"` 并清 `thinking`（修本仓非 DeepSeek `off` 被 `effortValueOff` 裸删致关思考静默失效）；清单外模型收到 `no_think` 改写回 `off` 走标准关闭（防 `deepseek` 撞 400 `no_think`）。四段+面板全链路：`thinking.no_think_models`（`EffortPolicy.NoThinkModels` + `Normalized` 默认两模型、留空恢复默认；`effortPolicyOf` 启动与 `saveConfig` 同源热生效不进 `restartRequiredFields`；`config.example.json` + `config_example_test.go` + 面板 `CFG_MAP`/列表解析/输入框与 hint）。
    - `11166` 模型下线（magpie MIT）：`Classify` 精确双判据 `hasBusinessCode(body,"11166") && strings.Contains(lower,"is offline since")` 归 `ErrModelMissing`；chat 该分支额外 `MarkModelGone`（TTL 30m 自愈，把仍列在 `/v3/config` 的下架模型暂时移出 `/v1/models` 防客户端反复选中），msg 里 `(replacement: ...)` 原文透传 400。
    - `extra_fields` 推理签名非空透传 + `11159` 请求级 fail-fast（magpie/BargainProxy MIT）：`normalizeFrame` / `withDeltaFromMessage` / `Aggregate` 对非空 map `extra_fields` 一层合并保留（nil/空对象剔除），给能处理签名的客户端原生通路；`IsBadSignatureBody`（精确 code `11159` / JSON `internal_code="11159"` / `thinking_signature_invalid` 等短语，不裸匹配数字）归 `ErrBadParams`（chat 走请求级 400 原文透传，不触发 11133 盲重试、不换号喂连败）。**未做**网关侧全量签名缓存回填与 11159 去签名重发子系统（见下方「后续候选」）。
    - `message` 快照两处流式缺陷（借鉴 ithtelab #632 0118 思想 MIT，按本仓语义独立实现）：① `Aggregate` 原单一 `gotAnyContent` 守卫导致「先 reasoning/tool 分片后 message 快照」拼成翻倍 reasoning 和非法 `arguments`、「先正文后 message.tool_calls」整块丢工具、「连续递增快照」丢后半段——改为**按字段非空快照覆盖**（`mergeMessageSnapshot` 重置对应 builder 并按数组下标重建完整 `tool_calls` 序号；同帧已有 `delta` 优先 `delta`，空串/空数组不覆盖），并合并非空 `extra_fields`；② `StreamHint` 原先在 `writeChunk` 末尾 `normalizeFrame` 才转 `message→delta`，导致 message 的 `tool_calls` 绕过 `stripToolCallNames`/`normalizeStreamToolCallIDs`/`maxToolIdx` 且连续快照重复发全文——新增 `messageDeltaState` 在 `writeChunk` **最前（`rst.apply` 脱敏还原之前）**把 `message` 快照差分为增量 `delta`（前缀匹配只发新增后缀、非前缀发本帧全文，`tool_calls` `arguments` 同法差分），下游复用既有 name/id/type/maxToolIdx 唯一实现；`normalizeFrame` 强制 `object="chat.completion.chunk"`（上游带 `object:"chat.completion"` 不再原样发给严格客户端）。
    - HTTP **408** 不作为 session dead（ithtelab #626 MIT）：`isSessionDeadBody` 首行排除 `http.StatusRequestTimeout`（408 可能携带旧认证错误信封），不动其它状态判据。`chat_stream` ≥400 WARN 日志补 `WWW-Authenticate`（截 160，上游 PR #453 小项，区分 openresty HTML 401 原因）。
    - miora 参数护栏补全（codebuddy2api / dsh PR #586 / wb-trae-media-mcp 协议事实，MIT/协议事实）：`output_format` 不再静默丢弃（`png`/`jpeg`/`webp` 透传、`jpg`→`jpeg`、其它本地 `MioraParamError` 拒绝）；`background:"transparent"` 要求模型 `SupportsBackground==true`（`MioraModelSpec` 新增字段解析 `supportsBackground`）；`footnote` 非空值 ≤32 字符且禁控制字符；`mioraSizeConstraintFromMap` 支持 `min_pixels`/`pixel_multiple` 等蛇形/侧长别名；`parseSizeWH` 支持 `*` 分隔。
    - **设备令牌与脚本护栏**：① 内置供给器内嵌 `deviceTokenHelperScript` 删掉 `watchdog.unref()`（**本仓真 bug**：独立脚本 12-30 已注明「看门狗绝不能 unref」，内置 helper 却两者都 unref——SDK Promise 不持 ref 句柄时 Node 立即 `exit 0` 空输出退出，feeder 每分钟重拉子进程空转；删一行由非 ref 看门狗托底事件循环，`finish` 本就 `process.exit(0)` 不拖正常退出）；② `resolveDeviceTokenDetail` 单点豁免静态 API Key 账号（`a.IsAPIKey()` 返回 `source="api_key"`, `Allowed=false`），出站 `injectDeviceToken` 与 `ExplainDeviceToken` 自动同源（`DingTom` `e9fd35a` MIT）；③ `scripts/device-token/generate.cjs` 补 `assertDomesticSDKVariant`（`turing-sdk-variant.json` 两处读取拒重复键、非 `domestic` 拒绝、拒 `400xxx` 海外渠道号，文件缺失且非海外渠道兼容放行，`3304711297` `1b18834` 思路 MIT + hub #271 渠道错配吊销教训）。
    - 11128 脱敏空白/大小写绕过加固（`XDTrees/dsh-xdpool` PR #380 MIT 真号实测）：`sanitizeDshPathsRe`/`sanitizeCodexIntroRe` 词间 `\s+`（Codex 尾窗口有界 `[\s\S]{0,120}?` 跨句内换行），`sanitizeDSHBrandRe` 覆盖 `DeepSeek\s+Harness` 变体；无尾句 DSH 短段补首句改写 + DSH `Tokens prefixed` 上下文内的 `Relative paths...` 子句改写（**严格限定在 DSH 上下文块内**，保留既有 `TestDshPathsUnrelatedAtTextUntouched`「裸 `Relative paths...` 正常技术句不改写」契约）；`hasFingerprint`/`hasIdentityFingerprint` 加窄宽松预检（宽预检只决定是否进精确正则，不误改散文）。
    - 签到小修（L0NE-6 v69 / wbmux MIT）：`parseCheckinCredit` 用 `flexInt` 兼容字符串数字，`credit` 缺失或为 0 且存在 `daily_credit` 时按 `daily_credit + bonus_credit` 兜底（`credit` 非零优先、`CreditKnown` 语义不变）；`isCheckinInactiveCode` 补 `12302`（活动未开始归 `Inactive` 不补签）。
    - 企业 `custom:*` 自定义模型合并（dsh-connect #578 MIT）：`fetchEnterpriseCustomModels` 在 CN 且 `EnterpriseID != ""` 时 best-effort GET `/console/enterprises/<id>/config/models`（`chatBase` + `CommonHeaders` + `c.do` 账号代理，兼容 `data` 数组与 `data.models` 两种信封，过滤规则复用 `nonChatModel` 与 `m.modelInfo()`），在 `FetchModels` 经 `mergeModelInfos` 只补缺不覆盖主目录，个人号零请求。
    - 小兼容与等价优化：`LoadDirReport` 预取 `mtime` 再排序（消除比较器里 O(N log N) 次 `os.Stat`，顺序语义不变，`khoandev` `7b6015d` MIT）；`/v1/models` 新增 `applyModelContextAliases` 在 CN/global 两处 `modelList` 同源补 `maxInputTokens`/`max_input_tokens` 与 `maxOutputTokens` 纯增量同值别名（`context_length`/`max_output_tokens` 原值类型不动，不加窗口覆盖新配置，hub issue #299）；模型页「测」`modelTest` 支持 `uid` 为空时后端按模型域与权重 `PickExcludingForRealm` 自动选号（返回 `uid`/`auto_picked`），前端「测」浮层**末尾**加「自动选号（健康号优先）」选项（保留原默认第一项不动，兼容既有 `TestAppJSModelTestPicker*` 断言），选中时结果行尾回显实际选中 uid。
  - **对照后明确不吸收 / 暂缓（本轮巡查，全部读过真实 diff 或本仓代码核对）**：
    - 上游 #453 其余部分（跨域借调 `realm_pool_join`、省积分独占模式、`authdiag.go` 落盘——**refresh raw body 落盘有泄露 token 风险**且热路径全局锁写盘、`weightview.go` 手抄平行权重公式、`TPSByAccount` 响应膨胀、批量测失败自动改下游可见性）；上游 #345 列宽拖拽大改（fixed 布局截断多列、+1397 行纯 UI 无 bug 修复）。
    - `caigee-cmd/cli2api` 签到「`CreditKnown=false` 回读状态 false 判失败」：**不吸收**——本仓既有契约测试 `checkin_receipt_test.go` 明确钉住 `fresh no credit field → CheckinChecked, CreditKnown=false` 为合法成功形态（`CreditKnown` 专为不编造积分数设计），强加回读会误杀真实成功签到；00:00–02:00 `already` 回读改判同理不改既有幂等落账契约。
    - `ithtelab` 的 `OriginUnit` 双字段过滤、`adoptNewerTokensFromDisk` AT 空守卫（**核查本仓 `auth.Parse` 已拒绝空 `accessToken` 返回 `missing accessToken`，该缺陷在本仓不存在**）、`toolNamePart`（推翻 `stripToolCallNames` 每 index 单 name 契约）、14003 整模型域级暂停 / 6004 24h 硬冷却（与本仓 `(账号,模型)` 短冷却及 `soft_rate_max` 契约冲突）。
    - miora 跨主机 `/tasks` 路由缺失换 origin 重试与 `image.merge_layers`/`video.enhance` 新端点：**不吸收/暂缓**——前者涉非幂等 `/tasks` 跨主机重发边界，红线优先级高于自动重试；后者为新功能非缺陷修复。
    - 国际版 `14017` 运行时补 register/trial 同号原地重试（零件 `GlobalCompleteRegistration`/`ClaimTrial` 已在仓内）：涉 chat 主换号循环控制流且本机无真号在线验证，本轮不塞核心热路径，列为候选。
    - 签到安全风控持久化冷却至次日 CST 零点（hub `10dffc26`）：涉 `state.json` 持久化 schema 与 scheduler/panel/UI 跨 5 模块；本仓已阻断「内联 2s/4s 重试」与「10m/40m 补签」两大自动连撞路径，持久化冷却列为后续候选不半套硬塞。
    - `auth/state` presence 头（`X-Device-Id` 等）去留与「按账号独立 `X-Device-Id`」：社区证据冲突（hub #289 称不做心跳发 presence 招吊销 vs 官方 5.13.2 HTTP Toolkit 抓包带这组头且 shift #159 G1 实验未复现吊销；88lin 跨账号单会话说法与桌面端一台机器一个 device-id 事实冲突）——维持 12-30 按官方抓包对齐的持久本机 `StableLoginDeviceID()`，**坚决不引入 `sessions/report` 或定时心跳**（DingTom issue #1 实测：不带 report 的会话带真票稳定 22h+，而做 report 后重登 17 分钟仍被撤）。
    - 调度器后台签到/保活/余额任务一刀切跳过 `HoldsActive` 域暂停：**不吸收**——`SetRealmHold`/`HoldsActive` 定位是拦截业务派发选号（chat/媒体等 token 消耗流量已全覆盖），保活 refresh 与只读余额查询在暂停期承担恢复/观测职能，一刀切停掉会导致暂停 1h 期间漏签到/断保活。
    - 预刷新退避只缓存 30min `ErrSessionDead` 不叠 `refreshUnsureStreak` 平行状态机、不做 `refresh_journal` 落盘；`WorkBuddy-app.exe` 自动探测宿主：**不改默认运行时选择**（PR #70 作者自承 T+64s 单样本且反证带它也秒掉），仅把 `device_token_feeder.go` 注释与实现对齐（默认 PATH `node`，需 `WorkBuddy-app.exe` 显式配 `device_token_node`）。
    - 其余沿用否决：DeepSeek 1214 短 system padding、缓存预热主动发包、篡改缓存命中率计量、多下游 API Key / 按 Key 计量 / 跨域借调 / `auto:` 跨域合并前缀 / 12153 短窗平行门（本仓 `hold401` 首号 1h 已更强）/ `X-Domain` CLI 域覆盖桌面抓包 / `force_login=1` 强制重输验证码 / `toolNamePart` / 11140 `rate-limiting` 塞进 `IsModelRateLimit`（污染 6004 账本与 flash 配额改道）。

- **12-31 批次②**（在 `docs/miora-integration-discussion` 上接 `f2da68a` 继续融合与借鉴；`upstream/main` 仍停 `a972061`（领先 122 / 落后 0），最新 Release 仍 `v2026.12.28.2309`（body 仍只有 1 行 Full Changelog 链接，正是本仓反例形态）；开放 PR 新出现 #472、#473，最新 issue #474（#474 之后暂无 #475+）；改用 3 路并行只读子代理增量扫描上游 PR/issue 新评论、核心网关仓、设备令牌/miora 生态、`AutoBot.yml` 全部 105 个参考仓默认分支 + 广域新 push fork，全程只读 GET 零写操作）：
  - **上游新 issue / 开放 PR 落地 2 项（均先 RED 后 GREEN）**：
    - **PR #472 周期口径修补**（`DavidGao520` `75f4a17`）：上轮 #471 把 `merged` 键扩为 `(code, end, created)`（批次粒度）后，`futurePerCode` 仍按 `merged` 条目计数——同码同 `end` 有 2 个批次时 `futurePerCode[code]=2`，把「明细自报 0 借用 summary 余额」的单周期兜底误关。修法（`billing_summary.go`）：先把 `merged` 按 `(code, end)` 合回 `cycles`（`remain` 累加、`end` 取最早、`estimate` 取或），再从 `cycles` 统计 `futurePerCode` 与遍历产出（保留本仓 `flexInt CreateTime` 字符串 epoch 兼容与 #200 同 `CreateTime` 去重）。测试 `TestGlobalExpirySingleCycleManyBatchesStillBorrowsSummary`（单周期 2 批自报 0 + summary 45 → 借出 45）。
    - **issue #474 会话粘性（Claude Code 经 magpie 分发跳号）**（`session.go` + `handler.go`）：根因是 `ExtractKey` 不认 Claude Code `metadata.user_id = user_<hash>_account_<uuid>_session_<uuid>` 的 `_session_` 会话段，也不认 `session_id`/`thread_id`；纯 `user_id` 触发 anti-monopoly 返回 `""` 后退回 `DeriveCacheKey(system+首条 user)`，Claude Code 动态 system/首条 user 导致内容哈希漂移；`/v1/messages` 转换又把 `metadata.user_id` 搬到 OpenAI `user` 字段并丢 `metadata`。落地：① 新增 `extractKeyExplicitFromMap` 与 `explicitSessionKey` 严格同序的显式键链：`metadata.conversation_id`/`conversationId` → 顶层 `conversation_id`/`conversationId` → `metadata.session_id` → `session_id` → `metadata.thread_id` → `thread_id` → `metadata.user_id`/顶层 `user_id`/`user` 中最后一个 `_session_<seg>`（`sessionSegmentFromUserID` 校验非空、`len<=128`、字符集 `[A-Za-z0-9_-]`，返回 `us-` 前缀键）→ `prompt_cache_key`；② 纯 `user_id`/`user`（无 `_session_`）仍走 anti-monopoly 返回 `""` 不粘死；`hasUser` 只统计 `user_id` 不含 OpenAI `user` 字段（保持 `user` 字段既有派生行为）；③ `chatCompletions` 的 `sessHint` 在 `X-BuddyHub-Session-ID` 为空时回落 `X-Conversation-ID` / `conversation-id` 请求头作粘性/聚合提示（`ExtractKeyWithHeader` 的 `h-` sha256 键空间隔离），**不改动**出站 `X-Conversation-ID` 原值透传、`ids.go` `ResolveConversationID` 与 `prompt_cache_key` 契约（issue #35）。测试 `session_newkey_test.go`、`messages_sticky_test.go`（`/v1/messages` 动态 body 同 `_session_` 4 轮同上游 token、`conversation-id`/`X-Conversation-ID` 头提示粘性、`X-BuddyHub-Session-ID` 优先级）、`fastpath_equiv_test.go` 等价向量扩充。
  - **参考仓 / fork 借鉴 2 组（均按本仓 Go 架构裁剪重写，未照搬跨域/越权部分）**：
    - `haohaomin/workbuddy2api-panel` `b0984e3e2a`（思路对照 MIT，**不搬其跨域切 `realm` 实现**）对照出本仓 3 处真实降级缺陷并修复：① `handler.go` 本地配额 `ActionDegrade` 原先目标被白/黑名单拒、`applyFallback` 失败、超 3 跳或降到的目标自身 `on_hit=hold` 时循环 `break` 后**穿透去发已判超额的模型**（`TestModelLimitsDegradeIntoHoldTargetStopsWith429` 等 RED）——抽 `writeModelLimitHold` 闭包供 `ActionHold` 与循环后 `if d.Action != ""` 共用（不重复记 `LimitEvent`、带 `Retry-After`/`setRateLimitResetHeaders` 回 `model_limit_hold`），循环条件收敛为 `hop < modelLimitDegradeHops && d.Action == ratelimit.ActionDegrade`，先判 `explicitCrossRealm` 再取裸名过 `allowedModel`/`hiddenModel`/`activeFallbackTried`，`applyFallback` 成功后才打日志与记 `st.modelEff`；② `fallbackTo` 两处原先提前剥 `cn:`/`global:` 前缀，使 `setOutboundModel` 的 H-5 跨域拒绝成为死代码（RED 实测 `global:glm-5.3` 被发到 CN 账号返回 200）——抽 `explicitCrossRealm`（`resolve_model.go`）在剥前缀前拒绝显式跨域目标，同域统一裸名过白/黑名单；③ `ratelimit/chain.go` `manualChain` 按 `strings.ToLower(bareFor(name, realm))` 去重（防 `"m2","cn:m2",...` 重复占满 `maxChainSteps=4` 把后面的模型挤出链），`crossRealmStep` 与 `tracker.go` `NextChainTarget` 跳过显式跨域环继续看后续同域环、`tried` 同时按原串与裸名匹配。**前端判据同源**：`app.js` `fallbackTargetFor` 同步 H-5（跨域前缀目标返回 `""` 不再显示「⤳ 已路由至」误导用户），`TestAppJSRenderModelLocks` 增补同域/跨域断言（不新增 `TestAppJS*` 计数）。测试 `model_limit_degrade_guard_test.go`、`chain_dedup_test.go`。
    - 官方 `mergeExtraFields` 两层浅合并口径（`magpie-community/plugins` MIT 逐字引用 WorkBuddy 5.5.6 / AI 5.6.2 `app.asar` 函数）：本仓 `sse.go` `AggregateWithSession` 的 `mergeExtraFields` 注释自称对齐官方、实际只做 `extraFields[k] = v`，跨 chunk 尾块只带 `reasoning_detail.text` 时会抹掉先到的 `reasoning_detail.content_signature`（RED 实测 `map[text:p2]`）或部分 `_meta`——改为顶层合并 + 子值双方均为 `map[string]any` 时**新建 map** 浅合并一层（不改写帧内 map），数组/标量/null 整体替换；只改聚合累计闭包，**流式 `StreamHint` 保持逐帧原样透传**（交客户端按官方函数合并）。测试 `TestExtraFieldsNestedShallowMergeAggregate`。
  - **对照后明确不吸收（本轮实证/源码核实）**：
    - **上游 PR #473**（客户端思考档位对不上改用网关目标档）：原样应用其实测在本仓探针中把 `hy4flash` 客户端 `off`（经 `translateThinkingOff` 翻为 `no_think`）**覆盖成 `reasoning_effort:"high"`（关思考变高档思考）**——且其 `policy.Enabled` 分支放在 `effortRank` 判断之前；另把 `override_scope=level` 下「`target=off` 不越权关思考」契约用 `disableThinking` 越权突破、把未知未来档位透传改成强改网关档，而 `thinking.enabled` 默认 `true` 会默认作用于所有用户。因默认配置下 `medium` 对 `[low,high,max]` 本仓 issue #175 同距优先模型默认档（同为 `high`）已给出相同结果，不吸收裁剪版或原版的策略翻转。**吸收的副产品（测试加固）**：原 `TestNoThinkModelsTranslation` 用空 `efforts` 缓存没跑到 `normalizeReasoningEffort` 真路径，已改为注入非空 `storeEfforts`——用 PR #473 变异实测该测试如期 RED（`reasoning_effort="high" want "no_think"`）。
    - `haohaomin` 跨域降级切闭包 `realm`（`body, realm, curModel = ...`）与引导配 `global:` 跨区链的前端下拉：违反本仓 H-5「跨域降级未实现」与不做跨域借调边界，且其跨域检查只查 11140 `h.restrict.remaining` 漏查 `hold401`。
    - `magpie-community/plugins` PR #3143（bare 401 不花 RT 只 `store` 里捡 AT）：作者 PR 明写「Not tried」、#2156 掉线样本未抓到首次 401 头（16:03Z 新评论仍未证实），与本仓 10-17 真机实测的 `VerifySessionByRefresh` 求证 + `ClearSessionDead` + `hold401` 首号 1h 域级止损冲突，不吸收。留作观察：`chat_stream` WARN 已补 `WWW-Authenticate` 日志，待真实线上样本再判。
    - `yfireabyss/credit-atlas` `a53fcd25`（自称对齐 5.11.6 静态还原出站头：删 `X-Root-Request-ID`、chat 写 `X-Private-Data:"true"`、`x-requested-with`/`x-codebuddy-request`、refresh UA 写 `CLI/2.63.2`、billing 用 `axios/1.16.1`）：与本仓 5.13.2 真机抓包 `official_chat_head.txt` 多处直接冲突且无改后存活对照数据，不吸收。
    - `caigee-cmd/cli2api` `X-Auth-Method`/`X-Userinfo`（本仓 `injectIdentityHeaders` 已更全且按 JWT claim 对齐抓包）与 `WORKBUDDY_DEVICE_TOKEN_FILE`（本仓 `device_token_file` 早已支持）、`abai569/dsh-proxy` 对 codebuddy.cn 关 keep-alive（无对照数据且违背抓包 `Connection: keep-alive` 指纹、本仓已有 stale conn 重拨与 idle 10s）、`marshalcn` `feat/intl-cn-entry-routing` 分支（多入口密钥/密钥归属/跨入口 global→cn 回退，属「多下游密钥 + 跨域」双红线，不做）、`guyu233/cli2api` 首帧后可重试换号（本仓 `StreamHint` 首帧否决窗口早已覆盖）与 `hasIncompleteTools`（本仓流式契约与续写层架构不同）。
    - 上游 #453 新 push `6503166e`/`8cda16e3`（官网价图 ×40 展示切换与日历 12px 固定格宽纯外观微调，其余跨域借调部分维持不吸收且维护者要求作者拆分重提）、#468（无新评论新 push，本仓 `f2da68a` 已更全覆盖）、#345 列宽拖拽；hub PR #300 `routing_order`/`allowed_models` 形参（hub 多密钥 `routing.key_orders` 专属）与 hub #298 `token_count` 400（hub Go 内核白名单问题，本仓无消息级字段白名单拒绝）；justin0406 `29a021d5`/`8672f9f3`/`0b55854e`（纯移植上游 #464，本仓早已吸收且有更强排他）；yreidev `043d8aa`（目录探测单次 12153 立即 `Disable` 绕过本仓连续阈值+求证，前提在本仓不存在）、`617cc24`（6004 不截断 `soft_rate_max` 已否决；小数积分本仓 `creditsRemainder` 已保留）、`9531a11`（自承未多机实测的 `gjson`/`sjson` 新依赖微优化）、`36abbf2369`（jin66god beta 分支实验性 5.3.8 老形态开关，包级全局变量无有效性实证）、`citie114514` `AuthRevoked` 软冷却修复（本仓无 `AuthRevoked` 软冷却态，`transition.go` 语义不同）。
    - 社区 12153/令牌新风评（均不据此改代码）：`#2156` 限并发=1 实验多人结果互相矛盾（有称不掉有称照掉，作者拒绝改默认并发）；shift #159 G5 剥 `X-Device-Token` 仅对「官方客户端已发放的既有会话单号分钟级观察」阴性（发放期 `/auth/state` 剥票实验因二次验证超时未完成，作者明确不能推广到第三方整体指纹），不推翻本仓按号真票策略；G4 同 RT 短时重复刷新未触发 12153 为单账号单时段观察，不改本仓按 UID 单飞 + `renewed` 复用；`wyjuven` 单样本时序（`revoked` 早于 `403 unusual activity` 约 4 分钟且封前并发仅 1）与现有 `revoked` 铁证 + `hold401` 相容，无新动作；`sessions/heartbeat` 定时心跳与多密钥/跨域借调继续否决。

- **12-31 批次③（多智能体队伍协同轮）**（在 `docs/miora-integration-discussion` 分支接 `d60a1ca` 继续；`upstream/main` 仍停 `a972061`、开放 PR head 无新 push，用户明确授权「组建合适的多智能体队伍完成每一个步骤」，据此按 **5 路并行只读调研队伍 → 主线程实现（逐组 RED→GREEN） → 2 路独立 Reviewer 分离审查 → 独立 Verifier 容器实测复核 → 28+ 项容器变异验证与全量/E2E 验证队伍** 推进，全程对上游/参考仓只读 GET、token 内存读取不打印不落盘）：
  - **调研覆盖规模**：5 路互不重叠覆盖：① 上游 PR diff 级 review 评论（实测为空，维护者评审均在 issue comments）、近期关闭 issue 处置（`merge-base` 核实 #437/#440/#461/#462 上游修复 commit 早已在本仓祖先链）、两个 hub 全分支与开放 PR；② `magpie-community/plugins` 开放 PR 与手动 cherry-pick 合入（`merged_at=null`）的协议改动、`ithtelab`/`caigee`/`cli2api` 等 Anthropic `/v1/messages` 与 `/v1/responses` 转换实现；③ 设备令牌/12153/OAuth/单号代理出口一致性 + shift #159、magpie #2156 最新评论（magpie PR #3143 于 18:53Z 被合入 `d15065d6`）；④ 成长任务「17/18」真相（见下）与 `L0NE` v71 后提交、签到/积分包/三类账号/miora 协议稳定性；⑤ **152 个 fork、664 条分支（130 条 ahead_by>0）逐分支 compare** + 广域 commit/bug 专搜（R5 另证本仓 7 处 `bufio.NewScanner` 均已 `Buffer` 扩容无 64KB 截断雷、proxypool 探测代次守卫已防晚到覆盖、代理出口无直连泄露旁路）。
  - **上游与协议/风控/计费落地（全部 RED→GREEN + 变异 RED）**：
    - **Prometheus `/metrics` 成功判据与归档/面板同源**（上游 #440 残余盲区，上游 `52d33aba5` 漏改 `metrics_prom.go`，上游 `main` 同病）：`noteProm` 原只看 `s.status == 200` 把 HTTP 200 流内错误帧/中断计 `success`；改为 `2xx && (outcome=="" || outcome==OutcomeSuccess)` 与 `logging.go:852` 同源，并把 `videos.go` 节流/限流回缓存的正常 200 快照 `outcome` 从自定义 `"throttled"`/`"rate_limited_cached"` 对齐 3D 改为 `"success"`（三处口径完全一致，正常视频轮询不推高指标失败率）。测试 `metrics_prom_outcome_test.go`、`reviewer_b_video_prom_test.go`。
    - **13 处非 chat `applyErrorPolicy` 改传 `ue.RawBody()` + `speech.go` 补 `Raw`**（踩坑 68）：修裸 HTML 401 + `WWW-Authenticate: revoked` 绕过 refresh 求证直禁活号并触发 1h `hold401`、11140 截断漏禁用等；附 AST 守卫 `TestApplyErrorPolicyNeverTakesMsgFieldAST` 禁传 `.Msg`，`speech.go` TTS 流内错误帧填 `Raw: payload`、ASR 填 `Raw: string(raw)`（原填合成串 `mark`）。测试 `nonchat_rawbody_test.go`。
    - **`x-anthropic-billing-hdr` 与 `-header` 双拼写清洗**（踩坑 69，Agent2API #685）：正则支持两种拼写、裸键名统一替换为中性词 `anthropic-header`（不再改写成官方指纹 `-hdr`）、`hasFingerprint` 用双完整字面量预检防误 TrimSpace，`rescue.go` `rescueKey` 剔除计费头行同步认 `-hdr`（大小写不敏感）。更新旧前提已过时的 `TestSanitizeSanitizedHeaderIsNotFingerprint` 夹具为真正中性产物。
    - **`refusal` 拒答全链路补齐且不触发饥饿重发**（踩坑 70，经 Reviewer A + Verifier 两轮返修全部收口）：`Aggregate`/`EmptyCompletion` 认 `refusal`；`frameHasClientOutput` 首帧否决认 `refusal`；`continueReader` 对 `refusal` 置 `sawRefusal`+`deltaNonEmpty`（含 `message` 快照分支）并在 `decideNext` 早退跳过救援换段（保留 `delta` 原样透传）；`finishStream` 在 `sawRefusal && finish=="" && !errSeen`（含 `pseudo` 伪流式豁免 `ErrStreamCut`）合成 `finish_reason:"stop"` 终态帧并并入 usage，error 帧后绝不补 finish；`SynthesizeStream` 补写 `refusal` delta；`starved.go` 四处饥饿判据排除 refusal；`messages`/`responses` 非流式与流式回程映射拒答文本与 `stop_reason:"refusal"`（流式只对同帧 content 同段文本去重、只在正文→拒答首次切换补换行、跨片增量不子串误杀）；`redact.go` 聚合还原含 `refusal`、`messageDeltaState` 对 `refusal` 做前缀差分。测试 `refusal_aggregate_test.go`、`refusal_guard_test.go`（含 deepseek 可关思考模型拒答不重发）、`reviewer_a_fix_test.go`。
    - **DeepSeek 思考回显剥离（`reasoning_echo.go`）**（magpie PR #2798 手动合入 `05537deef`，`merged_at=null` 常规扫描漏掉）：CN/GL DeepSeek 系约 20%–27.5% 轮次把整段 `reasoning_content` 逐字回显到 `content` 开头（单次或双次、无分隔）。按 MIT 行为契约独立 Go 实现 `reasoningEchoStripper`（TrimSpace 后 ≥16 rune 才认、64 KiB 缓冲封顶、首字分叉即 `pass` 正常回复零延迟、未剥到原样保留首尾空白、`end()` 终态 flush 零字节丢失）：非流式接 `AggregateWithSession`（`restoreAggregateMessage` 前），流式接 `StreamHint` `writeChunk`（`rst` 还原后，只改 `delta.content` 不删整帧；error 分支写 `writeRaw` 前先 `flushEcho()` 保证 error 是最后数据帧）；`continueReader` 用 `EffectiveBodyText` 判有效正文使纯回显流与非流式一致触发饥饿救援。测试 `reasoning_echo_test.go`、`reviewer_a_fix_test.go`。
    - **`/v1/messages` `anthropicStopReason`**：`tool_use` 块已发出但上游 `finish_reason="stop"`/缺省时 `stop_reason="tool_use"`，拒答 `end_turn` 改 `"refusal"`，保留 `max_tokens`/`content_filter` 不覆盖。
    - **chat 与 Responses 附件 part 归一（`file_parts.go`）**（magpie #2573 `11101` + BargainProxy BP P2-17 合并闭环）：`ImageFileDataURL` 魔数嗅探真图（PNG/JPEG/GIF/WebP，≤20 MiB，伪造 `image/*` 非图字节拒绝）把 `file`/`input_file` 图片外壳转 `image_url` 对象；`input_text`/`output_text` 转 `text`、`input_image` 转 `image_url` 对象、`input_audio`/`audio` 转文本占位；非图片 `file` 文本类 `file_data`（data URI base64 / URL 转义 / 裸 base64 / 纯文本）解码 ≤64 KiB 转 `[file: 名称]\n正文`（截断标注），二进制/PDF/`file_id` 转 `[attachment: ...]`（绝不塞 base64 进正文、绝不静默丢参），未知 `type`（如 `textarea`）原样不动；Responses `convertContent` 对非图片 `input_file` 也保留进 `parts` 交下游统一转换，修掉此前 **`input_file` 图片被静默压成纯文本丢图**与文档附件丢失两处问题。测试 `file_parts_test.go`、`responses_input_file_test.go`。
    - **错误分类、签到回执、订阅与积分解析健壮性**：① 裸 `queue.waiting.title`/`queue.full.title`（含 `WorkBuddy:`/`WorkBuddy AI:` 前缀）HTTP 429 无数字 code 时 `isBareQueueEnvelope`（JSON 精确字段值匹配、`code` 非空非 0/非字符串数字拒绝）归 `ErrUpstreamBusy` 不软冷却 2h（不碰 6020 `retry_after` 契约）；② `classifyCheckin` 在 `err==nil` 分支优先识别显式拒绝标记（`ok:false`/`success:false`/非空 `error`/非 0 非 200 `errcode`/`error_code`）判 `CheckinFailed` 不误写 `NoteCheckinDone` 跳过补签，同时 `benignCheckinErrorField` 放行 `"0"`/`" "`/`{"code":0}` 等零值等价形态与无 `code`/`success` 的平铺真机成功回执；③ `enterpriseResource` `Credit`/`UsedNum`/`CycleEndTime`/`CycleResetTime` 改 `flexFloat`/`flexText` 兼容字符串数字与 epoch；④ `ParseSubscription` 剥 UTF-8 BOM（开头 + base64 compact + `isClashProxiesKey` 三处，行号不漂移）；⑤ 国际版到期桶明细按 `remainByCode`（summary `PackageCode` 集合）白名单过滤残留旧包码（cc-switch #11134），`remain`/`total` 仍以 summary 为权威。
    - **miora 轮询误杀付费任务修复（`MioraPollTask`）**：非超时查询失败按性质分流——401/`ErrSessionDead` 单次 `RefreshToken(a)` **强制刷新**（`RefreshTokenIfNeeded` 受 `NeedsRefresh` 门控在 AT 未到期被废时是 no-op）换票原地续查，失败返回 `Submitted:true` 不 cancel；非瞬时 4xx（排除 429/408/`ErrSoftRate`/`ErrUpstreamBusy`，保留 `ErrContentBlocked`/`ErrModelMissing` Kind 判据）立即返回 `Submitted:true` 不空重试、不 cancel 在跑任务；网络错/5xx/429/408 保持原有 `failCount` 退避与超时 `cancelAndReconcile` 止损。所有出口 `Submitted:true` 钉死上层绝不换号重提、绝不回退 legacy。测试 `miora_poll_guard_test.go`。
  - **面板与成长任务落地（裁剪版，守无人值守风控红线）**：
    - **批量 accept 真实性**：`upstream/tasks.go` 新增 `AcceptTasksDetailed` 与 `classifyAcceptResults`（`AcceptTasks`/`AcceptTasksMP` 原签名委托它不变）：解析 `data.results`（`accepted`/`already_accepted` 及 `status` 或 `message` 中含 `does not require acceptance`/`already completed` 放行；`results` 缺省/空保持旧行为全计接受以兼容旧 mock 与旧响应），失败码精确归属；panel 统一 `acceptChunkedDetailed`（默认与 mp 均 ≤20 分片、片间 `acceptBatchGap`、部分被拒打 WARN 明细），接入 `accountTaskAccept`（空白码 400、全拒 502）、`taskAcceptAll`、`sweepAccount`、`acceptPendingTasks`、`runAutoAllObserved` 阶段 0/0b；`taskAcceptAll`/`acceptPendingTasks` 统一复用 `acceptPendingCodes`（排除已达标/锁定/已领/空码）；`sweepAccount` 有未接受成功码时返回非 nil `err`（领奖照常跑完）由 `RunTaskSweepNow` 如实计入「出错」账号数不再「接受 0 · 出错 0」假绿；`executeAutoTask` 对非 MP `not_accepted`/`""` 在 `act.run` 前 best-effort 补一次 `AcceptTasks`（失败仅 WARN 不阻塞，进度由回读判真伪）修单点「一键完成」0 次 accept 喷 5 次 report 不归账。测试 `accept_truth_test.go`、`reviewer_b_fix_test.go`。
    - **积分构成页不再对非 CN 个人号显示假 `0`**：`collectPackages` 对 `UsesEnterpriseBilling()`（企业/静态 API Key，CN 包端点恒空 Accounts）与 `s.Realm=="global"` 不再请求 CN 包端点，返回池内 `s.Credits` 快照 + `Note` 说明（`packageRow.Note`），前端 `renderPackages` 渲染快照大数字与说明、不渲染假 mixbar/「0 个包」，下方逐包明细跳过 note 行；`packages` 90s 缓存 key 不含 credits 是刻意保留（防余额跳动击穿全池缓存），note 已明示快照口径。测试 `packages_gate_test.go`（含新增 `TestAppJSRenderPackagesNoteCard`，`TestAppJS*` 由 91 增至 **92**）。
    - **新成长任务覆盖（前后端 `TestAutoActionsSyncWithFrontend` 同步）**：① `Buddy_APP_Click`（+50c+5e，hub `TASK_SPECS` 同为 `buddy5` kind）：复用 `runBuddyApp`（已带 5.13.2 指纹与实测 id，未下发时自动跳过），文案中性；② `skill_share`（+100c+5e，issue #243 上游当年点名）：新增 `skill_share.go` 拉技能市场列表（`chatBase` + `/v2/operation-platform/market/skill/list`，优先实测偏好 id，无候选报错不伪造）→ 在官方 Open Platform `asset-shares/c2c/channels` 创建真实分享渠道（`asset_ref` 紧凑 JSON 字符串、`ways` 三元素、`code` 兼容 0/200 数字与字符串、`channel_id`/`share_code`/`link.resource_ref` 三要素缺一报错）→ 用 `ReportDesktopEvent` 上报**唯一验证计分的单条 `wechat`/`success`/`mini_program_card` 事件（`id=channel_id`，无旧 `click`/`clipboard` 事件）**，头族/UA/`X-Domain` 与桌面 `ReportDesktopEvent` 完全同源（`desktopUAFor`/`desktopHost`，不走 billing axios UA）；进度确认与领奖复用 `executeAutoTask` 既有回读与领奖（未确认达标绝不领奖），并标记 `NonIdempotent: true` 禁止外层 429 整段重跑重复建渠道。测试 `skill_share_task_test.go`。
  - **「17/18」真相与 README 修正**：README「17/18」源自 2026-09-12 上游 `8d39cdb` 快照，缺的第 18 个是 `Expert_Philanthropy`（需真实捐款校验捐赠回执，非漏执行器，且该任务后来也已官方下架）；原表里 `create_canvas`/`Model_chat_GLM5.2`/`Buddy_App_QQ`/`black_cat` 均已下架，`skill_1` 与 `Expert_lighthouse` 本仓其实早已有实现而头注释未更新。已把 README 成长任务节改为「按官方实时下发」准确口径（含未下发自动跳过、人工不可伪造项不自动做），`autotask.go` 头注释同步修正。
  - **审查与验证纪律执行**：2 名独立只读 Reviewer 分域审查 + 1 名独立 Verifier 容器实测复核（与写代码的主线程完全分离），抓出并全部修复：Prometheus 视频缓存快照口径、伪流式 refusal 漏 `SynthesizeStream`/漏豁免 `ErrStreamCut`/`errSeen` 后多补 finish、`message.refusal` usage 吞帧、流式 refusal 跨片误去重插换行、`refusal` 脱敏未还原与快照未差分、`miora` 400 包装软限流误判非瞬时、Responses 非图附件丢失、`checkin` `error:"0"` 误杀、`queue` `code:true` 误配、公共前缀预检误 TrimSpace、error 后 flush echo 乱序、`skill_share` UA/`X-Domain`/`billing_base` 混搭与 429 重复建渠道、`accept` status 原因与已达标码、`accountTaskAccept` 空白码分片、重复 WARN 与 README 重复标题等（详见踩坑 68–71）。**变异验证累计 31 个独立行为变异场景全部 RED_OK**（多层冗余守卫经联合去守卫变异证明测试有效，编译失败变异一律重做合法变异不冒充 RED）。
  - **对照后明确不吸收 / 暂缓（本轮全部核过真实 diff 或源码）**：
    - `template_5` 改服务端 scenes ID + 重写四事件载荷 + 4×2s 组间轮询（R4-A8）：三方代码注释口径一致，但需改动本仓既有 `DesktopTemplateUseSequence` 事件契约并引入较长组间等待，且未经本仓真号抓包确认本账号当前任务认哪套字段——列为后续候选（建议先用 1 个测试号手动点一次并观察 `template_5` 回读增长再定），本轮不硬改已在运行的行为链。
    - PR #210 / R1 的「毒码逐码 fallback 补偿重试循环」（失败后最多 10~20 次单码 POST + 15s 预算）：只吸收了其「解析逐项结果消除假绿、分片统一、诚实计数/汇总、执行前补报名」等零放大风险部分；不搬在 **15 分钟无人值守自动清扫**和 per-account 任务锁内对毒码循环单码重发的机制（放大写 POST 撞上游风控、拉长任务锁占用），原 PR #210 自身还有按成功个数切 `codes[accepted:]` 写错失败码、401/429 也重试的硬伤。
    - `magpie` PR #3143（bare 401 不 refresh，已于 18:53Z 合入 magpie `d15065d6`）：作者与 yetone 均明写「Not tried / 是否主因没有证据」，与本仓 10-17 真机实测 HTML 401 走 `VerifySessionByRefresh` 恢复瞬时拦截号 + `hold401` 止损体系冲突，且本仓已有 RT singleflight/60s `renewed`/磁盘新 RT 采纳多重防重花；维持不吸收，靠已补的 `WWW-Authenticate` 日志观察。
    - `wscffaa/magpie-workbuddy-turing` 默认 fail-closed 无票拦截 chat（本仓默认可无票运行，G5 实测官方会话缺票单次 chat 200，默认拦截会全灭未配令牌号）；`xdpool` #378 按 uid 伪造硬件画像/`qimei36` 头与 `clamp(lifetime/4,...,5d)` 高频刷 RT、#388 Magpie Bridge 大改；`88lin` PR #67 企业号去企业头签到（作者自承无实机环境、issue #17 至今 0 实机确认回执，补充维持否决硬证据）；`jlhc1216`/`wangmingdong` 签到 `checkin_dates` 回读改判 `lastCheckinDay` 与 401 sleep 50s 重打签到（沿用已否回读改判与统一 401 求证契约）；`citie114514` `AuthRevoked` 软冷却平行维度；`kk-cao` AT 强一致门禁；`Zhengyuuuui` Python 双 session 文件锁；`hub` #242 每 key 节流（按 key 计量红线）、#297 动态提取槽位健康残留（本仓节点 URL 不可变 + 代次守卫已无此病）、#296 slow-mode 锁号、#295 Python 分发器漏 GET（本仓 Go ServeMux 自动 405）、#300 多密钥 `routing_order`；上游 #433 `panel.module_mode` 纯 UI 开关（上游未实现）、#436 meta 模型补入（本仓 `fetchV3ConfigModelMap` 未滤 `Disabled`，照搬会复活下架模型，作者已自关 PR）、#426 免费→付费自动路由（上游维护者明确不做）、#433/#442 缓存好奇问答；`A2P` #128 legacy 媒体加 `X-No-Enterprise-Id: "1"`（非桌面个人号抓包口径）；`Bubble-droid` fixed 绑定忽略 `unhealthy`（撞本仓「固定绑定不可用不静默直连防暴露本机 IP」契约）；`a30`/`caigee` `ensureLeadingSystem`/`tool_choice:"none"` 保留 tools（撞本仓既定契约）。

> 每轮「参考仓巡查」的逐项对照结论（吸收了什么 / 为什么不搬）见各轮 commit message（`git log --grep=参考仓巡查`）；本节只列**已吸收/已对照**的能力入口。

**吸收纪律**：hub 的实现是 Python/另一套架构，吸收时**按本仓 Go 架构重写并补回归测试**，不直接搬运；引用处写明 hub 的 issue/PR 号或文件名便于追溯。新增「参考上游」只在 `AutoBot.yml` 的 `repos` 清单里登记，**不**新增 git remote（`upstream` 只指向 `misakano7545/workbuddy2api-panel`，避免 `git fetch upstream` 拉错仓）。 `smart-open/TraeWorkAssistant` 等其它参考仓同样只读对照、只登记在 `AutoBot.yml` 的 `repos` 清单。


## Git / GitHub 协作规则

### 提交与分支

- 未经明确确认不执行 `git commit/tag/push`；`reset/rebase`、强推和删除历史必须明确指示。提交前检查 `git status` 与 `git diff --cached`。
- 提交信息沿用本仓惯例：`<type>(<scope>): 中文描述`（`feat/fix/chore/test`，scope 如 `panel`/`pool`/`upstream`/`proxypool`/`autobot`/`server`）；关联 issue 在句尾标 `（issue #N）`。
- **每次 commit 都要写详细到底做了什么**（用户要求，2026-12-19；2026-12-21 再次强调「把这条规则写进去」；2026-12-24、2026-12-27 收尾与 2026-12-28 保存进度收尾多次点名保留；**2026-12-29 用户再次明确要求把「每次 commit 都要写详细到底做了什么」写入并长期保留**；**2026-12-30 保存进度收尾用户再次明确要求「把每次commit都要写详细到底做了什么这一条规则写进去」**；**2026-12-31 保存进度收尾用户再次明确要求把「每次commit都要写详细到底做了什么」写进 AGENTS.md**，任何提交都不得以「小改/收尾/文档/测试提交/合并提交」为由省略详细中文 body；由 `cmd/server/agents_rules_test.go` 测试钉住原文与 CI 执行端）：**每一次** commit（不只是大改/合并）标题之外都必须有 body，逐条写清楚「做了什么 / 为什么这样做 / 涉及哪些模块或文件 / 验证方式与结果 / 未验证项（如有） / 风险与回滚」。不要一句话 commit、不要只写标题；合并/大改的 body 按条目列关键决策；纯文档/测试提交也要写清核对方式。正文用中文，结尾带 `Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>`。
- **用户明确说「commit / push / 合回 main」时即视为授权**：按「先 commit（详细 body）→ 在 main 上 ff-only 合入分支（若分支领先 main 多笔，`main` 上 `git merge --ff-only <分支>` 即可把整条分支的提交线性带入）→ `git push origin main`」执行；仍只推 `origin`，绝不推上游（见「上游边界」）。未获明确指示时不得擅自 commit/tag/push。
- **每次收尾交付（保存进度 / 整理文件 / 更新文档 / 合回 main）都要按同一条 checklist 走**：① 读 `git status` 与 `git log`，确认工作区干净、无未跟踪文件、无子目录残留 `.omc/`（`internal/panel/.omc/` 这种会随 OMC 在子目录运行再生，`rm -rf` 即可）；② 根目录只留受跟踪的 16 个文件 + `references/`（AGENTS 参考资料）+ `.gitignore` 覆盖的 `.omc/`/`.idea/`/`.remember/`；③ 新学到的经验写进 `references/AGENTS-pitfalls.md` 的「踩过的坑」（编号 +1，不重排）、每轮做了什么写进 commit body（`git log` 即历史）、基线计数更新为当前 `git ls-files` 实数；④ commit 用详细 body（见上一条）；⑤ **对合入前的提交快照（优先 `git -c core.autocrlf=false archive HEAD` 解到临时目录，保证 LF 且含 `.github`）在干净 Docker 容器里做全量 build/vet/test、`-race` 与真实二进制浏览器冒烟**，确认全绿后再 ff-only 合 main 并 push（只推 `origin`）；合 main 后若再补收尾文档提交，同样写详细 body 并至少跑 `TestAgentsMDReleaseAndCommitRules` 等规则执行端测试后再推；⑥ **启用多智能体队伍时守住三条边界**：调研子代理全部只读 GET（严禁向任何参考仓/上游写操作）、写代码的主线程与 `code-reviewer`/`Verifier` 审查子代理必须分离（作者不自审）、验证与变异测试放隔离容器副本（绝不让并行子代理同时改共享工作区源码导致 RED 基线被污染，教训见踩坑 66/70 与批次②③记录）。
- 在 main 上直接做小修可以，但较大改动或 CI/发布相关改动先开分支验证，再合 main。
- **验证没做完就不许合 main**：分支上必须把本轮约定的全部验证跑完（编译 / 测试 / `-race` / 端到端冒烟 / 浏览器真实渲染冒烟），**验证报告里不允许出现"未验证项"还照常合并**。写完"未做 X"却仍然合并，等于把 X 的风险推给线上——这条不因为"测试大体都绿了"而豁免。合 main 前把「未验证项」一节再过一遍：有就补做，补不了就明确告诉用户并等其决定。

### 合并上游更新

本仓是 `misakano7545/workbuddy2api-panel` 的衍生仓库，定期把上游合进来。流程（2026-11-18 首次、2026-12-09 合 65 个提交时走通）：

1. `git switch -c check/upstream-<日期>` 建检查分支（**不要直接在 main 上合**）。
2. `git fetch upstream --prune`，`git rev-list --left-right --count main...upstream/main` 看差距。
3. **先预演冲突，别急着 merge**：`git merge-tree --write-tree --name-only main upstream/main` 能列出会冲突的文件，不落工作区、不动 index。
4. 真要合时 `git merge --no-ff --no-commit upstream/main`，解完冲突后先 `git diff --cached --diff-filter=U` 确认无未解项、再 grep 全仓确认无 `<<<<<<<` 残留。
5. **文本冲突只是表面，语义冲突才是重点**（见下）。
6. 全量验证（build / test / SKIP 数 / `-race` / 端到端冒烟 / 浏览器渲染冒烟）——见 `references/AGENTS-verification.md`。
7. 提交 → `git switch main` → `git merge --ff-only <检查分支>` → 删分支 → `git push origin main`。

**语义冲突核查清单**（每轮合并必过，文本合并不报错不代表没问题）：

- **本地已修的数据竞争会被上游新代码重新引入**：本地把 `*auth.Auth` 的字段读取统一改成了加锁访问器（`NicknameValue()` / `ExpiresAtValue()` / `AccessTokenValue()` / `DomainValue()`），因为 `a.mu` 与 `p.mu` 是两层锁。上游不知道这件事，新代码照样直读 `a.Nickname`——自动合并不报错，`-race` 才会露。合并后跑：`git diff main -- '*.go' | grep -E '^\+.*\.Nickname\b' | grep -v NicknameValue`，把新增的直读逐处改回访问器。注意区分：读 `pool.Status` 值快照、`taskhist.Entry` 字段不是 `*auth.Auth`，无竞争，别乱改。
- **本地撤销/替换过的上游功能不能被复活**：曾撤销「号池分区」，合并后必须确认 `separate_text_media` / `pool_scope` / `ScopeText` / `ScopeMedia` / `scopeEnforced` / `号池分区` 六个关键词仍为 0 命中。
- **本地独占模块不能被上游同名逻辑顶掉**：`SetRealmHold` / `hold401.go` / `AutoRepair` / `Distribute` / 出口租约（`lease.go`）上游都没有，确认它们仍在、且接线未断。
- **「唯一权威」文件是否被绕过**：`internal/pool/transition.go` 是账号状态机唯一权威，上游新增的 `authStateOf`（按 `reason` 文案字符串匹配出六态枚举）与它并行存在——前者只读不改状态、可作派生展示，但**文案匹配与 transition 的判据会漂移**，改动风控时两边都要核。
- **「设备令牌解析」唯一权威是 `resolveDeviceTokenDetail`**（`internal/upstream/device_token.go`）：出站注入 `resolveDeviceToken` 与面板按号诊断 `ExplainDeviceToken` 都调它；合并上游若带新版 `resolveDeviceToken`，必须把逻辑合进 detail 并删掉平行实现，否则面板显示的「命中来源」会与真实出站头不一致（违反判据同源）。
- **接口签名变更要追全调用点**：上游把 `proxypool.Do` 从 4 参改成 5 参（多一个 `poolKey`），只改定义不改调用点会编译失败——这次是靠 `go build ./...` 抓到的，说明**编译这一步不能省**。同理 12-14 上游给 `reserveBlocked` / `selectable` 加了 `continuation` 参数，`nopick.go` / `window.go` / `state.go` 四处调用点都要补；**新增参数时先 grep 定义名而不是等编译报错**，因为 `continuation` 传错（true/false 反了）编译是过的，只有测试能抓。
- **上游的「提前 return」会静默回退本地的补偿逻辑**：12-14 上游在 `NoteModelCost` 里加了 `if tokens <= 0 { return }`（为了「没有 token 就不记单价账本」），而本地 H-6 的语义是「tokens=0 的 3D 按次计费**仍然扣余额**」。自动合并直接收下这个 return，`TestNoteModelCostZeroTokensStillDeducts` 当场变红。**合并时看到上游新增的 early return，先问一句「本地有没有依赖后半段副作用的路径」**——这类冲突文本上不冲突、语义上正相反。
- **上游新增日志/文案里的 `a.Nickname` 直读**：12-14 上游新加的伪流式日志与 billing 换域日志各带一处 `acct.Nickname` / `a.Nickname`。自动合并不会报错，`-race` 也不一定在常规测试里触发。合并后固定跑：`git diff main -- '*.go' | grep -E '^\+.*\.Nickname\b' | grep -v NicknameValue`，逐处改访问器（12-14 共抓到 5 处）。
- **上游把「错误出口」写成硬编码类型时，别覆盖本地的状态映射**：12-14 上游的 `writeOpenAIErrorHint` 用了 `k.writeErrorFrameExtra(status, "api_error", ...)`，而本地 2026-12-03 协议审查 M2 明确要求按状态码映射 `error.type`（`openAIErrorType`）。合并取上游的函数体、但把 `"api_error"` 换回 `typ := openAIErrorType(status)`——**函数是新的不代表它的某个参数值是对的**。
- **前端大改后 grep 不算验证**：上游 `index.html` / `app.js` 常大改（12-09 轮 +1534/−880、+753；12-14 轮 +288）。本地面板控件（派发暂停卡片、批量分配、出口租约）在试合并树里"grep 还在"不等于"渲染正常"，必须跑 `TestAppJS*` + 真实浏览器冒烟。
- **合并后要核对「示例配置 vs 新增配置键」**：12-14 上游新增 8 个配置键（`pseudo_stream` / `daily_credit_limit` / `reserve_credits_soft` / `reserve_credits_by_uid` / `min_dispatch_*` / `dispatch_max_wait` / `models.routes` / `cn.billing_fallback`），但**一个都没写进 `config.example.json`**。仓库纪律要求「新增配置项须同步 config.example.json 并有测试钉住」（`cmd/server/config_example_test.go`），所以合并提交里一并补了 8 个键 + 断言。**上游不遵守本仓的配置可见性纪律，合并方要替它补**。

**冲突规律**：本地相对上游长期只改 `.gitignore` / `AGENTS.md` / `CLAUDE.md` 三个文档类文件时，历史合并都是零文本冲突；一旦本地开始改业务代码（如 12-09 这轮），冲突会出现在 `cmd/server/main.go`、`internal/proxypool/pool.go`、`internal/scheduler/travel.go`、`internal/server/handler.go` 这类两边都在动的热点文件上——**合并前用 merge-tree 先看清楚，别凭"以前都是零冲突"的惯性直接合**。

### PR 与 Issue

- **只向本仓（`origin`）开 PR**；对上游仓库只读，不推送、不开 PR、不评论（见「上游边界（红线）」）。
- 修 issue 时先读 issue 原文与相关代码再动手，提交信息里标注 `（issue #N）` 便于追溯。
- 合并 PR 的提交沿用「合 PR #N：一句话说清修了什么」的格式。
- PR 正文用人和人说话的方式写（本仓 AutoBot 的 PR 也按这个口径）：说清问题、原因、改法，不只堆仓库名/提交号。
- GitHub 操作走 `gh` CLI；读自己历史 PR 的处置理由（为什么被关）来避免重复提案。
- **PR/Issue 里 `@` 只用于真实登录用户**；占位符、角色名写 backtick 或去掉 `@`，避免误触发通知。

### AutoBot 与 GitHub 的边界

- AutoBot 的所有写操作（开 PR、读历史）只发生在本仓，且 `GH_TOKEN` 要覆盖分析阶段（否则读自己历史的闸门恒为空，见踩坑 8）。
- AutoBot 开的 PR 仍需人工合并决策；它的产出是「待审提案」不是既成能力。

## 通用协作与交付纪律

- 文档、脚本与实际代码不一致时，以可执行现状为准并同步修正文档，不凭文档臆断实现。
- 只做当前任务必要改动，优先复用现有模块与配置；处理反馈时先还原完整业务契约，检查同语义涉及的网关、面板、配置与文档，禁止逐点堆补丁。
- 凭据只放本机 `config.json`（不入库的那份）或运行时环境变量，绝不入库或打印（含日志：API Key、Cookie、refresh token 一律不落日志）；构建产物、`__pycache__/`、运行状态默认不入库。`config.example.json` 里只放占位符，改了字段要同步它并有测试钉住（`cmd/server/config_example_test.go`）。
- 报告与脱敏：对外展示/落盘的报告只记状态、数量、哈希与通过结果，不复制 token、Cookie、账号密码等原值。
- 配置派生值在运行时计算，不持久化；新增配置项须同步 `config.example.json`、面板设置项与文档，并核对 面板 UI → 配置 → 后端消费的完整传递链（同族踩坑 2）。
- **布尔配置项默认开启时用 `*bool` + 缺键归一，不要用裸 `bool`**（2026-12-02）：裸 `bool` 的零值是 `false`，JSON 缺键就会把「默认开启」的功能静默关掉，老配置升级即回归。范式见 `upstream.auth_hold_enabled` / `restriction_hold_enabled`：字段声明 `*bool`，`normalize()` 里 `if x == nil { v := true; x = &v }`，消费侧 `derefBool(x, true)`。`config.example.json` 里必须显式写出 `true` 并由 `config_example_test.go` 钉住——否则用户既不知道有开关，也不知道默认值。
- **「保存即热生效」要真的热，别默认进重启清单**：能热更的配置在 `saveConfig` 里调对应的 setter（如 `gw.SetHolds`），并确认 `restartRequiredFields` **没有**列它；保存响应里的 `restart_required:[]` 是验收证据。并发读写的开关/时长用 `atomic` 存（`Handler.SetHolds` 范式），不要靠 `livecfg` 快照硬塞——消费点少时原子字段更直接，但要给「未装配」路径留兜底（`holdsEnabled` 在未调用 setter 时返回默认全开 + `Config` 里的值，保证裸用/测试零回归）。
- **「新增配置项」的检查清单，上游常常只做一半**（2026-12-14）：把配置项当四段链路逐段核——① `Config` 结构体字段（含 `*bool`/指针语义）② `normalize()` 的默认与非法值处理 ③ 消费侧 setter（启动 + `saveConfig` 两处都要调）④ **`config.example.json` + `config_example_test.go` 断言**。12-14 合上游时它只做了 ①②③ 中的一部分：8 个新键（`pseudo_stream` / `daily_credit_limit` / `reserve_credits_soft` / `reserve_credits_by_uid` / `min_dispatch_interval|jitter` / `dispatch_max_wait` / `models.routes` / `cn.billing_fallback`）一个都没进示例配置，合并方必须补齐并加断言。**面板控件是第五段但非必须**（上游同样没有 `pseudo_stream` / `daily_credit_limit` / `models.routes` / `billing_fallback` 的输入框，只能改 config.json；`daily_credit_limit` 只在账号行内有只读展示）——不要因为「示例里补了」就默认面板能改。
- **远端实例改配置：可以发差量，但必须回读核对**（2026-12-14）：`saveConfig` 是**深合并**（`mergeConfigMaps(oldRaw, incoming)`，未提交的键保持磁盘原值），所以只发 `{"server":{"pseudo_stream":true}}` 这类片段**不会**把其它段写回默认值——本轮实测片段保存后 `schedule.*_enabled` 全为 false、`api_key` 长度未变。**但**别据此认为片段保存绝对安全：合并只做浅层 overlay，数组字段（如 `schedule.checkin_hours`）整段替换而不是逐项合并，且保存会把 `merged` 整份写盘。稳妥做法仍是 **GET 全量 → 改目标字段 → 整份 POST → GET 回读核对**（核 `schedule` 各开关、`api_key` 长度、新字段生效值）。
- **开关类改动要在每个消费点都判一次，而不只在入口判**：本轮两道闸的开关在 `HoldsActive`（选号闸）、`chatCompletions` 前置检查、错误处置入口三处都读。只判一处会让「面板关掉了但残留暂停仍拦请求」或「关掉了仍暂停」这类半生效状态出现。
- 异步/定时任务（签到、保活、成长任务）失败必须写日志且对用户可见；外部调用必须有超时，非幂等提交不得盲目自动重试，应先核查是否已执行及产物状态。
- **原子写盘**：状态/配置写 JSON 一律走 `safefile.Write`（tmp + fsync + rename），失败保留 `.bak` 供追溯；不要直接 `os.WriteFile` 覆盖关键状态。
- **瞬时故障重试必须带退避，且退避等待前先 clear 停止信号**：通用重试间隔不能是固定几秒，要指数退避；等待循环前必须清残留 stop 信号，否则退避立即失效（同族：pool 熔断冷却的 `cooldownMax` 上限与 scheduler 的间隔）。
- **「数量守恒」类守卫必须同时查「对象数」和「独立单元数」**：一个集合里塞两个元素，对象数不变、编号却少一个——只统计对象数的守卫天生漏掉「合并」这类退化（同族：账号池/模型池的条目数与可用数要分开核）。
- 进程与平台：本仓会在 Windows 与 Linux/Docker 上跑。终止进程只按 PID 精确操作，绝不按进程名全局匹配（防误杀其他 claude/网关进程，同 OMC 安全线）；路径处理用 `filepath` 不写死分隔符。Git Bash 里 `taskkill /PID` 会把 `/PID` 当路径转换而静默失败，按 PID 杀进程用 `powershell Stop-Process -Id <pid>`。
- **「恢复工作文件」不批量回搬历史备份**：历史备份只应被读取，恢复工作件时先分清「本次要用的」与「仅供追溯的」，避免旧备份干扰「取最新文件」的选源逻辑（同族踩坑 2/7）。
- **「删除型」后处理必须在「补齐型」之后、且在写盘链路末端再重复一次**：任何「删掉 AI/上游生成的辅助内容」的清理，都要问一句「有没有哪条路径会把它补回来」，有就在最末端再删一次（同族：定时任务清理与心跳保活的顺序）。
- 用户可见能力、启动/部署或交付结构变化须同步 `README.md`；README 只保留项目定位、快速开始和主要入口。
- 长文件优先用小块 Edit；较大 Write/Edit 后检查 diff，出现乱码、重复或异常截断时立即停止并恢复，不带病提交。
- 较大改动收官时说明：改了什么、原因、验证、未验证项、风险和回滚方式。
- **域级连坐闸严禁并行另接 `SetRealmHold`**（2026-12-30 12153 止损调研确立）：`pool.SetRealmHold(fn)` 是单回调覆盖赋值，再调一次会把现有 401 失效潮 / 11140 连坐闸静默顶掉。任何新的域级暂停判据必须并入 `Handler.HoldsActive` 的 OR 条件、`HoldsSnapshot` 与 `ReleaseHold`，共享开关与面板恢复入口；状态机不另起平行文件。
- **凭证/令牌解析单一实现的合并守卫补充**：`resolveDeviceTokenDetail`（`internal/upstream/device_token.go`）除 5 级优先级外，还承担 `device_token_max_age` 超龄与离线降级（`0x01` 且 ≥273B）过滤——某级来源取到令牌但判超龄时**直接返回 `tok=""` 且 `source="expired"`，绝不继续往下回落**账号/静态旧票；改 `device_token.go` 或合并上游该文件时必须保留这段收敛包装，且 `ExplainDeviceToken` 只通过调用 detail 拿结果（禁止另写解析分支）。
- **设备授权登录状态机契约（12-30 加固）**：`loginSession.tok` 缓存已签发 `auth/token` 结果，`login/account` 返回 `12151`（账号落库中）等未完成态时下一轮 poll 只重试取账号，**绝不重新请求 `/auth/token`**；`loginPoll` 入口必须判 `time.Since(sess.created) > loginTTL` 回收并回 `410`（与前端 `pollLogin` 的 410 停轮询契约一致）；`saveLoginAuth` 成功后**先 `delete(p.logins, state)` 再执行**出口绑定/签到/余额副作用。前端连续加号场景，`pollLogin` 成功排下的 1.6s 延时关窗句柄存 `$('addVeil')._closeTimer` 私有属性并在 `openAdd`/`closeAdd` 清理（**不声明外部 `let` 计时器变量**，保证 `TestAppJS*` vm 切片沙箱兼容）。
- **登录三端点身份头判据同源（12-30）**：桌面三件套 `X-Client-Version` / `X-Client-Platform` / `X-Client-Product` 统一在 `loginsite.Site.EndpointHeaders()` 生成（`Version==5.11.8` 时 platform=`linux`，与 `AsLinuxClient` 同源）；未鉴权 `X-No-*` 哨兵只在 `sentinelNo(true)`（state/token）发齐 5 个（含 `X-No-Tenant-Id`），`login/account` 走 `sentinelNo(false)` 不带它们、`X-Device-Token` 在 `panel/login.go` 的 `accountHeaders` 包装补（与 `tokenHeaders` 同模式）；设备画像头集中在 `internal/loginsite/device_report.go` 产出且只挂 `HeadersForState` 的 CN 分支（持久 `X-Device-Id` == `X-Channel-Device-Id`、`os.Hostname()` 经 `PathEscape` 的 `X-Device-Name`、真实来源才发的 `X-Device-Id-List`）。
- **miora 媒体通道契约（2026-12-30 落地，代码与测试钉住）**：实现入口为 `internal/upstream/miora*.go` 与 `internal/server/miora_media.go` / `miora_video.go`。
  - **开关与配置热生效**：`upstream.miora_media_enabled`（`*bool` 默认 true）等 4 个 `miora_*` 配置保存即热生效（`gw.SetMioraMedia`），**不进 `restartRequiredFields`**；新增 miora 模型必须继续由实时 `capabilities` 下发与缓存合并进 `GenerationModels`，**禁止把静态社区模型表硬编码成唯一路由依据**。
  - **路由边界**：显式点名 legacy 媒体模型（`hunyuan-image-alpha*`、`hy-image-3.5`、`minimax-video-h3`、`kling-video-v3` 等 `IsLegacyMediaModel`）保持旧 `/v2/images`、`/v2/videos`；缺省 `model` 走选中账号 `capabilities` 的 `default_model`；带 `mask` 的请求对 legacy/缺省模型走旧 edits（miora 不支持 `mask`，**绝不静默丢参**）。
  - **防重提红线（最高优先级）**：任何路径只要拿到非空 `task_id`、或提交遇到超时/5xx/解析不出 `task_id`（`MioraTaskFailure.Submitted || NoReplay`），**禁止换号重提、禁止回退 legacy 重发**。只有提交前明确被拒（`MioraTaskFailure` 且 `!Submitted && !NoReplay`，或上传阶段 `UploadPhase` 瞬时失败，且不是 `*MioraParamError`/`proxypool.IsError`，并按两循环内的 `rejected`/`ErrModelMissing` 规则分流）才允许换号，且每次换号必须重新生成 `Idempotency-Key`（换号判据内联在 `miora_media.go` / `miora_video.go` 执行循环，禁止另写平行判据函数）；选号传 `realm=""` 跨域时也由 `pickCost.realmOK` 与循环内 `HoldsActive(a.Realm())` 双重拦截域级派发暂停，绝不穿透 `SetRealmHold`。以上红线由 `internal/server/miora_media_test.go` 的 `TestMioraServerNeverReplayAfterSubmit` / `TestMioraServerVideoGuardRails` 等测试钉住（改坏守卫测试必红）。
  - **出口与凭证纪律**：miora 业务请求与预签名上传一律经 `doMioraHTTP`（在 `proxy.go`，受 `TestAccountHTTPExitsUseProxyRouting` AST 守卫约束），预签名 PUT **严禁调用 `BillingHeaders` 或携带 `Authorization`/`Cookie`**（只带 `upload.headers`）；`actual_credit` 是字符串且 `"0"` 是合法实扣（用 `HasCredit` 区分「字段缺失」与「0」），产物 `url` 不截断且 `cos.tj-global.qq.com` 白名单为精确后缀而非 `.qq.com`。
- **参考仓借鉴的许可证与实证纪律（12-30）**：① 本仓为 MIT，对照 AGPL 许可仓（如 `yreidev/workbuddy2api-panel`，含 `SPDX-License-Identifier: AGPL-3.0-only`）只提炼协议格式、阈值与错误码契约后**按本仓代码风格独立编写**，绝不复制或改写其代码文本入库；② 上游/参考仓的 commit 标题与真实 diff 可能不符（本轮多次发现），吸收前必须读真实 diff 与测试而非只看标题；③ 变异验证顺序是「先在当前实现跑新测试确认 GREEN → 再在隔离副本回退实现确认 RED」，基线自身报错不算 RED 证据；测试里禁写 `|| true` 恒真断言，Mock 状态锁与请求循环不得在主线程持锁时二次发请求造成自锁。
- **降级/前缀归一与本地配额终态纪律（12-31 批次② 新增）**：对可能带 `cn:`/`global:` 前缀的模型目标（`fallbackTo`、`ActionDegrade` 的 `d.Target`）必须先判 `explicitCrossRealm`（H-5）**再**剥前缀取裸名，绝不允许先剥前缀再靠下游 `strings.HasPrefix` 判跨域（会把 H-5 变成死代码把跨域模型发给原域账号）；同域白/黑名单与去重统一用裸名（`explicitCrossRealm` 与 `resolveModel` 同口径）。本地配额 `ActionDegrade` 循环退出后只要 `d.Action != `（目标仍超额、落到 `on_hit=hold` 目标或链被截断）必须走同一 `writeModelLimitHold` 回 429 `model_limit_hold` 并 `return`，绝不穿透去选号发超额请求；面板 `fallbackTargetFor` 的「已路由至」标注必须与 H-5 同源不标跨域目标。
- **错误判据输入源与「可见产出/终态」链同源纪律（12-31 批次③ 新增，均有测试/AST 执行端）**：① `applyErrorPolicy` 与 `noteRestriction` 等非 chat 错误处置一律传 `ue.RawBody()`（禁传格式化/截断/拼 `WWW-Authenticate` 头的 `ue.Msg`，由 `TestApplyErrorPolicyNeverTakesMsgFieldAST` 钉住）；任何 `upstream.Error` 构造点都必须把未截断原始报文填进 `Raw`。② 新增或改变一类「客户端可见产出」（如 `refusal`）或下游剥离规则（如思考回显剥离）时，必须按同一张清单逐项核对：`frameHasClientOutput`（首帧否决窗口）→ `continueReader.frame` 的 `deltaNonEmpty`/`tail` → 饥饿救援/续写判空（用有效正文而非原始累计）→ `decideNext`/`finishStream`（含 `pseudo` 伪流式分支与 `errSeen` 终态分支）→ `SynthesizeStream` → `Aggregate`/`EmptyCompletion`/`restoreAggregateMessage` → `messages`/`responses` 流式与非流式回程（`message` 快照到适配器已是增量，禁跨片 `strings.Contains` 去重）；并始终维持「error 是最后一条数据帧、终态恰好一次、`[DONE]` 恰好一次」。③ 非幂等创建外部资产的自动任务动作必须在 `autoAction` 标 `NonIdempotent: true` 跳过外层 429 整段重跑；不得在上层未确认达标的轮询失败路径主动 `cancel` 已提交计费任务（miora 轮询非提交路径失败一律 `Submitted:true`）。
- **会话粘性键快路径/整树同源与 `_session_` 分层纪律（12-31 批次② 新增）**：`explicitSessionKey`（`jsonscan` 快路径）与 `extractKeyExplicitFromMap`（整树 map）的键优先级与 `NestedKeys`/`Top` 字段必须逐项同源，特别是 `metadata` 里 `user_id` 与 `session_id`/`thread_id` 同时存在时不能被 `hasUser` 提前返回 `` 截掉；纯 `user_id`/`user`（无合法 `_session_<seg>` 段）维持 anti-monopoly 不粘死，出站 `X-Conversation-ID` 原值透传与 `ids.go` `ResolveConversationID` 契约不随粘性键改动。改 `reasoning_effort` 归一化/关思考翻译时，测试必须在非空 `efforts` 模型档位表下进行（防空缓存让 `normalizeReasoningEffort` 首行早退掩盖 `no_think` 被覆盖）。
- **任何「规则/要求」新增后，必须确认有代码消费它**：写进 `AutoBot.yml` 硬禁项、`AGENTS.md` 或 README 的约束如果没有执行端（CI 检查、代码断言、测试钉住），只是文档不是防线（同族：AutoBot 禁区扫描曾扫错段落、检查口径三方失配）。

- **11140 就地停手与原始报文判据纪律（12-31 新增）**：任何新增的「失败换号循环」（chat、出图、出视频、miora、检索、语音、向量、3D、抓取、托管工具）在 `applyErrorPolicy` 之后必须接 `if h.noteRestriction(a, ue.Kind, ue.RawBody()) { 停手不换号 }`；传给它的 body 必须是**未截断原始报文**（`ue.RawBody()`），绝不传格式化/截断后的 `ue.Msg`（缺 JSON `code` 或被截断会让 `code+文案` 双判据漏判）。`noteRestriction` 返回 true 的「命中即停手」永远不受 `restriction_hold_enabled` 开关控制（开关只控域级暂停），域暂停一旦触发靠池内 `SetRealmHold` 在所有端点选号处统一拦截（严禁二次调用 `SetRealmHold` 覆盖回调；`NewHandler` 已接线）。媒体请求发上游前须 `Pool.Acquire` 并在闭包 `defer Pool.Release` 配对（异步视频只覆盖提交阶段，不占轮询期），抢不到名额退回预估积分并按 `busyWaitCap` 预算 50ms 退避，不拉黑账号也不把纯名额失败误报成 503 `no_account` / 400 模型不可用（回 429 `pool_busy` + `Retry-After`）。
- **「探活/探测」结果诚实性纪律（12-31 新增）**：非业务端点（如余额查询）返回 200 只能证明该端点可用，**不能作为「chat/媒体业务封禁已解除」的证据**（上游 11140 在余额侧可能不体现）。凡是给用户返回「已解封 / 可用」结论的探活，必须用真实业务链路的最小只读/微成本请求确认；未确认时返回明确中间态（如 `billing_ok`）并由 `advice` 同源文案说明，`probe_ban?deep=1` 是唯一给 `lifted` 的业务探活入口且只读不改池状态。
- **完整快照 `message` 与非流式 `delta` 区分纪律（12-31 新增）**：上游在流里发 `choices[].message` 是**完整快照**而非增量分片。`Aggregate` 必须按字段非空**覆盖**快照基准（不可用单一 `gotAnyContent` 一刀切丢 `message.tool_calls`，也不能对快照做 append 拼出翻倍 reasoning/arguments），同帧已有 `delta` 时优先 `delta`；`StreamHint` 流式出口在脱敏还原与工具名归一**之前**用 `messageDeltaState` 把快照**差分**成增量 `delta`（前缀只发后缀、非前缀发本帧全文），让后续 `stripToolCallNames` / `normalizeStreamToolCallIDs` / `rst` 对快照与增量帧统一生效，出口 `object` 恒为 `chat.completion.chunk`。

## 账号风控语义（冷却 / 熔断 / 降权 / 禁用四层）

改任何「账号被罚多久 / 能不能自愈」的逻辑前先读这一节，权威实现是 `internal/pool/transition.go`（文件头有迁移矩阵，**禁止在其他文件散写 `disabled` / `until` / `modelCooldowns` / `breakerUntil` 四个字段**）。

四个维度正交，按错误形态分派，**不是统一的「要么限时冷却要么永久封禁」**：

| 维度 | 触发 | 时长 | 自愈 |
|---|---|---|---|
| 账号级冷却 `until/coolKind` | 429 / 404 / 余额耗尽 | 固定或指数退避，封顶 `soft_rate_max`（默认 2h） | ✅ 到期 |
| 熔断 `breakerUntil` | 连续 5xx 达 `breaker_threshold`（默认 3） | 30min 起指数退避至 6h | ✅ 到期 + `NoteSuccess` |
| 连败降权 `degradeUntil` | 「原因不明」失败连续 5 次 | 固定 10min | ✅ 到期 |
| **禁用 `disabled`** | 见下 | **无限期** | ❌ **必须人工 revive** |

**11140 一个 code 承载四类方向相反的错误，靠 code + 文案双判据区分（`internal/upstream/restrict.go`）**：

- `request illegal` + code **11-128**（渠道校验）→ **软冷却**。请求级、可自愈，实测换模型换头不改结果、同号在别的客户端可用；禁用会误杀好号。
- `request illegal` + code **11140**（auth_forbidden）→ **硬禁用** `Disable`。
- 「账号存在异常行为，已被限制使用」/ `unusual activity` → **硬禁用** + 触发连坐保护。
- 限流文案（含 6004 重置墙钟）→ 软冷却到重置时刻（截断到 2h 上限）。

只按 code 判会把限流转成账号终态；只按「已被限制」这类泛化措辞判会把模型级限制误当设备级扫荡。**新增错误分支时必须确认 code 与文案两个条件都成立。**

**风控连坐保护**（`internal/server/restrict.go`）：11140 判在上游的设备/出口上而不是单账号上，所以命中后**就地停手不换号**，并在同域窗口内多账号被限时暂停该域派发。**12-31 起 `noteRestriction` 覆盖所有换号循环**（chat 三处 + legacy `images()`/`imageGenerate()`/`videos()` + miora `executeMioraImage`/`videosMiora` 提交被拒 + `search`/`searchtool` 探测与检索/`fetch`/`audio` TTS/ASR/`embeddings`/`three_d`）——此前只在 chat 调用导致出图/出视频一个请求连换 3 个号全送进 11140、且 `h.restrict` 计不上数永不触发域暂停（上游 issue #467 / PR #468 同缺陷）；媒体 HTTP 入口与循环同时经 `restrictionHoldHTTP` 透出 `503 account_restricted_hold` + `Retry-After`（池内 `SetRealmHold` 接线已收进 `NewHandler`）。阈值随池子规模缩放（`max(2, 本域可用号数/10)`），暂停从 30 秒起指数退避、封顶 `min(10min, upstream.restriction_hold_seconds)`，平静 30 分钟清零。**固定阈值 2 曾导致 340 个号的池上 0.6% 账号出事让 100% 请求失败（4,036 条 503），不要退回固定常量。**

**401 失效潮保护**（`internal/server/hold401.go`）：token 被确认作废后，本域**首个死号即暂停该域派发 1 小时**（其余号一个都不再消费——轮转只会把整池一个个送进 401、各自累计 session dead 直至全禁）。12-30 起「确认作废」统一收进同一道 `hold401`（不建平行域闸、绝不二次调 `pool.SetRealmHold` 覆盖回调）：① 网关 401 / 12153 经 `VerifySessionByRefresh` 求证判死（`VerifyDead`）；② 12153 明确吊销铁证 **`revoked` / `refresh_token_expired` / `refresh token expired`** 直禁（裸 `invalid_grant` **不算铁证**，仍走 `VerifySessionByRefresh` 求证，PR #277 教训）；③ 预刷新 `RefreshTokenIfNeeded` 直接 `ErrSessionDead` 且 AT 不可用（`!SessionDeadButUsable`）直禁。命中铁证或判死且触发 `hold401` 时**当前请求立即停手不换号**（`applyErrorPolicy` 后查 `h.hold401.remaining` break，末端统一回 `503 realm_auth_hold` + `Retry-After`）。暂停到期后、平静窗口（`hold401Calm`，1 小时）内**另一个号**也确认作废 → 翻倍（1h → 2h → 4h 封顶）；同一个号反复命中不重复触发；本域可用号 ≤1 不触发；距上次暂停结束超过 `hold401Calm` 无新号确认作废 → 计数清零。

两道闸都经 `pool.SetRealmHold` 在**选号处**统一拦截（`pick` / `PickByUIDForModel`），所有端点（chat / images / search / fetch / videos / 3D / embeddings）与粘性路径天然全覆盖；命中时该域请求快速失败（`503 realm_auth_hold` / `account_restricted_hold` + `Retry-After`）。生效中的暂停经 `GET /status` 的 `holds`、`GET /panel/api/overview` 的 `holds` 透出，面板「派发暂停」卡片可**手动恢复派发**（`POST /panel/api/holds/release`，只清网关侧暂停、不动账号状态）。

**两道闸各有独立开关，默认都开启**（`upstream.auth_hold_enabled` / `upstream.restriction_hold_enabled`，`*bool`，JSON 缺键 = 开启）；11140 的暂停时长 `upstream.restriction_hold_seconds` 也可在面板「上游与高级」里改。三者保存后**热生效**（`Handler.SetHolds`，原子读，不进重启清单）。关掉 11140 连坐只关「暂停整域派发」——**命中即停手始终生效**（那是止损，不是暂停）。暂停状态本身不持久化，重启清零（与 11140 一致）。

**自动 vs 人工恢复的边界**：冷却/熔断/降权靠到期；12153 会话失效需连续 3 次才禁用（中间任何一次 refresh 成功即 `ClearSessionDead` 清零，防误杀）；余额耗尽只解冻 `CoolHard` 到次日 04:00 等签到，**不碰**软限流与模型级冷却（余额恢复不是限流解除的证据）。`disabled` 只能 `POST /panel/api/accounts/{uid}/revive` 或重新登录。

**封禁探活用 `POST /panel/api/accounts/{uid}/probe_ban`**（只读、不改池状态、不自动 revive）：反复 revive 去试会立刻再撞 11140 加重判定。**12-31 起改为两级诚实口径（上游 #467 实测推翻「11140 在余额查询原样返回」的旧假设）**：① 默认轻量探测只查余额接口——余额 200 只说明登录态/余额接口正常，**不能证明 11140 业务封禁已解除**（实测余额 200 的号 revive 后 chat 2 秒内全部再 11140），故返回 `verdict=billing_ok` 并在 `advice` 明确说明，面板提示后可经用户 `confirm` 确认再调 `?deep=1`；② `?deep=1` 发一次最小业务探活（生产 `ChatStreamContext` 出站头、`max_tokens=1`、读到首块流数据即关闭、25s 超时、不改池状态）：业务探活正常出流才给 `verdict=lifted`（可以解冻），命中 `IsAccountRestriction` 判 `still_banned`，401 走 `VerifySessionByRefresh` 求证分 `blocked`/`session_dead`，限流/超时/其它异常一律 `inconclusive`（绝不拿非解封证据冒充已解封）。面板文案优先展示后端 `advice`（判据同源）。

## 面板与引擎判据同源

本项目近期多次踩「判定逻辑两处各写一份、悄悄漂移」的坑，凡是「某账号该不该签到 / 某模型会不会降级 / 某路由要不要鉴权」这类判据：

- 判定函数只允许有一份实现（Go 侧），面板 UI 展示必须调同一份或显式注明镜像关系，禁止前端/模板里再写一份平行逻辑。
- 改判据时把 UI 展示、配置示例、文档当检查清单逐项过（同族踩坑 1/3/4）。
- 账号类型分支（个人版 / 企业版 / API Key）改动后，三种账号的签到与成长任务行为都要各自核一遍。
- **「判活 / 兜底 / 豁免」禁止单一证据、禁默认项当豁免键**：判代理可用要回落（踩坑 5），判路由受保护用默认拒绝（踩坑 4），判任务该不该跑用显式快照/已完成态（踩坑 6）——不要拿「默认值 / 文件存在 / 单一内存标志」当依据。
- **「AI 自估 + 引擎核验」双口径的指标，必须在 prompt / 配置里写明引擎的确切算法**：否则两边永远对不上账（如成长任务进度、签到次数、降级档位的统计口径）。
- **「以模板/上游为准」的判据必须用相对比，不能用绝对常量**：先去模板/上游真实值里数一遍，别把「我以为应该是 X」写成硬编码常量——绝对常量式判据在真模板面前必然两边都错（同族：面板降级标注按域命中、锁池表「已路由至」标注）。
- **「某文档/状态是否达到某语境」必须用「段级 + 相对源版的增量」，不能用全文词频或绝对阈值**：全文词频会被合法提及拉高，绝对阈值两边都会错（同族：AutoBot 差异报告的质量判定）。

### 自查手法（可机检）

- 改判据 / 配置后：`grep` 该常量/函数名，确认 UI、引擎、示例配置、文档四处同一口径。
- 同语义断言用「逐处 × 逐分支」，禁止 `any(...)` 式只证明「某处有」。
- 新增「默认拒绝 / 兜底回落」路径后，先写失败态测试再写正常态。
- **新增「某条件豁免」时先确认该条件在默认状态下是否为真**：默认项做豁免键等于没有豁免（同族踩坑 4）。
- **新增阶段/步骤时，把所有「白名单点」当检查清单逐项过**：`Phase` 枚举 → 步骤表 → prompt builder → 引擎分发 → `check_init` 输入校验 → 分类整理豁免 → 前端选项 → 依赖链 → 输出文件名常量——漏任何一处都会表现为「阶段选了但没反应」（同族：新增签到类型或成长任务阶段时）。
- **「公共片段注入」与「同一 builder 双分支」必须逐项对齐**：漏一处不会报错，只会静默失守（同族：prompt 片段在 direct / omc 两种模式下的注入列表逐行比对）。

## AutoBot 协作规则

AutoBot（`scripts/autobot.py` + `AutoBot.yml` + `.github/workflows/autobot.yml`）是本仓的「读同类上游仓库 → 写差异报告 → 自动实现并开 PR」流水线，处于开发阶段。改动它时注意：

- **对上游只读**（见「上游边界（红线）」）；产物只能是在本仓开的 PR。
- 失败判定要保守：有产物才算成功，日志里出现 429 不重放整轮；implement 收到零份报告必须判红，不许假绿。
- 禁改路径（硬禁清单）要提前告诉 agent；patch 打不上时保留原文，不静默吞。
- 仓库识别用分支名等稳定信号，不要依赖会变的目标文本（标题正则曾失效）。
- 它应读自己的历史 PR（改了哪些文件、人关的理由），避免反复提同一件事；「不做清单」（如多密钥、按人计量）要真的生效。

## 版本发布

不跟上游 `1.x`。发版是打时间标签并推送，工作流看到 `v*` 才创建 Release。

> **发版两条铁律速查（本仓发 Release 必守，缺一都不算发完）**
>
> 1. **命名参考上游 releases 命名规则**：命名先对照直接上游 [`misakano7545/workbuddy2api-panel` 的 Releases](https://github.com/misakano7545/workbuddy2api-panel/releases) 现行格式（真实实例：`v2026.12.28.2309`、`v2026.12.27.2326`、`v2026.12.25.2259`）——即 **`v<上海日期>.<上海时分>`**（月/日/时不补零、分两位、不带秒），**标签名 = Release 标题**（`v2026.12.28.2309`），**绝不打 `v1.x` 标签**。
> 2. **每次 Release 都要有 history 正文，写清楚每一次 releases 具体做了什么**：正文必须有人能读懂的改动说明（新增/修复了什么功能、合入上游哪个版本/提交、吸收了哪些参考仓能力、关键验证结论），**不允许空 body，也不允许只有一行 `Full Changelog` 链接**；发布后必须用 `gh release view "v$VERSION" --json tagName,name,body` 回读核对非空且有改动条目。

> **两条硬性铁律（缺一都不算发完）**：① **发 Release 的命名必须参考上游的 releases 命名规则**（`v<上海日期>.<上海时分>` 不补零，Release 标题与标签同名）；② **发 Release 必须有 history 正文，写清楚每一次 Release 具体做了什么**（改了哪些功能/修复、合入哪个上游版本、吸收了哪些参考仓能力、验证结论），绝不允许空 body 或只有一行 `Full Changelog` 链接。

### 命名规则（参考上游 releases）

**发 Release 的命名必须参考上游的 releases 命名规则**（直接上游 `misakano7545/workbuddy2api-panel` 的 releases；上游实例：`v2026.12.19.1002`、`v2026.12.16.1225`、`v2026.12.6.750`），且**每次 Release 都要有 history 正文写清楚这次发版做了什么**（见下节「发布历史」；空 body 不允许）：

- 格式 `v<上海日期>.<上海时分>`，日期与时间均不补零：`2026.9.26` 是日期（月、日不补零），`711` 是 7:11（时不补零、分两位、不带秒）
- **Release 标题与标签同名**（`--title "v${VERSION}"`，不另起中文标题）
- 标签、Release、二进制用同一个号；二进制里不带 `v`，面板会自己加
- 不要打 `v1.x` 标签，也不要手改 `appVersion`
- 只有 `v*` 标签触发 release；`workflow_dispatch` 只构建 artifact，不隐式建标签

### 发布历史（Release body 必须写清每次做了什么）

**每次 Release 都必须有 history 正文**，写清楚这次发版包含什么——不能留空 body，也不能只有一行链接。

> **反面教材（上游实测踩坑，2026-12-30 实时复核）**：上游近期多个 Release（含截至 12-30 最新发布的 `v2026.12.28.2309`，以及 `v2026.12.27.2326`、`v2026.12.25.2259`、更早的 `v2026.12.6.812` / `v2026.12.4.1721`）body **只有一行 `**Full Changelog**: ...` 链接，没有任何改动条目**（2026-12-30 调 GitHub Releases API 实测近 10 个标签 `v2026.12.28.2309` 至 `v2026.12.4.1721`：**5 个**（`v2026.12.28.2309` / `v2026.12.27.2326` / `v2026.12.25.2259` / `v2026.12.6.812` / `v2026.12.4.1721`）body 均只有 1 行 Full Changelog 链接、零改动条目，其余 5 个有 `What's Changed` 项目符号条目；10 个标签的命名全部符合 `v<上海日期>.<上海时分>` 不补零形态，与本节命名规则一致）。原因是 `--generate-notes` 按「上一标签以来合入的 PR」生成条目——若区间内全是直接 push 的提交（没有 PR），GitHub 就只吐一行 Full Changelog。本仓工作流 `binaries.yml` 已在 `gh release create --generate-notes` 后加了兜底：**正文没有项目符号改动条目时，自动用 `<上一标签>..<当前标签>` 的 `git log` 补写中文 `## 本次发版包含` 正文并回读核对**，所以这条规则在本仓有 CI 执行端，不是靠口头约定。

上游两种参考形态都可以接受（本仓发版统一走工作流兜底 + 视需要人工润色）：

1. **自动生成（有 PR 条目时默认即合格）**：工作流 `gh release create "v${VERSION}" dist/*.zip --title "v${VERSION}" --generate-notes` 生成
   - `## What's Changed` + 逐条 `* <提交/PR 标题> by @<作者> in <PR 链接>`
   - 可选 `## New Contributors`
   - 结尾 `**Full Changelog**: https://github.com/<owner>/<repo>/compare/<上一标签>...<当前标签>`
   - 发布前确认上一标签以来确实有提交（`git log --oneline <上一标签>..HEAD`），否则说明这是误发/重发
2. **手写中文 history（推荐每次发版都补写，哪怕已有自动 PR 条目也建议人工汇总成一段「这次做了什么」的总览，上游 `v2026.11.29.1052` 也是中文条目）**：`## 本次发版包含`，按 `### 新增` / `### 修复` / `### 验证` 分节，逐条写清改动点、涉及模块与验证方式（若本次含上游合并，写明合到上游哪个提交、吸收了哪些参考仓能力、跑过哪些测试）。补写/改写用：
   ```bash
   gh release edit "v$VERSION" --title "v$VERSION" --notes-file release-notes.md
   # 回读核对非空且有改动条目（不许只改不验）：
   gh release view "v$VERSION" --json tagName,name,body
   ```
   新建时也可以 `--notes-file` 替代 `--generate-notes`（两者都行，但正文必须含具体改动条目）。

**每次发版后必做的核对清单**（缺一项都不算发完）：
- 标签与 Release 标题严格相同，格式为 `v<上海日期>.<上海时分>`（不补零），未打 `v1.x`；
- `gh release view "v$VERSION" --json body` 回读 body **非空且至少含一条改动说明**，不能只有 `**Full Changelog**` 链接；
- 若用中文 history，正文写清本次合入了哪些上游提交 / 本仓自有功能与修复、关键验证结论。
- 本规则「命名参考上游 releases」+「每次 Release 必须有 history」+「每次 commit 写详细 body」三者由 `cmd/server/agents_rules_test.go`、`cmd/server/release_workflow_test.go`（含假 `gh` + 真实临时 git 仓的行为测试 `TestReleaseHistoryFallbackScriptBehaviors`）钉住；**每次 commit 写详细中文标题与正文也是 Release history 可读的前提**（CI 兜底逐条取自 commit 标题）。

### 打标签

```bash
# 注意：本机（Windows / git-bash）没有 tzdata，`TZ=Asia/Shanghai date` 会**静默回落 UTC**，
# 打出来的标签整整早 8 小时。用显式加 8 小时，兼容有无 tzdata 两种环境：
VERSION=$(TZ=Asia/Shanghai date +%Y.%-m.%-d.%-H%M)
[ "$(TZ=UTC date +%H)" = "$(TZ=Asia/Shanghai date +%H)" ] && VERSION=$(date -u -d '+8 hours' +%Y.%-m.%-d.%-H%M)
git tag "v$VERSION"
git push origin "v$VERSION"
```

本地构建不注入，面板显示 `dev`。同一分钟再发才会撞号。

## 用户偏好

- 中文交流；文档、注释、PR 正文用简体中文（AutoBot 的 PR 按「人和人说话」的方式写）。
- 对「界面显示与实际执行不一致」零容忍：判定口径改动必须 UI 与后端同步（踩坑 1/3）。
- 重视「先理解全流程再动手」：网关链路长、状态多（账号池轮转 / 熔断冷却 / 会话粘性 / 定时任务交织），改任何一环前先追完整条链路的所有调用方。
- 对「静默失败 / 假绿 / 默认放行」零容忍：失败要显式、成功要按产物判、入口要默认拒绝（踩坑 2/4/8）。
- 对「阈值/口径」类规则接受三方契约：代码判定、面板提示、README 描述必须一致（如字数上限、降级阈值、签到间隔），任何一方漂移都会导致「AI 说达标、引擎说超标、台账说没这回事」的分裂。
- 对「并发 / 多任务 / 长任务」保持敬畏：账号池并发、定时任务并发、AutoBot 多路并发都要考虑「共享吞吐下的耗时放大」与「状态污染」；长任务监控要脱离会话（Bash 的 `run_in_background` 只有 2h 上限，靠不住）。
