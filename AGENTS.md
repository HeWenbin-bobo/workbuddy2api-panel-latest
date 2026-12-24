# AGENTS.md — 本项目 AI 协作规则的唯一真源

本项目是 WorkBuddy2API Panel：把腾讯 CodeBuddy 账号变成 OpenAI 兼容 API 的多账号网关（Go 单二进制 + Web 管理面板）。本文件供 AI 编码代理参考；`CLAUDE.md` 仅通过 `@AGENTS.md` 导入本文件。

## 使用导航

| 要做的事 | 先读这里 |
|---|---|
| 了解目录、入口和模块职责 | 下方「项目结构速查」 |
| 文件该放哪、临时产物怎么归档 | 「文件分类与仓库整洁」 |
| 改签到 / 成长任务 / 账号类型分支 | 「面板与引擎判据同源」与「踩过的坑」按关键词检索 |
| 提交、开 PR、处理 issue | 「Git / GitHub 协作规则」 |
| 改 AutoBot 流水线 | 「AutoBot 协作规则」及 `AutoBot.yml` / `.github/workflows/autobot.yml` |
| 发版本 | 「版本发布」（时间标签，禁打 v1.x） |
| 改冷却 / 熔断 / 封禁判据 | 「账号风控语义」+ `internal/pool/transition.go`（状态机唯一权威） |
| 查历史缺陷教训 | 「踩过的坑」按编号/函数/错误文本检索，编号不因整理重排 |
| 合并上游更新 | 「Git / GitHub 协作规则」→「合并上游更新」（含语义冲突核查清单） |
| 参考了哪些外部实现、各自贡献了什么 | 「参考上游与借鉴来源」（`misakano7545/workbuddy2api-panel` 与 `niyouqianma/workbuddy2api-hub`） |
| 验证 / 起服务 / 跑测试 | 「验证与验收」（Docker、node、GOPROXY、浏览器冒烟的具体命令与坑） |

> **当前基线**：Go 1.26.10，全部包跑 `go build ./...` + `go test ./...`（2026-12-24 计数：605 个 `*_test.go`、33 个测试包、898 个跟踪文件、85 个 `TestAppJS*`；以后写新文件后按 `git ls-files '*_test.go' | wc -l` 与 `git ls-files '*_test.go' | xargs -n1 dirname | sort -u | wc -l` 更新，别沿用过时数字）。执行事实以当前代码为准；历史记录用于追溯，不用旧结果替代本轮验收。

> **12-23 融合轮（分支 `feat/upstream-fusion-2026-12-23`，已 ff-only 合入 main 并推送；merge `6670786` 合入 upstream/main `22afd9d`；吸收 `058f025`；merge `5078fba` 合入 `fix/credit-guard-projected-cost`；文档 `7200fdb`/`a3efe6e`）**：
> - **真 merge 上游**：`git fetch upstream` 后 upstream/main 从 `942bfe1` 推进到 `22afd9d`（6 个提交：`313b539`/`977f39f`/`06c4751`/`118f056`/`d2d9d9a`/`22afd9d`，含 PR #424 根路径重定向、PR #425 模型 ID 复制按钮与 22afd9d panel.path 可配置）。`git merge-tree` 预演仅 `internal/panel/app.js` 冲突，`git merge --no-ff --no-commit upstream/main` 后两处冲突（`api()` 与 `btnLogExport`）保留本地超时/中止与 fetch+blob 导出实现、采纳上游相对路径 `api/...`，`node --check` 通过。上游带入：① `panel.path`（默认 `/panel`；`NormalizePanelPath` 校验 `[A-Za-z0-9_-]` 片段并拒绝根路径与保留顶层路由 `v1/v2/admin/healthz/metrics/status/mcp/messages/codex`；`panelAt` 把外部前缀改写成内部 `/panel/*`；`isPanelPath` 豁免跨站写闸与 IP 黑名单；根路径 `/` 不再 302 跳转改 404；`config.example.json` 加 `"path": "/panel"`）；② 「模型与档位」每行模型 ID 复制按钮 `button.mid-copy[data-copy-id]`（`copyText` + toast `已复制模型 ID：<id>` / 失败 `复制失败，请手动选择模型 ID：<id>`，`internal/panel/model_copy_frontend_test.go`）；③ `app.js` fetch 改相对路径。
> - **语义修正（关键）**：上游 22afd9d 注释写明 panel.path「改了需重启」，但 `restartRequiredFields` 漏列——面板会误报「已保存并立即生效」而实际访问路径没变。补 `changed("panel.path", current.Panel.Path, next.Panel.Path)`（`cmd/server/main.go`）+ `TestRestartRequiredIncludesAllAssemblyFields` 断言（`cmd/server/config_save_test.go`），并入 merge 提交。
> - **参考仓巡查（只读，未整仓搬运）**：`niyouqianma/workbuddy2api-hub` v2.8.5（`386e8bc`/`4680df4`，HEAD `4680df4`）逐项对照：① `merge_catalog` 在 primary 目录存活时不再混入静态快照独有旧 id、无有效 credits 的模型不进对外目录（#209）——本仓 `/v1/models` 的 `modelList` 纯动态（`fetchDynamicModels` 失败/无号 → 空列表，无静态兜底），`generationModelEntries`/`paidVariantEntries` 只来自最近一次上游目录解析旁路留存，不存在「静态快照旧 id 混入」问题，不搬；② 「网关模型清单」勾选约束 `/v1/models`、`/codex/models` 发现（#210，带 X-Panel-Token 旁路）——本仓对应能力是 `models.allowed` 白名单（热生效、覆盖 `/v1/models` + `/codex/models` 同源 `modelList`），语义等价且更强，不搬；③ Windows `CREATE_NO_WINDOW`（#212，pythonw 无控制台父进程拉起子进程弹窗）——本仓仅 `internal/updater/process_windows.go`（已 `setHiddenWindow`）、`cmd/server/browser.go`、`desktop_windows.go` 的 explorer，无 pythonw 监管进程，不适用；④ SQLite 账本字节空洞容错（#213）——本仓用量/状态为 JSON 文件，无 SQLite 账本，不适用；⑤ `PriceRefresher` 启动补抓/失败 15 分钟重试/未定价候选上限 8（#211）——本仓无定价刷新器，不适用；⑥ CodeArts/小浣熊定时 token 保活与 `/v1/models` 元数据（#206/#208）——本仓无 CodeArts/小浣熊通道，不适用；⑦ 账号表「入库时间」列（默认隐藏，`wb.accounts.hiddenColumns.v3`）——本仓账号表无列隐藏体系、auth 无 addedAt 字段，属可选增强未吸收；⑧ 总览国际版/国内版积分卡「7天内到期 XX 积分」副行（#214）——本仓已由 `summarizeRealmCredits` 的 `exp7` + `sCreditsExpBadge` / `renderRealmCreditTile` 的 `7日内到期 N` 展示（口径同源），等价不搬；⑨ 模型目录测试面板 token 401（#207）——本仓面板测试走自身鉴权，无此问题。`3304711297/workbuddy2api` HEAD `87368e6`（`27b7292` 吸收上游 #63 三项边界修复）：① cooldown 到期时间 RFC3339 显式偏移优先——本仓 12-22 已给 `parsePackageEndTime` 补过，**本轮补限流重置文案**：`ParseRateReset`（`internal/upstream/client.go`）改为显式时区偏移优先（EN 正则允许 T 分隔/小数秒/Z/±HH:MM/±HHMM/UTC±N 后缀，新增 `normalizeResetZoneSuffix`），无偏移仍按 UTC+8 墙钟，新增 `TestParseRateResetExplicitOffset`（`client_test.go`）；② Anthropic 流延迟 `tool_use` 开块直到 name 到达并缓冲参数——本仓 `/v1/messages` 适配器已有同口径（`internal/server/messages.go` 无名调用不开块、开块时整段补发缓冲参数、`closeAndStop` 跳过无名调用，见 README「首片无 name 的工具调用不丢 name」行），等价不搬；③ RE2 不支持 pattern 手写检测漏判（`\G \Z \R \h \K (?# (?x (?P=` 与字符类内误判）——本仓 `re2Pattern` 一律 `regexp.Compile` 由 Go RE2 原生判定，不存在漏判，不搬。`yreidev/workbuddy2api-panel` HEAD 仍 `1fc0c6d`（1.16.0），无新提交。
> - **验收（12-23）**：容器 `wb-test1`（`wb-gonode:1.26` = golang 1.26.12 + node v20.19.2）`go build ./...`、`go vet ./...` 通过；`go test -count=1 -v ./...` **33 包 ok / 0 FAIL / 3018 PASS / 24 SKIP / 85 个 `TestAppJS*`**（merge `6670786` 与吸收提交 `058f025` 之后各跑一遍，两次计数相同）；`go test -race` 6 包（pool/upstream/panel/scheduler/server/cmd/server）ok、0 DATA RACE；隔离实例 `wb-smoke7`（+ mock 上游 + 自签 CA + hosts + 宿主机 Playwright 真 Chrome）全细节 E2E **526/526 PASS / 0 FAIL**（0 page JS 错误、0 未预期 console 错误、0 5xx；22 条 409 批量互斥噪声、4 条 400/422 负向输入预期；含本轮新增 15 条：模型 ID 复制按钮 5 条、根路径 404 与 `/panel/` 仍 200 等 3 条、`panel.path` 非法值 400 / `/secret-x` 保存 `restart_required=[panel.path]` / 落盘 / 重启前仍 200 / 改回清零 / 尾斜杠接受 7 条；其中 credit-guard 断言按本分支状态（无 `fix/credit-guard-projected-cost` 提交）改为记录「仅按余额判」的现状：大请求放行 200、无 `credits_held` 字段、并发第二笔放行）；**自定义路径实测**：把 `panel.path` 设为 `/secret-x` 重启实例后启动横幅打印 `控制台 http://127.0.0.1:7863/secret-x/`，宿主机真 Chrome 打开 `/secret-x/` 登录→overview 15 账号→切 accounts/models/packages/config 四视图→账号表 15 行，全部 API 走 `/secret-x/api/...`、`/`、`/panel/`、`/panel/api/overview` 均 404，**13/13 PASS**（0 JS 错误、0 5xx）。**未覆盖**：真实上游账号链路（mock 上游 + 单测覆盖）；`fix/credit-guard-projected-cost`（`7ff9ca2`）仍单独挂在分支未合入本分支。
> - **文档**：README「与上游的差异」表补 22afd9d 行（panel.path + 模型 ID 复制按钮 + 根路径 404）与限流重置显式偏移行；基线计数更新 893 跟踪文件 / 602 `*_test.go` / 33 测试包 / 85 `TestAppJS*`；「版本发布」补明「发 Release 的命名必须参考上游的 releases 命名规则，且每次 Release 都要有 history 正文」。
> - **合入保留积分 / 积分保底修复分支（用户要求）**：`git merge --no-ff fix/credit-guard-projected-cost`（提交 `7ff9ca2`，12-22 修复轮）自动合并零文本冲突（AGENTS.md / README.md / internal/panel/index.html / internal/server/handler.go 均自动合，`handler.go` 的选号调用保留 22afd9d 的 `panelBase`/`panelAt` 又切到 `PickByUIDForModelTokensHold` / `PickExcludingForRealmTokensHold` 等带预估占用版本）；合并后（容器 `wb-test2`）`go build ./...`、`go vet ./...` 通过，`go test -count=1 -v ./...` **33 包 ok / 0 FAIL / 3031 PASS / 24 SKIP / 85 个 `TestAppJS*`**（3018 + credit-guard 新增 13 例），`go test -race` 6 包（pool/upstream/panel/scheduler/server/cmd/server）ok、0 DATA RACE；隔离实例 `wb-smoke8` + mock 上游 + 自签 CA + hosts + 宿主机 Playwright 真 Chrome 全细节 E2E **526/526 PASS / 0 FAIL**（0 page JS 错误、0 未预期 console 错误、0 5xx；22 条 409 批量互斥噪声、4 条 400/422 负向输入预期；credit-guard / media-hold 断言全部按带 hold 的预期通过：大请求 503 `floor=1`、`credits_held≈2.74`、并发第二笔 503 `reserve=1`、视频提交后 `credits_held=104`、终态释放并扣 57.14；首跑 1 条日期相关失败为测试夹具问题——种子行固定 2026-12-23，跨天后「今天」预设只剩当日实时行，断言改为日期无关后复跑全绿）；自定义 panel.path 浏览器实测也在融合后的 HEAD `5078fba` 上重跑：`wb-smoke9` 同一二进制把 `panel.path` 设为 `/secret-x` 重启后真 Chrome 打开 `/secret-x/` 登录→overview→accounts/models/packages/config 四视图→账号表 15 行→模型 ID 复制按钮 toast `已复制模型 ID：cn:fast-model`，全部 API 走 `/secret-x/api/...`，`/`、`/panel/`、`/panel/api/overview` 均 404，**14/14 PASS**（0 JS 错误、0 5xx）。
> - **收尾（12-24，用户指示「保存进度 / 整理文件 / 更新 AGENTS.md / commit / push / 合回 main」）**：checklist 实查——`git status` 干净、无未跟踪文件、无子目录残留 `.omc/`、`scripts/__pycache__` 不存在、`.playwright-mcp/` 不存在；根目录 16 个受跟踪文件 + 忽略目录 `.idea/`/`.omc/`/`.remember/`（`.omc/` 562K：2 份计划稿 + `smoke-20261220` 4 张截图 + OMC state/checkpoints，属运行态素材，按「先看清再处理」保留不入库）；全仓 **898 跟踪文件 / 605 个 `*_test.go` / 33 测试包 / 85 个 `TestAppJS*`**（12-24 实数）；`/tmp` 临时 E2E 脚本与容器（`wb-smoke8`/`wb-smoke9`/`wb-test1`/`wb-test2`）已全部清理。本轮全部代码与文档提交的验证已在分支上跑完（build/vet、33 包 ok/3031 PASS/-race 6 包/真 Chrome E2E 526/526 + 自定义 panel.path 14/14），**无未验证项**，按授权 `git switch main && git merge --ff-only feat/upstream-fusion-2026-12-23 && git push origin main`。**「每次 commit 都要写详细到底做了什么」规则**见「提交与分支」第 3 条（本轮 `6670786`/`058f025`/`7200fdb`/`5078fba`/`a3efe6e`/本收尾提交均按该格式写 body）。

> **12-22 保留积分 / 积分保底修复轮（分支 `fix/credit-guard-projected-cost`，已合入 `feat/upstream-fusion-2026-12-23`，merge 提交见下）**：
> - **用户报告**：设置保留积分 / 积分保底 50/100，余额仍被打到 0。
> - **根因**：① 旧判据只看**当前余额**——余额 120、保留线 50、保底 100 的号，一笔 100+ 积分的请求（长上下文 / 高档位思考）照样放行，一笔或一波并发就把余额打到 0；② 并发请求都看到同一份旧余额，没有「在途预估占用」，多个请求同时通过检查各自放行；③ 上游调用期间无成本占用，`NoteModelCost` 只在响应带 `usage.credit` 时事后扣减，并发窗口内余额恒为旧值。
> - **修法（对照 hub #442 的 `credit_held` + `wb_credit_cost.estimate`）**：① `internal/upstream/cost_estimate.go` 新增 `EstimateCostTokens(body)`（输入估算 + 输出预算，输出取显式 `max_tokens`/别名，缺省 4096；图片 data URL 每张 1600 token 不按 base64 字符算）；② `internal/pool/cost_estimate.go` 新增 `requestCostEstimateLocked`（本地实测 `CostPer1k` 优先，缺省按目录倍率 × 1/7300 积分/token 兜底；免费/未知 → 0）；③ `pool.entry.creditsHeld` + `HoldCredit`/`ReleaseCreditHold`，`reserveBlockedWithCost` / `floorBlockedForRealmModel` / `projectedFloorBlocked` / `mediaReserveBlocked` 全部按「余额 − 在途占用 − 本次预估」判（无预估时保留旧语义）；④ 选号与占住**同一把锁内原子完成**：`PickExcludingForRealmTokensHold` / `PickExcludingForRealmCostHold` / `PickByUIDForModelTokensHold` 返回 `(acct, held)`，handler / images / videos 全接入；`releaseHeld`/`fail`/`failKeepBinding`/函数出口 defer 与 Acquire 失败路径统一退回；⑤ 视频提交的占用转交台账 `videoTaskOwner.releaseCredit`，终态（completed/failed）/淘汰/重复 task id/`videoTaskTTL` 定时兜底退回；⑥ `Status.CreditsHeld` 透出（`credits_held`），`NoPickForRealmTokens` 归因按预估复刻；⑦ 面板 `index.html` 积分保底/保留积分 hint 与 README「保留积分 / 积分保底」行同步。
> - **验收**：`wb-gonode:1.26` 下 `go build ./...`、`go vet ./...` 通过；`go test -count=1 -v ./...` **33 包 ok / 0 FAIL / 3023 PASS / 24 SKIP / 84 个 `TestAppJS*`**（新增 `internal/pool/credit_projection_test.go` 8 例、`internal/upstream/cost_estimate_test.go` 1 例、`internal/server/credit_projection_test.go` 4 例）；`go test -race` 5 包（pool/upstream/server/scheduler/panel）ok。**未覆盖**：真实上游账号链路（预估单价取本地台账/目录倍率，真实扣费口径以单测为准）；未做浏览器冒烟（仅改了 `index.html` 两行 hint 文案，未动 JS 逻辑与结构）。
> - **踩坑 46**：积分闸门的「余额」必须是「当前余额 − 在途预估 − 本次预估」，只比当前余额的闸门在并发与单笔大请求下都会被穿透；选号与占住必须同锁原子完成（先选后占会被并发插队）。

> **12-22 本轮（分支 `feat/upstream-fusion-2026-12-22`，merge 提交 `3b96593` 合入 upstream/main `942bfe1`）**：
> - **真 merge 上游**：`git fetch upstream` 后 upstream/main 从 `33505d9` 推进到 `942bfe1`（新增 1 个提交 `feat(panel): 吐字速率折线空档改淡虚线连接并标注段数`）。`git merge-tree` 预演零冲突，`git merge --no-ff --no-commit upstream/main` 自动合并干净。上游改动：`internal/panel/app.js` 的 `renderUsageSpeedChart` 在无样本空档两侧有效点之间画 `<line class="speedgap">` 淡虚线（不画 0 tok/s）、统计 `gapCount`、图注追加「· 空档 N 段（虚线 = 该小时无非流式速率样本）」并同步 `note.title`；`index.html` 加 `.uschart-body .speedgap` 样式（accent 色、1.2 宽、3 3 虚线、0.4 透明度）；新增 `internal/panel/usage_speed_gap_frontend_test.go`（`TestUsageSpeedChartGapBridge`）。本地上一轮修复（`btn.parentNode.insertBefore`、`resolveGatewayEffortJS`）原样保留。
> - **参考仓巡查（只读，未整仓搬运）**：`niyouqianma/workbuddy2api-hub` 12-22 新提交 `0607710`（v2.8.4：SSE 写超时 1s→30s #203、Go MCP 鉴权与 `/v1/tools/*` 转发 #205、身份版本 CLI 2.191.3 / VSCode 1.151.1 / OpenAI Node SDK 7.2.0、`X-Agent-Core: agent-cli`、RE2 不支持 pattern 字符类漏判修复、`refresh_revocation_confirmed` 优先、`_package_expire_epoch` 显式时区偏移优先、弹窗交互修复）与 `16cef47`（`soonest_today_expiring_ts` 按 UTC+8 当日午夜）。逐项对照：① 本仓 Go `http.Server` 未设 `WriteTimeout`（只设 `IdleTimeout` 流中空闲上限），不存在 SSE 1s 写超时问题，不搬；② 本仓 `POST /mcp` 已是原生实现（`internal/server/mcp.go`），无 Go/Python 双内核转发问题；③ 身份版本本仓按官方分发包静态取证钉死 CN 5.13.2/CLI 2.185.0、GL 5.12.5/CLI 2.181.0，hub 的 CLI 2.191.3 是另一套版本线，不套用；④ RE2 pattern 本仓 `re2Pattern` 一律 `regexp.Compile` 校验，Go RE2 原生拒绝 `(?P=)`/`(?#)`/`(?x)`/`\G`/`\Z`/`\R`/`\h`/`\K` 与字符类内误判，不存在 hub 手写检测器的漏判；⑤ `refresh_revocation_confirmed`：本仓 `MarkRenewDead` 已区分 `renew_dead`/`session_dead` 且禁用需人工 revive，等价；⑥ **吸收 1 项**：`parsePackageEndTime`（`internal/upstream/client.go`）优先解析 RFC3339/ISO-8601 显式时区偏移（含 `Z`、`+0800`、`YYYY-MM-DD HH:MM:SS±HH:MM`），无偏移仍按 UTC+8 墙钟；新增 `TestParsePackageEndTimeExplicitOffset`（`billing_expiry_cycle_test.go`）；⑦ 到期「今日午夜」本仓 `cst` 已统一 UTC+8 自然日，等价。`yreidev/workbuddy2api-panel` 最新仍是 `1fc0c6d`（1.16.0），无新提交。
> - **发版命名/历史规则（写进「版本发布」）**：按用户要求，AGENTS.md「版本发布」补明 releases 命名参考上游规则（`v<上海时间 YYYY.M.D.HHMM>`、Release 标题 = 标签、`--generate-notes` 生成 `## What's Changed` + `**Full Changelog**` compare 链接，或手写中文 `## 本次发版包含` / `### 新增` / `### 修复` / `### 验证` 结构），每次 Release 必须有 history 写清做了什么。
> - **验收（12-22）**：容器 `wb-smoke5`（`wb-gonode:1.26` = golang 1.26.12 + node v20.19.2）`go build ./...`、`go vet ./...` 通过；`go test -count=1 -v ./...` **33 包 ok / 0 FAIL / 3010 PASS / 24 SKIP / 84 个 `TestAppJS*`**；`go test -race` 6 包（pool/upstream/panel/scheduler/server/cmd/server）+ 改动后 `internal/upstream` 单包 `-race` ok；隔离实例 `wb-smoke5` + mock 上游 + 自签 CA + 宿主机 Playwright 真 Chrome 全细节 E2E（重建二进制后重跑）：**476/476 PASS / 0 FAIL**，0 page JS 错误、0 未预期 console 错误、0 5xx（15 条 409 批量互斥噪声、4 条 400/422 负向输入预期）。**未覆盖**：真实上游账号链路（全部由单测/契约测试 + mock 上游 E2E 覆盖）。
> - **文档**：README「与上游的差异」表补 942bfe1 行（吐字速率折线空档淡虚线 + 空档 N 段标注）；基线计数更新 891 跟踪文件 / 600 `*_test.go` / 33 测试包 / 84 `TestAppJS*`。
> - **收尾（12-22，提交 `b4043f1` 之后）**：按用户指示「保存进度 / 整理文件 / 更新 AGENTS.md / commit / push / 合回 main」完成收尾——本段与下方「文件分类与仓库整洁」的 12-22 复查记录即本轮收尾更新；checklist 实查结果：`git status` 干净、无未跟踪文件、无子目录残留 `.omc/`、`scripts/__pycache__/` 不存在、`.playwright-mcp/` 不存在；根目录 16 个受跟踪文件 + 忽略目录 `.idea/`/`.omc/`/`.remember/`（`.omc/` 内为 2 份计划稿 + `smoke-20261220` 截图，共 527K，按「先看清再处理」保留不入库）；全仓 891 跟踪文件（`internal/` 812 / 30 包、`cmd/` 45、`scripts/` 11、`.github/` 7、根 16）。本轮全部代码提交（`3b96593` / `c1e64e1`）的验证已在分支上跑完（build/vet/33 包 ok/3010 PASS/-race 6 包 + upstream 单包/真 Chrome 476/476 E2E），**无未验证项**，故按授权 `git switch main && git merge --ff-only feat/upstream-fusion-2026-12-22 && git push origin main`。**「每次 commit 都要写详细到底做了什么」规则**见「提交与分支」第 3 条（`3b96593`/`c1e64e1`/`b4043f1`/本收尾提交均按该格式写 body）。

> **12-19 本轮（`check/upstream-2026-12-19` → merge `9e1638a` 已合 main 并推送；调研分支 `research/upstream-fusion-2026-12-19`）**：
> - **真 merge 上游**：把 `upstream/main`（`117210a`，相对上次基线 `6cc1616` 共 59 个提交）**真正 merge** 进 main（merge commit `9e1638a`，父 `06b40ec` + `117210a`），`git rev-list --left-right --count main...upstream/main` 从 `65 59` 变为 `76 0`，GitHub compare 显示 ahead 76 / behind 0，**消除「59 commits behind」横幅**。此前只 cherry-pick 等价内容永远不减 behind（git 只看祖先关系）。
> - **35 个冲突文件逐个解决**：保留本地实现——请求级脱敏会话（`redact.go`/`redact_test.go`/`sse.go`/`payload.go`/`payload_test.go`，上游是进程级全局表）、CN 5.13.2 指纹与 5 个身份测试（`headers.go`/`desktop.go`/`loginsite.go`/`client_identity_test.go`/`cn_contract_test.go`/`fingerprint_test.go`/`ua_family_test.go`/`useragent_test.go`）、11115/11-128/promptRetryUID 重试链（`handler.go`）、本地主题三态 `TestAppJSThemeCycle`；取上游——`toolonly_enabled`、`expiring_today_first`、`codexmodels.go`、`aftertools.go`、`responses.go` phase/唯一 ID、付费变体去重、`restartRequiredFields` 的 `maps.Equal`/`slices.Equal`、`app.js` 的 `decimate`/侧栏收起/模型规则到期同步、修好的 `TestAppJSTopLevelSmoke`（去掉 `has(){return true}` Proxy）与 `TestAppJSTokenUnitToggle`。
> - **语义冲突修正（关键）**：① 上游 `NoteModelCost` 的 `if tokens <= 0 { return }` 被合并带进来，`TestNoteModelCostZeroTokensStillDeducts` 变红——删掉该 return，恢复本仓 H-6（tokens=0 仍写 0 单价 modelCost 条目 + 扣余额，见踩坑 27）；② 上游 11153 分支的 `acct.Nickname` 直读改成 `NicknameValue()`；③ 上游 `internal/server/models_stale_test.go` 的 `var calls int` 在两个并发 goroutine 里 `calls++`，`-race` 报 DATA RACE——改 `atomic.Int32`；④ 合并把 `frontend_test.go` 的 `encoding/json` 导入与 ThemeCycle 测试弄丢/换成上游 `ThemeThreeState`（本地 app.js 标题文案不同会挂），已恢复本地 ThemeCycle + 导入。
> - **验收**：Docker `golang:1.26` + node v20.19.2，`go build ./...`、`go vet ./...` 通过；`go test -count=1 -v ./...` **33 包 ok / 0 FAIL / 2930 PASS / 24 SKIP / 80 个 `TestAppJS*`**；`go test -race` 5 个关键包（pool/upstream/panel/scheduler/server）全 ok。**未做**：真机上游账号复测、真实浏览器渲染冒烟（本轮只跑 node 级 `TestAppJS*` + `TestAppJSTopLevelSmoke`）。
> - **后续调研（`research/upstream-fusion-2026-12-19`，仅文档未改代码）**：直接上游已 100% 融合（behind 0）；上游 4 个未合 `autobot/*` 分支仅剩 `prompt.token_budget` 配置键未接线（`payload.go` 有 `PromptInputLimit`/`trimToTokenBudget` 无调用方）与 `config.forward` 旁路反代（产品决策）；参考仓可借鉴 4 小项（hub `6ed5eed` 的 `/v1/messages` 顶层 `effort`、`cch=` 计费头清洗、SSE 顶层 `credit` 采集，yreidev `10dc388` 的 refreshToken 一次性重放防护）与 3304711297 的 `textParts` 裸字符串。计划见 `.omc/plans/upstream-fusion-improvements-2026-12-19.md`（不入库）。

> **12-20 本轮（分支 `feat/upstream-fusion-improvements-2026-12-20`，按 `.omc/plans/upstream-fusion-improvements-2026-12-19.md` 实施第 1、2 批 6 项）**：
> - **A-1 `prompt.token_budget` 接线**：`Config.Prompt.TokenBudget`（默认 0 关；负数/超 2,000,000 拒绝）+ `Client.PromptTokenBudget atomic.Int64`；`prepareBodyOptSessBudget` 在 `trimHistory` 后、tool 配对前调 `trimToTokenBudget(obj, PromptInputLimit(obj, tokenBudget))`；`main.go` 启动 + `saveConfig` 两处热注入；`config.example.json` + `config_example_test.go` 断言；面板 `index.html`/`app.js` 输入框（`CFG_MAP.token_budget`）。
> - **A-2 `/v1/messages` 顶层 `effort`**：`effortFromMessages` 优先级 `output_config.effort` → 顶层 `effort`（trim+小写）→ `thinking.budget_tokens`；`validateMessagesEffort` 拒绝非字符串/空串/纯空白（400）；与 `thinking.type=adaptive` 同发不拒。
> - **A-3 `cch=` 计费头清洗**：`sanitizeKvRe` 扩为 `(?:cc_[a-z0-9_]+|cch)`；`sanitizeFeatures` 加 `"cch="`，`hasFingerprint`/`sanitizeTextWith` 用 `containsFoldASCII(text, "cch=")` 兜大小写；空值 `cch=;` 也剥。
> - **A-4 Responses `textParts` 裸字符串**：数组里的 `string` 元素（非空）按序保留（此前只取 map 的 `text`）。
> - **B-1 SSE 顶层 `credit` 采集**：`chatStatsReader`（流式统计）、`continueReader`（跨段续写，含 `toolOnlyFrame`）、`upstream.Aggregate`（非流式聚合）三处同时观察 chunk 顶层 `credit`（不在 usage 内）：最大合法值、非法值覆盖先前值；与 `usage.credit` 取大值、无 usage 时补建，客户端可见 usage 标 `credit_source=upstream_response`；`continueReader` 段末 `flushSegUsage`/`billedUsage` 折算进 `segUsage`/`r.usage`。
> - **B-2 refreshToken 一次性重放防护（对照 yreidev 10dc388）**：`refresh` 成功后 `persistRefreshed` 立即 `SaveAtomicRetry`（不依赖调用方，失败打 ERR）；12153 时 `adoptNewerTokensFromDisk` 回读磁盘（`safefile.Read`，单调到期守卫，不倒退）并重试一次（以采纳后令牌为新基线）；`refreshAttemptTrace`（httptrace）+ `isPreSendNetError` 只把发包前失败标 `preSendRefreshError`；`IsSafeRefreshRetry` 放行 preSend + 429，拒绝 5xx/12153/已写出后超时；scheduler `runKeepalive` 的 5 分钟重试闸改用 `IsRefreshThrottled(err) || IsSafeRefreshRetry(err)`。
> - **语义耦合修正（关键）**：`RefreshToken` 现在自己落盘，导致 `panel/import.go` 的「覆盖前求证」把**候选**凭据写进了正式账号文件——`TestImportCockpitKeepsCredentialWhenVerifyFails` 当场变红（refreshCalls=2）。修法：`verifyImportOverwrites` 求证期间临时清空候选 `a.FilePath`（新令牌只留内存），通过校验后 `commit` 再落盘。变异判据：去掉这处清空，该测试立刻红。
> - **验收**：Docker（`wb-gonode:1.26` = golang:1.26 + node v20.19.2）`go build ./...`、`go vet ./...` 通过；`go test -count=1 -v ./...` **33 包 ok / 0 FAIL / 2965 PASS / 24 SKIP / 82 个 `TestAppJS*`**；`go test -race` 6 包（pool/upstream/panel/scheduler/server/cmd/server）ok；10 项变异判据全部 KILLED；隔离实例 + 宿主机 agent-browser 真实 Chrome 冒烟：登录后 13 个视图逐个真实点击全部 shown、0 console/0 errors、配置页「输入 token 预算」回显 0→填 50000→保存→回读 50000（`热生效完成；需重启字段 0 个`）→重载仍 50000→改回 0→回读 0，截图目视正常；`/v1/messages` 顶层 `effort:123` 返回 400。**未覆盖**：真实上游账号打 12153/refresh 轮换（全由单测/契约测试覆盖）。

> **12-21/22 融合轮（分支 `feat/upstream-fusion-2026-12-21`，merge 提交 `032612f` 合入 upstream/main `33505d9`）**：
> - **真 merge 上游**：`git fetch upstream` 后 upstream/main 从 `117210a` 推进到 `33505d9`（本地基线相对上游落后 27 个提交，其中 `b973708`(#407)/`409d86f`(#409) 已由 12-20 轮本地提交等价吸收、由 merge 补齐祖先关系）。`git merge --no-ff --no-commit upstream/main` 后 8 个冲突文件逐个手工解决（app.js loadModels 取上游 `/panel/api/overview` 并行请求补 model_locks；continue.go 保留本地 attachUsageToTerminal 并采纳 #418 断流 error 帧；handler.go 采用上游 600714a `HasExpiringFirstCandidate` 新版 resolveSticky；modelrules_expiry_test.go 保留本地 mrAccNote 断言；fallback_sticky_test.go 取上游；taskjobs.go 保留本地 `.bad-` 留证改名；balance.go 取上游 flushMu+dirty 恢复并删本地 retryDirty；config.example.json 取上游 26 个缺项并去重 routes）。**踩坑 44**：上游曾先只推测试（ff1f2c9/9234433/db4f7e5/419e182），生产实现随后才推（172c639/9c6a652/8bbd685/c6506b7/7376163 等）；第一次 merge 后跑测试 12 项红，核对 `git log upstream/main` 发现新提交后 `git merge --abort` 重来，全绿。**教训：merge 前先 `git fetch upstream` 确认 HEAD 没再动，merge 后跑测试若红先看上游是否刚推了生产实现**。
> - **本地测试适配 #418**：`internal/server/usage_terminal_test.go` 的 `TestContinueReaderTruncationTerminalCarriesUsage` 改为断言断流补 error 帧（`code:upstream_stream_interrupted` 恰好一条、位于正文之后、不出现 `finish_reason=length`）、usage 恰好一条且为合法纯 usage 帧 `choices:[]`（或并入终态帧）、无假 choice+usage 帧。
> - **上游本轮带来的能力（已合入）**：#418 断流收尾改补 error 帧（chat error 帧 / responses `response.failed` / messages `event: error`；非流式 Aggregate 仍用 length）；到期积分优先清仓硬路由 1~7 日窗口（`pool.expiring_first_days` + 面板窗口下拉 1/2/3/4/5/6/7 日）；到期硬路由仅命中候选时绕过会话粘性（`HasExpiringFirstCandidate`，成功仍 Bind）；#419 首条 tool 结果前 system/developer 插入消息后移；#420 跟随上游限流行标「不拦截」；#417 OpenCode 2.x providers/package/settings 模板；#414 配置页语音合成/识别开关；积分到期分布改「账号 × 剩余天数」矩阵 + 热力药丸；落盘写侧互斥/坏文件降级/失败恢复 dirty（balance/quotascan/ratelimit/usage/taskjobs）；首片无 name 工具调用不再吞掉后到的 name + messages 参数缓冲；入站体超限统一 413 `payload_too_large`（search/fetch/audio/video/mcp/watermark）；面板跨站写闸（非 GET/HEAD 且 Sec-Fetch-Site/Origin/Referer 跨站证据 → 403 `cross_site_request_blocked`；Sec-Fetch-Site 优先，反代改写 Host 不误拦）与 `Cache-Control: no-store` 统一头；`transferRollback` 标记落盘失败带 `warning`；`panel.poll_interval_sec` 进 `restartRequiredFields`；`config.example.json` 补 26 个缺项 + `TestConfigExampleCoversAllConfigKeys` 覆盖守护。
> - **参考仓巡查（只读，未改代码）**：`niyouqianma/workbuddy2api-hub` 新提交（PR #200 11140 持久停用、PR #201 refresh 吊销 vs 本地过期区分、`soonest_today_expiring_ts` UTC+8 修正）：本仓 11140 已是永久 Disable + 人工 revive、`MarkRenewDead` 已区分 renew_dead/session_dead、到期按 UTC+8 自然日计算，均已有等价机制，无需搬运；`yreidev/workbuddy2api-panel` 1.16.0（dae2eff 面板积分统计排除禁用号、6042d76 socks5/socks5h 区分、03d8dbd 负优先级、c522623 国际版签到/IsAlreadyCheckin 严格前缀）：本仓 disabled 号 `credits=0` 且到期合计已剔除禁用号、transport 已区分 socks5（本地解析）/socks5h（代理解析）、`IsAlreadyCheckin` 已有失败硬词优先且 12-20 轮刚加 1002/1003 非故障，均已有等价或更强实现；**未吸收**：yreidev 的 `daily_credit + bonus_credit` 签到积分求和、`TCACA_code_053_E7ena9i4Ov` 一次性包码表（本仓无 freePackageCodes 表结构，属可选增强）。
> - **验收（12-22）**：Docker `wb-smoke4`（`wb-gonode:1.26` = golang 1.26.12 + node v20.19.2）`go build ./...`、`go vet ./...` 通过；`go test -count=1 -v ./...` **33 包 ok / 0 FAIL / 3008 PASS / 24 SKIP / 84 个 `TestAppJS*`**；`go test -race` 6 包（pool/upstream/panel/scheduler/server/cmd/server）ok；重建隔离实例（容器 `wb-smoke4` + mock 上游 + 自签 CA + hosts）+ 宿主机 Playwright 真 Chrome 全细节 E2E **476/476 PASS / 0 FAIL**（0 page JS 错误、0 未预期 console 错误、0 5xx；22 条 409 批量互斥噪声、4 条 400/422 负向输入预期响应）；截图目视抽查 packages/logs/accounts-holds 正常。测试期望更新两处：到期合计日期改按当前日期无关断言（/国内版/+/国际版/），积分构成到期分布改断言新矩阵（`.mx-name` + `.pk-pill` ≥3 + 剩余天数）。**未覆盖**：真实上游账号链路；未吸收的 yreidev 两小项。
> - **文档**：README「与上游的差异」表补本轮合入能力行；基线计数更新 890 跟踪文件 / 599 `*_test.go` / 33 测试包 / 84 `TestAppJS*`。

> **12-21 本轮（分支 `feat/upstream-fusion-improvements-2026-12-20` → 合 main；提交「fix(panel): 模型「测」弹框 insertBefore 崩溃 + 网关档位降级提示按当前下拉重算 + 浏览器全细节 E2E」）**：
> - **背景**：12-20 第二轮合入后用户要求「浏览器要全部细节都进行测试」。搭了隔离容器（`wb-smoke3` = `wb-gonode:1.26`）+ 本地 mock 上游（HTTP 18900–18904 + TLS :443 + CONNECT 隧道代理，`/etc/hosts` 把 `copilot.tencent.com`/`www.workbuddy.cn`/`www.codebuddy.cn`/`www.workbuddy.ai`/`www.codebuddy.ai`/`api.github.com`/`github.com`/`models.dev` 指到 127.0.0.1，自签 CA 进系统信任库）+ 宿主机 Playwright 真 Chrome，写了一份 476 条断言的 `e2e2.js`，覆盖 13 个视图的全部交互（筛选/弹窗/行内动作/批量动作/导出/任务/配置字段组）与 API 级链路（`/v1/messages` effort、`/v1/responses` 有状态、SSE 帧形态与 credit、6004 降级、11140 连坐、401 失效潮、`/status`、`/healthz`）。跑 9 轮修测试断言/顺序，最终 **476/476 PASS、0 FAIL**。
> - **真实缺陷 1（`internal/panel/app.js` 行内「测」按钮）**：`cell.insertBefore(box, btn)` 抛 `NotFoundError`——`btn` 包在 `<div style="margin-top:4px">` 里不是 `td` 直接子节点（issue #334 回归，origin/main 同病）。改 `btn.parentNode.insertBefore(box, btn)`。新增 `internal/panel/modeltest_picker_frontend_test.go`（最小 DOM 桩复现真实父子结构，旧写法必抛 NotFoundError，已做变异验证）。
> - **真实缺陷 2（`internal/panel/app.js` 配置页「默认网关档位」降级提示）**：原实现拿后端按**已保存**策略算的 `gateway_effort_wanted` 与新选档位对比，未保存时永远为空/误报（默认 high 显示 2 个模型降到 medium，改成 max 反而空白）。改为前端用模型条目的 `supported_efforts` + 已保存的 `thinking.model_defaults`（逐模型覆盖优先）按 Go 侧 `ResolveGatewayEffort` 同规则本地重算（新增 `resolveGatewayEffortJS` / `EFFORT_RANK_JS` 镜像）。新增 `internal/panel/effort_note_frontend_test.go`（钉住 JS 镜像与 Go 侧同口径：max/空→最高档、不支持取 ≤ 目标最高正档、无更低取最低正档、off 不参与降级、被 model_defaults 覆盖的模型不参与默认档提示）。
> - **测试基础设施经验**（mock 上游）：`/console/account` 按 uid 返回昵称表（否则 `balance_all`→`syncNicknames` 会把全部昵称改成 `MockNick-<uid4>`）；`/__mock/set` 的 `null` 值 = 重置该键为 DEFAULT_STATE 空容器；`resources_packages` 对 `hash(uid)%7==0` 的号只返回 1 个包；`chat_fail` 支持 `raw`/`ctype`/`headers` 模拟网关 401 HTML；`refresh.mode` 支持 `camel`/`snake`/`jwt`/`dead`/`throttle`；`quota_scan_limited` 让指定模型返回 6004。
> - **验收（12-21）**：Docker `wb-gonode:1.26` 下 `go build ./...`、`go vet ./...` 通过；`go test -count=1 -v ./...` **33 包 ok / 0 FAIL / 2983 PASS / 24 SKIP / 84 个 `TestAppJS*`**；`go test -race ./internal/panel/ ./internal/server/` ok；隔离实例真 Chrome E2E **476/476 PASS / 0 FAIL**（0 page JS 错误、0 未预期 console 错误、0 5xx；22 条 409 为批量互斥重试的预期噪声、4 条 400/422 为负向输入校验用例的预期响应）；截图目视抽查 config/models/proxies/modelrules 正常。**未覆盖**：真实上游账号（全由 mock + 单测覆盖）；提交前最后一次注释调整后 Docker Desktop 临时无法启动，仅用宿主 node 复跑两个新前端测试脚本 + `node --check` 确认（逻辑未变）。
> - **测试期望修正记录（非产品缺陷）**：① `status=success` 过滤 = `ok` 行、`error` = 非 2xx 行（含 live 行，success+error=all）；② 种子行 `req-smoke-0002` 的 `model_effort` 是 `deepseek-v4.1-flash->glm-5.3-flash`；③ 上下文弹窗角色块 `innerText` 被 CSS 大写（用 `textContent` 断言）；④ 日志频道单独筛选时没有「任务/对话/系统」标签（`logNote` 才有 `N 行`）；⑤ 种子行 `CN主号(u-cn-ok)` 只有 7 位 uid 前缀，不满足 `remarkSysLog` 的 8 位匹配（真实任务行 `CN主号(u-cn-ok-)` 才替换为 `主力号 CN主号(u-cn-ok-)`）；⑥ `#cfgForm [data-realm]` 先命中 tab 按钮（用 `label.fld[data-realm]`）；⑦ `token_budget` 的 `type=number min=0` 使负值被 HTML5 校验拦截（无 toast），后端 API 仍返回 400；⑧ 401 网关失效潮第一次只让 `session_dead_fails=1`（阈值 3 才禁用），断言改为 `auth_state=session_dead` / `session_dead_fails>=1`；⑨ 代理池 `#btnRefresh` 在 proxies 视图只重载代理表；`px-retired` 会被启动后 1 分钟内的 AutoRepair/RepairSwitches 迁走（手动修复预览为 0 迁移属正常）；⑩ 派发暂停卡片需等 overview 刷新（5s 轮询或点刷新）才渲染。

> **12-20 第二轮（同一分支 `feat/upstream-fusion-improvements-2026-12-20`，按 `.omc/plans/update-plan-2026-12-20-round2.md` 实施全部 9 项：上游 #407/#409 + hub v2.8.2 + 外部签到仓借鉴）**：
> - **提交 `1c95462` issue #407（上游 `b973708`）**：降级换模型后按新模型重解析会话粘性——`handler.go` 加 `stickyModelFor`（global 补 `global:` 前缀）/`resolveSticky` 闭包，`tryPoolQuotaFallback` 与无号降级分支各调一次（同号重试路径不调，保持原粘性语义）；新增 `internal/server/fallback_sticky_test.go`。
> - **提交 `9f27673` issue #409（上游 `409d86f`）**：模型规则页加「账号状态」列（`mrStatusCell`/`mrStatusPlain`/`renderMrStatusHead`，列头 `账号状态 - K` = 可用且无气泡状态里未挂规则数）；`mrExpSummary`/`mrExpCell`/`mrSyncRun` 全部跳过 `disabled` 号（到期列灰显 + title「禁用号，快照冻结」）；`index.html` 6 列（24/20/11/9/17/19%），空态 colspan 6；`modelrules_expiry_test.go` 扩断言。
> - **提交 `57a6077` hub v2.8.2**：`payload.go` `re2Pattern` 一律 `regexp.Compile`（前瞻/反向引用等 RE2 不支持 → 丢弃该 `pattern` 字段）；`tool_pairing.go` `cleanupOrphanToolCalls` 把 `arguments` 截断（`toolCallArgsTruncated` 复用 `isTruncatedArguments`）的 call 与 tool 结果成对剔除；新增 `tool_pairing_trunc_test.go`。
> - **提交 `0a81a0a` 签到/刷新/加固 5 项**：① 签到 `1002`（无资格）/`1003`（活动结束）非故障——`CheckinReceipt.Inactive`、`taskhist.StatusInactive`、`checkinOne` 打 INFO + 记 inactive + 返回 `errCheckinActivityClosed`、`runCheckin` 补签入队显式排除该哨兵（见踩坑 40）、`checkinGlobal` 同口径、面板 `checkin_state="inactive"`（不填 `checkin_error`）、`app.js` `checkinResultNote`/`checkinBatchResult`/组内批量单独计数；② `doRefresh` 兼容 `access_token`/`refresh_token`/`expires_in` + 缺 `expiresIn` 用 JWT `exp` 兜底（`jwtExpUnix`，仍受 `refreshTokenExpiresInMax` 与「脏值/过期保留旧值」约束）；③ `GetCheckinActivityStatus` 改 map + 键名归一（camelCase、`is_active`/`checked_in` 等别名、字符串布尔、嵌套 `result`/`data`）；④ `Scheduler.checkinRunning` 让排程 `runCheckin` 与手动 `RunCheckinNow` 互斥（`spreadRunning` 只覆盖摊开路径）；⑤ `runBatch` 任务 goroutine 与面板 `checkinAll/travelAll/activityAll/keepaliveAll` goroutine 加 `recover`（打 ERR + `debug.Stack()`，`finishBatch` 仍归还）。
> - **验收（12-21 跑）**：Docker `wb-gonode:1.26`（golang:1.26 + node v20.19.2）`go build ./...`、`go vet ./...` 通过；`go test -count=1 -v ./...` **33 包 ok / 0 FAIL / 2981 PASS / 24 SKIP / 82 个 `TestAppJS*`**（24 SKIP 与上轮同构成：root 权限 4 + 升级/fixture 4 + `TestOfficialParity` 1 + live 探针 15）；`go test -race` 6 包（pool/upstream/panel/scheduler/server/cmd/server）ok；本轮 9 项变异判据全部 KILLED（#407 resolveSticky、#409 状态列/disabled 剔除、re2 校验、截断 pair-drop、inactive-code、补签哨兵排除、checkin-mutex、runbatch-recover、panel-goroutine-recover、refresh-snake、refresh-jwt-exp、activity-compat、panel-inactive-state）；隔离实例（合成 2 账号、关全部定时任务、端口 17871）+ 宿主机 agent-browser 真实 Chrome 冒烟：登录后 13 个视图逐个真实点击全部 shown、0 console / 0 errors、账号池点击禁用 smoke-cn-2 后模型规则页表头 6 列（`账号 | 账号状态 - 1 | −7 日到期+ | 积分 | 已挂规则 | 操作`）、禁用行到期列 title「禁用号，快照冻结；未来 7 天内无到期积分」、列头 title 拆分为「可用且无气泡状态 1 个，其中已挂规则 0 个，可用未挂规则 1 个」，截图目视正常。**未覆盖**：真实上游账号打 1002/1003 回执、snake_case refresh 响应与 JWT exp（全由单测覆盖）；本轮分支尚未合 main。

> **12-18 本轮（`feat/proxy-pool-improvement-2026-12-17` 分支，已合 main）**：按 `.omc/plans/upstream-hub-fusion-plan-2026-12-18.md` 的优先级实施第 1~3 批共 12 项：
> - **直接上游 4 项**：U-1 `f234340`（清空更新代理/镜像前缀保存即生效：`CLEARABLE_CFG` 加 `update_proxy`/`update_mirror` + 提示）；U-2 `86a8d5f`/`6acb9fa`（积分到期前 3 天主动提醒：`scheduler.checkCreditExpiryReminders` 挂 `runBalanceRefresh` 的 `wg.Wait()` 后，D-3~D-1、9 点后、同批最多 3 次、落盘 `credit-reminders.json`、经 `sch.SetNotifier(mon.Notify)` 走 alerting webhook）；U-3 `8b4682e`（`alert.pool_pct_high` 规则 + `alerting.pool_pct_threshold`/`pool_pct_models` + `WB2A_ALERTING_POOL_PCT_*` env + 飞书/Lark webhook 自动转 text 格式）；U-4 `3e19b9d`（AutoBot `WITHDRAWN_TASK_CODES`/`withdrawn_hit`/`withdrawn_brief`，分析材料附已下架清单、`finish` 扫 diff 新增行驳回死任务码）。
> - **hub / autobot 分支 8 项**：H-1/A-1① `IsRefreshThrottled`（12153 + 频控文案不计 session dead，`verify.go` 判 `VerifyInconclusive`，保活/余额 401/预刷新/网关 401 四处）；A-1③ refresh 频控后 5 分钟单账号重试（`startRefreshRetry`，`refreshRetryPending` 去重）；A-1② 11-128 通道风控等 1.6s 同号重发一次（`Config.BlockedRetryDelay`，`IsChannelBlockedBody`）；H-2 429 绝对恢复时刻头 `X-RateLimit-Reset`（epoch 秒）+ `X-RateLimit-Reset-At`（ISO-8601 UTC），无确定时刻不发；H-3 `normalizeToolList`（过滤非法/重名工具名、丢裸服务端工具、旧 `functions` 迁移为 `tools`、全丢时连 `tools`/`tool_choice` 一起删）；H-4/A-2② `EstimatePromptTokens`/`TrimToTokenBudget` + 11115 先裁一半估算历史同号重试一次（`promptRetryLimit=1`）；A-3③ 账号导出/导入补 `device_token`；H-5 `glm-5.4` 档位（low/high/max，默认 high）与上下文（1M/131072）元数据 + GLM 思考字段透传测试。
> - **验收**：Docker（golang:1.26 + node v20.19.2）`go build ./...`、`go vet` 6 包、`go test -count=1 -v ./...` **33 包 ok / 0 FAIL / 2886 PASS / 24 SKIP / 77 个 `TestAppJS*` 真实执行**、`go test -race` 6 包 ok；容器装 PyYAML（`apt-get install -y python3 python3-yaml`）后 `python3 scripts/autobot_test.py` 4 条全过；隔离实例（独立 config/data、2 合成账号、关全部定时任务）+ 宿主机 agent-browser 真实 Chrome 全量浏览器测试：登录后 13 个视图逐个真实点击全部可见、0 JS 错误/0 console 消息、更新代理/镜像「填入→保存→回读→清空→保存→回读」全链路、账号池勾选/全选/暂停/恢复/选择条、主题三态循环、两张截图目视正常。**未覆盖**：真实 WorkBuddy 账号打上游、真实 webhook 接收端；`alerting` 的 `pool_pct_*` 目前只能改 `config.json`/env，面板配置页无输入框（上游也未加）。

> **当前进度（2026-12-16）**：上游 `misakano7545/workbuddy2api-panel` 的 `upstream/main` 已推进到 `a00743c`（比上次合入的 `6cc1616` 多 23 个提交）。本仓**没有全量 merge**，而是逐项选择性吸收（`974a9e0` + `95e2b83` 两个提交）：上游 PR #387 / #381 / #384（含 `25d2f84` 口径修正）/ #389、#394/#395 积分包单位过滤（`CapacityUnit=point` 资源点包不计入余额，issue #392/#390）、issue #391 国际版签到启用、12-16 动态抓包指纹更新（`v3ProbeUA` 三段 RPC UA + `X-Requested-With`、`checkinUA` Electron 全串、billing 资源包三条路径 `Accept-Language` zh/en）、hub 吸收批次（媒体保留线 `PickExcludingForRealmCost`/`mediaReserveBlocked`、出站剔除 `store`/`prompt_cache_retention`、异常 `finish_reason` 补 `error`/`network_error`、裸 HTTP 500 不 `NoteError`、`WWW-Authenticate` 诊断头、`upstream.model_idle_timeout_seconds`）、媒体模型下线（14401 `MarkModelGone` + 窄表 `knownMediaModel` 兜底）；以及本地自修：`/panel/api/packages` 并发 3→8 + 90s 服务端缓存 + 前端 120s 超时。**上游新增的大功能（#378 prompt 双向脱敏 +1013 行、#386 账号池多选、#385 到期提醒三档）与本地 `app.js`/配置冲突大或属产品决策，本轮未合**；`upstream/main` 仍领先本地（未 merge），下次合上游时要按「合并上游更新」的语义冲突清单逐项核。**未做真机上游账号复测**，全部由 3647 个单测/契约测试 + 隔离浏览器冒烟覆盖。

> **12-15 本轮（`7d454f1`，仅版本常量 + 注释 + 测试，无协议/逻辑改动）**：出站指纹跟版官方分发包到 **CN 5.13.1（commit `61cd03a9…`，releaseDate `1796898248490`）/ GL 5.12.5（commit `fa32a818…`，releaseDate `1797266420316`）**，CN 内置 CLI 升到 **2.185.0**，GL 内置 CLI 保持 **2.181.0**。改的常量分四处：`internal/loginsite/loginsite.go`（`ClientVersionWorkBuddyCN/GL`、`ClientVersionBuiltinCLICN/GL`）、`internal/upstream/headers.go`（`defaultClientVersionCN/Global`、`defaultCliVersionCN/Global`，出站 UA / X-Client-Version / X-IDE-Version 从这里取）、`internal/upstream/desktop.go`（CN/GL 桌面三元组）、以及 9 个测试文件（`loginsite` 的 `version_pin_test.go` / `loginsite_test.go`，`upstream` 的 `cn_contract_test.go` / `gl_contract_test.go` / `fingerprint_test.go` / `ua_family_test.go` / `useragent_test.go` / `client_identity_test.go` / `official_fixture_test.go`）。**注意 CN/GL 的 CLI 已不同步，不能全局替换 `2.181.0 → 2.185.0`**；`loginsite.ClientVersion = "2.176.0"` 是 CodeBuddy CLI 登录兜底版本，不是桌面 CLI，别动。本轮验收：Docker（golang:1.26 + node v20.19.2）`go build ./...` 通过、`go test -count=1 ./...` 33 包 ok / 0 FAIL / 3617 PASS / 24 SKIP / 71 个 TestAppJS、`go test -race ./internal/loginsite ./internal/upstream ./internal/panel` 全 ok；`agent-browser` 隔离冒烟（合成 2 账号、关全部定时任务、端口 17865）13 个视图切换正常、版本显示 `v2026.12.15.1400`、0 JS 错误。**版本常量只做静态/契约测试，未在真机上游账号复测；上游 `misakano7545` 未改版本，本仓 `origin/main` 现为 `7d454f1`。**
>
> **上游本轮（12-14，`6cc1616`）带来的能力**：`/v1/responses` **有状态**（`store` 归档、`previous_response_id` 回放、`GET/DELETE /v1/responses/{id}` / `cancel` / `input_items`；进程内 TTL 表 24h/512 条/64MB，**不是** Redis）；伪流式 `server.pseudo_stream`（先聚合再合成 SSE，断流可无损换号，默认关）；非流式 200 内错误帧换号 + 流式转号窗口延后；`models.routes` 有序路由表；`cn.billing_fallback` 换域（默认空 = 关，防凭证外发）；`pool.daily_credit_limit` / `reserve_credits_soft` / `reserve_credits_by_uid`；每账号出站最小间隔与抖动（默认关）；面板「客户端接入」页（`internal/agentcfg`，**只生成文本不写盘**）；会话成本归集 `usage/conversations`；能力探针（必须真调一次 Read）；导入导出 ZIP / 逐个子集 / 批次备份回滚；出站指纹跟版 CN 5.12.3 / GL 5.12.4 / CLI 2.181.0（**12-15 已升到 CN 5.13.1 / GL 5.12.5 / CN CLI 2.185.0，见上**）；11-128 同 body 重发；`cached_tokens` 为 null 不伪造 0。
>
> **本轮合入的语义决策**：本地原有一条 `previous_response_id` **显式 400 拒绝**（协议审查 M6，理由是「无状态网关静默丢弃引用 → 模型只看最后一轮」）。上游把「网关无法保存历史」这个前提删掉了——回放失败是**显式 404 `previous_response_not_found`**，恰好满足 M6 想要的「客户端能立刻发现」。故**删除本地 400 与 `hasNonEmptyKey`，接受上游有状态实现**。以后改 `/v1/responses` 时按这个结论走，不要再把无状态守卫加回来。
>
> **`restrictionGate` 有两个解除入口，语义不同不可合并**：`release()`（上游，解除**所有域**，返回 `map[域]剩余时长`，接 `POST /panel/api/restriction/release` 与额度扫描页按钮）与 `releaseRealm(realm)`（本地，解除**单个域**，返回 bool，接 `POST /panel/api/holds/release` 与账号池「派发暂停」卡片）。合并上游时若再出现同名 `release`，按此区分。
>
> **本轮验收记录（2026-12-14，已合 main 并推送）**：Docker（golang:1.26 + node v20.19.2）下 `go build ./...`、`go test -v ./...`（**33 包 ok / 0 FAIL / 3617 PASS / 71 个 `TestAppJS*` 真实执行 / 24 个环境性 SKIP**）、`go test -race` 5 个关键包全 ok。真机（`100.114.203.61` 旁路容器，119 真实账号）：非流式 / 流式 / 伪流式 / `/v1/messages` 流式 / Responses 有状态续链（模型正确答出上一轮内容）/ cancel 409 / DELETE 404 全通过；浏览器 13 页签、1266 行账号表、双主题色板 7/7、0 JS 错误。**生产 `wb2api-panel` 全程 0 重启、启动时间与 config mtime 未变、auths 只读未被写入**。
>
> **真机链路实测（2026-12-11 下午，服务器 `100.114.203.61`，旁路隔离环境）**：在服务器上另起**测试 wb2api-panel**（新版 `1d20900` 镜像、生产 auths **只读**挂载、独立 data/config、关闭全部 schedule 主动任务）+ **测试 new-api**（独立 sqlite，不连生产 mysql/redis），验证通过：
> - **直连新版 panel** `/v1/chat/completions`（stream:true）：usage 内联在 `finish_reason:stop` 那一帧上（`prompt_tokens:59 / completion_tokens:7 / total_tokens:66`），**无「假 choice + usage」帧、0 个空 choices 帧、恰好一条 `[DONE]`**。
> - **经测试 new-api** `/v1/messages`（stream:true，走 OpenAI→Claude 转换）：SSE 以 `content_block_stop → message_delta（含 usage，output_tokens=41）→ message_stop` 结束，**未断流、usage 未丢**，`billing_usage.source="oai_chat"` 确认走了转换路径。
> - **生产对照**：生产 7863 跑的是 `20261210-31d1e21-fix2`（**本身就带 usage 收尾修复**），所以新旧两侧都正常收尾——**没有复现到原始 bug**，真正的坏版本是 `20261210-31d1e21`（不带 fix2）。要复现需用那个镜像另起容器，本轮未做（用户决定新版正常即可）。
> - **清理**：两个测试容器、测试目录、测试镜像 tag、临时 iptables 规则已全部删除并验证无残留；生产容器 healthy、`healthz` 200、new-api 200、生产 auths 只读未被写入。**注意**：生产 `auths/*.json` 从 44 涨到 46 是**生产 panel 自己**在 12:18/12:26 跑「import global 注册激活」新增的真实账号，与测试无关，**不要当成测试残留去删**。
>
> **仍未覆盖**：真实 OpenAI SDK / Antigravity 客户端实连、原始 `31d1e21`（不带 fix2）的坏版本对照复现。23 个 SKIP 属环境性跳过而非通过。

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
- 媒体保留线 / 出站字段清理 / 异常收尾 / 裸 500 不 `NoteError` / `WWW-Authenticate` 诊断头等 12-16 批次（提交 `3cd9f52`，见「当前进度」）。
- 12-17 融合批次：托管 web_search 开关 `features.hosted_web_search_enabled`（上游 `13f2f63` / #396）、事件页 off 说明与推理筛选（`cc8fb0c` / #393）、到期提醒三档（PR #385）、账号池多选批量暂停/恢复（PR #386 + `b242c71` 列序）、出站 prompt 双向脱敏（`a3123b8` / #378，`internal/upstream/redact.go`）；对照 hub #163 补 `/v1/responses` 标准历史项兼容（`function` role、`reasoning_text`/`refusal`）；对照 hub #158 给 `NoteModelCost` 加单次 credit 异常值上限（>5000 忽略）。**B1 调研结论（不改代码）**：`3304711297/workbuddy2api` 的 12 项审计缺陷对本仓无新增可移植项（B-02 分域连坐已按 realm 实现、B-03 11140 rate-limiting 已落 softRate、B-04/B-06 对应机制本仓不存在或已用 `time.Time` 统一）；`bluechonk/modelmux` #472 的「连接层失败不计账号连败」本仓已由 `egress.go` 出口级归因覆盖；其「睡眠唤醒跳一轮」只对本地常驻桌面进程有意义，本仓余额刷新 ticker 在服务端/容器部署下不适用（仅 Windows 桌面场景可后续考虑）。
- **12-19 调研（`research/upstream-fusion-2026-12-19`，仅文档未改代码）**：直接上游已 100% 融合（behind 0）；上游 4 个未合 `autobot/*` 分支仅剩 `prompt.token_budget` 配置键未接线（`payload.go` 已有 `PromptInputLimit`/`trimToTokenBudget` 无调用方）与 `config.forward` 旁路反代（产品决策）；hub `6ed5eed` 可借鉴 `/v1/messages` 顶层 `effort`、`cch=` 计费头清洗、SSE 顶层 `credit` 采集；yreidev `10dc388` 的 refreshToken 一次性重放防护（立即落盘 + 12153 回读磁盘）；3304711297 的 `textParts` 裸字符串。**不取**：hub 403/11140 改 12h 冷却（本地 11140 = 硬禁用，四层风控语义）、`?key=` 查询参数（只认 Bearer，安全取舍）、`strict_settlement`（本仓无 SQLite 账本锁）。计划见 `.omc/plans/upstream-fusion-improvements-2026-12-19.md`。
- **12-22 调研（hub v2.8.4 `0607710` + `16cef47`）**：逐项对照后**吸收 1 项**——`parsePackageEndTime` 优先解析 RFC3339/ISO-8601 显式时区偏移（含 `Z` / `+0800` / `YYYY-MM-DD HH:MM:SS±HH:MM`），无偏移仍按 UTC+8 墙钟（hub `_package_expire_epoch`），测试 `TestParsePackageEndTimeExplicitOffset`。其余不搬：SSE 1s 写超时（本仓 `http.Server` 未设 `WriteTimeout`）、Go MCP 双内核转发（本仓 `POST /mcp` 原生）、身份版本 CLI 2.191.3（另一套版本线，本仓钉官方分发包 CN 5.13.2/CLI 2.185.0、GL 5.12.5/CLI 2.181.0）、RE2 pattern 手写检测漏判（本仓 `re2Pattern` 一律 `regexp.Compile`）、`refresh_revocation_confirmed`（本仓 `MarkRenewDead` 已分 `renew_dead`/`session_dead`）、今日午夜 UTC+8（本仓 `cst` 已统一）。`yreidev/workbuddy2api-panel` 无新提交（仍 `1fc0c6d` 1.16.0）。
- 12-18 融合批次（第 1~3 批，见「当前进度」）：`IsRefreshThrottled` 频控不计死（hub / wb-desktop `04042c9`）、refresh 频控 5 分钟重试、11-128 通道风控等 1.6s 同号重发（hub / wb-desktop）、429 `X-RateLimit-Reset(-At)` 头（hub #720）、`normalizeToolList` 工具名/裸工具/旧 `functions` 整理（hub `normalize_tools`）、11115 裁剪重试与 token 估算（hub `context_budget.py`）、导出 `device_token`（jiangwanying 分支）、`glm-5.4` 元数据（hub #162）；上游 `f234340` / `86a8d5f`（PR #361）/ `8b4682e`（#400）/ `3e19b9d`（PR #357）。完整调研与优先级表在 `.omc/plans/upstream-hub-fusion-plan-2026-12-18.md`（该目录被 `.gitignore` 覆盖，不入库）。

**吸收纪律**：hub 的实现是 Python/另一套架构，吸收时**按本仓 Go 架构重写并补回归测试**，不直接搬运；引用处写明 hub 的 issue/PR 号或文件名便于追溯。新增「参考上游」只在 `AutoBot.yml` 的 `repos` 清单里登记，**不**新增 git remote（`upstream` 只指向 `misakano7545/workbuddy2api-panel`，避免 `git fetch upstream` 拉错仓）。

## 项目结构速查

### 命令入口

- `cmd/server` — 主服务入口（网关 + 面板一体单二进制）
- `cmd/login` / `cmd/signin` / `cmd/credit` / `cmd/trial` — 独立小工具命令（登录、签到、查积分、试用）

### 核心包（internal/）

- `internal/server` — HTTP 服务与路由（OpenAI / Anthropic 兼容端点）。含 MCP 端点 `mcp.go`（`POST /mcp`，JSON-RPC 2.0 纯 POST，工具复用网关自己的 handler）、3D 端点 `three_d.go`、11140 风控连坐 `restrict.go`、401 失效潮连坐 `hold401.go`（`HoldView` / `HoldsSnapshot` / `ReleaseHold` / `SetHolds` 都在这两个文件里）、首帧保活 `headkeepalive.go`、裸名域偏好 `realmroute.go`（`models.bare_realm` 与 `models.routes` 的纯判定）、选号失败归因 `noselect.go`（域级闸优先于一切按号归因）、**`responses.go` 的 `responses_store` 段落（有状态 `/v1/responses`：`responsesStore` 进程内 TTL 表 + `expandPreviousResponse` 回放 + 四个子资源端点，常量集中在 `responsesStoreTTL` / `responsesChainMaxDepth` 附近）**、**`shape.go`（大请求体图片整形，`WB2A_SHAPE_MAX_BYTES` 开启，默认零分配直通）**、**`advisory.go`（11-128「请求被重新发送」同 body 重发预算）**、**`listing.go`（`/v1/models` 的 reasoning 档位声明修正）**
- `internal/upstream` — 上游 API 适配、连接复用、TLS 指纹（`testdata/` 有钉行为的测试）。`three_d*.go`（3D + TC3 签名与临时云凭证签发）、`campaign.go`（运营活动）、`sse_frame_split.go`（逐帧拆分）、`checkin_receipt.go`（签到回执）、**`connpool.go`（出站连接池按账号凭据隔离，默认开：同一 TCP/TLS 上不出现两个 Authorization）**、`verify.go` 的 `RefreshDeadKind`（refresh 失败按原文归成 revoked/expired/12153/gateway401）
- `internal/pool` — 账号池轮转、熔断与冷却、会话粘性。`SetBreaker(threshold, cooldown, cooldownMax)` 注入熔断参数（非正值保留默认）；`model_cooldowns` 持久化到 `state.json` 跨重启。**`transition.go` 是账号状态机唯一权威（见「账号风控语义」）；`modelrules.go` 是模型规则（deny 优先于 allow 与自动冷却）**。`SetRealmHold(fn)` 注入域级派发闸（`realmHeldLocked` 在 `pick` / `PickByUIDForModel` 最前面判，命中即返回 nil）——新增端点只要走这两个选号入口就自动受闸，不必各自接线。**`reserveBlocked(e, modelFree, continuation)` 与 `selectable(e, now, model, continuation)` 的 `continuation` 参数**：`true` = 该号已在服务当前会话，按硬线 `reserve_credits` 判；`false` = 新会话，按软线 `reserve_credits_soft` 判（软线只停新会话，保上游前缀缓存）。**`dailyCapped(e, now)`**（`pool.daily_credit_limit`，CST 切日）在 `selectable` 与 `pickEarliestExpiryLocked` 兜底路径都要判，漏一处就漏掉一条选号路径
- `internal/panel` — Web 管理面板（账号、配置、签到/成长任务入口、锁池表与降级标注）。`reload.go`（账号目录热重载，七道护栏）、`tasklive.go`（实时任务卡）、`modelrules.go`、`campaign.go`、`import.go`（cockpit 导入导出：JSON/ZIP、逐个子集、批次备份回滚）、**`agentconfig.go`（「客户端接入」页后端，委托 `internal/agentcfg`）**、`app.js`（前端逻辑全在这里，Go 编译器不检查它）
- `internal/agentcfg` — 把网关渲染成常见 AI 客户端可直接使用的配置片段（Claude Code / Codex / opencode / dsh / crush / zcode / hermes）。**只做文本生成：不读、不写任何文件，也不访问网络**——面板常部署在远端或容器里，让 HTTP 请求按参数决定写哪个文件等于把面板变成任意文件写入入口。要加新客户端只改这里的 `CLIENTS` 表
- `internal/scheduler` — 定时签到 / 活跃 / 旅行 / 保活。`checkin_retry.go`（补签退避）、`windowprobe.go`（额度窗口探针）、`quotascan_probe.go`（主动额度扫描的调度接线）。**任务历史与配额扫描都经这里写**：`Tasks *taskhist.Store` 与 `QuotaScan *quotascan.Recorder` 为 nil 时静默跳过，别假设它们一定装配了。
- `internal/auth` / `internal/httpauth` — 鉴权（面板路由「默认拒绝」，见踩坑 4）。**`Auth` 的字段读写必须走加锁访问器**（`NicknameValue()` / `ExpiresAtValue()` / `AccessTokenValue()` / `DomainValue()` / `RefreshTokenValue()`）：`a.mu` 与 `p.mu` 是两层锁，只持 `p.mu` 时直读 `a.Nickname` 这类 string 字段可能撕裂（2026-12-03 实测，见「合并上游更新」的语义冲突清单）。
- `internal/session` — 会话粘性路由：同一会话（conversationId / metadata 键）尽量绑定同一账号，支持从 Redis 恢复绑定（fast-path RLock / 双段分配 / TTL / 持久化）。**绑定已从单值改为 MRU 候选列表**（`history_depth` 默认 3）：降级只把号后移（`Demote`）而不解绑，保留暖号以便复用上游 prompt 缓存；`max_messages` 可让超长请求不参与粘性。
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
- `internal/safefile` — 原子写文件：tmp + fsync + rename，防止掉电留下长度正确但内容全 0 的文件；`.bak` 保留替换前有效内容。**读取时剥 UTF-8 BOM**（Windows 记事本保存的 JSON 会带 `﻿`，否则 `json.Unmarshal` 直接报错）
- `internal/cst` — 固定 UTC+8：上游「自然日」的唯一定义（额度、签到、每日活跃、积分到期都按北京时间切日；网关可能跑在任意时区）。
- `internal/loginsite` — 官方登录站点表与登录协议常量（对齐 CodeBuddy CLI 的 product.json 域表与 auth 码表），设备授权链路有多个调用方。
- `internal/prompt` — 网关自有系统提示词：内置默认 + 文件覆盖 + 降级中性提示词。
- `internal/ratelimit` — 模型限流映射与分类汇总别名的处理。`events.go` 是**真实限流事件账本**（6004 / 429 触发时冻结窗口累计，5 分钟同 key 合并、上限 300 条、落盘 `limit_events.json`）：来源五类（`upstream_6004` / `upstream_429` / `local_quota` / `local_hold` / `pool_credit`），`SetAccountQuota` 是「建议配额」的后端入口。**`CreditSamples=0` 表示没观测到积分样本，面板必须显示「—」而不是 0**。
- `internal/media` — 上游产出图片的本地后处理（目前只有「裁掉右下角水印」，默认关闭）。
- `internal/debugcap` — 一次性取证落盘（JSONL）。**默认完全不启用**：不设 `WB2API_CAPTURE_DIR` 就没有任何 IO。
- `internal/probe` — 真机测量工具（如跨账号前缀缓存是否共享、issue #169 的测量）。
- `internal/redisstore` — Redis 存储
- `internal/usage` / `internal/balance` / `internal/credithist` — 用量与积分
- `internal/alert` / `internal/reqlog` / `internal/logfmt` — 告警、请求日志（`logfmt.Truncate` 按字节安全截断，中文不会被切坏）
- `internal/updater` — 自更新

### 脚本与 CI

- `scripts/` — Python 辅助脚本，按前缀分类（**新增脚本沿用这些前缀，别再引入新的命名风格**）：
  - `autobot.py` / `acp_run.py` / `autobot_test.py` — AutoBot 流水线与 ACP 会话；`autobot_test.py` 是分片预算自检，CI 里 3 秒跑完
  - `probe_active.py` / `probe_max_tokens.py` — 上游探针（活跃上报 / 最大 token）
  - `task_*.py` — 一次性积分任务（`task_common.py` 是共享库，含 `time.sleep(gap)` 节流）
  - `cache_audit.py` — 按输入大小审计上游前缀缓存命中率
- `.github/workflows/` — `autobot.yml`（每日差异分析，已停每日定时、只留手动触发）、`binaries.yml`（`v*` 标签触发构建发布）、`docker-ghcr.yml`
- 根目录 `AutoBot.yml` — AutoBot 流水线配置（第 132 行起「硬禁项」段：给执行者的线，不是软约束）
- `internal/upstream/testdata/` — 真实上游响应头样本（official_*_head.txt 等），钉解析行为的测试素材
- `internal/scheduler/` — 定时任务核心：`growth.go`（成长任务，阶段 0 快照跳过已完成项）、`scheduler.go`（签到/保活调度）、`enterprise_gate_test.go`（企业版分支判据测试，判据同源的执行端）

### 文件分类与仓库整洁

2026-12-22 复查（12-22 融合轮收尾整理）：**根目录 16 个被跟踪文件 + 3 个被 `.gitignore` 覆盖的运行目录**（`.omc/`、`.idea/`、`.remember/`）。本轮新增 1 个前端测试文件（`internal/panel/usage_speed_gap_frontend_test.go`，上游 942bfe1 带入）并修改 `internal/panel/app.js` / `index.html` / `internal/upstream/client.go` / `internal/upstream/billing_expiry_cycle_test.go`，**没有移动任何源码包**。全仓 **891 个跟踪文件、600 个 `*_test.go`、33 个测试包**（`internal/` 812 个文件 / 30 个包，`cmd/` 45 个，`scripts/` 11 个 Python，`.github/` 7 个，根 16 个）。清理动作：删除宿主机临时目录 `wb-smoke5`、`wb-smoke5-src`、`wb-ref`（E2E 脚本 / mock / 参考仓只读克隆，不入库）与冒烟容器 `wb-smoke5`（按 PID 停 server/mock 后 `docker rm -f`）；子目录 `.omc/` 残留不存在、`scripts/__pycache__/` 不存在、`.playwright-mcp/` 不存在；根 `.omc/` 共 527K（2 份计划稿 + `smoke-20261220` 4 张截图）属被忽略的运行态素材，按「先看清再处理」保留（不入库）。移动源码只会制造巨大 diff 并打断上游合并——真正要管的是**新产生的文件落在哪**：

| 类别 | 应该放哪 | 禁止 |
|---|---|---|
| 命令入口 | `cmd/<name>/`（server / login / signin / credit / trial） | 在根目录新建 `.go` |
| 业务代码 | `internal/<领域>/`，与现有包同域；测试用同包 `xxx_test.go` | 跨域新建平行包、把测试塞进 `testdata/` |
| 辅助脚本 | `scripts/`，沿用既有前缀（`autobot_` / `probe_` / `task_` / `cache_`） | 另起命名风格、把一次性脚本留在根目录 |
| 工作流 | `.github/workflows/` | 在别处放 workflow 期望被 CI 发现 |
| 钉行为的样本数据 | 所属包的 `testdata/`（如 `internal/upstream/testdata/`） | 提交真实账号响应里的凭证/正文 |
| 项目文档 | 根目录只留 `README.md`（定位 + 快速开始 + 入口）与 `AGENTS.md`（AI 协作唯一真源，`CLAUDE.md` 仅 `@AGENTS.md` 导入） | 在根目录堆 `NOTES.md` / `TODO.md` / 临时分析稿 |
| 一次性验证脚本、容器内产物 | **容器 `/tmp`**（脚本走 stdin 传入，源码 `:ro` 挂载），不落工作区 | 把冒烟脚本/输出提交进仓库 |
| 运行态与浏览器产物 | `.omc/`、`.idea/`、`.remember/`、`.playwright-mcp/`、`auths/`、`data/`、`config.json` 等**已被 `.gitignore` 覆盖的运行目录** | 入库；Playwright 快照含面板表单明文（踩坑 13） |

收尾自检（一轮改动结束时跑，几秒钟）：

```bash
git status --short                 # 只应出现本轮真要提交的文件
git ls-files --others --exclude-standard   # 未跟踪文件：空才算干净
```

发现临时产物时**先看清是什么再处理**：2026-12-18 复查把根目录的忽略计划稿移进 `.omc/plans/`、删掉 `scripts/__pycache__/`，未跟踪文件只剩本轮要提交的 5 个新测试——「整理」不等于必须挪动东西，更不允许把历史备份回搬进工作区（见「通用协作与交付纪律」）。

2026-12-19 复查：工作区无未跟踪文件；`.omc/artifacts/workbuddy-5.13.2`（1.8G 解包产物）属被忽略的运行态目录，按「先看清再处理」原则未删（它是客户端指纹跟版的静态取证素材）；`scripts/__pycache__` 不存在。计划稿统一在 `.omc/plans/`：`upstream-fusion-plan-2026-12-19.md`（调研）、`upstream-fusion-improvements-2026-12-19.md`（待实施改进计划），均被 `.gitignore` 覆盖、不入库。

2026-12-24 复查（12-23 融合轮 + 合入 credit-guard 收尾整理）：`git status` 干净、无未跟踪文件、无子目录残留 `.omc/`；根目录仍为 16 个受跟踪文件 + 被忽略的 `.omc/`（562K：2 份计划稿 + `smoke-20261220` 4 张截图 + OMC state/checkpoints，运行态素材，先看清再处理，保留不入库）/`.idea/`/`.remember/`；`scripts/` 11 个 Python 文件前缀合规（`autobot_`/`acp_`/`cache_`/`probe_`/`task_`）；`scripts/__pycache__`、`.playwright-mcp/`、`auths/`、`data/` 均不存在；本轮新增/修改的源码全部落在 `internal/panel`、`internal/server`、`internal/pool`、`internal/upstream`、`cmd/server` 既有包内，无新平行包、无根目录新增 `.go`；全仓 **898 跟踪文件**（`internal/` 819 文件 / 30 个非 testdata 包、`cmd/` 45、`scripts/` 11、`.github/` 7、根 16）、**605 个 `*_test.go`、33 个测试包、85 个 `TestAppJS*`**（12-24 实数，`git ls-files` 实测）。本轮 E2E 脚本/mock/seed/自签证书全部只在宿主机 `%TEMP%` 与容器 `/tmp` 生成，跑完即删，未落工作区。

### 账号文件命名约定（热重载的硬前提）

`internal/auth` 只认**文件名匹配 `workbuddy*.json`** 的账号文件（`auth.LoadDirReport` 里 `filepath.Match("workbuddy*.json", ...)`）。其余名字**会被静默忽略**：账号目录热重载会报告 `files:0` 并「成功」返回，看起来一切正常但一个号都没加载。外部脚本往 `auths/` 同步账号时必须遵守这个命名；排查「号导入后没进池」先看文件名。

## Git / GitHub 协作规则

### 提交与分支

- 未经明确确认不执行 `git commit/tag/push`；`reset/rebase`、强推和删除历史必须明确指示。提交前检查 `git status` 与 `git diff --cached`。
- 提交信息沿用本仓惯例：`<type>(<scope>): 中文描述`（`feat/fix/chore/test`，scope 如 `panel`/`pool`/`upstream`/`proxypool`/`autobot`/`server`）；关联 issue 在句尾标 `（issue #N）`。
- **每次 commit 都要写详细到底做了什么**（用户要求，2026-12-19；2026-12-21 再次强调「把这条规则写进去」；2026-12-24 收尾再次确认保留）：**每一次** commit（不只是大改/合并）标题之外都必须有 body，逐条写清楚「做了什么 / 为什么这样做 / 涉及哪些模块或文件 / 验证方式与结果 / 未验证项（如有） / 风险与回滚」。不要一句话 commit、不要只写标题；合并/大改的 body 按条目列关键决策；纯文档/测试提交也要写清核对方式。正文用中文，结尾带 `Co-Authored-By: Claude Opus 5 <noreply@anthropic.com>`。
- **用户明确说「commit / push / 合回 main」时即视为授权**：按「先 commit（详细 body）→ 在 main 上 ff-only 合入分支（若分支领先 main 多笔，`main` 上 `git merge --ff-only <分支>` 即可把整条分支的提交线性带入）→ `git push origin main`」执行；仍只推 `origin`，绝不推上游（见「上游边界」）。未获明确指示时不得擅自 commit/tag/push。
- **每次收尾交付（保存进度 / 整理文件 / 更新文档 / 合回 main）都要按同一条 checklist 走**：① 读 `git status` 与 `git log`，确认工作区干净、无未跟踪文件、无子目录残留 `.omc/`（`internal/panel/.omc/` 这种会随 OMC 在子目录运行再生，`rm -rf` 即可）；② 根目录只留受跟踪的 16 个文件 + `.gitignore` 覆盖的 `.omc/`/`.idea/`/`.remember/`；③ 新学到的经验写进「踩过的坑」（编号 +1，不重排）、进度写进顶部对应轮次段、基线计数更新为当前 `git ls-files` 实数；④ commit 用详细 body（见上一条）；⑤ `bash` 里验证并清理临时文件/容器后，再 ff-only 合 main 并 push。
- 在 main 上直接做小修可以，但较大改动或 CI/发布相关改动先开分支验证，再合 main。
- **验证没做完就不许合 main**：分支上必须把本轮约定的全部验证跑完（编译 / 测试 / `-race` / 端到端冒烟 / 浏览器真实渲染冒烟），**验证报告里不允许出现"未验证项"还照常合并**。写完"未做 X"却仍然合并，等于把 X 的风险推给线上——这条不因为"测试大体都绿了"而豁免。合 main 前把「未验证项」一节再过一遍：有就补做，补不了就明确告诉用户并等其决定。

### 合并上游更新

本仓是 `misakano7545/workbuddy2api-panel` 的衍生仓库，定期把上游合进来。流程（2026-11-18 首次、2026-12-09 合 65 个提交时走通）：

1. `git switch -c check/upstream-<日期>` 建检查分支（**不要直接在 main 上合**）。
2. `git fetch upstream --prune`，`git rev-list --left-right --count main...upstream/main` 看差距。
3. **先预演冲突，别急着 merge**：`git merge-tree --write-tree --name-only main upstream/main` 能列出会冲突的文件，不落工作区、不动 index。
4. 真要合时 `git merge --no-ff --no-commit upstream/main`，解完冲突后先 `git diff --cached --diff-filter=U` 确认无未解项、再 grep 全仓确认无 `<<<<<<<` 残留。
5. **文本冲突只是表面，语义冲突才是重点**（见下）。
6. 全量验证（build / test / SKIP 数 / `-race` / 端到端冒烟 / 浏览器渲染冒烟）——见「验证与验收」。
7. 提交 → `git switch main` → `git merge --ff-only <检查分支>` → 删分支 → `git push origin main`。

**语义冲突核查清单**（每轮合并必过，文本合并不报错不代表没问题）：

- **本地已修的数据竞争会被上游新代码重新引入**：本地把 `*auth.Auth` 的字段读取统一改成了加锁访问器（`NicknameValue()` / `ExpiresAtValue()` / `AccessTokenValue()` / `DomainValue()`），因为 `a.mu` 与 `p.mu` 是两层锁。上游不知道这件事，新代码照样直读 `a.Nickname`——自动合并不报错，`-race` 才会露。合并后跑：`git diff main -- '*.go' | grep -E '^\+.*\.Nickname\b' | grep -v NicknameValue`，把新增的直读逐处改回访问器。注意区分：读 `pool.Status` 值快照、`taskhist.Entry` 字段不是 `*auth.Auth`，无竞争，别乱改。
- **本地撤销/替换过的上游功能不能被复活**：曾撤销「号池分区」，合并后必须确认 `separate_text_media` / `pool_scope` / `ScopeText` / `ScopeMedia` / `scopeEnforced` / `号池分区` 六个关键词仍为 0 命中。
- **本地独占模块不能被上游同名逻辑顶掉**：`SetRealmHold` / `hold401.go` / `AutoRepair` / `Distribute` / 出口租约（`lease.go`）上游都没有，确认它们仍在、且接线未断。
- **「唯一权威」文件是否被绕过**：`internal/pool/transition.go` 是账号状态机唯一权威，上游新增的 `authStateOf`（按 `reason` 文案字符串匹配出六态枚举）与它并行存在——前者只读不改状态、可作派生展示，但**文案匹配与 transition 的判据会漂移**，改动风控时两边都要核。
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
- **任何「规则/要求」新增后，必须确认有代码消费它**：写进 `AutoBot.yml` 硬禁项、`AGENTS.md` 或 README 的约束如果没有执行端（CI 检查、代码断言、测试钉住），只是文档不是防线（同族：AutoBot 禁区扫描曾扫错段落、检查口径三方失配）。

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

**风控连坐保护**（`internal/server/restrict.go`）：11140 判在上游的设备/出口上而不是单账号上，所以命中后**就地停手不换号**，并在同域窗口内多账号被限时暂停该域派发。阈值随池子规模缩放（`max(2, 本域可用号数/10)`），暂停从 30 秒起指数退避、封顶 `min(10min, upstream.restriction_hold_seconds)`，平静 30 分钟清零。**固定阈值 2 曾导致 340 个号的池上 0.6% 账号出事让 100% 请求失败（4,036 条 503），不要退回固定常量。**

**401 失效潮保护**（`internal/server/hold401.go`）：网关 401 经 `VerifySessionByRefresh` 求证为**真失效**后，本域**首个死号即暂停该域派发 1 小时**（其余号一个都不再消费——轮转只会把整池一个个送进 401、各自累计 session dead 直至全禁）。暂停到期后、平静窗口（`hold401Calm`，1 小时）内**另一个号**也 401 → 翻倍（1h → 2h → 4h 封顶）；同一个号反复 401 不重复触发（那是它自己的 session dead 计数该管的）；本域可用号 ≤1 不触发。距上次暂停结束超过平静窗口没有新号 401 → 计数清零。

两道闸都经 `pool.SetRealmHold` 在**选号处**统一拦截（`pick` / `PickByUIDForModel`），所有端点（chat / images / search / fetch / videos / 3D / embeddings）与粘性路径天然全覆盖；命中时该域请求快速失败（`503 realm_auth_hold` / `account_restricted_hold` + `Retry-After`）。生效中的暂停经 `GET /status` 的 `holds`、`GET /panel/api/overview` 的 `holds` 透出，面板「派发暂停」卡片可**手动恢复派发**（`POST /panel/api/holds/release`，只清网关侧暂停、不动账号状态）。

**两道闸各有独立开关，默认都开启**（`upstream.auth_hold_enabled` / `upstream.restriction_hold_enabled`，`*bool`，JSON 缺键 = 开启）；11140 的暂停时长 `upstream.restriction_hold_seconds` 也可在面板「上游与高级」里改。三者保存后**热生效**（`Handler.SetHolds`，原子读，不进重启清单）。关掉 11140 连坐只关「暂停整域派发」——**命中即停手始终生效**（那是止损，不是暂停）。暂停状态本身不持久化，重启清零（与 11140 一致）。

**自动 vs 人工恢复的边界**：冷却/熔断/降权靠到期；12153 会话失效需连续 3 次才禁用（中间任何一次 refresh 成功即 `ClearSessionDead` 清零，防误杀）；余额耗尽只解冻 `CoolHard` 到次日 04:00 等签到，**不碰**软限流与模型级冷却（余额恢复不是限流解除的证据）。`disabled` 只能 `POST /panel/api/accounts/{uid}/revive` 或重新登录。

**封禁探活用 `POST /panel/api/accounts/{uid}/probe_ban`**（只读、不改池状态）：反复 revive 去试会立刻再撞 11140 加重判定，探活走最轻的余额查询端点。返回 200=已解封 / 11140=仍封 / 401=登录失效 / 其它=无结论。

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

## 验证与验收

- 改动后至少跑 `go build ./...`；有测试的包跑 `go test ./...`（全仓跑，别只跑自己改的那个包）。
- **本机（Windows / 开发机）没有 Go 工具链，但 `node.exe` 在 PATH 里**（2026-12-11 实测更正，旧文写成"没有 node"是错的）：`go build` / `go test` 仍必须走 Docker（`golang:1.26` 镜像，实际 1.26.11 满足 `go 1.26.10`），而**浏览器冒烟可以直接用宿主机的 node + agent-browser**，不必为浏览器再装一套。**不要**因为本机 `go: command not found` 就跳过编译与测试，也不要把「没跑」说成「跑过了」。每次先 `where node` / `docker version` 实测，别照抄旧结论。
- **用 Docker 跑测试必须装 node，否则前端测试会被静默跳过**：`internal/panel` 有大量 `exec.LookPath("node")` 兜底 `t.Skip`，`golang` 官方镜像里**没有 node**，所以裸跑 `go test ./...` 会输出 `ok ... 32s`（退出码 0）却把整批 `TestAppJS*` 前端渲染用例跳过。**不要写死 SKIP 数**——它随上游新增测试浮动：2026-12-11 是 23 个、2026-12-14 合 `6cc1616` 后是 **24 个**（新增 `TestZZLiveProbe377`），`TestAppJS*` 从 69 涨到 **71**（总 PASS 3617）。SKIP 的构成稳定：root 下权限用例 4 个（`TestSaveConfigWhenDirNotWritable` / `TestLoadDirReportDirErrors` / `TestSaveAtomicPermissionHint` / `TestFaultReadOnlyDirPOSIX`）、升级/fixture 冒烟 4 个（`TestUpgBinaryUpgradeSmoke` 需 `WB2API_UPGRADE_OLD_SRC`，`TestRestartFixtureProcess` / `TestInstallFixtureProcess` / `TestInstallReplacesRestartsAndRecovers`）、`TestOfficialParity` 对拍 1 个、需真实账号/真实网络的 live 探针 15 个。验收口径是**逐个列出 SKIP 并说明原因**，而不是拿旧数字比对；同时打印 `--- PASS: TestAppJS` 的条数证明 JS 真跑了。
- **Debian 官方源会 502，node 从 npmmirror 下 tarball 更可靠**（2026-12-09 实测）：`apt-get install nodejs` 连续失败（`Connection failed` / `502 Bad Gateway`，换阿里云镜像又 404）。可用做法：`curl -fsSL -o /tmp/node.tar.gz https://npmmirror.com/mirrors/node/v20.19.2/node-v20.19.2-linux-x64.tar.gz && tar -xzf /tmp/node.tar.gz -C /usr/local && ln -sf /usr/local/node-v20.19.2-linux-x64/bin/node /usr/local/bin/node`。**别用 `.tar.xz`**——`golang:1.26` 镜像里没有 `xz`，`tar` 会直接失败。
- **依赖下载失败要换 GOPROXY，别当成代码问题**：`proxy.golang.org` 在本机网络下会 `EOF`，导致整批包报 `[setup failed]`（不是编译错误，很容易误判）。加 `-e GOPROXY=https://goproxy.cn,direct` 重跑即可。
- **`set -e` + 只读挂载会让测试"静默不跑"**：`go mod download all` 在 `:ro` 挂载下写 `go.sum` 失败，`set -e` 会把整个脚本中断，`go test` 压根没执行，输出却是 `EXIT=0`、FAIL/SKIP 全空——和"全绿"长得一模一样（同族踩坑 9 的假绿）。验证脚本里别对 `go mod download` 用 `set -e`，并且**跑完必须打印 `ok` 包数与 SKIP 数**，两者都对才算真跑过。
- **全细节浏览器 E2E（2026-12-21 落地）**：隔离容器（固定名 `wb-smoke3`，镜像 `wb-gonode:1.26` = golang:1.26 + node v20.19.2 + python3）+ 容器内 mock 上游（HTTP 18900–18904 / TLS :443 / CONNECT 隧道代理，`/etc/hosts` 把上游域名指到 127.0.0.1 + 自签 CA 进系统信任库）+ **宿主机 Playwright 真 Chrome**（`NODE_PATH="$(npm root -g)" node e2e.js`，脚本与 mock 都只放 `%TEMP%`/容器 `/tmp`，不入库）。改 `app.js` 后要 `docker cp` 进容器并重编 `/tmp/wb`（资源是 `go:embed`）。每轮先跑 reset 脚本回到种子态，断言详情要截全；跑完按 PID 停 mock/server → `docker rm -f wb-smoke3` → 删临时目录。覆盖口径与实操坑见踩坑 43。
- **本机检出的 Go 文件是 CRLF，`gofmt -l` 会全量误报**（2026-12-09）：`core.autocrlf=true` 下 `gofmt -l ./cmd ./internal` 报出 721 个文件"未格式化"，那不是真的格式问题。要判格式就把工作区拷进容器后先 `dos2unix`/`sed -i 's/\r$//'` 再跑；或者只对本次改动的文件用 `git diff --check` + 人工看。**别为了消这个警告去全仓 `gofmt -w`**，那会把整个仓库刷成一次巨大 diff。
- **用 Python 脚本批量改文件后要把行尾改回去**：`io.open(..., "w")` 写出的是 LF，而 Windows 检出的工作区是 CRLF，混用后 `gofmt` 与 `git diff` 都会出噪音。要么统一走 `Edit` 工具，要么写完把该文件转回 CRLF（`b.replace(b"\n", b"\r\n")`）。
- **验证要在 Docker 里做、不要把测试脚本落到本机**：脚本走 stdin 传给容器（`docker run -i ... node - <<'EOF'`），源码目录用 `:ro` 只读挂载，产物留在容器 `/tmp`。Windows 下 Git Bash 会把容器内路径 `/src` 改写成 `C:/Program Files/Git/src`，**必须加 `MSYS_NO_PATHCONV=1`**。
- **面板前端渲染不能靠 grep HTML 判断**：`app.js` 里的列表/表格是 JS 动态渲染，静态 HTML 里根本没有那些文本。要看渲染结果就真实执行 `app.js`（在容器里用 node + `vm` 切出目标函数跑），或起服务真正打开页面。
- **Docker 里能做的验证不止 build/test，还包括起真实二进制做端到端冒烟**（2026-12-02 补）：`golang:1.26` 容器里 `go build -o /tmp/wb ./cmd/server` 后直接跑，配 `-p <宿主机端口>:7863` 暴露给宿主机，就能用 curl / Playwright 打真实 HTTP。要点：
  - 服务默认只绑 `127.0.0.1`，容器内要改 `WB2A_LISTEN=0.0.0.0:7863`（**不是** `LISTEN`——环境变量名以 `cmd/server/config.go` 的 `os.Getenv` 为准，猜错会静默回落配置文件值）。
  - 配置不存在时会**自动生成并写入随机 `api_key`**；脚本里要读回该值再带 `Authorization: Bearer`，否则全是 `invalid_api_key`。
  - 关容器用 `docker rm -f <name>`，冒烟容器命名固定（如 `wb-smoke`）便于清理。
  - **冒烟端口先查占用，别默认 7863 空闲**（2026-12-11 实测）：宿主机 7863 当时已被一个**本任务之外的现有进程**占用（`netstat -ano | grep 7863` 能看到 PID），而容器映射到已占用端口时 `docker run` 仍会成功、`docker port` 却打不出映射。此时 curl 打到的是**那个旧实例**：`/panel/` 404、带新 key 的 overview 401，很容易被误判成「本次改动把鉴权改坏了」。正确做法：`netstat -ano | grep <端口>` 先看，被占就换一个（本轮用 17863）；**绝不按进程名去杀那个占用者**，它不是本任务派生的（同 OMC 进程安全线）。判别信号：同一 key 在**容器内** `wget` 自测能通、宿主机不通，就说明打错地方了。
  - **Windows 上 `docker exec <容器> ls /tmp/...` 也要加 `MSYS_NO_PATHCONV=1`**：否则容器内路径会被 Git Bash 改写成本机临时目录，报 `cannot access 'C:/Users/.../AppData/Local/Temp/wbhome'`——这是路径转换问题，不是文件真不存在。同样地，`curl -o /tmp/x.json` 写到的是 Git Bash 的 `/tmp`（不是 Windows Python 看到的那个），**JSON 结果直接管道进 `python -I` 读 stdin**，别跨程序传 `/tmp` 路径。
**远端服务器（Docker 部署）的升级流程**（2026-12-05 实证，服务器 `100.114.203.61`）：

```bash
# 1) 备份（镜像 tar + 配置 + 账号 + 状态 + 容器 inspect）
TS=$(date +%Y%m%d%H%M); mkdir -p /root/wb2api-backup-$TS
cp -a /opt/wb2api-panel/{config.json,auths,data} /root/wb2api-backup-$TS/
docker inspect wb2api-panel > /root/wb2api-backup-$TS/container-inspect.json
docker save wb2api-panel:<旧标签> -o /root/wb2api-backup-$TS/image.tar

# 2) 构建（服务器 git/docker/goproxy 都通，直接在上面构建）
git clone --depth 1 --branch <分支> <repo> /root/wb2api-src && cd /root/wb2api-src
docker build --build-arg GOPROXY=https://goproxy.cn,direct -t wb2api-panel:new-$TS .

# 3) 切换：旧的改名保留（秒级回滚），新的用**完全相同**的参数起
docker stop wb2api-panel && docker rename wb2api-panel wb2api-panel-old
docker run -d --name wb2api-panel --restart unless-stopped --user 10001:10001 \
  -e TZ=Asia/Shanghai -e WB2A_LISTEN=0.0.0.0:7863 \
  -p 127.0.0.1:7863:7863 -p <tailscale-ip>:7863:7863 -p 172.17.0.1:7863:7863 \
  -v /opt/wb2api-panel/auths:/app/auths -v /opt/wb2api-panel/data:/app/data \
  -v /opt/wb2api-panel/config.json:/app/config.json wb2api-panel:new-$TS
```

升级后必查：`docker ps` 状态 healthy、启动日志**没有** `Fatal` / `拒绝启动` / `proxy pool: proxy not found`（见踩坑 20）、`GET /panel/api/overview` 的 `version` 变了而 `accounts` 数量与升级前一致、发一个真实 chat 请求确认 200。**升级前必须先把 `docker inspect` 的 Mounts/Env/Ports 抄下来**，`docker run` 的参数要逐字一致（端口有三份绑定、`--user` 与 `WB2A_LISTEN` 都不能漏）。

**远端没有 SSH 时用 QwenPaw**（见踩坑 21）：它在这台服务器上有 `execute_shell_command` 工具，能跑上面全部命令。**优先走 REST API 而不是它的 Web 控制台**（控制台对话区会启动失败，见踩坑 21 更正）：`POST /api/console/chat/task` 提交任务 → `GET /api/console/chat/task/{task_id}` 轮询到 `finished`，返回里能看到每次 `execute_shell_command` 的真实命令与输出。**发 JSON body 时必须纯 ASCII 或显式 UTF-8**，本机 Python 默认把中文编成 GBK，会一律报「解析 body 错误」（踩坑 25）。

**QwenPaw 通道的四个实操要点**（2026-12-14 实测补充）：
- 用户名是 **`hwb`**（不是 `admin`/`root`；服务端 `GET /api/auth/status` 返回 `{"enabled":true,"has_users":true}`，版本 `2.3.0.post1`）。
- 同一 `session_id` **串行**：正在跑时再提交返回 `409 A task is already running for this chat`，换一个 `session_id` 即可并行。轮询到 `status:"finished"` 才算完；`plugin_call_output` 里 `data.arguments` 是命令、`data.output` 是输出。
- **agent 会把密钥类输出脱敏**（`sk-***`），`base64` 也会被识别。需要测试实例的密钥时**本地生成一个已知值写进测试配置**，别想办法绕过脱敏（踩坑 29）。
- 一次任务里可以跑多行 shell（`set -e` + heredoc 都行），但**长命令（>2 分钟）要放后台**：`nohup ... > log 2>&1 &` 后轮询日志，否则任务会等到超时。

**在服务器上构建测试镜像**（2026-12-14 实测，比在本机 Docker 里跑更有说服力）：
```bash
git clone --depth 1 --branch <分支> <repo> /root/wbtest-src
cd /root/wbtest-src && sed -i 's#dl-cdn.alpinelinux.org#mirrors.aliyun.com#g' Dockerfile   # 或复制成 Dockerfile.test
docker build -f Dockerfile.test --build-arg GOPROXY=https://goproxy.cn,direct -t wb2api-panel:test-<日期> .
```
**`alpine:3.20` 的 `apk add` 在国内网络下极慢**（几分钟只下几个包），不换源会误以为卡死（踩坑 29）。构建前先 `ps -ef | grep "docker build"` 确认没有**并行构建**（QwenPaw 的 agent 可能自己补起一条）。

**真机旁路测试容器的标准参数**（12-14 实测可用，逐项都是安全边界）：
```bash
docker run -d --name wb2api-test-merge --restart no --user 10001:10001 \
  -e TZ=Asia/Shanghai -e WB2A_LISTEN=0.0.0.0:7863 \
  -p 127.0.0.1:7865:7863 -p <tailscale-ip>:7865:7863 \
  -v /opt/wb2api-panel/auths:/app/auths:ro \
  -v /root/wbtest-run/data:/app/data \
  -v /root/wbtest-run/config.json:/app/config.json \
  wb2api-panel:test-<日期>
```
配置从生产 `config.json` 复制后**改这几项**：`schedule.{checkin,travel,activity,keepalive,growth,balance_refresh,task_sweep,window_probe,web_activity,blackcat}_enabled=false`、`pool.quota_scan_enabled=false`、`accounts.reload_interval="0s"`、`update.auto_enabled=false`、`state_file=/app/data/state.json`、**`api_key` 换成本地生成的已知值**。启动日志应逐个打印「已禁用」——那是隔离生效的证据。



- **真实浏览器验证用 Playwright，但产物要立刻清掉**：MCP 会把快照/console 日志写到 `.playwright-mcp/`，**快照含页面表单明文**（踩坑 13）。验证完 `rm -rf .playwright-mcp`，该目录已在 `.gitignore`。面板 key 存 `localStorage['wb2api.key']`，注入后重载页面即可免登录。
- 面板行为改动要实际起服务、开页面做真实渲染冒烟；改判定函数必须对应改 UI 展示，两侧口径一致（见「面板与引擎判据同源」）。
- **浏览器真实渲染冒烟属于「合并前必做」，且必须在分支上完成**（2026-12-09 实测教训）：合并上游或较大面板改动时，先把服务真实起起来、用 Playwright 打开页面逐个点过**再**合 main。顺序不能反——「先合 main、再说稍后补冒烟」会把未验证的 UI 直接推到线上分支。起服务的做法：`golang:1.26` 容器里 `go build -o /tmp/wb ./cmd/server`，`WB2A_LISTEN=0.0.0.0:7863` 起进程，宿主机 `-p <端口>:7863` 暴露；配置不存在时服务会自动生成并写入随机 `api_key`，读回它再注入 `localStorage['wb2api.key']` 并重载页面免登录。
- **冒烟要覆盖「有数据」的渲染路径，不能只看空态**：空账号池下很多卡片/表格本来就隐藏（如「派发暂停」`holdsBox` 无暂停时 `hidden`），只看空页会漏掉渲染缺陷。做法是真实点击每个页签/视图，再对纯前端渲染函数（如 `renderHolds`）直接喂构造数据，确认表格行数、按钮文案、格式化后的时间/计数都对。
- **切视图要用真实点击，不要在 evaluate 里直接改 `location.hash`**：hash 赋值不触发 `hashchange` 监听时，视图 `hidden` 仍为 true，会误判成"导航坏了"。用 `browser_click` / agent-browser 的 `document.querySelectorAll('[data-view]')[i].click()` 点导航项，点完等一帧再读 `section.view` 的 `hidden`。
- **agent-browser 是 Playwright 的可用替代，本机已装**（2026-12-11 首次实测跑通）：`agent-browser skills get core` 先看用法，然后 `open` / `snapshot -i` / `eval` / `close` 即可驱动真实 Chrome。两个实测坑：Chrome 自动拉起失败（`exit code 3 ... DevToolsActivePort`）时 **`--args "--no-sandbox"`** 就能开；`eval` 传 JS 时**别用单行 `if (x) a=1; else a=2;`**（CLI 会报 `Invalid left-hand side in assignment`），改成 `x ? (a=1) : (a=2)` 或完整 if/else 块。面板 key 同样注入 `localStorage['wb2api.key']` 后重载。
- **验证「值真的生效」要读计算样式，不能只读属性字符串**：余额趋势色板那类 bug 的现场就是「DOM 里 6 条 `<path>` 都在、`stroke` 属性写着 `var(--bh-1)`，但变量没定义」。正确断言是 `getComputedStyle(path).stroke` 去重后有 6 个不同颜色（本轮实测 `rgb(240,224,112)` / `rgb(167,250,112)` …），而不是 `path.getAttribute('stroke')` 非空。**深/浅两套主题要分别测**：先把 `data-theme` 原值存下来，测完还原；`document.documentElement` 初始没有 `data-theme` 属性时代表深色（`:root`），设成 `light` 才走浅色块——只测当前主题等于另一半没验。同理，配色/曲线类改动要**喂构造数据**调用渲染函数（`renderBalanceChart(series)` / `renderAccounts(list)` / `renderHolds(rows)`），空态看不到任何曲线。
- **页面控件「没找到」先查它是不是在折叠的 `<details>` 里**：代理池的租约 / 国家偏好 / 单节点账号上限都在默认收起的「高级」区块，`innerText` 查不到关键词不代表控件丢了。用 `el.closest('details').open = true` 展开后再断言；`index.html` 里 grep 到、浏览器里"没有"，多半是这个原因，而不是合并时被删了。
- **改动协议形态 / 收尾帧时，测试必须带「变异判据」**（2026-12-11 实测）：本仓自己的测试全绿也漏掉了「假 choice 帧让 new-api 收不了尾」（踩坑 24），因为旧断言本身就是按旧行为写的。有效做法两步：① 把对端的收尾契约写成断言（这里复刻 new-api 只认「空 choices 的 usage 帧」或「finish+usage 同帧」两条）；② **把实现临时回退成旧版（测试保留）跑一遍，新用例必须红**，并留下旧形态确实收不了尾的对照组，然后恢复修复版。只写「新行为应该长这样」的正向断言，抓不住「对端根本不认这个形态」这类缺陷。回退/恢复用 `git checkout HEAD -- <文件>` 前先备份修复版到临时目录，恢复后 `git diff --stat` 确认与预期一致。
- **协议改动要在真机上用「对端断言」验一遍，不要只验 HTTP 200**（2026-12-14 补充）：本地单测只能证明「本仓输出符合本仓预期」。12-14 合入有状态 responses 后，真机验证的判据是**语义**而不是状态码——`previous_response_id` 续链必须让模型答出上一轮内容（本轮答出「42」），`cancel` 对已完成响应必须 409 而非 200，`DELETE` 后 `GET` 必须 404。流式则数三类帧：`data:` 帧数、**空 choices 帧必须为 0**、`[DONE]` **恰好 1 条**，以及 usage 是否落在带 `finish_reason` 的终态帧上（踩坑 24 的回归点）。**「HTTP 200」在协议层几乎不携带信息。**
- **有状态 `/v1/responses` 的验收清单**（2026-12-14）：`store:true` 落库 → 用返回的 `resp_*` 作 `previous_response_id` 续链 → `GET /v1/responses/{id}` 200 且 `status=completed` → `input_items` 分页字段齐全 → 对已完成 id `cancel` 得 409 `response_not_cancellable` → `DELETE` 后再 `GET` 得 404。注意 `max_output_tokens` 太小（如 64）时上游可能把预算全烧在思考上、正文为空，**这时续链仍然成功但看起来"没答"**，验历史回放要用 512 量级的预算。
- 定时任务/签到类改动：核对「企业版 / API Key 账号不签到」之类账号类型分支。
- 网络/代理层改动（`internal/upstream` / `internal/proxypool`）优先用真实连接写钉行为的测试（参考 `internal/upstream/testdata` 的做法：用真实 TLS 连接钉死 Connection 头不破坏连接复用）。
- CI 与发布改动先在分支上验证工作流语法，再合 main。
- **验收口径要落到「代码判定 + 面板展示 + 文档」三处，只改一处必然失配**（同族踩坑 1/2/3：引擎说能签、面板说不能签、README 说第三种口径的分裂）。
- **「零命中」日志先怀疑「定位假设错了」或「前一步刚补过」，再下「本来就没有」的结论**：零命中是最需要追的证据信号，不是安全信号。
- **「补充/扩展/规范化」类后处理，先问「目标字段有没有硬性长度或格式约束」，有就排除**：避免把合规字段改坏（同族：模型别名通配、配置项补全）。
- **「以模板为准」的判据必须用相对比，不能用绝对常量**：先去模板真实值里数一遍，别把「我以为应该是 X」写成硬编码常量。
- 每轮实测发现的缺陷要回写为「踩过的坑」新条目（最大编号 +1），并在下轮改动时按编号复核，不让同一缺陷换皮复发。

## 版本发布

不跟上游 `1.x`。发版是打时间标签并推送，工作流看到 `v*` 才创建 Release。

### 命名规则（参考上游 releases）

**发 Release 的命名必须参考上游的 releases 命名规则**（直接上游 `misakano7545/workbuddy2api-panel` 的 releases；上游实例：`v2026.12.19.1002`、`v2026.12.16.1225`、`v2026.12.6.750`），且**每次 Release 都要有 history 正文写清楚这次发版做了什么**（见下节「发布历史」；空 body 不允许）：

- 格式 `v<上海日期>.<上海时分>`，日期与时间均不补零：`2026.9.26` 是日期（月、日不补零），`711` 是 7:11（时不补零、分两位、不带秒）
- **Release 标题与标签同名**（`--title "v${VERSION}"`，不另起中文标题）
- 标签、Release、二进制用同一个号；二进制里不带 `v`，面板会自己加
- 不要打 `v1.x` 标签，也不要手改 `appVersion`
- 只有 `v*` 标签触发 release；`workflow_dispatch` 只构建 artifact，不隐式建标签

### 发布历史（Release body 必须写清每次做了什么）

**每次 Release 都必须有 history 正文**，写清楚这次发版包含什么——不能留空 body。上游两种形态都可以参考：

1. **自动生成（默认，上游多数版本用）**：工作流 `gh release create "v${VERSION}" dist/*.zip --title "v${VERSION}" --generate-notes` 生成
   - `## What's Changed` + 逐条 `* <提交/PR 标题> by @<作者> in <PR 链接>`
   - 可选 `## New Contributors`
   - 结尾 `**Full Changelog**: https://github.com/<owner>/<repo>/compare/<上一标签>...<当前标签>`
   - 发布前确认上一标签以来确实有提交（`git log --oneline <上一标签>..HEAD`），否则说明这是误发/重发
2. **手写中文（上游部分版本用，如 `v2026.11.29.1052`）**：`## 本次发版包含`，按 `### 新增` / `### 修复` / `### 验证` 分节，逐条写清改动点、涉及模块与验证方式。补写/改写用：
   ```bash
   gh release edit "v$VERSION" --notes-file release-notes.md
   ```
   新建时也可以 `--notes-file` 替代 `--generate-notes`（两者都行，但正文不能空）。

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

## 踩过的坑（Bug 教训，勿重蹈）

> 编号是历史交叉引用的稳定标识，不因整理而重排。新增教训从当前最大编号 +1 开始（当前下一条为 48）。按函数名、提交号或错误文本全文检索。
>
> **分段索引**：1～3 判据同源 / 账号分支｜4～6 鉴权 / 兜底 / 幂等｜7 网络与代理｜8 AutoBot｜9～10 验收假绿（依赖缺失 / ok 不等于做成）｜11～15 并发 / 作用域 / 批量操作与测试有效性｜16～17 随机粒度与判据时效｜18～19 指针字段与文案一致性｜20～22 配置校验 / 远程部署 / 代理出口真实性｜23 验证流程（合并前必做项）｜24 协议字段兼容性（对端收尾契约）｜25 本机中文编码（GBK vs UTF-8）｜26 本机代理与浏览器（Tailscale 段绕过）｜27 合并上游的「提前 return」语义回退｜28 真机旁路测试的隔离判据｜29 远端构建与密钥外显（apk 源 / agent 脱敏）｜30 客户端版本跟版（4 处常量 / CN-GL CLI 不同步 / 安装包静态取证）｜31 浏览器冒烟（agent-browser 登录与清理）｜32 选择性吸收上游提交（cherry-pick 冲突与 reset --merge 陷阱）｜33 积分包单位过滤（CapacityUnit=point 资源点包不算积分）｜34 代理池自愈边界（0 值 omitempty / 退役解耦额度 / 熔断 / 手动修复 / 同出口 IP / 多探针 / 按需探测 / 告警桥接）｜35 出站脱敏（请求级会话 / 128 位占位符 / 精确模板豁免 / 变异判据）｜36 出站工具整理（无名占位工具 / 顶层 name 扁平工具 / 裸服务端工具）｜37 本轮验证与浏览器实操（容器装 PyYAML / config API 裸对象 / agent-browser 登录与截图）｜38 真 merge 上游消 behind 横幅（-race 抓上游测试 race / 合并冲掉本地测试 / 语义回退再查）｜39 共享底层副作用式落盘的 FilePath 归属｜40 不补签哨兵被当瞬时失败｜41 DOM insertBefore 参照节点必须是直接子节点｜42 前端未保存预览不能拿后端按已保存配置算的派生值｜43 隔离容器真 Chrome E2E 实操清单｜44 merge 上游前确认上游 main 是否只推了测试（生产实现被误留后推）｜45 发 Release 的命名与历史照上游规则（每次 Release 必须有 history 正文）｜46 积分闸门只看当前余额被并发/大请求穿透（预估扣费 + 在途占用 + 同锁原子选号占住）｜47 改了需重启的配置键必须进 restartRequiredFields + 分叉分支融合后在同一棵树重验 + E2E 夹具不写死绝对日期。

1. **签到判据两处漂移**（`f6c4a45`）：面板登录入口的签到判据没对齐 `SupportsPersonalGrowth`，同一账号「能不能签到」在 UI 显示和实际执行不一致。**凡「某账号该不该做某事」的判据，只许一份实现，UI 与引擎必须同源。**

2. **默认网关档位降级到 off 的静默破坏**（PR #148 / `b954462`）：档位配置面板可配后，非法/缺省值被静默降级成 off，网关能力悄悄关闭且无任何告警。**配置项的非法值应回落默认或显式报错，不能静默钳到最弱档；新增「全局约束」类配置要沿「面板控件 → 配置 → 引擎消费」逐段确认。**

3. **企业版 / API Key 账号误跑个人版动作**（PR #151 / `27217e4`、`6ddbaf8`）：自动签到与成长任务没按账号类型分支，企业版 / API Key 账号也跑 → 报错或产生垃圾请求。**凡按账号类型分叉的行为，三种账号各自核一遍；判据同源（踩坑 1）。**

4. **面板鉴权默认放行**（`6020a64`）：原鉴权是「默认允许 + 逐个列保护」，新增路由漏包即静默公开。已改「默认拒绝」。**凡白名单式豁免，先问默认状态是否为真/放行——默认项做豁免键等于没有豁免；新增路由先确认被鉴权覆盖。**

5. **代理全停用后不走直连**（`8d48ee5`）：proxypool 在全部代理被停用时随机绑定逻辑出错，请求没回落直连。**「兜底回落」路径要写测试钉住，别只测正常路径。**

6. **成长任务重复执行与无节流**（`5866d6f`）：成长任务未按「阶段 0 快照」跳过已完成项，且项间无统一节流。**幂等/增量任务必须记录已完成态并跳过；对外部接口的批量调用统一节流。**

7. **经代理的 HTTPS 丢指纹 / SOCKS 绕过代理直连**（PR #135~#137 / `673a446`、`f909de7`、`bbf2bb9`）：HTTP 代理下 TLS 指纹握手丢在隧道之前、SOCKS 场景绕过代理直连。已修为先建隧道再走指纹握手，并按域命中降级标注。**网络层修复用真实连接测试钉死行为（见「验证与验收」）。**

8. **AutoBot 的假绿与误触发**（`41a2d39`、`d8cb1db`、`9a122b6`、`ac22925`、`edcfdf8`）：日志出现 429 就重放整轮、implement 零报告也报绿、靠 PR 标题正则认仓库失效、禁区扫描误扫对比表、patch 失败静默吞。**自动化流水线的成功判定要按「产物是否存在」而非日志关键词；识别信号用稳定字段；失败要显式，不静默。**

9. **无 node 环境下前端测试静默跳过，验收报「全绿」其实是假的**（2026-11-18 合上游 177 个提交时踩到）：用 `golang:1.26` 镜像裸跑 `go test ./...`，输出 30 个包全 `ok`、退出码 0，但 `internal/panel` 里有 **60 个测试被 `t.Skip` 跳过**（其中 48 个是 `TestAppJS*` 系列，靠 `exec.LookPath("node")` 兜底）。装 node 后 SKIP 从 60 降到 1，`internal/panel` 耗时从 32.7s 涨到 38.7s——多出来的 6 秒才是真实执行 JS 的时间。**「测试全绿」必须同时看 SKIP 数，不能只看 ok/退出码；验收环境缺依赖时的 t.Skip 兜底会把「没跑」伪装成「通过」，与踩坑 8 的假绿同族。**

10. **账号文件名不匹配 `workbuddy*.json` 时热重载静默不生效**（同上轮实测）：验证账号目录热重载（`accounts.reload_*`，issue #199）时用 `a.json` / `b.json` 造号，`POST /panel/api/accounts/reload` 每次都返回 `ok:true` 且 `skipped:false`，但 `files:0`、池子一个号都没加载——`auth.LoadDirReport` 里是 `filepath.Match("workbuddy*.json", ...)`，别的名字连候选都进不去。**「接口返回 ok」不等于「事情做成了」：判成功要看结果字段（`files` / `added` / `pool`），不看 `ok` 和 HTTP 200（同族踩坑 8 的假绿）。**

11. **`break` 只跳出 `switch`，不终止轮转循环**（2026-12-02 加 401 失效潮暂停时踩到）：在 `applyErrorPolicy` 的 `case upstream.ErrSessionDead` 里写 `break` 想「本请求不再换号」，实际只跳出 `switch kind`，调用方 `chatCompletions` 的 `for i < MaxRotate` 照常 `continue`，下一个号立刻被选中。**「在错误处置函数里终止轮转」这个念头本身是错的——处置函数拿不到循环控制权。** 正确做法是把「该域已暂停」变成选号侧的事实：`pool.SetRealmHold` 注入判断，`pick` / `PickByUIDForModel` 返回 nil，轮转自然拿不到号而结束（顺带覆盖 images / search / fetch / videos / 3D / embeddings 全部端点）。同族：WAF IP 级拦截用的是 `break` 但它在轮转循环体内，所以有效——**先确认自己写在哪个函数里**。

12. **修改 `if` 块内的代码时缩进漂移会把语句挪出/挪进作用域，编译器不报错**（同一轮）：给网关 401 分支加代码时，`h.cfg.Pool.Disable(uid, "上游 12153 session dead...")` 被多缩进了一层，从 `case ErrSessionDead` 的作用域掉进了 `if IsGatewayUnauthorized(...)` 块内——12153 带 JSON 信封，永远进不了那个 `if`，于是「一次即禁」静默失效，`TestChatSessionDeadDisables` 变红。**大段 `Edit` 后必须看 `git diff` 的缩进变化，不能只看「编译过了」；失败测试先怀疑「语句被挪了位置」而不是「逻辑写错了」。** 定位手法：`git clone` 一份干净 HEAD 跑同一个测试，确认是不是自己引入的（本轮就是这样排除掉 `internal/auth` 那个既有的时间夹具失败的）。

13. **Playwright 快照会把页面表单值原样写进 yml，含明文密钥**（2026-12-02 安全审查命中）：用 Playwright MCP 打开面板做真实渲染验证后，`.playwright-mcp/page-*.yml` 里出现了配置页「API 密钥」输入框的完整 `sk-...` 值。**浏览器自动化产物、agent 运行态（`.omc/`）一律不入库**，已在 `.gitignore` 里显式忽略并写明原因；做过浏览器验证后要检查有没有生成这类目录。同族纪律见「报告与脱敏」：对外产物只记状态与哈希，不复制原值。

14. **「重跑一次配置」把稳定状态打乱，本身就是风险信号**（2026-12-04 加批量分配出口时踩到）：批量分配的 `overwrite` 最初语义是「覆盖已有固定绑定」，回归测试立刻抓到重跑会把已经摊平的绑定全部换一遍。多账号网关里**账号的出口 IP 是风控看的历史属性**，不是每次都能重算的无状态选择——「重跑一次全池换 IP」比「分布不均」更危险。**批量/幂等操作要问一句「重跑会不会改动已经正确的状态」**，会就改成只修复坏的那部分（现在是：绑在可用节点上的号重跑不动，`overwrite` 只修复绑在已删/停用节点上的号）。同族：`ReloadAccounts` 的七道护栏、池子「只增不删」原则。

15. **「随机挑」在批量场景会静默失效**（同一轮）：加号出口原本从健康节点里随机挑，10 个新号有相当概率全落在同一条出口上，而它们从此被钉在那里（绑定持久、批量分配又不重排可用节点上的号）——「不同账号不同 IP」这个目标悄悄落空，且没有任何报错。**凡「挑一个」的逻辑都要问「挑到重复的会怎样」**：在还能自动摊开的时机（登录那一刻，还没有 uid）按负载挑，之后就没有「自动」可言了。验证这类概率性缺陷时，判据必须是**确定性**的（构造「a 背 5 个、b/c 空载，30 次里一次都不该挑 a」），「6 次分 3 条恰好每条 2 个」这种判据随机实现也有约 12% 概率通过，抓不住回归。
16. **「随机」在每请求粒度的语义错误，会静默制造风险信号**（2026-12-04 加出口租约时修）：代理池的 `random` 绑定原来是**每个 HTTP 请求**重新抽节点，于是同一个账号的连续请求从不同 IP 出去。运维说的「随机」是「从池里挑一条给我」，不是「每次换一条」——在多账号场景里，出口漂移比固定更显眼（风控看的是账号维度的历史）。已改成**出口租约**（`lease.go`，`lease_minutes` 缺键 = 30 分钟）：期内同一 uid 固定同一条节点，到期按「被租账号数最少」重挑并尽量避开原节点。**凡「随机/轮换」类选择都要先问「粒度是什么」**——请求级、连接级、账号级、天级是完全不同的风险画像；本项目要的是账号级粘性（同族：`internal/session` 的会话粘性）。配套：节点停用/删除/探测失败/分区默认改动都要**立刻失效指向它的租约**，否则「停用」对已租出去的号静默不生效。

17. **「探测健康」不能当「节点坏了」的判据做持久决定**（同一轮）：批量分配原先把候选集定为「启用且探测健康」，一次探测抖动就会让整批号换出口——正是要避免的漂移。健康是**瞬时**结论，只该影响「这个请求走不走它」；「这个号绑不绑它」要看**运维的持久决定**（启用/删除）。现在分配只看启用集；停用/删除才触发重排。代价是可能绑到当下不通的节点，但 `fixed` 不可用会**报错**而不是静默直连，运维看得见。**判据要分清「瞬时状态」与「配置意图」**，拿瞬时的去改持久的，就是在制造不可见的抖动。

18. **给结构体加指针字段后，原来的 `==` 比较会静默变成「永远不相等」**（2026-12-04 自查命中）：`Settings` 为了区分「缺键」与「显式 0」把 `LeaseMinutes` 改成 `*int`，而 `Configure` 里的 `if d.Settings == s { return nil }` 原本是**值比较**，改完变成比指针——面板每次保存都传新对象，于是永远判成「变了」，清空全部出口租约、所有账号重挑出口。恰好是这次改动要修的毛病，而且面板显示「保存成功」。**加指针字段后必须 grep 该类型的所有 `==` / `map` 键用法**，改成显式逐字段比较（并在函数上钉一句「新增字段必须同步」）。同族：踩坑 2 的静默半生效。

19. **面板文案是「判据」的一部分，不是装饰**（同一轮，代码审查两条 MEDIUM 都是它）：确认框写「已绑定的固定出口会被改写」，而实现是「绑在启用节点上的号一律不动」；文案写「摊到启用且可用」，而实现刻意只看「启用」不看探测健康（该 UI 里「可用」一贯 = 健康）。两处都会让运维做出错误决定——要么怕「全池换 IP」不敢跑本该跑的修复，要么以为会跳过红节点、结果账号被绑到不通的节点上。**改行为时必须回头改所有向用户描述该行为的文字（确认框、note、下拉项、README），逐条对上**，这是踩坑 1/3「界面显示与实际执行不一致」在文案层的同一件事。

20. **「配置校验」把运营常态当损坏，会让进程起不来**（2026-12-05 端到端实测命中）：`proxypool.New()` 原先对每条落盘绑定调 `validateBindingLocked`，而它对 `fixed` 要求 `proxy_id` 指向**现存的**节点。订阅更新会把节点整条换掉（URL 变了就是新 ID），旧绑定必然悬空——这在运营里是常态，不是损坏。结果：换过订阅的服务器**重启直接退出**，报 `proxy pool: proxy not found`，而本可以自动修复它的 `AutoRepair` 根本没机会跑。**校验要分清「配置写坏了」与「配置指向的东西暂时不在了」**：前者拒绝启动，后者留给修复逻辑。现在只拒 `fixed` 缺 `proxy_id`、`random` 带 `proxy_id`、`mode` 拼错三种真损坏。同族：踩坑 17（瞬时状态 vs 配置意图）。
21. **远程部署前先确认「这台机器能不能被自己连上」，别默认 SSH 可用**（2026-12-05；2026-12-11 更新通道用法）：远端服务器 `100.114.203.61` 的 22 端口从本机连不上（electerm 走的是别的通道），但同一台机器上有 **QwenPaw**（`http://100.114.203.61:8088`，Web 控制台 + `execute_shell_command` 工具）可以执行任意 shell。**排查「连不上」时先看有没有别的执行通道**（Web 控制台 / agent 工具 / 云厂商 VNC），不要卡在 SSH 上。
    **2026-12-11 更正：优先走 REST API，别死磕它的 Web 控制台。** 实测控制台的对话区会「控制台启动失败」（后端 API 响应 4~7s，前端并发启动超时；直连/走代理都复现，与代理无关），此时 UI 完全不可用，而 REST API 一直正常：
    - 登录：`POST /api/auth/login`，body `{"username":..,"password":..}` → 把返回的 `token` 放进 `localStorage.qwenpaw_auth_token`；之后所有请求带 `Authorization: Bearer <token>`。
    - 下指令：`POST /api/console/chat/task`，body 形如
      `{"channel":"console","user_id":"default","agent_id":"default","session_id":"<已有会话id>","input":[{"role":"user","type":"message","content":[{"type":"text","text":"<指令>"}]}]}`
      → 返回 `{"task_id":"task-<hex12>"}`；**同一个 session_id 复用**，agent 会带着上文。
    - 取结果：`GET /api/console/chat/task/{task_id}` 轮询到 `status:"finished"`，`result.output[]` 里能看到每次 `execute_shell_command` 的真实 command 与输出。
    - `input` 是**消息对象数组**（`content:[{type:text,text:...}]`），不是字符串；字段名或结构错都会得到 `400 There was an error parsing the body`（这个错误信息不区分「字段错」和「编码错」，见踩坑 25）。
    - token 在 `localStorage.qwenpaw_auth_token`；登录/对话的 API 前缀是 `/api/`。**「走 UI 更省事」是过时结论**——逆向 API 花的时间远超收益，但 UI 挂掉时 API 是唯一出路，两者都要会。
22. **「配了代理池」不等于「IP 隔离了」——先确认出口是不是真的多个**（2026-12-05）：v2rayA 的 20170/20171/20172 三个端口看起来像三条节点，实测出口 IP **全是 `43.255.191.6`**——它们只是同一个 `v2raya_core` 的三个 inbound，共用一条出站。把 26 个号分配到 3 个「节点」上，风控看到的仍是同一个 IP，而且因为集中反而更显眼。**配代理池前必须验证每个节点的实际出口 IP**（`curl -x <proxy> https://api.ipify.org` 逐个比），不同端口 ≠ 不同出口。另外容器连宿主机代理还有两层坑：`v2raya_core` 只绑 `127.0.0.1`，以及 `-A INPUT ! -i lo -p tcp --dports 20170:20172 -j DROP` 的显式防火墙——后者是**刻意的安全设计**，别为了连通去拆它，改容器 `--network host` 更合适。
23. **「测试大体都绿了」不是跳过浏览器冒烟的理由，更不是提前合 main 的理由**（2026-12-09）：合上游 65 个提交时，`go build` / `go test ./...`（32 包全绿、0 SKIP、68 个 `TestAppJS*` 真实执行）/ `-race` / 端到端 curl 冒烟全过，就在**没做浏览器真实渲染冒烟**的情况下合了 main 并推送，验证报告里自己写着"未验证项：未做浏览器真实渲染冒烟"——用户当场指出。**"写了未验证项"不等于"已经告知风险"**：把未验证项写进报告却照常合并，只是把风险记录下来了，不是处置了。正确顺序是**先在分支上把冒烟跑完再合**；跑不完就停下来问用户，而不是合完再补。补做冒烟本身没查出缺陷（本地面板控件、上游新页、三页签、状态筛选都正常），但**"没查出问题"不能反证"当时可以跳过"**——如果那次真有问题，线上已经带着它了。同族：踩坑 8/9 的假绿，区别在于那两条是"测试没真跑"，这条是"该跑的验证压根没排进流程"。
24. **「为兼容某类客户端而伪造协议字段」之前，先核对另一类客户端的收尾判据**（2026-12-11 修；缺陷由 31d1e21 引入）：空 choices 帧补假 choice 的严格客户端（Antigravity）兼容改动，把末段 usage 帧变成 `choices:[{index:0,delta:{}}] + usage`。而 OpenAI 兼容网关（new-api）的 OpenAI→Claude 流转换只认两种收尾信号——(a) usage 帧 choices 为空数组；(b) finish_reason 与 usage 同帧——假 choice 帧**两条都不满足**，于是不补 `message_delta` / `message_stop`，Claude Code 报 "Connection lost mid-response"、usage 与输出 token 全丢。**协议字段不是「多给一个总没坏处」：在对端实现里它可能是控制信号**，「信息量等价」不等于「行为等价」。修法不是二选一，而是让两类判据都成立：续写层把 usage 并进最后一条带 finish_reason 的终态帧（`continue.go` 的 `attachUsageToTerminal`），`normalizeFrame` 只在帧不带 usage 时才补假 choice；没有终态帧的异常路径才退回标准纯 usage 帧 `choices:[]`。改协议形态前把「OpenAI SDK / OpenAI 兼容网关 / 严格客户端」三类对端的收尾契约当检查清单过一遍（同族：踩坑 1/3 的判据同源，只不过这里的判据在**对端实现**里）。这类缺陷本仓测试全绿也照样漏：验收必须用**变异判据**——把两处实现回退成旧版，新增用例必须红（本轮实测全红，且输出正是报告里的坏帧形态）。
25. **本机生成 JSON body 发远端时，中文必须显式 UTF-8——Windows 默认是 GBK**（2026-12-11，本次最耗时的坑）：本机 Git Bash 里 `python -c "print(json.dumps({...中文...}))"` 的输出编码是 **GBK**（Windows locale），重定向进文件再 `curl --data-binary` 发给远端，远端按 UTF-8 解析 → 一律 `400 There was an error parsing the body`。**换成纯 ASCII 立刻 200**。教训是**判别顺序**：先用纯英文发一次，通了就别再查字段名 / API 路径——问题在编码不在接口（我反着做，白花了大量时间逆向端点）。配套：`sys.stdout.reconfigure(encoding='utf-8')` 或 `io.open(path,'w',encoding='utf-8')` 写文件、`json.dumps(...,ensure_ascii=True)` 直接转义；本机控制台打印含特殊字符的响应也会 `UnicodeEncodeError: 'gbk' codec`，那是**本机显示问题**，不代表远端执行失败，别误判。
26. **Tailscale 段不在本机代理绕过列表里，浏览器/Chrome 要单独处理**（2026-12-11）：本机系统代理 `127.0.0.1:7897` 的 `ProxyOverride` 有 `10.*` 但**没有 `100.64.0.0/10`**，于是对 `100.114.203.61` 的请求全被送进代理：curl 000 超时、Chrome 502。curl 一律加 `--noproxy '*'`（仅对这些内网地址）或设 `NO_PROXY=100.64.0.0/10,...`（**不改系统代理设置**）。agent-browser 启动 Chrome：`--args` 是**逗号分隔**（写成空格分隔的两个参数会让 Chrome 起不来，报 `exit code 3 ... DevToolsActivePort`），正确写法 `--args "--no-sandbox"` + `--proxy-bypass "100.114.203.61"`。**别用 `--no-proxy-server`**——那会把外网依赖也直连，QwenPaw 前端要拉的外网资源随之挂掉，页面只剩空白。另外 QwenPaw 前端对话区**依赖的启动 API 慢**（后端 4~7s）会导致「控制台启动失败」，与代理无关，此时改走 REST API（踩坑 21）。
27. **合并上游时，上游新增的「提前 return」会静默回退本地的补偿逻辑**（2026-12-14）：`NoteModelCost` 里上游加了 `if tokens <= 0 { return }`（「没 token 就不记单价账本」），而本地 H-6 的语义是「tokens=0 的 3D 按次计费**仍然扣余额**」。文本合并零冲突、编译通过，只有 `TestNoteModelCostZeroTokensStillDeducts` 变红才暴露。**看到上游新增 early return 时，先问「本地有没有依赖后半段副作用的路径」**；合并后第一时间跑全量测试而不是只跑编译。同族：踩坑 12（缩进漂移把语句挪出作用域），都是「代码还在，但语义被挪走了」。
28. **真机旁路测试的隔离判据要「可证明」，不能靠「我没动」**（2026-12-14）：在 `100.114.203.61` 上做合并验证时，隔离要素逐项钉住——测试容器 **另一个名字**（`wb2api-test-merge`）、**另一个宿主端口**（7865，且额外绑 Tailscale IP 以便本机浏览器访问）、**独立 config/data**（`/root/wbtest-run`）、**生产 auths 只读挂载**（`docker inspect` 里 `RW=false` 可证）、**关闭全部 schedule 主动任务**（启动日志逐个打印「已禁用」可证）。验收时还要反向证明生产没被碰：`docker inspect` 的 `StartedAt`/`RestartCount`、`healthz`、`overview` 账号数、`config.json` 的 mtime、以及生产日志里 `Fatal|panic|拒绝启动` 计数为 0。**「我小心了」不是证据，「容器启动时间还是两天前」才是。** 同族：踩坑 23（写了未验证项不等于处置了风险）。
29. **远端构建卡住与密钥外显，两个都会伪装成别的问题**（2026-12-14）：① 在服务器上 `docker build` 时，`alpine:3.20` 的 `apk add` 在国内网络下极慢（几分钟才下几个包），表现为「构建没报错但一整天不动」。改用 `sed -i s#dl-cdn.alpinelinux.org#mirrors.aliyun.com#g /etc/apk/repositories` 的 `Dockerfile.test` 后数分钟完成；同时要确认没有**两个构建并行跑**（QwenPaw 的 agent 会自己补启动一条，`ps -ef | grep "docker build"` 能看到）。② 经 QwenPaw 的 `execute_shell_command` 读 `config.json` 的 `api_key` 会被 agent **脱敏**（`sk-***`），拿不到原值；`base64` 也会被识别。**正确做法是本地生成一个已知测试密钥写进测试实例的配置**（只影响测试容器），而不是想办法绕过脱敏。同族：踩坑 25（GBK 编码伪装成接口错误）——都是「先怀疑自己的取值/连接方式，别急着逆向对方」。另记：QwenPaw 的 `session_id` 串行，同一 session 有任务在跑时再提交返回 **409 `A task is already running for this chat`**，换一个 `session_id` 即可并行。

30. **客户端版本跟版要改四处常量，且 CN/GL 的 CLI 已不同步**（2026-12-15，`7d454f1`）：官方分发包 CN `5.13.1` 内置 CLI `2.185.0`、GL `5.12.5` 内置 CLI 仍是 `2.181.0`——**不能全局替换 `2.181.0 → 2.185.0`**，必须按 realm 分别改：`internal/loginsite/loginsite.go`（`ClientVersionWorkBuddyCN/GL`、`ClientVersionBuiltinCLICN/GL`）、`internal/upstream/headers.go`（`defaultClientVersionCN/Global`、`defaultCliVersionCN/Global`——出站 UA / X-Client-Version / X-IDE-Version 从这里取，漏了它测试会红）、`internal/upstream/desktop.go`（CN/GL 桌面三元组 version/commit/releaseDate）、以及 9 个测试文件（`loginsite` 的 `version_pin_test.go` / `loginsite_test.go`，`upstream` 的 `cn_contract_test.go` / `gl_contract_test.go` / `fingerprint_test.go` / `ua_family_test.go` / `useragent_test.go` / `client_identity_test.go` / `official_fixture_test.go`）。`loginsite.ClientVersion = "2.176.0"` 是 CodeBuddy CLI 登录兜底版本，不是桌面 CLI，别动。**取证方法**：官方更新接口 `https://www.workbuddy.cn/v2/update?platform=workbuddy-win32-x64-user` 与 `.ai` 返回 version/url/sha256；下载 exe 后用 7zr 可解出 `versions/<ver>/resources/install-manifest.json`（appVersion）、`cli/product.json`（genieVersion/commit/date→毫秒）、`cli/package.json`（version 即内置 CLI）。**本轮只做了静态取证与契约测试，未在真机账号上复测出站指纹**；版本号对齐不等于协议层变更（协议/逻辑零改动）。

31. **agent-browser 冒烟的三个实测坑**（2026-12-15）：① `agent-browser open` 首次启动可能超过 120s 才返回（后台继续，`get url` / `snapshot` 已可用），别急着判失败；启动参数用 `--args "--no-sandbox"`。② 面板未登录时前端每 5s 轮询会刷一批 `401 密钥无效或未填写` console 日志——这是预期行为；**登录后先 `console --clear` + `errors --clear` 再 `reload` 复检**，才能证明 0 JS 错误。登录方式：打开页面后在密钥输入框 `fill` 测试 key 并点击「进入」（key 会存 `localStorage['wb2api.key']`），不需要手动注入。③ 隔离冒烟用合成账号（`auth_dir` 指向容器内 `/tmp/smoke/auths`，文件名必须 `workbuddy*.json`）、关闭全部 `schedule.*_enabled`、`pool.quota_scan_enabled=false`、`accounts.reload_interval=0s`、`update.auto_enabled=false`，端口先 `netstat -ano | grep <端口>` 确认空闲（本轮 7863 被 electerm 占用，用 17865/17866）。

32. **选择性吸收上游提交时，cherry-pick 的冲突不能靠 `git reset --merge` 处理**（2026-12-16）：上游 `a00743c` 有 23 个提交，本地用 `git cherry-pick -n <sha>` 逐项吸收（无冲突的直接进 index；`3cd9f52` 在 `handler.go` 有 1 处文本冲突，手工保留 `abnormalFinishReason` 版本后 `git add`）。`4065421`（CN 指纹）与本地 12-15 的 `7d454f1` 冲突面很大（11 个文件 UU），此时 `git cherry-pick --abort` 报 "no cherry-pick in progress"（因为 `-n` 不写 CHERRY_PICK_HEAD），而 `git reset --merge` 会把**之前已 cherry-pick 进 index 的全部改动一起清掉**——本轮因此丢过一次工作并重做。**正确做法**：① `-n` cherry-pick 中途想放弃冲突文件，用 `git checkout HEAD -- <冲突文件>` + `git reset HEAD -- <冲突文件>` 逐个还原（或把已成功的提交先 `git commit` 落盘再试下一个）；② 冲突面大的「跟版类」提交（指纹/版本/面板大改）**别硬 cherry-pick**，直接 `git show upstream/main:<file>` 取上游文件、再手工合并本地差异（本轮 CN/GL 指纹就是手工改 `headers.go`/`client.go` + 取上游 4 个测试文件 + 改 `headorder.go`/fixture）。**同一个功能上游可能后续又修了口径**（#384 合入后又出 `25d2f84` 口径修正：`accStateOf` 保留服务端非 ok 的 auth_state、只把 paused 单列），cherry-pick 前先看该功能之后还有没有 follow-up 提交，别只挑第一个。

33. **余额聚合必须按 `CapacityUnit` 过滤，`point` 资源点包不是积分**（2026-12-16，#394/#395）：上游 12-16 起 `get-user-resource` 的 `Accounts[]` 与 global summary/明细里会混入 `CapacityUnit: "point"` 的「15000 体验版资源点包」，它不能用于对话计费。判据 `isCreditUnit(unit)`：空 / `credit` / `credits`（大小写不敏感）才算积分，其余（`point`）跳过；`CreditPackages`、`UserResourceSnapshot`、`globalUserResource` 的 summary 与 paid/free 明细、`cmd/credit` 五处都要过滤——只过滤 summary 不够，明细按同码带回的 point 包仍会进到期桶（上游变异测试实测桶变 15124）。测试见 `internal/upstream/billing_unit_filter_test.go` 与 `sse_test.go` 的 `TestResourcePointPacksAreNotCredits`。

34. **代理池自愈的边界与 0 值语义**（2026-12-17，`feat/proxy-pool-improvement-2026-12-17`）：① `Snapshot.MaxSwitchPerDay` 不能用 `omitempty`——0 是合法值（关闭自动换线），漏序列化时前端会回退成 1，出现「界面说每天换 1 次、实际关闭」（踩坑 19 同族）。改完必须由测试钉住 JSON 里含 `"max_switch_per_day":0` 且 `auto_switch_enabled=false`。② 退役修复与每日额度解耦（`subscriptions.repair_retired`，默认 `true`）：节点已从订阅消失时绑定必然失效，`MaxSwitchPerDay=0` 不应把退役修复也关掉；显式 `false` 才退回旧语义——旧测试 `TestSwitchDailyCap` / `TestSwitchMaxZeroDisables` 因此显式设 `repair_retired=false` 才验证旧语义。③ 大面积故障熔断：不健康换线在 `switch_max_accounts_per_tick`（单轮上限）或 `switch_min_healthy_nodes`（健康候选下限）触发时**整批不执行**，不修改绑定、不扣额度；退役修复不受限。④ 手动修复 `POST /panel/api/proxies/repair` 的 `dry_run` 默认 `true`（防误操作），手工停用节点永远跳过，未知 UID 记 `not_found` 而不是 404 整个请求。⑤ 同出口 IP 防护（`max_accounts_per_exit_ip` / `prefer_distinct_exit_ip`）只在出口画像新鲜（`proxy_exit_lookup` 有数据）时生效，画像未知不排除；`Configure` 在 `proxy_exit_lookup` 关闭时拒绝这两项（与 `preferred_countries` 同口径）。⑥ 多探针 `probe_urls` / `probe_mode`（`any` 默认 / `all`）：`any` 模式任一成功即健康，`all` 模式任一失败即失败；`ProbeURLs` 为空时行为与单 URL 完全一致。⑦ 按需探测 `requestCheckLocked` 只在请求路径持锁时设标记并唤醒 Run 循环（10 秒去抖），绝不在锁内做网络 I/O；错误语义仍是 `no healthy proxy available`。⑧ 换线阻塞告警经 `mon.Notify` 推送（`SwitchBlockedAlert()` 聚合计数 + 最多 5 个短 UID 样本，5 分钟节流），`mon` 在 ticker goroutine 之后创建，用闭包变量 `switchAlert` 桥接，不改变 `internal/alert` 依赖方向。

35. **出站脱敏的占位符表不能做进程级全局，豁免判据不能用宽字符集**（2026-12-17，U7 安全复查命中，同批修复）：① 初版把「占位符 → 原值」存在包级全局 map 里（且只取 sha256 前 4 字节 = 32 位），同进程的 A 请求登记过的值，B 请求的回复里只要出现同一占位符（模型复述 / 提示注入 / 日志回放）就会被还原成 A 的原值——**跨请求泄露**。改为请求级 `RedactSession`（`ChatMeta.Redact` 贯穿 `prepareBodySess` → `ChatStreamContext` → `StreamHint(WithRedactSession)` / `AggregateWithSession` / 续写 `continueReader` 共享同一会话，换号/重试/续写不丢还原），占位符升级为 sha256 前 16 字节（128 位）；只还原本会话登记过的占位符，别的请求的占位符原样保留。② `redactWorthy` 的 `strings.ContainsAny(val, "()<>$")` 宽判据会把中间带这些字符的真实密码（`Sup3r$ecret`）原样发给上游——**脱敏绕过**。改为整值精确判定：`$NAME`/`${NAME}`（合法变量名）、`<placeholder>`（整值尖括号 + 标识符字符）、`fn(`（点分标识符 + 左括号）；SECRET 规则另跳过点分标识符或全大写常量名，裸小写字面量不再豁免。③ 测试必须带变异判据：把全局 map 加回去 → `TestRedactSessionIsolationAcrossRequests` 与 `internal/server/redact_e2e_test.go` 的 `TestChatRedactDoesNotLeakAcrossRequests` 必红；把 `ContainsAny` 加回去 → `TestRedactTemplateRefPrecision` 必红。

36. **工具名过滤要兼容「顶层 name 扁平工具」，且既有占位用例会被新规则改掉**（2026-12-18，H-3 `normalizeToolList`）：① 第一版只认 Chat 形态 `tools[].function.name`，把 Responses 风格/裸 `{"type":"function","name":...}` 与本地既有 `TestToolsSurviveForClientShapes` 里的扁平声明一起丢光——`tools_survive_test.go` 当场变红。正确做法：名字先看 `function.name`，没有就看顶层 `name`（两者都无才视为裸服务端工具丢弃）；只做丢弃、不做改名（改名会让模型发出的 `tool_calls` 名与客户端已知的对不上）。② 过滤规则会改变既有测试夹具的预期：`TestPrepareBodyToolChoiceFunctionObject` 原先的 `tools:[{"type":"function"}]` 是故意不带 `name` 的占位，新规则会丢它，必须把夹具换成真实形状（带合法 `function.name`），而不是放宽过滤。③ 全丢时连 `tool_choice` 一起删——留着指向不存在工具的 `tool_choice` 上游同样拒收。

37. **本轮的容器 / 配置 API / 浏览器实操坑**（2026-12-18）：① 容器里跑 `scripts/autobot_test.py` 不能靠 stub：`autobot.py` 顶层 `import yaml`，`golang:1.26` 镜像无 pip；`apt-get update -qq && apt-get install -y -qq python3 python3-yaml` 在 Debian 官方源下可用（Python 3.13.5 + PyYAML 6.0.2），装完 4 条自检全过。② `POST /panel/api/config` 的 body 是**裸配置对象**（不是 `{"config":{...}}` 包一层）；包一层时后端 `json.Unmarshal(raw, &incoming)` 解出空 `incoming`，`mergeConfigMaps(cur, incoming)` 保留旧值 → 保存返回 200 但回读不变——很容易被当成「保存没生效」的 bug。③ agent-browser 操作面板：`open` 首次启动可能超过 180s 才返回（`get url` / `snapshot` 已可用），命令会被转到后台，别重复开；登录用 `fill` + `click 进入`，然后 `console --clear` + `errors --clear` + `reload` 复检 0 错误；`eval` 里连续点击 `document.querySelectorAll('.nav a')` 后立刻读 `hidden` 可能只看到最后一个 view，要**逐项 click 后立即读该 view 的 hidden**（或逐项 eval）才准；`screenshot` 目标目录不存在会报 `os error 3`，先 `mkdir -p`。④ `wb2api-panel-proxy-pool-improvement-plan.md` 这类计划稿被 `.gitignore` 的 `*.md` 覆盖，不要留在根目录——归到 `.omc/plans/`（整个 `.omc/` 也被忽略，不入库）。⑤ `gofmt` 校验要先把文件 `sed 's/\r$//'` 到容器 `/tmp` 再跑；新增的 map 条目若让 gofmt 报列对齐（如 `effort_catalog.go` 加 `glm-5.4` 后 key 宽度变化），要按 gofmt 结果调注释位置而不是忽略。
38. **「选择性吸收」永远消不掉 GitHub 的 behind 横幅，只有真 merge 才行**（2026-12-19，`9e1638a`）：本仓长期 cherry-pick / 手写等价吸收上游，但 `git rev-list --left-right --count main...upstream/main` 始终是 `65 59`——git 只看祖先关系，内容等价不算。用户要求消横幅后，在 `check/upstream-2026-12-19` 上 `git merge --no-ff --no-commit upstream/main`（`117210a`，59 个提交），35 个冲突文件逐个解，ff-only 合 main 并 push，compare 变为 ahead 76 / behind 0。**同类教训**：① 冲突解完跑 `-race`——上游 `internal/server/models_stale_test.go` 的 `var calls int` 在两个并发 goroutine 里 `calls++`，普通测试全绿、`-race` 才报 DATA RACE，改 `atomic.Int32`；② 冲突解完看 `go vet`/编译——合并把 `frontend_test.go` 的 `encoding/json` 导入与本地 `TestAppJSThemeCycle` 弄丢/换成上游 `ThemeThreeState`（本地 app.js 的 title 文案不同会挂），恢复本地测试与导入；③ 上游新增的 early return 又一次回退本地 H-6（见踩坑 27，`NoteModelCost` 的 `if tokens <= 0 { return }` 被合并带进来，`TestNoteModelCostZeroTokensStillDeducts` 变红，删掉恢复）；④ 上游 11153 分支 `acct.Nickname` 直读改 `NicknameValue()`。**合并流程补充**：解完冲突先 `go build ./...` + `go vet ./...` + `go test -count=1 ./...` + `go test -race` 关键包，再 ff-only 合 main；合并提交信息写清「保留哪些本地实现 / 取哪些上游 / 语义冲突修了哪几处 / 验证数字」。

39. **让底层自动落盘后，所有「用临时凭据做求证」的调用方都要检查 FilePath 归属**（2026-12-20，B-2）：refresh 拿到新令牌后立即 `SaveAtomicRetry` 到 `a.FilePath` 是 yreidev 10dc388 的一次性 RT 重放防护，但 `panel/import.go` 的「覆盖前求证」拿**候选**凭据（带正式账号的 FilePath）调 `VerifySessionByRefresh`——求证成功/失败都会把候选的新 RT 写进正式账号文件，直接打红 `TestImportCockpitKeepsCredentialWhenVerifyFails`（refreshCalls=2、原文件 old-at 被覆盖）。修法：求证期间临时清空候选 `FilePath`（只留内存），通过后再 `commit` 落盘。**教训**：给共享底层函数加「副作用式落盘」时，grep 所有 `FilePath:` 构造点（panel/import.go、login.go、apikey.go、cmd/signin|credit|trial）确认每个调用方的 `*auth.Auth` 是否真是该文件的所有者；同类测试（import_verify_test）就是哨兵。

40. **「不补签哨兵」是普通 error，会被 `IsTransientBilling` 当成网络错误放行**（2026-12-20，签到 1002/1003）：`checkinOne` 对活动已结束 / 1002 / 1003 返回 `errCheckinActivityClosed`（非 `*upstream.Error`），而 `upstream.IsTransientBilling` 对「非 `*Error` 的传输失败」恒返回 true——`runCheckin` 里 `if !done && cerr != nil && upstream.IsTransientBilling(cerr)` 会把已结束活动的账号排进补签队列，每轮补签再撞一次、永远出不来（`TestCheckinRunDoesNotQueueClosedActivityForRetry` 抓到的就是它）。修法：入队条件显式 `&& !errors.Is(cerr, errCheckinActivityClosed)`。**教训**：给「不重试」类结果复用哨兵 error 时，先 grep 所有 `IsTransientBilling`/`errors.As(&ue)` 判断点——它们把「不是 `*Error`」等价于「网络层瞬时失败」，任何自定义哨兵都会被误判；要么哨兵改成 `*upstream.Error{Kind: ErrClient}`，要么每个判断点显式排除。

41. **DOM `insertBefore` 的参照节点必须是父节点的直接子节点**（2026-12-21，浏览器 E2E 抓到，issue #334 回归）：`mdRowHtml` 把「测」按钮包在 `<div style="margin-top:4px">` 里，点击处理却写 `cell.insertBefore(box, btn)`（`cell` 是 `td`）——`btn.parentNode` 是内层 `div` 而不是 `td`，真实浏览器直接抛 `NotFoundError: Failed to execute 'insertBefore' on 'Node'`，表现为点「测」毫无反应；纯 node 级 `TestAppJS*` 没跑这段 handler 所以全绿。修法 `btn.parentNode.insertBefore(box, btn)`；`modeltest_picker_frontend_test.go` 用最小 DOM 桩复现「btn 不是 td 直接子节点」的结构（桩的 `insertBefore` 校验 `ref.parentNode === this`），旧写法必红。**教训**：动态插 DOM 前先确认参照节点与容器是直接父子关系（`btn.closest('td')` ≠ `btn.parentNode`）；凡是只有真浏览器才暴露的 DOM 异常，必须靠真实 Chrome 点击路径覆盖，不能只靠 `vm` 切函数。

42. **前端拿后端「按已保存配置算出的派生值」做未保存预览，永远对不上**（2026-12-21）：配置页「默认网关档位」降级提示原先用 `/panel/api/models` 的 `gateway_effort_wanted`（后端按**已保存**的 `thinking.default_effort` 算）与新选档位对比：默认 high 时显示「2 个模型不支持 high → medium」（其实这 2 个 global 模型确实会降级，属真实提示），但下拉改成 max/low 还没保存时 `wanted` 仍是 high，提示变空白（操作员看不到影响面），保存后才恢复。修法：前端用模型条目的 `supported_efforts` + 已保存的 `thinking.model_defaults`（逐模型覆盖优先）按 Go 侧 `ResolveGatewayEffort` 同规则本地重算（`resolveGatewayEffortJS` 镜像）；被 `model_defaults` 覆盖成别档的模型不参与「默认档」提示（与后端 `DefaultEffortFor` 口径一致）。测试 `effort_note_frontend_test.go` 钉住 JS 镜像与 Go 同口径。**教训**：派生自「已保存状态」的后端字段只能用于回显，不能用于「编辑中」的实时预览；预览逻辑要么前端按同源规则重算，要么后端提供带预览参数的接口——并写测试钉住两侧同口径。

43. **隔离容器真 Chrome E2E 的实操清单（mock 上游 + 断言写法）**（2026-12-21）：① mock 上游要按 uid 返回昵称（`/console/account` 读昵称表），否则面板 `balance_all`→`syncNicknames` 会把全部昵称改成 `MockNick-<uid4>` 并写回 auths；② mock 控制面 `null` 值重置为默认空容器（不是删键）；③ 401 失效潮第一次只累计 `session_dead_fails=1`（阈值 3 才禁用），断言应看 `auth_state=session_dead`/`session_dead_fails>=1`；④ 派发暂停卡片等 overview 刷新（5s 轮询或点刷新）后才渲染，11140/401 触发后立即断言会读到旧 DOM；⑤ `#cfgForm [data-realm]` 会先命中 tab 按钮（用 `label.fld[data-realm]`）；⑥ 日志频道单独筛选时无频道标签（`logNote` 才有 `N 行`）；种子行 7 位 uid 前缀不满足 `remarkSysLog` 的 8 位匹配（真实行 `CN主号(u-cn-ok-)` 才替换）；角色块 `innerText` 被 CSS 大写，用 `textContent`；⑦ 批量互斥 409 会作为 `console error` 出现（预期噪声），负向输入校验用例的 400/422 同理——测试里分类计数而非一律当失败；⑧ 每次改完 `app.js` 要 `docker cp` 进容器并重编 `/tmp/wb` 再跑浏览器（面板资源是 `go:embed`）；⑨ 冒烟容器固定名（`wb-smoke3`），跑完按 PID 停 mock/server、`docker rm -f`、删临时目录；⑩ 断言详情要截全（如整行 `innerText` 而非前 120 字符），否则失败时看不到后半段。

44. **merge 上游前要确认「上游 main 刚推的是不是只有测试」**（2026-12-21/22，`032612f`）：上游 `419e182`（跨站写闸标题）只提交了 `csrf_test.go`，`ff1f2c9`/`9234433`/`db4f7e5` 同样只提交了测试，生产实现（`172c639`/`9c6a652`/`8bbd685`/`c6506b7`/`7376163` 等，提交信息写明「上一批只提交了回归测试，生产改动被误留在 stash/随后才推」）在之后才推上 main。第一次 merge 到 `419e182` 后 `go test ./...` 12 项红（实测 `upstream/main@419e182` 自身也红：TestCrossSiteWriteBlocked / TestLoadCorruptFallsBackToBak / TestConcurrentUpsertKeepsAllOverrides / TestFlushStaleSnapshotCannotOverwriteNewer / TestSmallEndpointOverLimitIs413 / TestLateToolNameNotStripped / TestMessagesToolArgsBeforeNameNotLost / TestWatermarkMultipartBodyCappedBeforeSpool），核对 `git log upstream/main` 发现有新提交后 `git merge --abort` 重来。**教训**：① merge 前后各 `git fetch upstream` 一次并看 `git log --oneline <旧>..upstream/main`；② 合并产物测试红时先判断「是本地冲突解错」还是「上游自己就没实现」，可另解一份 `git archive upstream/main` 到容器跑同测试对照；③ 看到只有 `*_test.go` 的 commit 要警惕，它可能是「测试先行、实现待补」的半成品。

45. **发 Release 的命名与历史要照上游规则来**（2026-12-22，用户要求）：本仓发版标签/标题/正文对齐直接上游 `misakano7545/workbuddy2api-panel` 的 releases——标签 `v<上海日期不补零>.<HHMM>`（如 `v2026.12.19.1002`）、Release 标题 = 标签、`gh release create ... --generate-notes` 生成 `## What's Changed` + `**Full Changelog**: compare/<prev>...<cur>`；**每次 Release 必须有 history 正文**写清做了什么（自动 notes 或手写中文 `## 本次发版包含` / `### 新增` / `### 修复` / `### 验证`，`gh release edit --notes-file` 可补写），不许空 body。详规见「版本发布」。

46. **积分闸门只看「当前余额」会被并发与大请求穿透**（2026-12-22，`fix/credit-guard-projected-cost`）：用户设保留积分/积分保底 50/100 余额仍到 0。根因是 `reserveBlocked` / `floorBlockedForRealmModel` 只比 `e.credits`（请求结束才由 `NoteModelCost` 扣），① 余额 120、保留线 50 的号一笔 100+ 积分的请求照样放行；② 并发请求都看到同一份旧余额同时通过检查。修法：`upstream.EstimateCostTokens`（输入+输出预算，图片每张 1600 token）+ `pool.requestCostEstimateLocked`（实测 `CostPer1k` 优先、目录倍率 × 1/7300 兜底）预估本次扣费，`entry.creditsHeld` 记录在途占用，所有闸门按「余额 − 在途占用 − 本次预估」判；**选号与占住必须同一把锁内原子完成**（`PickExcludingForRealmTokensHold` / `PickExcludingForRealmCostHold` / `PickByUIDForModelTokensHold` 返回 `(acct, held)`，先选后占会被并发插队）；视频占用转交台账 `videoTaskOwner.releaseCredit` 并在终态/淘汰/TTL 定时器退回，否则残留占用会把账号永久算成余额不足。测试 `credit_projection_test.go`（pool/server）与 `cost_estimate_test.go` 钉住单笔大请求拦截、并发占用拦截、退回恢复、视频终态释放。

47. **「改了需重启」的配置键必须同时进 `restartRequiredFields`，且分叉分支融合后要在同一棵树上重验**（2026-12-23/24，`6670786`/`5078fba`）：① 上游 22afd9d 给 `panel.path` 的注释写明「改了需重启」，但只做了 normalize 与启动装配，没列进 `restartRequiredFields`——面板保存会报「已保存并立即生效」而实际访问路径没变（静默半生效，同族踩坑 2/18/19）。合并上游新增配置键时，凡「只在装配期读、没有热改入口」的字段逐项对照 `restartRequiredFields` 补齐并加断言（本轮补 `changed("panel.path", ...)` + `TestRestartRequiredIncludesAllAssemblyFields`）。② 两条各自验证过的分支（上游融合分支 + credit-guard 修复分支）真正 merge 后，`handler.go` 的选号路径同时被两边改过——文本自动合并零冲突不代表语义正确，融合后必须在新树上重跑 build/vet/全量测试/-race/真 Chrome E2E（本轮融合后 33 包 ok/3031 PASS/-race 6 包/526 断言全绿才确认）。③ E2E 夹具不要写死绝对日期：种子行固定 2026-12-23，跨天后「今天」预设只剩当日实时行，断言 `>=12` 失败——按「>0 且 <= 全量」或按相对日期写，否则测试会在第二天无故变红（同族踩坑 16 判据时效）。

## 用户偏好

- 中文交流；文档、注释、PR 正文用简体中文（AutoBot 的 PR 按「人和人说话」的方式写）。
- 对「界面显示与实际执行不一致」零容忍：判定口径改动必须 UI 与后端同步（踩坑 1/3）。
- 重视「先理解全流程再动手」：网关链路长、状态多（账号池轮转 / 熔断冷却 / 会话粘性 / 定时任务交织），改任何一环前先追完整条链路的所有调用方。
- 对「静默失败 / 假绿 / 默认放行」零容忍：失败要显式、成功要按产物判、入口要默认拒绝（踩坑 2/4/8）。
- 对「阈值/口径」类规则接受三方契约：代码判定、面板提示、README 描述必须一致（如字数上限、降级阈值、签到间隔），任何一方漂移都会导致「AI 说达标、引擎说超标、台账说没这回事」的分裂。
- 对「并发 / 多任务 / 长任务」保持敬畏：账号池并发、定时任务并发、AutoBot 多路并发都要考虑「共享吞吐下的耗时放大」与「状态污染」；长任务监控要脱离会话（Bash 的 `run_in_background` 只有 2h 上限，靠不住）。
