// miora_video.go 网关侧 miora 视频通道：提交循环（防重提红线 + 白名单/回退纪律）+ 与 videoLedger / awaitVideo / recordVideoUsage 衔接。
//
// 与 legacy /v2/videos 的分工：
//   - 提交阶段走 /miora/v1/tasks（capability="video.generate"，Idempotency-Key 每次尝试唯一）；
//   - 提交成功后立刻写入 videoLedger 并打 Miora 标记，查询（GET /v1/videos/{id}、POST /v1/videos/tasks、
//     wait=true 同步等待、/content 取片）全部由原有 videoLedger 单飞、频率护栏与记账逻辑承接，
//     只把底层查询函数分流到 /miora/v1/tasks/batch-get。
package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/logfmt"
	"github.com/misakano7545/workbuddy2api-panel/internal/proxypool"
	"github.com/misakano7545/workbuddy2api-panel/internal/reqlog"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// videosMiora 处理一次已判定走 miora 的视频提交（st 已由调用方建好并挂 defer st.done()）。
// 返回 handled=false 仅表示「缺省模型且全程没有向 /miora/v1/tasks 发起过任何提交」可安全回退 legacy videos() 旧路径；
// handled=true 时响应已写出（或客户端已断开），调用方直接 return。
func (h *Handler) videosMiora(w http.ResponseWriter, r *http.Request, req map[string]any, realm, bare string, st *chatStat, start time.Time) bool {
	s := h.mioraSettings()
	explicitModel := bare != ""
	syncWait, waitSet := h.videoWait(req)
	tried := map[string]bool{}
	var lastErr error
	var lastSubmitUE *upstream.Error
	sawCatalog := false
	submittedPhaseReached := false
	catalogMissOnly := true
	holdBlockedSeen := false

	const maxSkips = 8
	skips := 0
	attempt := 0
	slots := &mediaSlotGate{}

	for {
		if attempt >= videoAttempts || skips > maxSkips {
			break
		}
		if r.Context().Err() != nil {
			return true
		}
		videoCost := mioraVideoCostEstimate(req)
		a, heldCredit := h.cfg.Pool.PickExcludingForRealmCostHold(tried, bare, realm, videoCost)
		if a == nil {
			if !slots.blocked {
				slots.noteNoAccount(h.cfg.Pool, bare, realm, tried)
			}
			if slots.blocked && slots.sleepSlot(r.Context()) {
				resetTried(tried)
				continue
			}
			break
		}
		tried[a.UID] = true

		// 域级派发闸防御（双保险，池内 pickCost 已按账号域过滤）
		if h.HoldsActive(a.Realm()) {
			if heldCredit > 0 {
				h.cfg.Pool.ReleaseCreditHold(a.UID, heldCredit)
			}
			holdBlockedSeen = true
			catalogMissOnly = false
			skips++
			continue
		}

		cat, cerr := h.cfg.Upstream.MioraCapabilities(r.Context(), a, false)
		if cerr != nil || cat == nil || cat.Group(upstream.MioraVideoCapability) == nil {
			if heldCredit > 0 {
				h.cfg.Pool.ReleaseCreditHold(a.UID, heldCredit)
			}
			lastErr = cerr
			catalogMissOnly = false
			skips++
			continue // 只读目录拉不到不罚号；缺省模型稍后回退 legacy
		}
		sawCatalog = true
		grp := cat.Group(upstream.MioraVideoCapability)
		modelID := bare
		if modelID == "" {
			if s.videoDefault != "" {
				if _, ok := grp.Model(s.videoDefault); ok {
					modelID = s.videoDefault
				} else {
					log.Printf("videos miora: 配置的默认视频模型 %s 不在账号 %s capabilities 中，改用上游 default_model", s.videoDefault, a.UID)
				}
			}
			if modelID == "" {
				modelID = cat.DefaultModel(upstream.MioraVideoCapability)
			}
		}
		spec, hasSpec := grp.Model(modelID)
		if modelID == "" || !hasSpec {
			if heldCredit > 0 {
				h.cfg.Pool.ReleaseCreditHold(a.UID, heldCredit)
			}
			lastErr = fmt.Errorf("模型 %s 不在账号 %s 的 miora video.generate 目录内", modelID, a.UID)
			skips++
			continue // 该账号目录不含此模型：换号，不向上游提交、不罚号
		}
		acctRealm := a.Realm()
		if acctRealm == "" {
			acctRealm = realm
		}
		if !h.allowedModel(acctRealm, modelID) || h.hiddenModel(acctRealm, modelID) {
			if heldCredit > 0 {
				h.cfg.Pool.ReleaseCreditHold(a.UID, heldCredit)
			}
			st.model = modelID
			if explicitModel {
				st.status, st.outcome = http.StatusBadRequest, "http_error"
				writeOpenAIError(w, http.StatusBadRequest, "model_unavailable",
					"model is not in the gateway allowlist or is hidden by gateway configuration")
				return true
			}
			// 缺省模型不在白名单/被隐藏：未提交过任务才回退给 legacy 做白名单兜底；已提交过绝不回退，换号继续。
			if !submittedPhaseReached {
				return false
			}
			lastErr = fmt.Errorf("账号 %s 解析出的默认视频模型 %s 不在网关白名单或被隐藏", a.UID, modelID)
			catalogMissOnly = false
			skips++
			continue
		}

		plan, perr := upstream.BuildMioraVideoPlan(spec, req)
		if perr != nil {
			if heldCredit > 0 {
				h.cfg.Pool.ReleaseCreditHold(a.UID, heldCredit)
			}
			st.status, st.outcome = http.StatusBadRequest, "http_error"
			st.model = modelID
			log.Printf("videos miora model=%s: 本地参数校验拒绝（未发上游、未扣费）：%v", modelID, perr)
			writeOpenAIError(w, http.StatusBadRequest, "invalid_request", perr.Error())
			return true
		}

		st.uid, st.nick, st.model = a.UID, a.NicknameValue(), modelID
		st.attempts = attempt + 1

		amt := heldCredit
		var releaseOnce sync.Once
		var holdTimer *time.Timer
		releaseHold := func() {
			releaseOnce.Do(func() {
				if holdTimer != nil {
					holdTimer.Stop()
				}
				if amt > 0 {
					h.cfg.Pool.ReleaseCreditHold(a.UID, amt)
					amt = 0
				}
			})
		}
		if !slots.acquire(h.cfg.Pool, a.UID, releaseHold) {
			heldCredit = 0
			delete(tried, a.UID)
			catalogMissOnly = false
			if slots.sleepSlot(r.Context()) {
				continue
			}
			break
		}
		holdTimer = time.AfterFunc(videoTaskTTL, releaseHold)

		task, err := func() (upstream.MioraTask, error) {
			// 名额只覆盖视频提交阶段；拿到 task_id 后的轮询/等待不占用，避免饿死 chat。
			defer h.cfg.Pool.Release(a.UID)
			return h.cfg.Upstream.MioraVideoSubmitOnce(r.Context(), a, spec, plan)
		}()
		if err != nil {
			releaseHold()
			lastErr = err
			// ① 本地参数/素材格式/大小/SSRF 拒绝：立即 400，不换号、不回退。
			var pe *upstream.MioraParamError
			if errors.As(err, &pe) {
				st.status, st.outcome = http.StatusBadRequest, "http_error"
				writeOpenAIError(w, http.StatusBadRequest, "invalid_request", pe.Error())
				return true
			}
			// ② 代理池故障与账号无关：立即停手（503 proxy_unavailable）。
			if proxypool.IsError(err) {
				st.status, st.outcome = http.StatusServiceUnavailable, "http_error"
				writeOpenAIError(w, http.StatusServiceUnavailable, "proxy_unavailable", err.Error())
				return true
			}
			var tf *upstream.MioraTaskFailure
			if errors.As(err, &tf) {
				if tf.Submitted || tf.NoReplay {
					// 红线：提交结果不确定或已建任务 → 绝不换号重提！
					submittedPhaseReached = true
					status := http.StatusBadGateway
					if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || r.Context().Err() != nil {
						status = http.StatusGatewayTimeout
					}
					st.status, st.outcome = status, "http_error"
					log.Printf("videos miora model=%s %s: 提交结果不确定/已提交，不换号重放：%v", modelID, logfmt.UID8(a.UID), err)
					writeOpenAIErrorHint(w, status, "upstream_error", err.Error(),
						"若怀疑任务已在上游创建，请先查账号积分流水；网关未自动换号重提以防重复扣费")
					return true
				}
				if tf.UploadPhase {
					// ③ 上传阶段瞬时失败（非参数错、未建任务）：可换号重试。
					attempt++
					continue
				}
			}
			// ④ 真实发起了 /tasks 提交但被建任务前拒绝：此后绝不回退 legacy 换模型扣费！
			submittedPhaseReached = true
			catalogMissOnly = false
			var ue *upstream.Error
			if errors.As(err, &ue) {
				lastSubmitUE = ue
				if ue.Kind == upstream.ErrModelMissing {
					// 单账号运行时报模型不可用：不 MarkModelGone、不罚号，有界换号。
					skips++
					continue
				}
				rejected := ue.Status >= 400 && ue.Status < 500 &&
					ue.Status != http.StatusUnauthorized && ue.Status != http.StatusForbidden &&
					ue.Status != http.StatusTooManyRequests && ue.Kind != upstream.ErrUpstreamBusy
				if (rejected || requestLevelFailFastKind(ue.Kind)) && ue.Kind != upstream.ErrAccountFault {
					status := ue.Status
					if status < 400 {
						status = http.StatusBadRequest
					}
					st.status, st.outcome = status, "http_error"
					log.Printf("videos miora model=%s: 请求级拒绝 kind=%v，不罚号不换号", modelID, ue.Kind)
					writeOpenAIError(w, status, "upstream_error", ue.Msg)
					return true
				}
				h.applyErrorPolicy(a.UID, ue.Kind, ue.RawBody(), modelID, ue)
				if h.noteRestriction(a, ue.Kind, ue.RawBody()) {
					stCode := ue.Status
					if stCode < 400 {
						stCode = http.StatusForbidden
					}
					st.status, st.outcome = stCode, "http_error"
					log.Printf("videos miora model=%s %s: 命中 11140 账号限制，就地停手不换号", modelID, logfmt.UID8(a.UID))
					writeOpenAIError(w, stCode, "upstream_error", ue.Msg)
					return true
				}
				attempt++
				if h.HoldsActive(acctRealm) {
					st.status, st.outcome = http.StatusServiceUnavailable, "http_error"
					writeOpenAIError(w, http.StatusServiceUnavailable, "realm_hold",
						"上游域级暂停生效（401/11140 风控保护），已停止换号重试")
					return true
				}
				continue
			}
			// 未明确允许重放的未知错误：保守不换号重放。
			st.status, st.outcome = http.StatusBadGateway, "http_error"
			writeOpenAIError(w, http.StatusBadGateway, "upstream_error", err.Error())
			return true
		}

		// 已拿到非空 task_id：从此绝不换号、绝不回退 legacy。
		taskID := task.TaskID
		h.videoLedger.putHeld(taskID, a.UID, acctRealm, modelID, heldCredit, releaseHold)
		heldCredit = 0 // 占用已转交台账
		h.videoLedger.markMiora(taskID, task.NextPollAfterMs)
		seed := task.ToVideoTaskState(taskID)
		seed.Progress = task.Progress
		if seed.Status == "" {
			seed.Status = "queued"
		}
		h.videoLedger.noteState(taskID, seed)
		modelRate := h.modelRate(acctRealm, modelID)
		payloadModel := requestedModel(modelID, acctRealm)
		log.Printf("videos miora %s model=%s: 任务已提交 task=%s status=%s seconds=%d resolution=%s 用时=%s",
			logfmt.Label(a.UID, a.NicknameValue()), modelID, taskID, task.Status, plan.Seconds, plan.Resolution, time.Since(start).Round(time.Millisecond))

		// 提交响应本身已是终态：直接处理（不再进 awaitVideo 多发 batch-get）。
		if seed.Done() {
			if (seed.Succeeded() || seed.Credit > 0) && h.videoLedger.claimCharge(taskID) {
				h.recordVideoUsage(st, acctRealm, a.UID, modelID, modelRate, taskID, seed, start)
			}
			if !seed.Succeeded() {
				st.status, st.outcome = http.StatusBadGateway, "upstream_failed"
				msg := seed.ErrorText
				if msg == "" {
					msg = "上游出片失败"
				}
				writeOpenAIErrorHint(w, http.StatusBadGateway, "video_failed", "上游出片失败："+msg, "任务 "+taskID+" 已终止")
				return true
			}
			st.status, st.outcome = http.StatusOK, "success"
			writeJSON(w, http.StatusOK, videoTaskPayload(taskID, h.videoLedger.snapshotOr(taskID, seed), payloadModel, h.videoLedger))
			return true
		}

		if !waitSet || syncWait <= 0 {
			st.status, st.outcome = http.StatusOK, "success"
			writeJSON(w, http.StatusOK, videoTaskPayload(taskID, seed, payloadModel, h.videoLedger))
			return true
		}
		final, perr := h.awaitVideo(r.Context(), a, taskID, syncWait)
		if r.Context().Err() != nil {
			st.status, st.outcome = 499, reqlog.OutcomeInterrupted
			log.Printf("videos miora task=%s: 客户端断开，停止同步等待（任务已提交，可继续查询）", taskID)
			return true
		}
		if perr != nil {
			log.Printf("videos miora task=%s 等待失败：%v（任务已提交，可继续查询）", taskID, perr)
			pending := upstream.VideoTaskState{Status: "queued"}
			writeJSON(w, http.StatusAccepted, videoTaskPayload(taskID, pending, payloadModel, h.videoLedger))
			return true
		}
		if !final.Done() {
			st.status, st.outcome = http.StatusOK, "success"
			writeJSON(w, http.StatusAccepted, videoTaskPayload(taskID, final, payloadModel, h.videoLedger))
			return true
		}
		if !final.Succeeded() {
			if final.Credit > 0 && h.videoLedger.claimCharge(taskID) {
				h.recordVideoUsage(st, acctRealm, a.UID, modelID, modelRate, taskID, final, start)
			}
			st.status, st.outcome = http.StatusBadGateway, "upstream_failed"
			writeOpenAIErrorHint(w, http.StatusBadGateway, "video_failed",
				"上游出片失败："+final.ErrorText, "任务 "+taskID+" 已终止（failed）")
			return true
		}
		if h.videoLedger.claimCharge(taskID) {
			h.recordVideoUsage(st, acctRealm, a.UID, modelID, modelRate, taskID, final, start)
		}
		st.status, st.outcome = http.StatusOK, "success"
		writeJSON(w, http.StatusOK, videoTaskPayload(taskID, final, payloadModel, h.videoLedger))
		return true
	}

	if !submittedPhaseReached && slots.blocked && lastSubmitUE == nil {
		st.status, st.outcome = http.StatusTooManyRequests, "http_error"
		w.Header().Set("Retry-After", strconv.Itoa(poolBusyRetryAfterSec))
		writeOpenAIError(w, http.StatusTooManyRequests, "pool_busy", "miora 候选账号在途名额占满，请稍后重试")
		return true
	}
	// 域闸暂停导致的无号可选：直接回 503 + Retry-After，绝不回退 legacy。
	if !submittedPhaseReached && (holdBlockedSeen || h.mioraAllCandidateDomainsHeld(realm)) {
		st.status, st.outcome = http.StatusServiceUnavailable, "http_error"
		w.Header().Set("Retry-After", "30")
		writeOpenAIError(w, http.StatusServiceUnavailable, "realm_hold",
			"miora 候选账号所属域正处于派发暂停（401 失效潮 / 11140 风控保护），已停止派单")
		return true
	}
	// 回退与错误出口（此时循环内已保证没有 task_id 产生；只有 submittedPhaseReached=false 才允许回退 legacy）：
	if !explicitModel && !submittedPhaseReached {
		if lastErr == nil {
			lastErr = errors.New("没有可用的 miora 视频账号")
		}
		log.Printf("videos miora: 缺省模型未能走 miora（%v），回退旧 /v2/videos 通道（未向 miora 提交过任务）", lastErr)
		return false
	}
	if submittedPhaseReached && lastSubmitUE != nil {
		// 发生过真实提交被拒（如全池 miora 429/额度耗尽）：如实透传，绝不回退 legacy 换模型扣费。
		st.status, st.outcome = max(lastSubmitUE.Status, http.StatusBadRequest), "http_error"
		if lastSubmitUE.RetryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(lastSubmitUE.RetryAfter.Seconds())))))
		}
		writeOpenAIError(w, st.status, "upstream_error", lastSubmitUE.Msg)
		return true
	}
	if explicitModel && sawCatalog && !submittedPhaseReached && catalogMissOnly {
		st.status, st.outcome = http.StatusBadRequest, "http_error"
		writeOpenAIError(w, http.StatusBadRequest, "model_unavailable",
			fmt.Sprintf("模型 %s 不在 miora video.generate 目录内或当前无可用账号（请确认模型名，例如 global:minimax-h3）", bare))
		return true
	}
	status, code := http.StatusBadGateway, "upstream_error"
	if proxypool.IsError(lastErr) {
		status, code = http.StatusServiceUnavailable, "proxy_unavailable"
	} else if lastErr == nil {
		lastErr = fmt.Errorf("miora 视频提交未获得可用账号")
	}
	st.status, st.outcome = status, "http_error"
	log.Printf("videos miora model=%s realm=%s: 提交失败（tried=%d）：%v", bare, realm, len(tried), lastErr)
	writeOpenAIError(w, status, code, lastErr.Error())
	return true
}

// mioraVideoCostEstimate 选号积分预估上界（仅用于「付得起吗」闸门；miora estimated_credit 恒 0 不能用来估）。
// 真机 minimax-h3 768P/4s 实扣 40.64（~10.16/s），2K 更贵；按 16 积分/秒向上保守估、下限 40。
func mioraVideoCostEstimate(req map[string]any) float64 {
	sec := 5
	if n, ok := numberToInt(req["seconds"]); ok && n > 0 {
		sec = n
	} else if s, ok := req["seconds"].(string); ok {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n > 0 {
			sec = n
		}
	}
	est := 16 * float64(sec)
	if est < 40 {
		est = 40
	}
	return est
}
