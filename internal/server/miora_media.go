// miora_media.go 网关侧 miora 图像 / 视频接入：通道判定、miora 出图循环、热生效配置。
//
// 通道规则（与 README / AGENTS.md 同一口径，代码测试钉住）：
//   - upstream.miora_media_enabled 关闭（或缺省/legacy 模型带 mask）→ 旧 /v2/images、/v2/videos 原样不变；
//   - 显式点名 legacy 已知媒体模型（IsLegacyMediaModel，且未被本域 miora 目录收录）→ 保持旧通道；
//   - 显式点名 miora 模型（或加 miora: 前缀）→ 走 miora；按各账号 capabilities 判定是否含该模型；
//   - 未传 model（缺省）→ miora 开启时按选中账号 capabilities 的 default_model（或配置的覆盖模型）执行。
//
// 回退 legacy 的唯一许可（防悄悄换贵模型/换水印图，方案 4.1 / 5.4）：
//   - 仅当缺省模型（未显式点名）且全程没有发起过任何一次 /miora/v1/tasks 提交（capabilities 全部拉不到、
//     或目录全不含默认模型、或 mask / 白名单兜底转交）时，才允许回退 legacy 由 legacy 完整白名单逻辑处理；
//   - 一旦对 /tasks 发起过提交（哪怕被 429/402/401/403 拒绝后耗尽重试），绝不回退 legacy 换模型扣费，如实返回最后错误；
//   - 拿到非空 task_id 或提交结果不确定（超时 / 5xx / 解析失败）→ 绝不换号重提（NoReplay 红线）。
package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/logfmt"
	"github.com/misakano7545/workbuddy2api-panel/internal/proxypool"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

type mioraMediaSettings struct {
	enabled      bool
	imageDefault string
	videoDefault string
	imageTimeout time.Duration
}

// SetMioraMedia 热生效设置 miora 媒体通道（启动装配与 saveConfig 各调一次；不进 restartRequiredFields）。
// imageTimeoutSec <= 0 用默认 180s；非 0 但小于 MioraImageTimeoutMin（30s）时收敛到 30s 防同步模型被掐断。
func (h *Handler) SetMioraMedia(enabled bool, imageDefault, videoDefault string, imageTimeoutSec int) {
	to := time.Duration(imageTimeoutSec) * time.Second
	if imageTimeoutSec <= 0 {
		to = upstream.MioraImageTimeoutDefault
	} else if to < upstream.MioraImageTimeoutMin {
		to = upstream.MioraImageTimeoutMin
	}
	h.mioraMedia.Store(&mioraMediaSettings{
		enabled:      enabled,
		imageDefault: strings.TrimSpace(imageDefault),
		videoDefault: strings.TrimSpace(videoDefault),
		imageTimeout: to,
	})
	if h.cfg.Upstream != nil {
		h.cfg.Upstream.SetMioraMedia(enabled)
	}
}

// mioraSettings 当前 miora 设置（未显式 SetMioraMedia 的裸 Handler / 单测默认开启 + 内置默认超时）。
func (h *Handler) mioraSettings() mioraMediaSettings {
	if p := h.mioraMedia.Load(); p != nil {
		return *p
	}
	enabled := true
	if h.cfg.Upstream != nil {
		enabled = h.cfg.Upstream.MioraMediaEnabled()
	}
	return mioraMediaSettings{enabled: enabled, imageTimeout: upstream.MioraImageTimeoutDefault}
}

func hasNonEmptyMask(req map[string]any) bool {
	m, ok := req["mask"]
	if !ok || m == nil {
		return false
	}
	if str, ok := m.(string); ok {
		return strings.TrimSpace(str) != ""
	}
	if arr, ok := m.([]any); ok {
		return len(arr) > 0
	}
	return true
}

// mioraImageRoute 判断一次图像请求是否走 miora 通道：返回 (useMiora, realm, bare)。
// bare 为空表示「缺省模型，待选中账号后按 capabilities 解析 default_model」；realm 为空表示裸模型名跨域按账号判。
func (h *Handler) mioraImageRoute(model string, req map[string]any) (bool, string, string) {
	s := h.mioraSettings()
	if !s.enabled || h.cfg.Upstream == nil || h.cfg.Pool == nil {
		return false, "", ""
	}
	hasMask := hasNonEmptyMask(req)
	trimmed := strings.TrimSpace(model)
	if trimmed == "" {
		if hasMask {
			return false, "", ""
		}
		return true, "", "" // 缺省 miora 跨域选健康号，用选中账号自己的 capabilities.default_model 与 chatBase
	}
	forceMiora := false
	if strings.HasPrefix(trimmed, "miora:") {
		forceMiora = true
		trimmed = strings.TrimPrefix(trimmed, "miora:")
	}
	realm, bare := resolveModel(trimmed)
	if hasMask && !forceMiora && h.cfg.Upstream.IsLegacyMediaModel(realm, bare, "image") {
		return false, "", ""
	}
	if forceMiora {
		return true, realm, bare
	}
	if h.cfg.Upstream.IsLegacyMediaModel(realm, bare, "image") {
		return false, "", ""
	}
	if !strings.Contains(trimmed, ":") {
		realm = "" // 裸 miora 模型名跨域选号，按各账号 Realm() 与 capabilities 判定
	}
	return true, realm, bare
}

// mioraVideoRoute 判断一次视频请求是否走 miora 通道（规则同 mioraImageRoute）。
func (h *Handler) mioraVideoRoute(model string) (bool, string, string) {
	s := h.mioraSettings()
	if !s.enabled || h.cfg.Upstream == nil || h.cfg.Pool == nil {
		return false, "", ""
	}
	trimmed := strings.TrimSpace(model)
	if trimmed == "" {
		return true, "", "" // 缺省 miora 跨域选健康号，用选中账号自己的 capabilities.default_model 与 chatBase
	}
	forceMiora := false
	if strings.HasPrefix(trimmed, "miora:") {
		forceMiora = true
		trimmed = strings.TrimPrefix(trimmed, "miora:")
	}
	realm, bare := resolveModel(trimmed)
	if forceMiora {
		return true, realm, bare
	}
	if h.cfg.Upstream.IsLegacyMediaModel(realm, bare, "video") {
		return false, "", ""
	}
	if !strings.Contains(trimmed, ":") {
		realm = ""
	}
	return true, realm, bare
}

// mioraImageHoldEstimate 选号积分预估占用上界（只用于「付得起吗」闸门，不用于报价；免费款活动会变不写死 0）。
const mioraImageHoldEstimate = 5.0

// executeMioraImage 在 miora 通道内执行一次出图。
// 返回 (data, fallbackToLegacy, err)：fallbackToLegacy=true 仅发生在缺省模型且全程未发起任何 /tasks 提交的前提下。
func (h *Handler) executeMioraImage(ctx context.Context, req map[string]any, realm, bare string, st *chatStat) ([]byte, bool, error) {
	s := h.mioraSettings()
	timeout := s.imageTimeout
	if timeout <= 0 {
		timeout = upstream.MioraImageTimeoutDefault
	}
	explicitModel := bare != ""
	start := st.start

	fail := func(status int, code, msg string) ([]byte, bool, error) {
		if status < 400 {
			status = http.StatusBadRequest
		}
		st.status, st.outcome = status, "http_error"
		return nil, false, &mioraGatewayError{status: status, code: code, msg: msg}
	}
	failUpstream := func(ue *upstream.Error) ([]byte, bool, error) {
		stCode := ue.Status
		if stCode < 400 {
			stCode = http.StatusBadRequest
		}
		st.status, st.outcome = stCode, "http_error"
		return nil, false, ue
	}

	tried := map[string]bool{}
	var lastErr error
	var lastSubmitUE *upstream.Error
	sawCatalog := false
	submittedPhaseReached := false // 是否向 /miora/v1/tasks 发起过任何提交（决定能否回退 legacy）
	catalogMissOnly := true        // 未发提交前的失败是否全部只是「目录不含该模型」

	// 预算约束：提交换号最多 imageAttempts（3）次账号级失败；目录/只读失败跳过最多 maxSkips 个号防超大池空转。
	const maxSkips = 8
	skips := 0
	holdBlockedSeen := false
	slots := &mediaSlotGate{}

	for attempt := 0; attempt < imageAttempts && skips <= maxSkips; {
		if err := ctx.Err(); err != nil {
			lastErr = err
			break
		}
		a, heldCredit := h.cfg.Pool.PickExcludingForRealmCostHold(tried, bare, realm, mioraImageHoldEstimate)
		if a == nil {
			if !slots.blocked {
				slots.noteNoAccount(h.cfg.Pool, bare, realm, tried)
			}
			if slots.blocked && slots.sleepSlot(ctx) {
				resetTried(tried)
				continue
			}
			break
		}
		tried[a.UID] = true
		release := func() {
			if heldCredit > 0 {
				h.cfg.Pool.ReleaseCreditHold(a.UID, heldCredit)
				heldCredit = 0
			}
		}
		// 域级派发闸防御（双保险，池内 pickCost 已按账号域过滤）：域正处于 401/11140 暂停时不派单。
		if h.HoldsActive(a.Realm()) {
			release()
			holdBlockedSeen = true
			catalogMissOnly = false
			skips++
			continue
		}

		cat, cerr := h.cfg.Upstream.MioraCapabilities(ctx, a, false)
		if cerr != nil || cat == nil || cat.Group(upstream.MioraImageCapability) == nil {
			release()
			lastErr = cerr
			catalogMissOnly = false
			skips++
			if skips > maxSkips {
				break
			}
			continue // 只读目录拉不到不罚号；缺省模型稍后回退 legacy
		}
		sawCatalog = true
		grp := cat.Group(upstream.MioraImageCapability)
		modelID := bare
		if modelID == "" {
			if s.imageDefault != "" {
				if _, ok := grp.Model(s.imageDefault); ok {
					modelID = s.imageDefault
				} else {
					log.Printf("images miora: 配置的默认图像模型 %s 不在账号 %s capabilities 中，改用上游 default_model", s.imageDefault, a.UID)
				}
			}
			if modelID == "" {
				modelID = cat.DefaultModel(upstream.MioraImageCapability)
			}
		}
		spec, hasSpec := grp.Model(modelID)
		if modelID == "" || !hasSpec {
			release()
			lastErr = fmt.Errorf("模型 %s 不在账号 %s 的 miora image.generate 目录内", modelID, a.UID)
			skips++
			if skips > maxSkips {
				break
			}
			continue // 该账号目录明确不含此模型：跳过它（不提交、不罚号）
		}
		acctRealm := a.Realm()
		if acctRealm == "" {
			acctRealm = realm
		}
		if !h.allowedModel(acctRealm, modelID) || h.hiddenModel(acctRealm, modelID) {
			release()
			if explicitModel {
				st.model = modelID
				return fail(http.StatusBadRequest, "model_unavailable",
					"model is not in the gateway allowlist or is hidden by gateway configuration")
			}
			// 缺省模型被黑白名单拦截：未提交过任何任务时才回退给 legacy 做白名单兜底；若此前已提交过则绝不回退，换号试其他候选。
			if !submittedPhaseReached {
				return nil, true, nil
			}
			lastErr = fmt.Errorf("账号 %s 解析出的默认模型 %s 不在网关白名单或被隐藏", a.UID, modelID)
			catalogMissOnly = false
			skips++
			continue
		}

		plan, perr := upstream.BuildMioraImagePlan(spec, req)
		if perr != nil {
			release()
			if errors.Is(perr, upstream.ErrMioraUnsupportedMask) {
				if !explicitModel && !submittedPhaseReached {
					return nil, true, nil // 缺省模型带 mask 且未提交过任务：回退 legacy（legacy 支持 mask）
				}
				return fail(http.StatusBadRequest, "invalid_request",
					"该 miora 模型不支持 mask 蒙版参数；请去掉 mask，或改用支持蒙版的旧模型 cn:hunyuan-image-alpha-edit")
			}
			return fail(http.StatusBadRequest, "invalid_request", perr.Error())
		}

		st.uid, st.nick, st.model = a.UID, a.NicknameValue(), modelID
		st.attempts = attempt + 1
		// 所有本地参数与目录校验通过、即将发上游前才抢在途名额；抢不到退回预估积分换号不占尝试数。
		if !slots.acquire(h.cfg.Pool, a.UID, release) {
			heldCredit = 0
			delete(tried, a.UID)    // 纯名额抢占失败不拉黑账号
			catalogMissOnly = false // 不能把它误报成「目录不含模型」
			if slots.sleepSlot(ctx) {
				continue // attempt 与 skips 均不增，deadline 保证有界
			}
			break
		}
		task, rerr := func() (upstream.MioraTask, error) {
			// 名额覆盖这次出图任务全程；函数返回（含 panic）即归还名额。
			defer h.cfg.Pool.Release(a.UID)
			return h.cfg.Upstream.RunMioraImage(ctx, a, spec, plan, timeout)
		}()
		release()
		if rerr != nil {
			lastErr = rerr

			// ① 本地参数/素材格式/大小/SSRF 拒绝（含上传阶段的 *MioraParamError）：立即 400，不换号、不回退。
			var pe *upstream.MioraParamError
			if errors.As(rerr, &pe) {
				return fail(http.StatusBadRequest, "invalid_request", pe.Error())
			}
			// ② 代理池故障与账号无关：立即停手（与 legacy images/videos 一致）。
			if proxypool.IsError(rerr) {
				return fail(http.StatusServiceUnavailable, "proxy_unavailable", rerr.Error())
			}
			var tf *upstream.MioraTaskFailure
			if errors.As(rerr, &tf) {
				if tf.Submitted || tf.NoReplay {
					// 红线：任务已建或提交结果不确定，绝不换号重提、绝不回退 legacy！
					submittedPhaseReached = true
					status := http.StatusBadGateway
					if errors.Is(rerr, context.DeadlineExceeded) || errors.Is(rerr, context.Canceled) || ctx.Err() != nil {
						status = http.StatusGatewayTimeout
					}
					if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
						status = 499
					}
					if tf.HasCredit {
						st.credit, st.hasCredit = tf.Credit, true
						h.cfg.Pool.NoteMediaCharge(a.UID, tf.Credit)
					}
					log.Printf("images miora uid=%s model=%s: 不重放失败 task=%s submitted=%v noreplay=%v: %v",
						logfmt.UID8(a.UID), modelID, tf.TaskID, tf.Submitted, tf.NoReplay, rerr)
					return fail(status, "upstream_error", rerr.Error())
				}
				if tf.UploadPhase {
					// ③ 上传阶段网络/5xx 瞬时失败（UploadPhase=true 且无参数错误）：未建计费任务，允许换号重试。
					attempt++
					continue
				}
				// ④ 真实发起了 /tasks 提交但被建任务前拒绝：此后绝不回退 legacy 换模型扣费！
				submittedPhaseReached = true
				catalogMissOnly = false
				var ue *upstream.Error
				if errors.As(rerr, &ue) {
					lastSubmitUE = ue
					if ue.Kind == upstream.ErrModelMissing {
						// 单账号运行时报模型不可用：不 MarkModelGone（防隐藏全池 30m）、不罚号，换号有界尝试。
						lastErr = ue
						skips++
						if skips > maxSkips {
							break
						}
						continue
					}
					rejected := ue.Status >= 400 && ue.Status < 500 &&
						ue.Status != http.StatusUnauthorized && ue.Status != http.StatusForbidden &&
						ue.Status != http.StatusTooManyRequests && ue.Kind != upstream.ErrUpstreamBusy
					if (rejected || requestLevelFailFastKind(ue.Kind)) && ue.Kind != upstream.ErrAccountFault {
						// 请求级参数/审核拒绝：换号必然同样失败，不罚号立即透传上游状态码与原文。
						return failUpstream(ue)
					}
					// 账号级原因（429 / 积分不足 / 401 会话 / 403 11140 / 排队 UPSTREAM_BUSY）：按策略处置后换号。
					h.applyErrorPolicy(a.UID, ue.Kind, ue.RawBody(), modelID, ue)
					// 11140 判在设备/出口上：即便外层 HTTP 是 400/403，命中即停手不换号，并计入域连坐。
					if h.noteRestriction(a, ue.Kind, ue.RawBody()) {
						log.Printf("images miora %s model=%s: 命中 11140 账号限制，就地停手不换号（不提交新任务）", logfmt.UID8(a.UID), modelID)
						stCode := ue.Status
						if stCode < 400 {
							stCode = http.StatusForbidden
						}
						return fail(stCode, "upstream_error", ue.Msg)
					}
					attempt++
					if h.HoldsActive(acctRealm) {
						return fail(http.StatusServiceUnavailable, "realm_hold",
							"上游域级暂停生效（401/11140 风控保护），已停止换号重试")
					}
					continue
				}
			}
			// 未归类的普通错误：保守按不重放处理（防重复扣费优先）。
			return fail(http.StatusBadGateway, "upstream_error", rerr.Error())
		}

		// rerr == nil：任务已终态
		if task.Succeeded() {
			body, berr := upstream.MioraImageOpenAIBody(task, plan.Size)
			if berr != nil {
				if task.HasCredit {
					h.cfg.Pool.NoteMediaCharge(a.UID, task.ActualCredit)
					st.credit, st.hasCredit = task.ActualCredit, task.HasCredit
				}
				return fail(http.StatusBadGateway, "upstream_error", berr.Error()+"（miora task="+task.TaskID+"，不会自动重提）")
			}
			recordImageUsage(h, st, acctRealm, a.UID, modelID, h.modelRate(acctRealm, modelID), body, req, start, task.HasCredit)
			log.Printf("images miora %s model=%s: 出图成功 task=%s credit=%.2f hasCredit=%v size=%s 用时=%s",
				logfmt.Label(a.UID, a.NicknameValue()), modelID, task.TaskID, task.ActualCredit, task.HasCredit, task.Size, time.Since(start).Round(time.Millisecond))
			return body, false, nil
		}

		// 终态失败（failed / cancelled）：已建任务，绝不换号重提（内容审核失败换号也是同一 prompt 被拦）。
		msg := task.ErrorText
		if msg == "" {
			msg = "上游 miora 图像任务失败"
		}
		status, code := http.StatusBadGateway, "upstream_error"
		kind := upstream.MioraTaskFailureKind(task.ErrorCode, task.ErrorText)
		if kind == upstream.ErrAccountFault {
			// 终态失败若上游回的是账号风控限制，同样喂入域连坐计数（本请求已不换号）。
			h.noteRestriction(a, kind, task.ErrorText)
		}
		if kind == upstream.ErrContentBlocked {
			status, code = http.StatusBadRequest, "content_blocked"
		} else if kind == upstream.ErrBadParams {
			status, code = http.StatusBadRequest, "invalid_request"
		}
		fullMsg := fmt.Sprintf("%s（miora task=%s 已终止 status=%s，未自动重提）", msg, task.TaskID, task.Status)
		if task.HasCredit {
			st.credit, st.hasCredit = task.ActualCredit, true
			h.cfg.Pool.NoteMediaCharge(a.UID, task.ActualCredit)
		}
		return fail(status, code, fullMsg)
	}

	// 纯名额阻塞（未发生真实提交被拒 lastSubmitUE 时）：回 429 pool_busy，不误报模型目录不可用或上游 502。
	if !submittedPhaseReached && slots.blocked && lastSubmitUE == nil {
		st.status, st.outcome = http.StatusTooManyRequests, "http_error"
		return fail(http.StatusTooManyRequests, "pool_busy", "miora 候选账号在途名额占满，请稍后重试")
	}
	// 域闸暂停导致的无号可选：直接回 503 + Retry-After，绝不回退 legacy 撞域闸或绕过暂停。
	if !submittedPhaseReached && (holdBlockedSeen || h.mioraAllCandidateDomainsHeld(realm)) {
		st.status, st.outcome = http.StatusServiceUnavailable, "http_error"
		return nil, false, &mioraGatewayError{status: http.StatusServiceUnavailable, code: "realm_hold",
			msg: "miora 候选账号所属域正处于派发暂停（401 失效潮 / 11140 风控保护），已停止派单"}
	}
	// 循环耗尽：只有「缺省模型且全程未向 /tasks 发起过任何提交」才允许回退 legacy。
	if !explicitModel && !submittedPhaseReached {
		if lastErr == nil {
			lastErr = errors.New("没有可用的 miora 图像账号")
		}
		log.Printf("images miora: 缺省模型未能走 miora（%v），回退旧 /v2/images 通道（未向 miora 提交过任务）", lastErr)
		return nil, true, nil
	}
	if submittedPhaseReached && lastSubmitUE != nil {
		// 发生过真实提交被拒（如全池 miora 429 限流/额度不足）：如实透传最后上游错误，绝不静默换贵模型回 legacy。
		return failUpstream(lastSubmitUE)
	}
	if explicitModel && sawCatalog && !submittedPhaseReached && catalogMissOnly {
		return fail(http.StatusBadRequest, "model_unavailable",
			fmt.Sprintf("模型 %s 在已检查的 miora 账号目录内不可用（请确认模型名与 miora 能力目录，或用 legacy 模型）", bare))
	}
	status, code := http.StatusBadGateway, "upstream_error"
	var ue *upstream.Error
	if errors.As(lastErr, &ue) && ue.Status >= 400 {
		status = ue.Status
	}
	if lastErr == nil {
		lastErr = errors.New("没有可用的 miora 账号")
	}
	return fail(status, code, lastErr.Error())
}

// mioraGatewayError 携带对外 OpenAI 错误码（区分 invalid_request / model_unavailable / upstream_error 等）。
type mioraGatewayError struct {
	status int
	code   string
	msg    string
}

func (e *mioraGatewayError) Error() string { return e.msg }

// mioraWriteError 把 miora 错误写到 HTTP 响应（*mioraGatewayError / *upstream.Error 按各自状态码，其余 502）。
func mioraWriteError(w http.ResponseWriter, err error) {
	var ge *mioraGatewayError
	if errors.As(err, &ge) {
		if ge.code == "realm_hold" {
			w.Header().Set("Retry-After", "30")
		} else if ge.code == "pool_busy" {
			w.Header().Set("Retry-After", strconv.Itoa(poolBusyRetryAfterSec))
		}
		writeOpenAIError(w, ge.status, ge.code, ge.msg)
		return
	}
	var ue *upstream.Error
	if errors.As(err, &ue) {
		status := ue.Status
		if status < 400 {
			status = http.StatusBadGateway
		}
		writeOpenAIError(w, status, "upstream_error", ue.Msg)
		return
	}
	writeOpenAIError(w, http.StatusBadGateway, "upstream_error", err.Error())
}

// mioraAllCandidateDomainsHeld 判断候选域是否全部处于域级派发暂停（纯暂停池时不回退 legacy 直接回 503）。
func (h *Handler) mioraAllCandidateDomainsHeld(realm string) bool {
	if h.cfg.Pool == nil {
		return false
	}
	if realm != "" {
		return h.HoldsActive(realm)
	}
	sawAny := false
	for _, st := range h.cfg.Pool.List() {
		a := h.cfg.Pool.AuthByUID(st.UID)
		if a == nil {
			continue
		}
		sawAny = true
		if !h.HoldsActive(a.Realm()) {
			return false
		}
	}
	return sawAny
}
