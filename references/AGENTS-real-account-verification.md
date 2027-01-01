# 真实账号全量测试记录（2027-01-01）

分支：`test/real-account-full-2027-01-01`
基线：`d31f5fa`（与当时 `origin/main` 一致）
范围：用户授权的本机 CN/global 真实账号、真实上游；不是 mock。

> 本文件只记录测试状态、错误码、数量和协议行为，不包含 access token、refresh token、Cookie、账号名、邮箱、UID 或请求 ID。真实授权 ZIP 与临时解包目录均不入库。

## 结论

本轮确实执行了真实上游测试，但**不能宣称双账号全量通过**：

- CN 在余额、目录、chat、签到状态与两轮 schema 探针成功后，出现 HTTP 401 `Session has been revoked`；只读余额也随之失效，`VerifySessionByRefresh` 返回 `dead`。此后停止 CN 的所有业务、语音、签到及刷新重试。CN 完整验证被真实会话吊销阻断，需要重新登录并导出新的授权。
- global 保持可用，完成身份头、余额/目录/chat、工具 schema 两轮、null/default/enum 形态、请求错误与长输入、TTS、流式 ASR 及长语音/分片/空流/噪声边界测试。
- global 的旧 `#257` 探针失败是测试口径过时：当前实现与官方 5.13.x 头族均要求 CN/GL 两侧发送 `X-Client-*`，仅产品值分别为 `WorkBuddy` / `workbuddy-ai`。修正探针后真实复测 PASS，生产代码未改。
- global 的 multipart ASR 短 WAV 实测 `15053 ASR recognition failed`；流式 ASR 对同类 TTS 素材能正确识别。后续 TTS 进入 `14003` 配额限流，已停止重试，不能据此宣称 multipart ASR 已修复或全部通过。

## 逐项真实执行

| 测试 | CN | global | 解释 |
|---|---|---|---|
| 只读余额与模型目录 | PASS（23 个模型） | PASS（32 个模型） | 真实上游返回 |
| `TestZZLiveProbe377` 状态/余额/签到 | 执行完成 | 未执行（该测试为 CN 专用） | CN 当日已签到；两次签到请求均 10001 幂等拒绝，未重复发放 |
| `TestZZLiveProbe257` 身份、上报、chat | PASS | 初 FAIL，修正旧断言后 PASS | 旧探针错误要求 GL 无 `X-Client-*`；真实请求均 200 |
| `TestZZLiveProbe11129` round 1 | 9/9 HTTP 200 | 9/9 HTTP 200 | 当前上游接受这些 schema；旧“必然 11129”前提不成立 |
| `TestZZLiveProbe11129` round 2 | 10/10 HTTP 200 | 10/10 HTTP 200 | 同上 |
| `TestZZLiveProbe266` null/default/enum 等 | **无效：9/9 均 401 revoked** | 9/9 HTTP 200 | CN 的旧探针只打印结果，不能看 Go `PASS` 当业务成功 |
| `TestZZLiveProbe268` 异常工具参数 | **无效：全部 401 revoked** | 全部 200 正常流 | 当前 global 不再必然拒绝这些 schema |
| `TestZZLiveProbe268TooLong` 约 520 KB | **无效：401 revoked** | 200 正常流 | 当前 global 接受该输入，未触发旧的必然 11115 前提 |
| `TestZZLiveProbeSpeechVoices` | 中止 | TTS 默认音色成功；3 个不支持音色明确报参数错误 | global 同一测试也覆盖 global TTS |
| `TestZZLiveProbeSpeech` multipart ASR | 中止 | **FAIL：15053** | TTS 成功，WAV multipart ASR 识别失败 |
| `TestZZLiveProbeSpeechStream` | 中止 | PASS | 流式 ASR 返回预期文本 |
| `TestZZLiveProbeStreamEdges` | 中止 | 16/16 子测试 PASS | 实时/2x/5x 长语音、分片、空流、静音/低幅噪声均实际执行 |
| `TestZZLiveProbe277` | 中止 | 已执行，混合结果 | 裸 PCM/短 WAV/2.9MB 为 15053；3.1/4MB 为 15052；长 TTS 为 14003 |

### global 语音边界的具体观察

- 50ms、300ms、奇数 1001B 分片与短音频整块推送均能正确识别。
- 约 34 秒长语音在实时、2x、5x 推流下均返回 162/162 字。
- 一次推送 1,086,720B 没有 final 文本；分片推送正常。`524288B` 能识别，`524289B` 无 final，但 `655360B`、`786432B` 又能识别，说明不是简单的 512 KiB 上限，不能臆造阈值。
- 空流与噪声均没有正文；低幅噪声没有必然携带 `noise_reject`，不能据此推断上游一定发生误识别。

## 因真实测试而修改的探针（不改生产代码）

- `zz_live_257_test.go`：与 `headers.go`、`client_identity_test.go` 的现行两侧 `X-Client-*` 契约对齐；修正后 global 真实复测 PASS。
- 新增 `zz_live_guard_test.go` 的 `requireLiveProbeResult`：真实探针遇 HTTP 401/403 或无响应的传输失败必须 `FAIL`，防止“全部 revoked 仍 `--- PASS`”的假绿。
- 将该守卫接入 `zz_live_11129_test.go`、`zz_live_266_test.go`、`zz_live_268_test.go`。没有把拒绝预期的 4xx/5xx 一律判失败，因为这些探针本身要观察参数拒绝形态。

## 离线全量验证

在同一分支的隔离容器中：

- `go build ./...`、`go vet ./...`：rc=0。
- `go test -v -count=1 -timeout 25m -p 4 ./...`：34 包 ok，3468 顶层 PASS + 1076 子测试 PASS，0 FAIL，`TestAppJS` 92/92。
- 全 34 包 `go test -race -count=1 -timeout 30m -p 4 ./...`：全 ok，0 DATA RACE。
- SKIP=33：基线 24 + 9 个既有 CST 21:00–24:00 `TestExpiringFirst*` 时段保护；不是用 SKIP 冒充真实测试。
- 真实 Chromium E2E 152/152 已在同一 `d31f5fa` 业务代码上完成；本分支只改真实探针与测试文档，未改前端或业务行为，因此不把 mock E2E 当成真实账号全量测试的替代。

## 阻断与后续

1. 在官方客户端重新登录 CN，再导出新的授权；在此之前不要继续重放 CN 探针。原始 ZIP 未修改，但其中 CN 会话已不能继续使用。
2. 重新登录后再执行 CN 的 `266/268/TooLong/Speech/SpeechStream/StreamEdges/277`，并确保新的 401/403 防假绿守卫在场。
3. multipart ASR 的 15053 需要等 14003 配额窗口恢复后，使用缓存的同一份 TTS 素材分别测试 24kHz 与 16kHz WAV，避免每次重新生成语音造成额外限流；当前不能判断是采样率、短音频还是上游识别服务限制。
4. 旧探针中“必然拒绝”的 schema/长文本前提在当前 global 已不成立，后续应先更新测试目的为“记录当前上游接受行为”，不要为迎合旧预期改生产请求。
