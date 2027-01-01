// miora_exec.go 单账号粒度的 miora 图像 / 视频任务执行。
// 选号、换号次数、积分占用与账户惩罚全部留给上层 server 层（那边有 pool 与 applyErrorPolicy），
// 本文件只保证：一次调用内绝不跨账号轮询；一旦拿到 task_id 绝不重提；轮询始终用提交它的同一账号。
package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// RunMioraImage 在账号 a 上执行一次完整的 miora 图像任务（上传参考图 → 提交 → 终态消费或轮询到终态）。
// 调用方传入 ctx 已可携带总超时；timeout 参数是本次出图的总预算上限（<=0 用 MioraImageTimeoutDefault）。
// 失败返回的 error 若是 *MioraTaskFailure 且 Submitted=true（或 NoReplay=true），上层禁止换号重提。
func (c *Client) RunMioraImage(ctx context.Context, a *auth.Auth, s *MioraModelSpec, plan *MioraImagePlan, timeout time.Duration) (MioraTask, error) {
	if c == nil || a == nil || plan == nil {
		return MioraTask{}, &MioraTaskFailure{NoReplay: false, Err: errors.New("miora 出图参数不完整")}
	}
	if timeout <= 0 {
		timeout = MioraImageTimeoutDefault
	}
	// 单一总预算覆盖「上传 + 提交 + 轮询」全过程（避免上传、提交、轮询各算各的超时叠加失控）
	runCtx, cancelAll := context.WithTimeout(ctx, timeout)
	defer cancelAll()
	// 参考图字节在每次换号重试时都要用原图重传——plan.RefURLs 保存的是原始入参（data URL / URL），
	// 不把第一次账号的 file_key 缓存进 plan（file_key 属于具体账号空间，跨号未必可读）。
	params := map[string]any{}
	for k, v := range plan.Params {
		params[k] = v
	}
	for _, ref := range plan.RefURLs {
		fk, err := c.MioraUploadMedia(runCtx, a, s, "reference_images", "image", ref)
		if err != nil {
			// 上传不创建计费任务（UploadPhase=true）；*MioraParamError 在上层会被先识别为 400 不换号。
			return MioraTask{}, &MioraTaskFailure{Submitted: false, UploadPhase: true, Err: err}
		}
		refs, _ := params["references"].([]map[string]any)
		params["references"] = append(refs, map[string]any{"file_key": fk})
	}
	if prompt, _ := params["prompt"].(string); prompt == "" {
		return MioraTask{}, &MioraParamError{"prompt is required"}
	}

	idem := mioraNewIdempotencyKey("image")
	task, err := c.MioraSubmitTask(runCtx, a, MioraImageCapability, s.ID, params, idem)
	if err != nil {
		return task, err // MioraSubmitTask 已包装 MioraTaskFailure（Submitted=false）
	}
	// 无论提交响应是否已终态，统一交给 MioraPollTask 的入口终态判据裁决（唯一实现）：
	// 已终态时它在入口直接返回、batch-get 0 次；未终态才按 next_poll_after_ms 同账号轮询。
	polled, perr := c.MioraPollTask(runCtx, a, task.TaskID, &task, timeout)
	if perr != nil {
		return polled, perr
	}
	return polled, nil
}

// MioraImageOpenAIBody 把成功的 miora 图像任务映射成网关 OpenAI 图像回执形状（与 /v2/images 兼容）。
// usage.credit 取 actual_credit（字符串/数字已统一解析）；HasCredit=false 时不写 credit 键（不编数）。
func MioraImageOpenAIBody(task MioraTask, sizeHint string) ([]byte, error) {
	urls := task.ImageURLs()
	if len(urls) == 0 {
		return nil, errors.New("miora 任务已成功但 artifacts 中没有可用的图片 URL")
	}
	created := task.CreatedAt
	if created <= 0 {
		created = time.Now().Unix()
	}
	data := make([]map[string]any, 0, len(urls))
	for _, u := range urls {
		data = append(data, map[string]any{"url": u})
	}
	out := map[string]any{
		"created": created,
		"data":    data,
	}
	sz := task.Size
	if sz == "" {
		sz = sizeHint
	}
	if sz != "" {
		out["size"] = sz
	}
	usage := map[string]any{}
	if task.HasCredit {
		usage["credit"] = task.ActualCredit // 保留 "0"（真 0 积分模型如实展示）
	}
	out["usage"] = usage
	return json.Marshal(out)
}

// MioraVideoSubmitOnce 在账号 a 上上传媒体并提交一次 miora 视频任务（返回首个非空 task_id 的回执）。
// 调用方拿到 task.TaskID != "" 后必须立刻记入台账并把该任务绑定到账号 a，绝不回退 legacy。
func (c *Client) MioraVideoSubmitOnce(ctx context.Context, a *auth.Auth, s *MioraModelSpec, plan *MioraVideoPlan) (MioraTask, error) {
	if c == nil || a == nil || plan == nil || s == nil {
		return MioraTask{}, &MioraTaskFailure{Err: errors.New("miora 视频提交参数不完整")}
	}
	params := map[string]any{}
	for k, v := range plan.Params {
		params[k] = v
	}
	// 同一次提交内按 (ref) 去重上传（首尾帧与参考图共用同一张图时秒传/只传一次）
	uploaded := map[string]string{}
	for _, mf := range plan.Media {
		for _, ref := range mf.Refs {
			fk, ok := uploaded[ref]
			if !ok {
				var err error
				fk, err = c.MioraUploadMedia(ctx, a, s, mf.Field, mf.Kind, ref)
				if err != nil {
					// 上传阶段失败未创建任务：UploadPhase=true（本地参数/SSRF 错误由上层识别后 400 不换号）。
					return MioraTask{}, &MioraTaskFailure{Submitted: false, UploadPhase: true, Err: err}
				}
				uploaded[ref] = fk
			}
			switch mf.Field {
			case "first_frame", "last_frame":
				params[mf.Field] = map[string]any{"file_key": fk}
			default:
				arr, _ := params[mf.Field].([]map[string]any)
				params[mf.Field] = append(arr, map[string]any{"file_key": fk})
			}
		}
	}
	// 视频 submit 是异步接单（实测 1.5s 内返回），单独给 45s HTTP 超时；
	// 超时/5xx/缺 task_id 都属于结果不确定（NoReplay=true），绝不换号重提。
	subCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	idem := mioraNewIdempotencyKey("video")
	task, err := c.MioraSubmitTask(subCtx, a, MioraVideoCapability, s.ID, params, idem)
	if err != nil {
		return task, err
	}
	return task, nil
}

// MioraQueryVideoTask 查询一次 miora 视频任务（POST /tasks/batch-get），映射成 VideoTaskState。
// 任务查不到（tasks 数组里没有该 id）时返回 *Error{Status:404, Kind:ErrClient}，供未知任务探测判「不是这个号」。
func (c *Client) MioraQueryVideoTask(ctx context.Context, a *auth.Auth, taskID string) (VideoTaskState, MioraTask, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	got, err := c.MioraBatchGet(ctx, a, []string{taskID})
	if err != nil && mioraPollTransientError(err) && ctx.Err() == nil {
		// 普通查询（非轮询）同样容忍一次瞬时抖动；只在原账号原地重查，
		// 不换号、不重提、不取消上游任务。退避等待可被客户端取消中断。
		if waitErr := sleepMioraPoll(ctx, 200*time.Millisecond); waitErr == nil {
			got, err = c.MioraBatchGet(ctx, a, []string{taskID})
		}
	}
	if err != nil {
		// 网络超时/传输错误包装成非 404 的 *Error，避免上层把「查询抖动」误报成「任务不存在 404」
		var ue *Error
		if errors.As(err, &ue) {
			return VideoTaskState{}, MioraTask{}, err
		}
		stCode := http.StatusBadGateway
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			stCode = http.StatusGatewayTimeout
		}
		return VideoTaskState{}, MioraTask{}, &Error{Kind: ErrServer, Status: stCode, Msg: "miora batch-get 查询失败: " + err.Error()}
	}
	t, ok := got[taskID]
	if !ok {
		// 有些实现只回单个任务且不带 task_id 字段（少见）：仅当返回恰好 1 条时宽松接纳。
		if len(got) == 1 {
			for _, v := range got {
				t, ok = v, true
				t.TaskID = taskID
			}
		}
	}
	if !ok {
		return VideoTaskState{}, MioraTask{}, &Error{Kind: ErrClient, Status: 404, Msg: fmt.Sprintf("miora 未找到任务 %s（不属于该账号或已过期）", taskID)}
	}
	st := t.ToVideoTaskState(taskID)
	st.HasCredit = t.HasCredit
	st.Progress = t.Progress
	return st, t, nil
}
