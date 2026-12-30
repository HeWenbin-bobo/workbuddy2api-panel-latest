# 接入 miora 生图新平台的优缺点分析与具体修改方案（讨论稿）

> **实施状态（2026-12-30）**：用户已拍板 **方案 A（图像 + miora 视频一起接入，默认跟随上游 `capabilities.default_model`）**，代码已在分支 `docs/miora-integration-discussion` 落地。本文件保留当时的方案对比与 7 项方案审阅记录供追溯；**落地后的真实实现口径以下方「0. 实施结果与落地差异」和代码/README 为准**（个别章节中早期设想的默认值/回退细节若与实施结果节冲突，以实施结果节为准）。
>
> ### 0. 实施结果与落地差异（最终实现口径）
> - **落地文件**：
>   - 上游协议层：`internal/upstream/miora.go`（`capabilities` 解析与按 uid 60s 缓存/失败 15s 退避单飞、`mioraDo` 与错误映射 `mioraErrKind`、`mioraPutBytes` 预签名上传）、`internal/upstream/miora_media.go`（尺寸规划 `PlanMioraImageSize` / `BuildMioraImagePlan` / `BuildMioraVideoPlan`、媒体上传与魔数嗅探 `MioraUploadMedia`、SSRF 安全下载 `downloadMioraRefURL`、提交/批量查询/取消/`MioraPollTask` 轮询状态机）、`internal/upstream/miora_exec.go`（单账号执行 `RunMioraImage`、`MioraImageOpenAIBody`、`MioraVideoSubmitOnce`、`MioraQueryVideoTask`）；HTTP 统一出口 `internal/upstream/proxy.go` 的 `doMioraHTTP`（与 `c.do` 同走 `clientFor` 凭据隔离池与 `ProxyPool.Do`，`Timeout:0` 由 ctx 控制、禁跟随 3xx）。
>   - 网关与台账层：`internal/server/miora_media.go`（热配置 `SetMioraMedia`、通道判定 `mioraImageRoute` / `mioraVideoRoute`、图像 miora 执行循环 `executeMioraImage`）、`internal/server/miora_video.go`（视频 miora 提交循环 `videosMiora`）；`images.go`（`images()` 与 `imageGenerate()` 双入口接入）、`videos.go`（台账 `owner.Miora` / `NextPollMs` 字段、`queryVideoTask` 按 miora 分流到 `batch-get`、`awaitVideo` 按 `next_poll_after_ms` 动态轮询、`recordVideoUsage`/`videoTaskPayload` 支持 `HasCredit`）、`videos_probe.go`（重启后 `mmt_` 前缀未知任务按 miora `batch-get` 有界探测收养）、`watermark.go`（`watermarkHostSuffixes` 精确加 `".cos.tj-global.qq.com"`）。
>   - 配置四段 + 面板：`upstream.miora_media_enabled`（`*bool` 默认 `true`）、`miora_default_image_model`（`""`）、`miora_default_video_model`（`""`）、`miora_image_timeout_seconds`（`180`，0..600），全部热生效不进 `restartRequiredFields`，`config.example.json` + `config_example_test.go` + 面板 `CFG_MAP` 与 4 个控件齐全；面板模型页对 `image_generation` / `video_generation` 行隐藏对话探针「测」按钮。
> - **与早期讨论稿的主要差异（按工程稳健性与兼容性收敛）**：
>   1. **显式点名 legacy 模型名一律保持 legacy**（如 `cn:hunyuan-image-alpha`、`global:hy-image-3.5`、`cn:minimax-video-h3`、`cn:kling-video-v3`），保留已验证便宜路径与存量契约；只有未传 `model`（缺省）或显式点 miora 目录模型（或用 `miora:<模型名>` 前缀强制）才走 miora。
>   2. **缺省模型在各账号粒度解析 `default_model`**（选到哪个账号就用它 `capabilities` 的 `default_model` 或配置覆盖，并逐账号核对目录是否包含该模型，不含则跳过换号且不罚号）；只有**全程没有向 `/miora/v1/tasks` 发起过任何提交**（目录拉不到/目录不含默认模型/mask 或白名单兜底）才允许回退 legacy；一旦向 `/tasks` 提交过（哪怕 429/402/401/403 耗尽重试）也绝不回退 legacy 换高价旧模型，如实透传最后错误；拿到 `task_id` 或提交结果不确定后**绝不换号重提、绝不回退**。
>   3. **`actual_credit="0"` 如实记入账**：新增 `RecordImageChargeObserved`（保留原 `RecordImageCharge` 对 `credit<=0` 不入账的旧契约与测试不变）与 `VideoTaskState.HasCredit` / `recordImageUsage(..., observedCredit)`，让 0 积分模型在 `usage.credit`、流水 `hasCredit` 与分档实扣均价里都如实显示 `0`。
>   4. **视频 miora `params` 按 `codebuddy2api` 生产实现核对**：`params.type` 取 `text` / `frames` / `reference`（不是 `image_to_video`），首尾帧参数名是 `first_frame` / `last_frame`（值为 `{"file_key":...}`），工具名为 `text_to_image` / `edit_image`。
>   5. **视频缺省仍为异步秒回 `task_id`**（`wait=true` 才同步等出片），miora 模型同样走原有 `videoLedger` 台账、单飞、终态缓存与「已记账」防重复扣费标记；台账未命中且 ID 以 `mmt_` 开头时走 miora `batch-get` 有界探测。
> - **验证与未验证项边界（诚实声明）**：已完成单测、7 项基线 GREEN→变异必红验证、`-race` 核心包、全量 `go test`、真实二进制 + mock 上游的 Playwright 真浏览器 E2E（连续两轮 21/21 PASS，覆盖 UI 保存热生效链路与 `/v1/models` 联动）。**本机没有真实国际版账号凭据，未在本机直接对腾讯线上 miora 端点重新发起扣费任务**；协议报文与默认值依据 2026-12-30 在真实国际版账号池上完成的只读与小额实测回执编写。部署到装有真实账号的环境后，建议先用未传 `model` 的 `/v1/images/generations` 小额核对一次缺省路由与实扣对账，以及一次 `wait:true` 视频出片。

> 分支：`docs/miora-integration-discussion`（仅讨论与方案评审，不实施业务代码改动）。
> 调研依据：本仓当前 `main`（`abd0c71`）源码逐行核对 + 4 个独立外部项目的真实 miora 实现交叉对照 + **2026-12-30 在 298 个国际版真实账号池上的真机小额实测校准报告**（覆盖 `hy-image-3.5-official` 同步付费图、`gpt-image-2.6-sunburst-f` 0 积分图、`pixverse-video-v7-f` 限免视频、`minimax-h3` 付费视频四项端到端实测与余额差对账）。

---

## 1. 一句话结论（先说判断）

**值得接，但不要一刀切替换，做成「CN 与国际版双通道并存 + 默认切到 miora 的 `hy-image-3.5` + 旧 `/v2/images` 保留回退 + 独立开关」最划算（miora 并非 CN 独占，国际版同样支持，且国际版 miora 模型库更宽）。**

理由浓缩成三点：

1. **有真实用户收益，且不是伪需求**：miora 是官方桌面端 5.13.2 内置的现行生图通道，直接解决了三个本仓已存在的痛点——① 旧 `hunyuan-image-alpha` **强制带「AI生成 WORKBUDDY」右下角水印**（上游服务端落盘后处理，`LogoAdd: 0` 参数实测无效，已有第三方 issue 验证）；② 旧通道 `hy-image-3.5` 在本仓被写死只能走 `global`（0.27 积分档是 global 的模型，CN 想调新模型完全调不到）；③ 社区真机实测 miora 默认模型 `cn:hy-image-3.5` 出 2K 图**无水印且实扣约 2.18 积分/张**，比旧 `alpha` 的 **5.71~7.26 积分/张**便宜一半以上。
2. **生态共识已经形成，不是单一插件的私货**：至少 4 个互不相干的网关/插件已上线该接口，且默认模型都收敛到了 `hy-image-3.5`、旧 `/v2/images` 保留兼容。其中 `maiphucgiang/codebuddy2api` 已明确覆盖 **CN 与国际版全部 4 种产品档案**（`cn-cli`/`cn-work`/`intl-cli`/`intl-work`）的 miora 能力任务接口。协议主干（capabilities → uploads → tasks → batch-get）已经稳定。
3. **主要代价集中在「异步任务状态机 + 尺寸/参考图适配」的边界正确性，而不是主流程代码量**：如果照搬 OpenAI 同步响应式的写法（拿到请求打一发 HTTP 等结果），会在「轮询阶段失败换号重发导致二次扣费」「默认尺寸 1024×1024 被最小像素约束拒绝」「蒙版 `mask` 与新接口不兼容」三处踩大坑。把这些约束在方案里提前钉死，风险可控。

---

## 2. miora 协议到底是什么（与旧接口对比）

### 2.1 链路与报文形态

| 步骤 | 方法 / 路径（拼在 `chatBase` 后） | 请求要点 | 响应要点 |
|---|---|---|---|
| 1. 能力目录（只读） | `GET {chatBase}/miora/v1/capabilities` | 与现有业务请求同身份头（Bearer、`X-User-Id`、`X-Domain`、`X-Client-*`） | `data.capabilities[]` 中找 `key == "image.generate"`（也兼容 `data.models` 包裹、`capabilities` 为 map 等形态），内层有 `default_model` 与 `models[]` |
| 2a. 参考图元数据（仅改图） | `POST {chatBase}/miora/v1/uploads` | body：`{"mime_type":"image/png","bytes":<字节数>,"sha256":"<hex>"}`；只收 `png`/`jpeg`/`webp` | 返回 `file_key`、`reused`（秒传标志）、`upload:{url,method,headers}`（预签名 COS 直传地址） |
| 2b. 直传图片字节（仅未命中秒传） | `upload.method` 请求 `upload.url`（通常 PUT） | **body 为原始图片字节，请求头只用 `upload.headers`**——**绝不能带网关的 `Authorization: Bearer` 业务头**（预签名 URL 自带鉴权，多带 Bearer 会签名校验失败或泄露凭据） | HTTP 2xx 即成功；之后把 `file_key` 放进任务 `params.references` |
| 3. 提交任务 | `POST {chatBase}/miora/v1/tasks` | **必须带 `Idempotency-Key: image-<hex>` 头**；body：`{"capability":"image.generate","model":"<裸模型>","params":{...}}` | `data`（或 `data.task`）含 `task_id`、`status`；拿到非空 `task_id` 即视为**已提交（`submitted=true`）** |
| 4. 轮询结果 | `POST {chatBase}/miora/v1/tasks/batch-get` | body：`{"task_ids":["<task_id>"]}`；间隔取响应 `next_poll_after_ms` 夹到 `[50ms, 10000ms]`，缺省 2000ms | `data.tasks[]`（兼容 `data` 直接为数组）；`status` 小写后终态为 `succeeded` / `failed` / `cancelled` / `canceled`；图片 URL 在 `artifacts[]` 里找 `kind=="image"` 或 `mime_type` 以 `image/` 开头的项（排除 `expired==true`）；**实扣积分在 `billing.actual_credit`（兼容 `actualCredit`/`credit`），不在 `usage.credit`** |
| 5. 取消任务 | `POST {chatBase}/miora/v1/tasks/{task_id}/cancel` | 独立 5s 超时，body `{}`，尽力而为 | 失败只记日志，不覆盖原本的错误原因 |

`params` 核心字段：

- `prompt`：必填提示词；
- `size`（`"2048x2048"`）与 `resolution` / `aspect_ratio`（如 `"2K"` / `"16:9"`）**互斥，二选一**——给了 `resolution` 或 `aspect_ratio` 就绝不写 `size`；
- `references`：`[{"file_key":"fk_xxx"}]`（改图用；为空数组时**省略该键**，不要发空数组）；
- `footnote`：水印控制参数，**只在值为非空字符串时传**（例如关闭水印传 `"0"`；`enable` 值通常是 `""`，表示默认带水印即不传）。

### 2.2 模型与能力（早期 CN 社区参考，非最新真机下发——最新实测以 2.4 节为准）

| 模型 ID | 实测可用档位 / 约束 | 参考图上限 | 水印特性 |
|---|---|---|---|
| `hy-image-3.5`（miora 默认） | **只支持 2K**（`sizeConstraint.minPixels = 3,686,400`，传 `1024x1024` 必被拒）；`aspectRatioSizes` 给换算表 | 5 张 | `supportsWatermark: false`（**原生无水印**），CN 早期单台机器实测约 **2.18 credit/张**（注意：国际版 `hy-image-3.5-official` 2K 实测为 **4.06 积分/张**，价格因模型 ID/区域不同而不同，以实际回执 `actual_credit` 为准） |
| `hy-image-3.5-preview` | `1K` / `1.5K` / `2K` | 10 张 | `watermarkFootnoteValues: {"enable":"","disable":"0"}`，可传 `footnote:"0"` 关水印 |
| `minimax-image-h3` / `-highspeed` | `1K` / `2K` / `4K` | 16 张 | `supportsWatermark: false`（原生无水印） |
| `kling-image-v4` | `2K` / `4K` / `8K` | 10 张 | `supportsWatermark: false`（原生无水印） |

### 2.3 两个易混淆的「miora」不要混为一谈

调研中发现 `Ianzhyh/workbuddy-to-dsh` 文档里还有另一套同名链路：先 `POST /v2/api-keys` 换 15 分钟临时 key，再请求 `https://public.miora.qq.com/api/ai/workbuddy-proxy/image/generate/submit`。那是官方 CLI 内 `miora-mcp` 走临时密钥的另一条外部通道，**且该仓文档自述两次真机提交均同步失败、尚未真机成功出图**。

本方案明确只接 **`{chatBase}/miora/v1` 第一方接口**（与 `/v2/chat/completions` 同一个域、直接用账号 OAuth `Bearer` token，无需换临时 key、无跨第三方域名鉴权），这与 dsh-connect、codebuddy2api、Agent2API 已上线跑通的口径一致。

### 2.4 国际版（WorkBuddy AI）miora 真机实测报告（2026-12-30 真账号池实测，最高优先级）

> **本节结论全部来自真机跑通任务 + 查官方余额对账，比社区静态表/转述更权威。此前社区静态表（`codebuddy2api` `STATIC_IMAGE_MODEL_CAPABILITIES`）里的部分模型名（如 `hy-image-3.5-f`、`midjourney-v7`）在真机国际版 `capabilities` 实时下发里并不在列——证明 `capabilities` 接口是动态下发的，静态表只能兜底，实现必须实时读 `capabilities`。**

#### 1. 账号权限与目录形态
- 在 5 个健康国际版账号（`www.codebuddy.ai` 与 `www.workbuddy.ai` 两种域名的号各若干，均走各自 `fixed` 海外代理）上只读 `GET /miora/v1/capabilities`：**5/5 全部 HTTP 200、`code:0`，无需任何白名单**。模型集合在两种域名间一致。
- 返回共 **5 个能力项**：`image.generate`、`video.generate`、`image.merge_layers`（图层合并）、`image.remove_background`（去背景）、`image.upscale`（放大）。每个能力项 `billing` 字段都是 `"modelhub"`（表示走 WorkBuddy 统一积分池，不在此接口返回价格）。
- **积分完全与 WorkBuddy 通用**：真机验证付费任务前后官方余额接口 `get-user-resource-summary` 的差值与任务回执 `billing.actual_credit` **分毫不差**（如 970.59 → 966.53，差 4.06，回执 `actual_credit="4.06"`）。
- `/v3/config` 与 miora 是两套目录：国际版 `/v3/config` 只下发 `kling-video-v3` 和 `hy-image-3.5` 各一个媒体模型（`credits` 字段为 null），miora 里丰富的模型完全在 `/v3/config` 之外。

#### 2. 国际版 `image.generate` 实测下发的 4 个模型

| model_id | 名称 | resolutions（默认） | 参考图上限 | 同步/异步（实测） | 实扣 / 备注 |
|---|---|---|---|---|---|
| **`hy-image-3.5-official`** | Hy Image3.5（**默认 `default_model`**） | `["2K"]`（2K） | 5 | **`supportsAsyncSubmit: false`**，但提交响应**同步带 `status:"succeeded"` + `artifacts` + `task_id`**（实测 16.03s 完成） | **实扣 4.06 积分**（2K 实测值，区别于社区其他机器测的 2.18 或免费档） |
| `nano-banana-3` | Nano Banana 3 | `["1K","2K","4K"]`（默认 1K） | 14 | `supportsAsyncSubmit: false` | 未单独测，能力目录在列 |
| `midjourney-v8.2` | Midjourney v8.2 | `["720P"]`（默认 720P） | 4 | 能力目录在列（注意它的分辨率档写的是 `720P` 不是 `1K`/`2K`！尺寸规划器必须直接读 `allowedResolutions`，不能假设只有 1K/2K） | 未单独测 |
| **`gpt-image-2.6-sunburst-f`** | GPT Image 2.6 Sunburst **Free** | `["1K","2K","4K"]`（默认 2K） | — | 提交同步成功（实测 61.38s 完成） | **`actual_credit="0"`，余额前后零变化（真 0 积分）**；`minPixels=655,360` 门槛低，`size:"1024x1024"` 直接可用（其 `convertExtraParametersToSize=false`，传 `size` 最稳） |

> **注意尺寸规划差异（真机新证据）**：
> - `hy-image-3.5-official` 实测传 `size:"2048x2048"` 成功；它有 `convertExtraParametersToSize:true`（传 `resolution:"2K"`+`aspect_ratio:"1:1"` 也会换算成 2048×2048），传 `size` 或 `resolution` 二选一都可以，但**二者绝不能同时传**。
> - `gpt-image-2.6-sunburst-f` 的 `convertExtraParametersToSize=false`，**应直接传 `size`**（如 `"1024x1024"`）而不是 `resolution`。所以尺寸规划器不能只靠静态硬编码规则，要优先看模型的 `sizeConstraint` / `allowedSizes` / `aspectRatioSizes` 或能力里的 `allowedResolutions` 与 `convertExtraParametersToSize` 字段，综合决策。
> - **水印 `footnote` 坑（实测 `params_schema` 原文）**：`"footnote": "...; omitted keeps it on; false, 0, off or no turns it off"` —— **不传 `footnote` 默认是开可见水印**！虽然实测 `hy-image-3.5-official` 的 `watermarkFootnoteValues` 是 `{"enable":"","disable":""}` 两个空串，网关如果有「无水印」诉求，应当检查模型 `supportsWatermark` 并允许显式传 `footnote`（布尔转字符串或 `"0"`），并在 README 如实说明「省略 `footnote` 上游默认保留水印，不要误以为 miora 一律无水印」。

#### 3. 国际版 `video.generate` 实测下发的 6 个模型（解开之前 MiniMax 视频疑问的最终答案！）

**之前我们查 MiniMax 视频争议的原因找到了**：
1. WorkBuddy 里**没有** `minimax-video-h4` 这个 ID；
2. 国际版**传统 `/v2/videos/generations`（`/v3/config` 目录）确实只有 `kling-video-v3` 一个视频模型**（本报告 5 个国际号 `/v3/config` 与网关 `/v1/models` 实测均确认 global 视频只有 `kling-video-v3`）；
3. 但在 **miora `video.generate`** 能力目录里，**国际版的默认视频模型就是 MiniMax H3，模型 ID 是 `minimax-h3`（不带 `-video-` 前缀！）**！

实测下发的 6 个 miora 视频模型：

| model_id | 名称 | resolutions（默认） | secondsRange（默认） | 实扣实测 |
|---|---|---|---|---|
| **`minimax-h3`** | MiniMax H3（**默认 `default_model`**） | `["768P","2K"]`（768P） | `4~15s`（默认 5s） | **768P / 4s 实测扣 40.64 积分**（约 10.16 积分/秒），异步跑完耗时 **107.28s**（`estimatedDurationSeconds` 写 500s 只是保守预估） |
| `wan-3.0` | 万相 3.0 | `["480P","720P","1080P"]`（720P） | `3~15s`（默认 5s） | 未测，目录在列 |
| `custom-model-happywan` | HappyWan | `["480P","720P","1080P"]`（720P） | `2~45s`（默认 5s） | 未测，目录在列 |
| `custom-model-happywan-prime` | HappyWan Prime | `["480P","720P","1080P"]`（720P） | `2~45s`（默认 5s） | 未测，目录在列 |
| `seedance-2.5` | S2.5 Video | `["480P","720P","1080P"]`（720P） | `4~30s`（默认 5s） | 未测，目录在列 |
| **`pixverse-video-v7-f`** | PixVerse V7 **Free** | `["480P","720P","1080P","2K"]`（720P） | `3~60s`（默认 5s） | **`actual_credit="0"`，余额前后零变化（当前「活动限免」）**；3s/480P 异步耗时 99.72s |

#### 4. 真机钉死的任务协议细节（实现 miora 层必须严格照此写）

1. **同步模型（`supportsAsyncSubmit: false`）也统一返回 `task_id` 和终态**：
   - 提交 `POST /miora/v1/tasks` 返回结构三种实测模型完全一致：
     - `data` **直接就是任务对象**（实测确认 `data` 本身就是 `{task_id, status, ...}`，不在 `data.task` 里，但写 `if data.task is map 优先 else data` 的兼容提取最稳）；
     - `data.task_id` 形如 `"mmt_..."`；
     - `data.status`：同步模型提交时就已是 `"succeeded"` 且 `progress: 100`、`data.artifacts` 当场齐全（**绝不能再拿 `task_id` 进 `batch-get` 重新查一遍覆盖/丢字段**！应先检查提交返回的 `status` 是否已是终态，是终态直接消费本次返回！）；
     - 异步模型提交返回 `status: "running"`、`stage: "generating"`、`progress: 5`、`next_poll_after_ms: 5000`。
2. **轮询间隔必须动态读 `next_poll_after_ms` 并在每次轮询后更新**：
   - 实测 `minimax-h3` 的 `next_poll_after_ms` **是动态变化的**（5000 → 5732 → 6493 → 7345 → 9165 逐步拉大），不要写死 2s/3s sleep；每次读到新的 `next_poll_after_ms` 就按新值睡（夹到 `[500ms, 15000ms]` 区间）。
3. **轮询响应结构**：`{"code":0,"data":{"tasks":[{任务对象...}]}}`（`data` 是对象含 `tasks` 数组）。
4. **`artifacts` 与 `billing` 精确格式（实现解析器逐字对齐）**：
   - `artifacts` 是数组，元素含 `media_id`（`"mmf_..."`）、`kind`（`"image"` / `"video"`）、`url`（字符串直链）、`expires_at`（毫秒时间戳，有效期 **24 小时**）、`mime_type`（`"image/png"` / `"video/mp4"`），图片项还有 `width` / `height`。
   - **产物 URL 可能不带签名 query，且域名有两种**：
     - `*.cos.ap-hongkong.myqcloud.com/...`（不带 `q-signature` 等签名参数，就是裸 HTTPS 公开直链）；
     - **`https://cos.tj-global.qq.com/hy-image-3.5-oversea/...png`（注意！域名是 `cos.tj-global.qq.com`，以 `.qq.com` 结尾，不是 `.myqcloud.com`！）**
     - **本仓必须同步改的坑**：本仓 `internal/server/watermark.go:53` 的 `watermarkHostSuffixes = []string{".myqcloud.com"}` 被 `openMedia` / `fetchMedia`（用于 `response_format=b64_json` 转换、`/v1/responses` 托管出图 `imageResultB64`、去水印回读）共用——**如果不把 `.qq.com`（或精确加 `cos.tj-global.qq.com`）加进白名单，国际版 miora 出的图在网关回读转 base64 时会直接报「直链主机 cos.tj-global.qq.com 不在上游产物域内，不回读」！** （待实现时同步改 `watermark.go` 的 `watermarkHostSuffixes` 并在测试里钉住 `cos.tj-global.qq.com` 允许、`attacker.qq.com` 仍拒绝）建议精确加主机后缀 `".qq.com"` 范围太宽（整个腾讯系 QQ 空间等都在 qq.com 下），**最稳妥是白名单里精确加 `"cos.tj-global.qq.com"` 或后缀 `".cos.tj-global.qq.com"`（以及 `"cos."` 下的 COS 子域策略）**，仅放行腾讯云 COS 产物域而不放开全 `.qq.com`。
   - `billing` 对象是 `{"policy": "modelhub", "estimated_credit": "0", "actual_credit": "4.06", "frozen": false}`：
     - **`actual_credit` 和 `estimated_credit` 都是字符串（如 `"4.06"`、`"0"`），必须按 `float64` 兼容字符串解析（`json.Number` 或自定义 `flexFloat`）**——如果用 `float64` 普通字段接字符串 `"4.06"`，`json.Unmarshal` 会直接报错！
     - **`estimated_credit` 实测恒为 `"0"`，绝不能拿它预估价格**；价格以终态 `actual_credit` 为准（即使 `actual_credit == "0"` 也是合法零值，只有缺失 `actual_credit` 字段时才视为未返回用量，不要把 `"0"` 当成「没给 credit」忽略掉！—— 注意本仓 `recordImageUsage` 当前是 `if u.Credit > 0` 才记 `hasCredit` 与 `NoteModelCost`，对 0 积分模型会显示无扣费记录，`usage.Recorder` 的 `HasCredit` 也会是 false；若希望面板如实显示 `0` 积分实扣，应在 `Miora` 结果映射中区分「字段存在」与「字段缺失」）。
   - `effective_params` 对象回显上游最终生效参数（如自动补齐 `size:"1024x1024"`、`resolution:"1K"`、`quality:"high"`），写回响应 `size` 时优先读 `artifacts` 里的宽高拼 `WxH` 或读 `effective_params.size`（比请求原值更准）。
5. **错误与重提红线（结合实测强化）**：
   - 提交 `POST /tasks` 只要返回了 `task_id`（哪怕是 `status:"failed"` 的同步失败终态），都算已创建过任务对象，**绝不重提**；
   - 如果传输超时/5xx 导致**没收到提交响应**，即便带了一致的 `Idempotency-Key` 也不要换号重提（参考 `codebuddy2api` 铁律：「可能已被接受的任务提交（超时、5xx 或响应解析失败）绝不重放」；只有**明确的提交前建连失败、以及明确的 401/403/429 业务拒绝**才允许换号重试——429/401/403 被上游明确拒在任务创建之前的，用**新的幂等键**换号再提）。
6. **免费模型 `-f` 后缀不要硬编码免费**：`gpt-image-2.6-sunburst-f`（`actual_credit` 实测 `"0"`）和 `pixverse-video-v7-f`（官方标注「活动限免」，实测 `"0"`）当前确实 0 积分，但名字带 `-f` 不保证永久 0 积分。选号积分预估（`imageCostEstimate`）对未观测过的模型保守估正数上界，对已实测过 0 积分的模型也不要在代码里写死 `credit=0` 绕过余额闸门——一律按上游回执 `actual_credit` 记账。

---

## 3. 接入的优点（Pros）

1. **解决「带水印」和「新模型看不见」两大刚需**：
   - 旧 `hunyuan-image-alpha` 的「AI生成 WORKBUDDY」角标是上游服务端落盘后处理加上的（Agent2API #1164 专门验证过 `LogoAdd` 参数无效），本仓既有的 `media` 裁切后处理默认关闭且是「物理裁边」会损失画面高度；miora 的 `hy-image-3.5` 等模型从服务端就是**原生无水印**。
   - `/v3/config` 的国内媒体标签里只下发 `hunyuan-image-alpha` / `alpha-edit`，国内用户现在完全无法通过本仓调用官方 App 里已经在用的 `hy-image-3.5`（CN 版）、`minimax-image-h3`、`kling-image-v4`。
2. **单价更低、能力更强**：
   - 旧 CN `alpha` 每张实测 5.71（另有实测记录 7.26）积分；miora 默认 `hy-image-3.5` 出 2K 大图实测约 **2.18 积分**。
   - 旧 `alpha` 最大约 1536 档，miora 默认就有 2K（且支持多画幅比例映射），新模型最高支持 4K/8K。
3. **自带幂等提交与任务取消语义，比旧的同步盲等更可控**：
   - 旧 `/v2/images` 超时后客户端完全不知道任务是不是还在跑，网关也不掌握任务 ID；miora 有 `Idempotency-Key`、明确的 `task_id` 与 `/cancel` 端点，超时/客户端断开可以主动尝试取消止损（而非放任上游跑完扣费）。
4. **本仓基础设施几乎都能复用，不用动主链路架构**：
   - 域名与出口：`{chatBase}` 与账号出站同源，直接走本仓 `c.growthJSON` / `c.do` 通道（按凭据隔离连接池、TLS 指纹、代理绑定、uTLS 指纹全部现成）。
   - 产物 URL 回读：miora 返回的 `artifacts` URL 仍是腾讯云 COS 签名地址（`.myqcloud.com`），本仓 `openMedia` / `fetchMedia`（`b64_json` 转换与 `/v1/responses` 托管出图转 base64 都走这里）的 `watermarkHostAllowed` 已放行 `.myqcloud.com`，**回读链路零改动**。
   - 计费与台账：只要把 miora 的 `billing.actual_credit` 映射成 OpenAI 形状的 `usage.credit`（并补一个合理的 `total_tokens` 供 `Estimate` 或 `NoteModelCost` 使用，注意本仓 `NoteModelCost` 对 0 token 仍扣余额），本仓 `recordImageUsage`（`NoteModelCost` + `usage.Recorder` + `RecordImageCharge`）与 `/v1/responses` 托管工具都能原样复用。
5. **为后续视频统一打底（远期收益，非本期范围）**：社区 `codebuddy2api` 已经把视频也放进了同一套 miora `capability` 契约（`image.generate` 之外还有视频 capability）。先把图片这条链路打磨好，未来若要扩展视频 miora 有现成骨架。

---

## 4. 缺点、风险与真实踩坑点（Cons & Risks）

这部分是决定是否接、以及怎么接的关键。以下每条都对应本仓代码里的具体冲突点，不是泛泛而谈。

### 4.1 异步任务模型与本仓「同步请求-响应」心智冲突（最高风险：重复扣费与换号误罚）

- **现象**：miora 一次出图不是一次 HTTP 往返，而是「上传参考图 → 提交 → 每 2 秒轮询一次直到终态」。社区实测单张耗时 **12.9s ~ 38.7s**（社区代码里超时上限定的是 **180s**），比旧同步接口 `IMAGE_TIMEOUT` 常见的 30~60s 长得多。
- **本仓冲突点**：
  1. `internal/server/images.go` 的 `images()` 和 `imageGenerate()` 目前用 `h.cfg.Pool.PickExcludingForRealmCostHold(...)` 选号占住积分后，调用完立即 `ReleaseCreditHold`——这两个循环的注释明确写着「上游一次只出一张（2026-11-05 实测 n=2 仍只回 1 条）」，面向的是单次同步调用。接入 miora 后**一次上游调用会持续占用 goroutine 数秒到 3 分钟**，在途 `heldCredit` 若在整个轮询期不释放会长期占着该账号的积分预估占用（合理，能防超卖；但若超时取消失败，积分占用与上游实际扣费要一致收尾）。
  2. **客户端断开语义相反**：`images.go` 顶部注释对旧同步接口写的是「已经发出去的那次不取消，上游多半照扣，取消只会让回执丢失、账本少记」（`images()` 连 `ctx` 都没传给上游，直接 `imageGenerations(a, out)`）。而 miora 社区实现的做法是客户端断开 → **主动调 `/cancel`**。这里要想清楚并统一口径：客户端断开后主动取消能省积分（好事），但如果上游取消前已经出图完成、实际已扣费，而网关把错误直接返回且**没记账**，账本就会漏记这笔已扣费。所以「取消后是否做最后一次 `batch-get` 确认终态并记账」必须定死。
- **回退安全红线（最容易出事故的地方）**：
  - **只有「提交前」且明确是路由不存在（`NO_ROUTE`：`HTTP 404`/`405`、`error_code=ROUTE_NOT_FOUND`、`code=14401`、文案含 `route config not found`）或 capabilities 拉不到**时，才允许在同一请求内回退旧 `/v2/images`。
  - **一旦拿到 `task_id`（`submitted=true`），后续任何失败（包括轮询回 404/14401、超时、客户端断开、`status=failed`）都绝不回退旧接口重新生成**——旧接口回退等于再建一次任务，而第一个任务可能还在上游跑、已经扣了费，直接造成**双倍扣费**。
  - **429 / 额度耗尽（`14018`）/ 401/403 鉴权失败绝不回退旧接口**：这些是账号/配额问题，不是路由缺失，回退旧接口只是白打旧接口一次；正确做法交给本仓 `applyErrorPolicy` 走 `ErrSoftRate` 软冷却换号、`ErrHardCredit` 冷却到 04:00，或鉴权错误处理。

### 4.2 尺寸约束与 OpenAI 客户端默认参数冲突（用户最容易第一个踩到）

- OpenAI SDK / DSH / Cherry Studio 等客户端发图片请求时，**默认爱带 `size: "1024x1024"`**（甚至不带 `model` 直接默认 `1024x1024`）。
- 而 miora 默认模型 `hy-image-3.5` 的 `sizeConstraint.minPixels = 3,686,400`（约 1920×1920），**`1024x1024`（1,048,576 像素）直接超下限被拒**（`INVALID_ARGUMENT`）。
- 同时本仓 `images.go` 注释写着「size 生效（默认 1536x1536）」——客户端不填 `size` 时旧上游默认 `1536x1536`（2,359,296 像素）**同样低于 `minPixels`**！
- **结论**：接入 miora **不能只把请求体换个字段转发**，必须实现 `planMioraSize` 尺寸规划器：
  1. 优先从 `allowedSizes` + `aspectRatioSizes` 展开候选尺寸集合，**严格过滤**满足 `sizeConstraint`（`minPixels`/`maxPixels`/`minEdge`/`maxEdge`）的候选（注意 `7ddc17e0` 修过的 bug：候选全部不满足约束时不能退回未过滤全集硬发越界尺寸）；
  2. 客户端尺寸不在 `allowedSizes`（含未传或 `"auto"`）时，按「宽高比最接近优先、面积次近优先」选合法档位，并把**请求原值 `requested_size` 与实际使用尺寸**记进日志（响应要不要加扩展字段见下文取舍）；
  3. 没有可用 `allowedSizes` 但有 `sizeConstraint` 时按等比缩放凑进约束区间；只有 `allowedResolutions`/`aspectRatios` 时改发 `resolution` + `aspect_ratio`（不写 `size`）。

### 4.3 `imageRouteRealm` 硬编码与 `GenerationModels` 多消费方耦合（架构层面的坑）

这是我在逐行读本仓代码时确认的、比「改 `images.go`」更容易漏掉的点：

- **冲突 1**：`internal/upstream/images.go:233` 有硬编码表：
  ```go
  var imageRouteRealm = map[string]string{
      "hunyuan-image-alpha":      "cn",
      "hunyuan-image-alpha-edit": "cn",
      "hy-image-3.5":             "global", // ← 把 hy-image-3.5 写死成 global！
  }
  ```
  如果 miora 的 `hy-image-3.5` 加进 `c.imageModels["cn"]`，`GenerationModels("cn")` 会执行 `if r, known := imageRouteRealm[m.ID]; known && r != realm { continue }` **把它过滤掉**；而且裸名 `hy-image-3.5` 没有 `cn:` 前缀时，客户端传 `model: "hy-image-3.5"` 会被路由到 `global` 域（走 `/v2/images` global 通道）而不是 CN miora。必须改成「动态来源感知」：miora 目录里出现的模型属于 CN miora 通道，不能被静态 global 映射顶掉（或者同名模型按前缀/目录来源区分路由通道）。
- **冲突 2**：`GenerationModels(realm)` 不只服务出图——`internal/server/videos.go:429/451`（视频白名单兜底 `firstAllowedGenerationVideo` 与视频模型查找 `generationModel`）、`internal/server/mcp.go:529`、`internal/panel/panel.go:1243` 都在消费它。虽然代码里用 `GenerationKind`（`"image"` / `"video"`）区分，但 **`stashGenerationModels` 目前是「只增不减」合并**（注释：ponytail 只增不减，下架等重启）——而 miora 的模型列表是动态能力目录，会随上游活动/套餐上下架。如果把 miora 模型塞进同一个 `imageModels` map 又不清理，下架的 miora 模型同样会残留。
  - **更干净的做法（推荐）**：miora 的能力目录**单独建一个实例级缓存**（例如 `c.mioraCaps` 按 realm/账号维度缓存 + 60s~10min TTL + 失败 15s~30s 短退避，借鉴 `codebuddy2api` 的 `CAPABILITY_FAILURE_BACKOFF_SECONDS = 15s`），`GenerationModels` 里对 CN image 单独走「miora 目录 ∪ legacy 目录（去重）」拼装，或拆一个 `MioraImageModels(realm)` 供 `/v1/models` 和 `firstAllowedGenerationImage` 显式调用。这样不动视频那套留存逻辑，也不会污染 `imageRouteRealm` 的静态语义。
- **参考图张数上限与 `n` 语义**：本仓 `/v1/images/generations` 目前硬拒绝 `n > 1`（400），miora 的 `n` 支持情况社区没有给出正向实测证据（`params` 契约里没有 `n` 字段），**保持 `n>1` 拒绝不变**最稳；但改图参考图上限从「旧接口无显式声明」变成了模型级 `maxReferenceImages`（`hy-image-3.5` 只有 **5 张**，`hy-image-3.5-preview` 10 张），超出应在本地直接 400（不扣上游费用、不盲目换号）。

### 4.4 图生图入参兼容差异（`image` URL、`mask` 蒙版、文件格式）

- **入参格式与本地校验**：miora `/uploads` **只接受 `png` / `jpeg` / `webp`**，dsh-connect 的实现是收到非这三类 MIME（比如用户传 `gif`、透明通道的 `avif`、`bmp`，或 multipart 上传时浏览器给的 `application/octet-stream`）直接报 `INVALID_ARGS`。本仓 `fileToDataURL` 现在把客户端传的 `Content-Type` 原样写进 `data:...`（客户端写什么就是什么，不可信）。所以转 miora 前必须**看文件魔数（magic bytes）判定真实格式**，非目标格式要么本地 400 给出明确提示，要么用 Go `image` 标准库解码转 PNG（支持 `image/png` + `image/jpeg` 原生解码，WebP 需要 `golang.org/x/image/webp` 现依赖里是否有需核对）。建议最小实现：**魔数识别 + 不支持时本地 400 说明**，不引入转码膨胀。
- **URL 形式的参考图（`image: "https://..."`）**：本仓 `imageRequest` 注释明确写着 `image（data URL / URL，或 image 数组）`，旧 `/v2/images/edits` 允许直接传 URL 让上游自己去拉。而 miora `/uploads` 要的是**字节**！
  - 如果要支持 URL 输入，网关需要先下载该 URL 再上传：但本仓 `fetchMedia` / `openMedia` **只放行 `.myqcloud.com`**（防 SSRF 收口），直接调 `fetchMedia` 下载用户的任意图床 URL 会报「不在上游产物域内」；而如果随便 `http.Get(url)` 又开了 **SSRF 漏洞**（内网探测、元数据 `169.254.169.254`）。
  - **安全做法（推荐）**：复用 `internal/proxypool` 已有的 `ssrf.go` 校验思路（禁私网/回环/链路本地/CGNAT IP、`CheckRedirect` 不跟随或逐跳重校验、限制 20 MiB 大小与 60s 超时）写一个窄的 `downloadReferenceImage` 助手；或者**第一版只支持 data URL / multipart 上传的字节流，URL 入参给出明确错误提示**（二选一，在评审时拍板，绝不能裸 `http.Get`）。
- **`mask`（局部重绘蒙版）缺口**：OpenAI 的 `images/edits` 支持 `mask`（本仓 `multipartToImageJSON` 会解析 `out["mask"]` 透传给旧 `/v2/images/edits`）。miora `buildMioraTaskBody` 的 `params` 里**只有 `prompt`/`size`/`resolution`/`aspect_ratio`/`references`/`footnote`，没有 `mask` 字段**。如果不处理，接进 miora 后客户端传 `mask` 会被**静默忽略**、变成整图重绘——这违反本仓「对静默失败零容忍」原则。处理规则必须明确：**请求带 `mask` 时直接路由到旧 `/v2/images/edits`（或本地 400 明确说明 miora 不支持蒙版）**，绝不能静默丢掉 `mask`。我建议「带 `mask` 走旧通道」最省心且零功能倒退。

### 4.5 错误映射、台账归属与风控差异

- **miora 错误码与旧接口不同，必须做映射适配，不能直接丢给 `Classify`**：
  - miora 有 `error_code` 字符串字段（`QUOTA_EXCEEDED` / `RATE_LIMITED` / `CONCURRENCY_LIMITED` / `UPSTREAM_BUSY` / `UNAUTHENTICATED` / `CONTENT_REJECTED` / `INVALID_ARGUMENT` / `MODEL_NOT_AVAILABLE` / `ROUTE_NOT_FOUND`），且可能包在 HTTP 200 外层 `code!=0` 里或异步任务终态 `task.error.code` 里。
  - 本仓 `c.growthJSON` 走的是 `doJSONRaw` → `Classify(resp.StatusCode, string(raw))`：如果 HTTP 200 且 envelope `code` 非 0，`growthJSON` 返回的错误 Kind 是否一定能命中 `ErrHardCredit` / `ErrSoftRate` / `ErrContentBlocked` / `ErrModelMissing` 取决于现有 `Classify` 关键字表，而 `error_code: "QUOTA_EXCEEDED"` 不含中文「额度」词时可能漏判成 `ErrClient`（只换号不冷却积分耗尽的号）。
  - **要求**：miora 自己的错误解析函数 `parseMioraError` 先把 `error_code` 与业务码映射到本仓标准 `upstream.ErrKind`（`QUOTA_EXCEEDED`/`14018` → `ErrHardCredit`；`RATE_LIMITED`/`CONCURRENCY_LIMITED`/`UPSTREAM_BUSY`/`429` → `ErrSoftRate`；`UNAUTHENTICATED`/`401`/`403` → 对应鉴权错误；`CONTENT_REJECTED` → `ErrContentBlocked`；`INVALID_ARGUMENT` → `ErrBadParams`；`MODEL_NOT_AVAILABLE`/`14401`/`ROUTE_NOT_FOUND` → `ErrModelMissing`），构造标准 `*upstream.Error` 返回给 `images.go`，这样上层现有的 `applyErrorPolicy` 与 `requestLevelFailFastKind` 就能原样正确工作。
- **轮询阶段的错误处理（dsh-connect 代码里的一个细节缺陷，我们不要照搬）**：
  读 dsh-connect `mioraImage` 循环源码（`upstream.ts:7491-7525`）发现：它的轮询请求 `batch-get` 如果抛出非 `NO_ROUTE` 错误（比如瞬时 500、网络抖动、一次 429），代码是 **`throw error` 直接中断整个出图**（连「已扣费任务」也不管了），而且外层 `runMioraImage` 对非 `NO_ROUTE` 错误直接抛给调用方（dsh-connect 上层会不会自动重试 `runMioraImage` 取决于宿主——如果重试就会重新走一遍 `mioraImage` 提交新任务！）。
  - **本仓实现要比它更稳**：轮询 `batch-get` 遇到瞬时错误（网络断开、HTTP 5xx、429 限流）应**有界容忍**（例如连续 3~5 次轮询失败或连续失败总时长超 30s 才放弃，并先尝试 `cancel` 旧任务止损），而不是一次 502 就把已跑了一半的任务扔掉；只有终态 `status == failed/cancelled`、总超时（建议默认 180s 可配）或任务被取消才终止。
  - **任务状态查询必须始终用提交任务的同一个账号 `a`**（参考本仓视频 `VideoTask` 注释：「任务只能被提交它的账号看到，故调用方必须传入同一账号」）——绝不能在轮询中途换号查 `batch-get`。换号只发生在「提交阶段就失败且确认未提交成功」时。
- **代理出口一致性（真机审阅发现的头号环境坑）**：那台有 298 个国际号的网关上，所有账号都 `fixed` 绑定了各自的海外住宅/机房固定 IP。如果用独立 Python/Node 脚本脱离网关直连上游，默认会走**服务器本机机房 IP**，造成同一账号「平时走固定海外 IP、突然从机房 IP 拉配置/出图」的 IP 跳变（风控忌讳）。**在网关内部实现时必须强制走 `c.do(req, a, false)` 或 `ProxyPool.Do`**——它天然按 `a.UID` 走账号绑定的 `fixed` 代理出口，与账号 chat 完全同一个出口 IP，绝不能像脚本那样用 `http.DefaultClient` 直连。另外，提交任务（`POST /tasks`）和查询任务（`POST /tasks/batch-get`）、取消任务（`/cancel`）必须**全程使用同一个账号 `a`**（任务按账号归属，换号查会报任务不存在）。提交和轮询虽然走 `c.do` 同一个 `a` 会自动走同一出口，但**参考图直传 COS 预签名 URL 的那次 PUT（`upload.url`）不能带业务 `Authorization` 头，也不应该走错域名的账号隔离 cookie 逻辑**（COS 域名不在 WorkBuddy API 域里，建议直接用独立的不带业务头的 `http.Client` 或明确剥离鉴权头后再发，且注意若账号绑了代理，COS 上传走不走代理要统一——建议走 `c.do` 或独立直连超 60s 均可，但要记录超时预算）。同时 `/cancel` 与 `batch-get` 属于控制面请求，必须走账号绑定的出口（防跨 IP 查任务）。
- **计费观测的坑（`RecordImageCharge` 与分档展示）**：本仓 `ImageChargeAgg` 注释写着「CN 每张固定 5.71」，而 miora 模型按分辨率/模型分档（2K 约 2.18，不同模型与分辨率价格不同）。`recordImageUsage` 的分档 key 是 `realm:model@size/quality`——miora 回执里**不一定回 `size` 字段**（图片尺寸在 `params` 或 `artifacts` 里），所以映射 OpenAI `data` 时必须把**实际出图使用的 `size`** 写回响应的 `size` 字段（既让 `recordImageUsage` 的分档 key 拿到真实档位、不全部挤进 `"-"`，也对客户端更诚实），同时把 `credit` 放进 `usage.credit`。

### 4.6 其它产品与运维缺点

- **维护面增加**：多一套模型目录（`/miora/v1/capabilities`）意味着 `/v1/models`、面板「模型与档位」页、`models.hidden` / `models.allowed` 黑白名单、`ModelRate`（模型倍率）都要认识这批新模型。miora 模型默认没有 `/v3/config` 里的 `credits` 牌价倍率字段，面板上「倍率」可能显示为空或默认 1——需要明确展示口径（按实测 `measured_credit` 展示实扣均价，本仓面板已有 `measured_credit` 与 `charge_variants` 展示机制可复用！）。
- **能力字段变动风险**：miora 的 `capabilities` JSON 结构在社区解析器里写了四五种兼容形态（`data.capabilities` 数组、`capabilities` 字典、扁平 `models` 等），说明上游不同版本/入口下发格式有漂移。解析器必须写得宽容、且「解析出 0 个模型时视同获取失败回退旧目录」而不是返回空列表让 CN 出图全灭。
- **国际版同名模型别混通道**：虽然国际版支持 miora（见 2.4 节），但 `global:hy-image-3.5` 走 legacy `/v2/images` 的 0.27 积分/张是本仓 10-22 实测确认过的便宜档位，而国际版 miora 的 `hy-image-3.5`（2K）单价尚未实测——若把用户点名 `global:hy-image-3.5` 的流量悄悄改道 miora，可能出现「单价变了、尺寸也变了」。所以路由口径应是：**显式写 `global:hy-image-3.5` 时尊重 legacy 默认（或提供配置开关决定同名模型默认走哪条），而 miora 独占模型（`midjourney-*`/`nano-banana-*`/`seedream-*`/`hy-image-3.5-preview` 等）必然走 miora**；国际版请求 miora 时必须打到账号自己域名（`www.codebuddy.ai` / `www.workbuddy.ai`），不能跨域乱打。

---

## 5. 具体要修改哪些内容（按模块列出文件、函数与改动点）

下面按推荐方案（**CN 双通道并存、默认切 miora `hy-image-3.5`、开关可切回纯旧通道**）给出精确到文件与函数的修改清单。

### 5.1 配置层（新增开关，遵循仓库 `*bool` 与五段链路纪律）

在 `upstream` 配置节新增两个键（不要新建顶级 `miora` 段，复用现有 `Upstream` 结构）：

1. `upstream.miora_image_enabled`（`*bool`，**缺键默认 `true` 开启**还是 **`false` 保守默认**？——见第 7 节决策点 1，我推荐 `*bool` 默认 `true` 或配置热切换先 `false` 灰度）：
   - 遵守 AGENTS.md「布尔默认开启必须用 `*bool` + `normalize()` 缺键归一」铁律。
2. `upstream.miora_image_default_model`（`string`，默认 `"hy-image-3.5"`，允许配成 `""` 表示用 miora `capabilities.default_model`）：
   - 仅 `CN` 且 `miora_image_enabled=true` 时生效；`normalize()` 校验裸模型名不含 `/` 和控制字符（防路径注入）。
   - **热生效**：保存即生效（`SetMioraConfig(enabled bool, defaultModel string)`，用 `atomic` 或加锁字段存，不进 `restartRequiredFields`）。

**必改文件**：

| 文件 | 改动点 |
|---|---|
| `cmd/server/config.go` | ① `Upstream` 结构体加 `MioraImageEnabled *bool`、`MioraImageDefaultModel string`；② `normalize()` 做 `*bool` 缺键补默认、字符串 trim 与合法性校验；③ 可选 env `WB2A_MIORA_IMAGE_ENABLED` / `WB2A_MIORA_DEFAULT_MODEL` 加入 `applyEnv` 与 `EnvironmentManagedFields` |
| `cmd/server/main.go` | 启动装配（`up.SetMioraConfig(...)`）与 `saveConfig` 热生效闭包各调一次 setter |
| `config.example.json` | `upstream` 段显式补 `"miora_image_enabled": true`（或选定默认值）与 `"miora_image_default_model": "hy-image-3.5"` 及注释 `_comment_miora` |
| `cmd/server/config_example_test.go` | 补两条断言钉住示例值与默认值一致；`TestRestartRequiredIncludesAllAssemblyFields` 确认热生效键不在重启清单 |

### 5.2 上游层：新建 `internal/upstream/miora.go`（核心新文件，约 450–550 行含注释）

职责：把 miora 协议细节封装在 upstream 包内，对上暴露干净的接口，不让 `server` 层直接拼 miora URL 或解析 `batch-get` 报文。

1. **常量与类型**：
   - 路径常量：`mioraCapabilitiesPath = "/miora/v1/capabilities"`、`mioraUploadsPath`、`mioraTasksPath`、`mioraTasksBatchPath`、`mioraImageCapability = "image.generate"`；
   - `MioraModelSpec`：`ID`, `Name`, `IsDefault`, `SupportedTools []string`（`canText2Image`, `canEditImage` 两个布尔方法）, `MaxReferenceImages int`, `AllowedSizes []string`, `AllowedResolutions []string`, `AllowedRatios []string`, `AspectRatioSizes map[string]map[string]string`, `SizeConstraint struct{MinPixels, MaxPixels, MinEdge, MaxEdge float64}`, `SupportsWatermark bool`, `WatermarkFootnoteValues map[string]string`, `DefaultResolution string`, `PromptLengthLimit int`；
   - `MioraImageRequest`：`Model, Prompt string`, `Size string`（原始请求尺寸）, `ReferenceImages []ImageInput`（`Data []byte`, `Mime string`）, `Watermark *bool`（可选水印开关）；
   - 错误扩展：在 `MioraFailureError`（内部结构）解析出 `NoRoute bool`, `Submitted bool`（是否已过 `/tasks` 拿到 task_id）并转成标准 `*upstream.Error`（按 4.5 节映射 `Kind`/`Status`/`Msg`）。
2. **能力目录获取与缓存**：
   - `func (c *Client) MioraImageModels(a *auth.Auth) ([]MioraModelSpec, string, error)`：
     - 统一写一个包内小助手 `mioraJSON(ctx, a, method, path, body, extraHeaders)`：内部构造 `http.NewRequestWithContext` 拼 base+path（base：CN 用 `c.chatBase(a)`，global 用 `c.globalChatBase(a)`）（已核实 `internal/upstream/travel.go:49` 的 `growthJSON` 就是 `c.chatBase(a)+path` + `c.BillingHeaders(req,a)` + `c.doJSON`，默认走 `www.workbuddy.cn`，支持自定义 `cn.chat_base`），复用 `c.BillingHeaders` 身份头，额外写入 `extraHeaders`（如 `Idempotency-Key`），并调用 `c.doJSON(req, a)` 解 `{code,msg,data}` 信封。**注意**：`growthJSON` 本身不支持 `extraHeaders`（加不了 `Idempotency-Key`），而 `doJSON` 在 HTTP 错误时会用通用 `Classify` 分类——所以 miora 特有的 `error_code` 字符串映射由 `mioraJSON` 在 HTTP ≥400 时自行读取原始 body（用 `c.do` 后读 body 走与 `doJSONRaw` 相同解压，或包内直接调 `c.do` + `decodeResponseBody` + 自写信封判定）完成，确保 `QUOTA_EXCEEDED`/`RATE_LIMITED` 等精确映射为 `ErrHardCredit`/`ErrSoftRate`；
     - 宽容解析 `key == "image.generate"`（支持数组/字典/嵌套 `capabilities` 三种外层形态）；模型字段按 4.2/2.2 合并 capability 外层约束与 model 自身 `entry.capabilities` 覆盖；
     - **实例级缓存**：在 `Client` 上加 `mioraMu sync.Mutex`, `mioraCache map[string]mioraCapEntry`（按 realm 或 `realm:uid` 存——推荐**按 realm 存池级共享目录**并选健康 CN 号拉取，或者按 uid 缓存避免不同套餐账号看到的能力不同。这里有个取舍见决策点 2：`hy-image-3.5` 等基础模型个人号都有，但个别高级模型可能按会员等级开放。若缓存池级共享列表，派发时 `pick` 的号不一定有该模型权限；若按账号维度拉目录取并集，选号时优先挑「目录里声明支持该模型的号」。推荐**第一版按 `uid` 缓存能力列表（TTL 10min，失败退避 30s），选号时过滤**）。0 个模型返回 error 触发上层回退，绝不缓存空列表。

3. **尺寸规划器（纯函数，独立可单测）**：
   - `PlanMioraSize(spec MioraModelSpec, requested string) (plannedSize string, resolution string, ratio string, changed bool, err error)`：
     - 实现 4.2 节的严格候选池过滤 + 同比例/面积打分选档 + 无候选池时按 `minPixels` 等比放大兜底；
     - `size` 与 `resolution`/`aspect_ratio` 互斥由输出字段保证（只返回一种组合）；
     - 带 `plan_miora_size_test.go` 覆盖：`1024x1024` 请求 `hy-image-3.5` → `2048x2048`；未传 `size` → 模型默认合法档；超宽比例请求映射到最接近合法比例等。

4. **参考图准备与上传**：
   - 输入归一助手：把本仓 `imageRequest` 产出的 `data:` URL（或 server 层已转成 data URL 的 multipart 字节）解析为 `(bytes, mime)`，**校验 magic bytes**（PNG `89 50 4E 47`、JPEG `FF D8 FF`、WebP `RIFF....WEBP`），非法格式本地报错不耗上游请求；单张上限沿用 20~30 MiB 保护；
   - `uploadMioraReference(ctx, a, img)`：POST `/miora/v1/uploads` 拿 `file_key` 和 `upload`；`reused=false` 时向 `upload.url` 发 `upload.method` 请求，**只带 `upload.headers`（绝不带 `Authorization`/`X-Device-Token`/`X-User-Id` 等业务头）**，超时上限 120s；检查 HTTP 2xx。

5. **任务提交、轮询与取消（状态机主体）**：
   - `func (c *Client) MioraGenerateImage(ctx context.Context, a *auth.Auth, req MioraImageRequest) (data json.RawMessage, err error)`：
     - 一次逻辑调用生成**固定一个 `Idempotency-Key`**（`image-<sha256(uuid:now)前40位>`）；
     - 上传所有参考图（`ctx` 取消立即停止上传，未提交任务无需取消）；
     - 按 `PlanMioraSize` 组装 `params`（`references` 空则省略，`footnote` 仅在非空时带）；
     - POST `/miora/v1/tasks`：**只要响应成功解析出 `task_id` 就置 `submitted = true`**（对外通过错误结构或回调让 `server` 层知道任务已提交）；
     - 轮询循环（使用**同一个 `a`**）：检查 `ctx.Err()` 或 `time.Since(start) > timeout`（建议 180s，可用 `upstream` 超时设置兜底）→ 若超时/取消则异步 `cancelMioraTask`（5s 超时）后返回明确错误（`Kind` 带 `ErrClient` 或专用超时代码且标注 `Submitted: true`，防止上层误换号重发——**这是最关键的一条：`server` 层看到 `Submitted==true` 的错误必须 fail-fast 返回，绝不进入下一个 `attempt` 换号重发！**）；
     - 调 `batch-get`：瞬时错误（网络错误 / 5xx / 429）做有限次数重试（如同轮连续 4 次失败才放弃，放弃前同样先 `cancel`）；拿到 `succeeded` 解析 `artifacts` 第一个未过期 `url`（若只有过期/无 URL 返回明确错误，提示任务已完成但产物缺失）；终态非 `succeeded` 按 `task.error.code` 映射 `ErrKind`；
     - 成功返回**合成 OpenAI 形状的 `data`**：
       ```json
       {
         "created": 1798700000,
         "data": [{"url": "https://cos.tj-global.qq.com/...完整原样直链不做任何截断..."}],
         "size": "2048x2048",
         "usage": {"credit": 4.06, "output_image_counts": 1}
       }
       ```
       - `url` **必须原样完整保留**（真机已证实可能是 `cos.tj-global.qq.com` 或 `.myqcloud.com`，且不带签名 query——**绝不能对 URL path 做截断省略**，必须给客户端可直接打开下载的完整地址）；
       - `credit` 用自定义 `flexFloat` 解析 `billing.actual_credit`（兼容字符串 `"4.06"` 和数字 `4.06`；解析失败才视为未返回，**`"0"` 是合法值**）；
       - `size` 写实际生效尺寸（优先取 `effective_params.size` 或按 `artifacts[0].width`×`height` 拼，取不到再用规划值），让分档账本 `ImageCharges` 按真实尺寸分桶；
     - **配套修改 `internal/server/images.go` 的 `recordImageUsage` 与 `internal/upstream/images.go` 的 `RecordImageCharge`（已核查既有测试钉住）**：
       - 已核实 `internal/upstream/imagecharge_test.go:19` 明确钉住 `credit<=0` 调用 `RecordImageCharge` **不入账**（防上游省略 usage 时假记 0 分）——所以**不要改 `RecordImageCharge` 的原行为**！
       - 做法：保留 `RecordImageCharge` 原签名与 `credit<=0` 忽略逻辑，新增一个内部带布尔参数的 `recordImageChargeObserved(realm, model, size, quality string, credit float64, tokens int64, coefficient float64, observed bool)`（`RecordImageCharge` 以 `observed=false` 委托给它，`credit<=0 && !observed` 时跳过）；miora 路径确认 `billing` 里**存在 `actual_credit` 键**时传 `observed=true`，并把 `recordImageUsage` 里判断 `u.Credit > 0` 改为「`credit` 键存在（含 `0`）且非旧路径省略」——注意同时保持 `NoteModelCost` 对 `credit==0` 的处理：查 `NoteModelCost` 对 0 的处理（上轮已知它支持 `tokens=0` 按次扣费，但 `credit=0` 时扣 0 余额、记不记 `ModelCost` 样本要核 `pool` 测试，最稳是 `credit>0` 才调 `NoteModelCost` 扣余额，`credit==0` 只调 `RecordImageCharge(..., observed=true)` 和 `usage.Recorder` 的 `HasCredit=true`），这样既不扣费又能让面板显示「实测 0/张」。
     - **必须同步修改 `internal/server/watermark.go:53`**：
       `watermarkHostSuffixes` 当前只有 `[]string{".myqcloud.com"}`，无法放行实测出现的 `cos.tj-global.qq.com`。新增精确主机白名单（如 `watermarkExactHosts = []string{"cos.tj-global.qq.com"}`，或在 `watermarkHostAllowed` 中除现有后缀外放行精确匹配 `host == "cos.tj-global.qq.com"` / `strings.HasSuffix(host, ".cos.tj-global.qq.com")`，**绝不放开整个 `.qq.com`**），并补测试：`cos.tj-global.qq.com` 允许，`attacker-tj-global.qq.com`、`qq.com`、`cos.tj-global.qq.com.evil.com` 一律拒绝。

### 5.3 目录与模型注册层改动（解决 `imageRouteRealm` 与 `/v1/models` 露出）

| 文件 | 具体改动 |
|---|---|
| `internal/upstream/images.go` | 修改 `GenerationModels(realm)`：CN 的 image 分支改为「若 miora 开启且缓存/目录中有 miora 模型，用 miora `MioraModelSpec` 转出的 `ModelInfo`（`GenerationKind:"image"`, `Tags:[]string{"text-to-image","image-to-image"}`）与 legacy `imageModels["cn"]` 合并去重」，合并时 miora 来源模型**跳过静态 `imageRouteRealm` 的 global 归属过滤**（或把 `imageRouteRealm` 改为「legacy 静态映射仅对非 miora 来源生效」）。新增 `HasMioraModel(realm, bare string) bool` 或 `MioraModelSpecFor(bare string)` 供 server 层判定走哪条通道 |
| `internal/server/handler.go`（`modelList` 出图单列段，约 1267 行） | 确认 miora 模型进入 `GenerationModels` 后能自然出现在 `/v1/models` 的 `image_generation` 单列里（检查 `entry` 的 `credits`/`measured_credit` 字段在无 `/v3/config` 牌价时是否误导——无牌价时不写 `credits` 倍率，只带 `image_generation: true`） |
| `internal/panel/panel.go`（`GenerationModels` 消费处，约 1243 行） | 确认面板模型列表展示 miora 模型时带上 `image_generation: true`，`measured_credit` 由 `ImageCharges` 实扣数据填充（已有机制自动覆盖） |

### 5.4 服务端派发层改动（`internal/server/images.go`，重点整合两套循环）

当前 `images()`（HTTP `/v1/images/generations` 和 `/v1/images/edits`）和 `imageGenerate()`（`/v1/responses` 托管 `image_generation` 工具）是**两段几乎复制粘贴的选号循环**（一个 140–198 行，一个 277–314 行），这正是 AGENTS.md 反复警告的「判据两份会漂移」高发区。**接 miora 时强烈建议顺手把这两段收敛成一个共享函数**（例如 `runImagePipeline(ctx, req, edit, recordMode) ([]byte, *upstream.Error)`），让 HTTP 入口与托管工具共用同一套通道选择、回退、取消与记账逻辑。

共享循环里增加的分支逻辑：

1. **通道判定（`routeImageChannel`）**：
   - 域为 `global`：若 `miora_image_enabled` 开启且该模型属于「miora 独占模型」（不在 legacy 静态可用集 `IMAGE_TEXT_MODELS`/`IMAGE_EDIT_MODELS` 里，如 `midjourney-*`/`nano-banana-*`/`seedream-*`）→ 走 `miora`；若该模型在 legacy 可用集里（如 `hy-image-3.5`），默认保持 legacy（保住 0.27 实测档），用户显式传 `resolution`/`aspect_ratio`/`footnote`/`watermark` 等 miora 专属参数时可路由到 miora（或按全局开关配置）；如果 `miora_image_enabled=false` 则全部走 legacy。
   - 请求带 `mask`（局部重绘蒙版）→ **走 `legacy`**（miora `params` 不支持 `mask`，防静默丢弃；或者显式 400，推荐走 legacy 保功能）。
   - `miora_image_enabled=false` 时恒走 legacy（行为与改动前 100% 一致）。CN 域在 `miora_image_enabled=true` 时：
     - 未指定模型 → **默认取该账号 miora 能力目录返回的 `default_model`**（CN 实测默认即 `hy-image-3.5`，国际版实测默认是 `hy-image-3.5-f`——用上游下发默认值比硬编码模型名跨域更准），若配置了 `miora_image_default_model` 非空且该模型确实在目录中再优先用配置值；但**先过 `h.allowedModel` / `h.hiddenModel` 黑白名单与 `firstAllowedGenerationImage` 兜底**（复用 `imageModel()` 的白名单逻辑，把默认名解析抽成 `h.resolveImageRoute(model, edit)` 保证黑白名单对 miora 默认模型同样生效，不能因为用户没传 `model` 就绕过 `models.allowed`！）；
     - 显式传了 miora 目录里的模型（如 `cn:hy-image-3.5`、`cn:minimax-image-h3`）且模型支持对应能力（文生图 `text_to_image` / 改图 `edit_image`）→ 走 `miora`；
     - 显式传了旧模型（如 `cn:hunyuan-image-alpha`、`hunyuan-image-alpha-edit`）→ **尊重用户点名走 `legacy`**（旧模型不是 miora 目录主力，且带水印是旧模型固有属性，用户点名就别偷偷换模型）。
2. **选号过滤（让积分预估与模型权限匹配）**：
   - miora 通道选号时，除现有 `PickExcludingForRealmCostHold(tried, bare, realm, mioraCostEstimate)`（`mioraCostEstimate` 按模型档估，默认给 **4.0~5.0** 或按请求尺寸估上界，实测 2.18 留余量即可）外，建议加一层「该账号 `uid` 的 miora 能力缓存若存在且不含 `bare` → 跳过该号」过滤（防把 A 套餐专属模型发给没权限的 B 号白撞一次）。
3. **提交前回退（仅 `!submitted` 且 `IsMioraNoRoute(err)` 或能力目录获取失败时，且仅限「legacy 兼容模型」）**：
   - 先区分两类模型：**legacy 兼容模型**（`hy-image-3.5` 等旧 `/v2/images` 本来就认识的模型）允许回退，回退前若请求带了 `resolution`/`aspect_ratio`/`background` 等 miora 专属字段则返回 400 说明不兼容（不静默丢弃用户参数）；**miora 独占模型**（`hy-image-3.5-preview`、`midjourney-v*`、`nano-banana-*`、`seedream-*` 等旧接口没有路由的）**绝不回退 legacy**（回退必 14401 白打全池），直接报明确错误；
   - 在当前 `attempt` 内、**同一个账号 `a`** 上直接改调 `ImageGenerations` / `ImageEdits`（legacy），不额外消耗换号 `attempt` 次数、不换 `bare` 名（回退时把 `bare` 改回 `hunyuan-image-alpha` / `alpha-edit` 还是保持原名？——如果 miora 模型本身在旧接口不存在，回退旧接口也应该打旧模型对应的默认模型 `alpha`，**这一点要在日志和响应 `model` 字段里如实标注实际出图模型**，不能回了旧模型却报成 `hy-image-3.5` 误导用户）。
4. **提交后错误处置（`submitted=true`）**：
   - **绝不回退 legacy、绝不换号重发**（直接 break 返回给客户端）；
   - 按映射后的 `ue.Kind` 调 `applyErrorPolicy`（`ErrSoftRate` 软冷却该号、`ErrHardCredit` 冷却到次日 4 点，风控类照常走连坐保护）；
   - **特殊记账问题**：如果任务返回 `failed` 或客户端取消但上游可能已扣费——miora `batch-get` 在 `failed` 状态时若 `billing.actual_credit > 0` 也会返回实扣，我们解析失败错误时若拿到了 `actual_credit > 0` 应当一并记入 `NoteModelCost`（**出图失败但扣了费也要如实记成本**），并在错误信息中告知「任务已失败/取消（可能已扣积分 X）」。这是对旧代码「只有成功才 `recordImageUsage`」的必要补充。
5. **换号重试的精确边界（真机核实社区最终契约）**：
   - `POST /tasks` **明确返回业务 `code!=0`**（如参数错误 `INVALID_ARGUMENT`）或明确的 **401/403/429 HTTP 拒绝**：这些是上游在创建任务前就明确拒掉的，没有产生后台任务——`400` 参数错误按请求级 fail-fast 不换号；`401`/`403` 立即换号重试，`429` 按软限流冷却该号后换号重试（换号重试时生成**新的 `Idempotency-Key`**），同时喂 `applyErrorPolicy` 冷却坏号。
   - `POST /tasks` **传输层超时、连接中断、5xx 响应、或 HTTP 200 但响应体解析不出合法任务对象**：此时无法确定上游是否已经受理——**绝不重放，绝不换号重提**（`codebuddy2api` 文档铁律：「可能已被接受的任务提交绝不重放」）。返回给客户端的错误里明确写出「任务提交结果未确认（上游超时/响应异常），为避免重复扣费未自动重试，请稍后查询余额后决定是否重发」。
   - 只要响应里解析出了非空 `task_id`：若 `status` 已是终态（`succeeded`/`failed`/`cancelled`/`canceled`），直接处理该结果（**同步模型也是这个流程**）；若非终态才进入 `batch-get` 轮询，轮询间隔取每次响应最新的 `next_poll_after_ms`（夹逼 `[500ms, 15000ms]`，缺省 2000ms）。`batch-get` 是只读查询，遇瞬时 429/5xx 有界重试（如连续 5 次失败或持续超 30s 才放弃并尝试调 `/cancel`）。

6. **客户端取消与超时**：
   - 旧 `imageGenerate` 对 `/v1/images` 走的是不带 `ctx` 的 `ImageGenerations`；对 miora 必须传入 `r.Context()`（HTTP 入口）/ `ctx`（托管工具）派生带超时（如 `180s`）的子 `ctx` 给 `MioraGenerateImage`，保证轮询 goroutine 不会无限悬挂。

### 5.5 请求体入口归一（`internal/server/images.go` 的 `imageRequest`）

- `imageRequest` 目前允许 `image` 元素是 URL 字符串原样透传：接 miora 时需要在进入 `MioraGenerateImage` 前将 `image` 里的 `http(s)://` URL **安全下载成字节**（按 4.4 节加 SSRF 校验的下载助手，或者首版明确拒绝非 data URL 的参考图并在 400 文案里写明原因——评审拍板，见决策点 3）；
- 校验 `len(image)` 不超过模型的 `maxReferenceImages`（超了本地 400，不打上游）；
- 若用户传了 `quality`（如 `"hd"`/`"high"`）miora `params` 没有对应字段——明确映射规则：如果 `allowedResolutions` 有值可把 `low→1K`/`high→2K` 作为 `resolution` 参考（可选简化：忽略 `quality` 但在文档注明，或直接报错不支持的参数？推荐映射到 `resolution` 简单档并在 hint 说明），`response_format=b64_json` 继续在网关层用 `b64JSONImages` 转换（不变）。

### 5.6 面板与文档同步（「判据同源」纪律）

- **面板「上游与高级」或模型设置区**：
  - 是否给 `miora_image_enabled` 加 checkbox 控件？——遵循 AGENTS.md 五段链路「面板控件是第五段非必须但强烈建议加」，加在 `index.html` + `app.js` `CFG_MAP`（走通用表单自动获得环境变量托管禁用与热保存），必须跑 `TestConfigFormMatchesCFGMap` 和 `TestIndexHTMLConfigInputsUnique`。
  - **「测」按钮/模型列表（已查实的现存缺陷，建议一并修）**：`internal/panel/app.js:2131` 的 `mdRowHtml` 目前**对所有行（含 `image_generation` 出图模型）都无条件渲染「测」按钮**，而 `internal/panel/modeltest.go` 后端调的是 `Scheduler.ProbeModel`（发对话 + `Read` 工具调用探针）——现在对 `cn:hunyuan-image-alpha` 点「测」就是拿生图模型去发对话调 Read 工具，结果必然报错或被误判「不可用」。接入 miora 后多出 5 个出图模型会放大这个问题，改动只需 3 行：`mdRowHtml` 里 `m.image_generation` 时不渲染该「测」按钮（改显示 `—` 或 `title="出图模型请用 /v1/images 实测"` 的占位），并补一条 `TestAppJS...` 用例钉住出图模型行不出现 `data-test-id`。
- **README.md**：同步 CN 生图默认通道、默认模型变化（`hunyuan-image-alpha` → `hy-image-3.5`）、价格变化（5.71 → 实测 2.18 量级）、无水印特性、尺寸自动对齐规则、`mask` 仍走旧通道、回退规则（仅提交前路由缺失回退）。
- **配置示例与测试**：`config.example.json` + `config_example_test.go` + `AGENTS.md` 结构索引更新。

### 5.6.5 延伸讨论：miora 视频要不要也一起接？（基于真机实测的新建议）

真机实测前，我原本把 miora 视频排除在范围外；**真机拿到回执后，我建议视频可以作为「第二阶段」接着做，因为契约其实高度统一，而且国际版收益比国内更直接**：

**为什么值得做（尤其国际版）**：
- 国际版现状：`/v2/videos` 通道只有 **`global:kling-video-v3`** 一个模型能用（本仓 5 个国际号 + 网关 `/v1/models` 实测一致）。而接上 miora 视频后，国际版直接多出 **`minimax-h3`（MiniMax H3 默认视频模型，支持多模态输入与原生立体声）、`wan-3.0`（万相 3.0）、`seedance-2.5`（S2.5 Video）、`happywan` / `happywan-prime`、`pixverse-video-v7-f`（当前活动限免 0 积分）** 6 个模型！
- 契约与图像高度复用：miora 视频也是 `POST /miora/v1/tasks`（`capability: "video.generate"`）→ `POST /miora/v1/tasks/batch-get`（`data.tasks[]`）→ `artifacts[]` 取 `kind=="video"` 的 `url` → `billing.actual_credit`（字符串）取实扣，取消也是 `POST /tasks/{id}/cancel`。在图像的 `miora.go` 状态机写好后，视频只需要换 `capability`、加视频专属参数映射和轮询超时时长。
- `params` 差异（真机视频实测传入字段）：视频是 `{"type": "text", "prompt": "...", "resolution": "480P", "seconds": 3, "aspect_ratio": "16:9"}`（**多了一个 `type` 字段**，文生视频 `"type":"text"`，图生/参考模式对应其他值如 `"image"`——需按模型 `supportedTools` / `supportsImageUrl` 校验后填）；而图像**没有** `type` 字段，靠 `references` 有无区分文生/图生。

**如果做 miora 视频，本仓现有视频链路必须处理的 3 个差异**：
1. **接口形态不同（异步 vs 长等待）**：本仓 `internal/server/videos.go` 的 `POST /v1/videos` / `/v1/videos/generations` 已经支持 OpenAI 风格 `wait: true/false`（默认异步返回任务 ID 用 `GET /v1/videos/{id}` 查，带 `videoLedger` 任务归属台账）。miora 视频可以直接复用这套 `videoLedger`：提交时拿到 `mmt_...` 作为网关 task ID（或网关生成自己的 ID 映射 `taskID → upstreamTaskID + ownerUID`），查询时调 miora 的 `batch-get` 而不是旧的 `/v2/videos/tasks`！
2. **状态名映射**：miora 终态成功是 **`succeeded`**，而本仓 `VideoTaskState.Done()` 和 `Succeeded()`（`videos.go:81-94`）**已经把 `"succeeded"` 算进完成态了**（`case "completed", "succeeded", "success"`）——这点本仓竟然已经天然兼容！但网关对外的 OpenAI 视频状态映射（`queued/running` → `in_progress`、`succeeded` → `completed`）要确认走 `videoTaskPayload` 正确映射，别漏掉 `"running"` 状态（miora 运行中返回 `status:"running"`，而 `Done()` 只认 completed/failed/succeeded，不影响）。
3. **轮询超时**：miora 付费视频 `minimax-h3` 实测约 **107s** 出片（虽然 `estimatedDurationSeconds` 标 500s），`pixverse-video-v7-f` 实测 **99.7s**。超时建议给 `600s`（`codebuddy2api` 对图像 miora 超时给的 600s），取消时用同一个提交账号 `a` 调 `POST /miora/v1/tasks/{id}/cancel`。并且注意本仓 `VideoTask` 注释强调「任务只能被提交它的账号看到」——miora 同理，`videoLedger` 里存的 `ownerUID` 必须严格传给 miora 的 `batch-get`。
4. **视频参数严格校验（防白扣费）**：视频 `seconds`（如 `pixverse-video-v7-f` 是 3~60s，`minimax-h3` 是 4~15s）、`resolution`（`480P`/`720P`/`768P`/`1080P`/`2K`）必须从该模型 `capabilities` 的 `secondsRange` 和 `resolutions` 里读，客户端传的越界（比如给 `minimax-h3` 传 1 秒）在本地直接 400，**不要发给上游撞 14407 白打号**。

**工期增量评估**：如果图像和视频共用底层 `mioraTaskSubmitAndWait`（参数化 `capability`、`params`、超时），把视频一起做大约只比纯图像方案多 **250~350 行生产代码 + 300 行测试**，主要是 `videos.go` 提交/查询分支、参数校验和视频台账映射。考虑到国际版传统通道只有 1 个视频模型，**做「图像 + 视频一起接」的收益/代价比其实非常高**——建议你拍板是做「先图像」还是「图像 + 视频一起做」。

---

### 5.7 测试清单（没有测试不许合并）

1. **上游协议单测（`internal/upstream/miora_test.go`）**：用 `httptest.Server` 模拟完整 miora 端点：
   - `capabilities` 四种 JSON 包裹形态解析、空 models 视为失败；
   - 尺寸规划矩阵（`1024x1024` → `2048x2048`、比例保持、`resolution`/`size` 互斥校验）；
   - `uploads` 秒传（`reused=true` 不发 PUT）与真传（PUT 到独立 `httptest` URL，**断言 PUT 请求头不含 `Authorization`**）；
   - `tasks` 请求带 `Idempotency-Key`、`params.references` 结构正确、空参考图省略 `references`；
   - `batch-get` 轮询到 `succeeded`：URL 提取、`billing.actual_credit` → `usage.credit` 映射正确；`batch-get` 模拟前 2 次 502、第 3 次成功 → 任务正常完成不重提任务（`tasks` POST 计数必须 `==1`）；
   - 超时与 `ctx` 取消 → 自动调用 `/tasks/{id}/cancel`；
   - 终态 `failed` 带 `error_code=QUOTA_EXCEEDED` 或 `CONTENT_REJECTED` → 映射成正确的 `upstream.ErrKind`。
2. **服务端路由与防重复扣费测试（`internal/server/images_miora_test.go`）**：
   - 默认不传 `model` 走 miora 默认模型；显式 `cn:hunyuan-image-alpha` 走 legacy；显式 `global:hy-image-3.5` 走 legacy；
   - 带 `mask` 请求走 legacy，绝不静默丢 `mask`；
   - **提交前 14401 → 同号回退 legacy 成功**（legacy 被调 1 次，最终模型如实上报）；
   - **提交后（拿到 `task_id` 后）轮询 404/14401/超时 → 绝不调 legacy、绝不换下一个号重发**（断言 legacy 调用 0 次、上游 `/tasks` 总提交数 1 次、其余号 0 次调用——变异判据：把 `submitted` 检查改成 `false` 本用例必红）；
   - miora 返回 429 / 14018 时不回退 legacy，换号/冷却逻辑与 chat 一致；
   - `models.allowed` 白名单不含默认 miora 模型但含 `alpha` 时走兜底；含 `mask` 走 legacy 也受黑白名单约束。
3. **合并与竞态测试**：目录合并后 `GenerationModels("cn")` 包含 miora 模型且不丢 `alpha`、不误伤 `GenerationModels("global")` 与视频模型；跑 `-race`。

---

## 6. 编写方案时已查实的前置代码事实（附行号）

1. **模型页「测」按钮确实会对出图模型发对话探针（现存缺陷，接入 miora 会放大）**：
   - `internal/panel/app.js:2131` 的 `mdRowHtml` **无条件渲染** `<button data-test-id="...">测</button>`（只对档位下拉 `gw` 做了 `m.image_generation` 判断，对「测」按钮没做）；
   - 后端 `internal/panel/modeltest.go` 的 `modelTest` 无条件调用 `p.cfg.Scheduler.ProbeModel(...)`——它发的是「调 `Read` 工具读 `/external/probe-<nonce>.txt`」的**对话能力探针**（`windowprobe.go:97` `capabilityProbeBody`），并判据「必须产出匹配的 `tool_call`」。
   - 也就是说现在点 `cn:hunyuan-image-alpha` 的「测」，就是拿生图模型去对话+调 Read 工具，结果不是上游报错就是判「不可用」。接入 miora 一次性多出 5+ 个 `image_generation` 模型，这个问题会非常显眼。
   - **建议随 miora 一起做**（改动很小、零风险）：`mdRowHtml` 对 `m.image_generation` 不渲染对话探针的「测」按钮（改显示 `—` 或 `title="出图模型请用 /v1/images 实测"` 的提示；不在对话模型测试按钮里偷偷花积分出图）。
2. **裸模型名的默认域解析**：`upstream.SplitRealmPrefix`（`internal/upstream/payload.go:95`）对**没有 `cn:`/`global:` 前缀的裸名恒返回 `realm="cn"`**。而 `imageRouteRealm` 只是把 `hy-image-3.5` 从 `GenerationModels("cn")` 列表里滤掉，并没有改变 `imageModel` 的选号域——所以现在客户端传裸名 `hy-image-3.5` 时，本仓实际是拿 **CN 号去打旧 `/v2/images` 的 `hy-image-3.5`**（而非走 global 的 0.27 积分通道，除非显式写 `global:hy-image-3.5`）。这个事实让「CN 默认走 miora 的 `hy-image-3.5`」非常顺：默认域本来就是 `cn`，接上 miora 后裸名 `cn:hy-image-3.5` 和裸名 `hy-image-3.5` 都能自然落到 CN miora，只要处理好在 global 与 cn miora 同名时的选通道优先级。
3. **面板倍率列已经原生支持出图模型实扣均价**：`app.js:1834` 的 `rateCell` 对 `image_generation` 走 `imageRateCell`（展示 `charge_variants` 分档、`charge_last` 最近实扣、`measured_credit` 账本均价），`panel.go:1243` 的循环也已经在拼这三个字段。所以只要 miora 模型经 `GenerationModels` 出来并写好 `ImageCharges`（尺寸落 `size` 键），面板的「实扣/张」列**自动生效**，不需要新做前端表格列。

---

 模型（`hy-image-3.5-official`、`gpt-image-2.6-sunburst-f`、`nano-banana-3` 等）走 miora。因为 `imageModel()` 已天然支持 `global:` 前缀路由到 global 池选号，前缀解析不用重写。

---

