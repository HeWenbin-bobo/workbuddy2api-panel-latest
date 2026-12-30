// miora.go miora 第一方媒体能力协议层：{chatBase}/miora/v1/*（直接用账号 OAuth Bearer，
// 与 /v2/chat/completions 同域，非 public.miora.qq.com 临时 key 那条）。
//
// 协议事实来源（2026-12-30 国际版 5 个健康真机实测 + 出图/出片实扣对账，详见
// references/AGENTS-miora-proposal.md 第 2.4 节）：
//   - GET  /miora/v1/capabilities         data.capabilities[]（含 image.generate / video.generate，
//     各有 default_model 与 models[]；模型约束在各自 capabilities 子对象里）；
//   - POST /miora/v1/uploads              {mime_type, bytes, sha256} → {file_key, reused, upload:{url,method,headers}}；
//     reused=false 时对 upload.url 发 PUT，只带 upload.headers（绝不带业务 Authorization）；
//   - POST /miora/v1/tasks                必须带 Idempotency-Key；body {capability, model, params}；
//     返回 data 直接是任务对象（兼容 data.task 嵌套）：task_id（"mmt_..."）、status、artifacts、billing；
//   - POST /miora/v1/tasks/batch-get      {"task_ids":[...]} → data.tasks[]；next_poll_after_ms 动态变化；
//   - POST /miora/v1/tasks/{id}/cancel    尽力取消（独立 5s 超时）。
//
// 四条真机红线：
//  1. supportsAsyncSubmit:false 的模型也返回 task_id，且提交响应常已是 status="succeeded" +
//     完整 artifacts —— 终态必须直接消费提交响应，绝不再进 batch-get 覆盖；
//  2. billing.actual_credit / estimated_credit 是字符串（如 "4.06"、"0"），estimated_credit 恒 "0" 不可用；
//     actual_credit 字段存在即有效（含 "0"），缺失才表示未回报用量；
//  3. 产物 artifacts[].url 是完整无签名 COS 直链（24h 有效，域名含 cos.*.myqcloud.com 与
//     cos.tj-global.qq.com），绝不能截断 URL path；
//  4. 一旦拿到 task_id（哪怕 status=failed）都算已建任务，绝不重提、绝不换号重放。
package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// miora 接口路径与能力键。
const (
	mioraCapabilitiesPath = "/miora/v1/capabilities"
	mioraUploadsPath      = "/miora/v1/uploads"
	mioraTasksPath        = "/miora/v1/tasks"
	mioraBatchGetPath     = "/miora/v1/tasks/batch-get"

	MioraImageCapability = "image.generate"
	MioraVideoCapability = "video.generate"

	mioraCapCacheTTL     = 60 * time.Second
	mioraCapFailBackoff  = 15 * time.Second
	mioraCapFetchTimeout = 8 * time.Second
)

// MioraSizeConstraint 图片像素/边长约束（对应 capabilities.sizeConstraint）。
type MioraSizeConstraint struct {
	MinPixels     int64
	MaxPixels     int64
	MinEdge       int64
	MaxEdge       int64
	PixelMultiple int64
}

// MioraModelSpec 一个 miora 模型的归一化能力描述（图像或视频）。
type MioraModelSpec struct {
	ID                        string
	Label                     string
	Capability                string // image.generate / video.generate
	IsDefault                 bool
	SupportsAsync             bool
	SupportedTools            []string // text_to_image / edit_image 等
	AllowedResolutions        []string // 图像 allowedResolutions 或视频 resolutions
	Resolutions               []string // 原始 resolutions（视频）
	AspectRatios              []string
	AspectRatioSizes          map[string]map[string]string // ratio -> resolution -> "WxH"
	AllowedSizes              []string
	DefaultResolution         string
	DefaultAspectRatio        string
	DefaultSeconds            int
	SecondsMin                int
	SecondsMax                int
	AllowedSeconds            []int
	AllowedSecondsByRes       map[string][]int
	MaxReferenceImages        int // 0 = 未声明
	MinReferenceImages        int
	SupportsRefImages         bool
	SupportsRefImagesSet      bool
	SupportsWatermark         bool
	WatermarkDisable          string // watermarkFootnoteValues.disable（可能为空串）
	WatermarkEnable           string
	ConvertExtraToSize        bool
	RequireSizeForAspectRatio bool
	PromptLengthLimit         int64
	MaxN                      int
	SizeConstraint            MioraSizeConstraint
	RefImageMaxBytes          int64 // referenceImagePreprocess.maxSizeBytes（0 = 未声明）
	// 视频支持位（缺失 = 未声明 false，仅显式 false 拒绝）
	SupportsTextToVideo                    *bool
	SupportsImageURL                       *bool
	SupportsLastImageURL                   *bool
	SupportsAspectRatioParam               *bool
	SupportsAspectRatioWithFrames          *bool
	SupportsAudioControl                   *bool
	SupportsReferenceImages                *bool
	SupportsReferenceVideos                *bool
	SupportsReferenceAudios                *bool
	ReferenceImagesMin, ReferenceImagesMax int
	ReferenceVideosMin, ReferenceVideosMax int
	ReferenceAudiosMin, ReferenceAudiosMax int
	Constraints                            []MioraVideoConstraint
	// AllowedFormats capabilities.inputFileFormats（如 firstFrameImage: ["jpg","png"]）
	AllowedFormats map[string][]string
}

// MioraVideoConstraint 视频 conditional 约束（constraints[] 的 when/then）。
type MioraVideoConstraint struct {
	WhenTaskType string
	When         map[string]any
	Then         map[string]any
	Message      string
}

// MioraCapabilityGroup 单个能力键（image.generate / video.generate）的目录。
type MioraCapabilityGroup struct {
	Key          string
	DefaultModel string
	Models       []MioraModelSpec
	byID         map[string]*MioraModelSpec
}

// Model 按裸模型名查规格。
func (g *MioraCapabilityGroup) Model(id string) (*MioraModelSpec, bool) {
	if g == nil {
		return nil, false
	}
	m, ok := g.byID[strings.TrimSpace(id)]
	return m, ok
}

// MioraCatalog 一个账号一次拉取的 miora 能力目录快照。
type MioraCatalog struct {
	Image     *MioraCapabilityGroup
	Video     *MioraCapabilityGroup
	FetchedAt time.Time
	Realm     string
}

// Group 按能力键取组。
func (c *MioraCatalog) Group(capability string) *MioraCapabilityGroup {
	if c == nil {
		return nil
	}
	switch capability {
	case MioraImageCapability:
		return c.Image
	case MioraVideoCapability:
		return c.Video
	}
	return nil
}

// HasModel 报告模型 id 是否出现在指定能力目录中。
func (c *MioraCatalog) HasModel(capability, id string) bool {
	_, ok := c.Group(capability).Model(id)
	return ok
}

// DefaultModel 返回指定能力的默认模型（若 default_model 不在 models 列表里则取 models[0]）。
func (c *MioraCatalog) DefaultModel(capability string) string {
	g := c.Group(capability)
	if g == nil {
		return ""
	}
	if g.DefaultModel != "" {
		return g.DefaultModel
	}
	if len(g.Models) > 0 {
		return g.Models[0].ID
	}
	return ""
}

// mioraCacheEntry 按账号 UID 缓存的目录（含失败退避）。
type mioraCacheEntry struct {
	cat       *MioraCatalog
	err       error
	expiresAt time.Time
	fetching  bool
	done      chan struct{}
}

// mioraCacheState Client 级 miora 能力目录缓存与热生效开关（挂在 Client 字段上，由 mu 保护）。
type mioraCacheState struct {
	mu      sync.Mutex
	enabled bool
	byUID   map[string]*mioraCacheEntry
}

func (c *Client) mioraState() *mioraCacheState {
	if p := c.mioraCachePtr.Load(); p != nil {
		return p
	}
	fresh := &mioraCacheState{
		enabled: true,
		byUID:   map[string]*mioraCacheEntry{},
	}
	c.mioraCachePtr.CompareAndSwap(nil, fresh)
	return c.mioraCachePtr.Load()
}

// SetMioraMedia 设置 miora 媒体通道开关（热生效，每次请求读取，无需重启）。
// nil/零值 Client（单测直接字面量构造）也可用。
func (c *Client) SetMioraMedia(enabled bool) {
	if c == nil {
		return
	}
	st := c.mioraState()
	st.mu.Lock()
	st.enabled = enabled
	st.mu.Unlock()
}

// MioraMediaEnabled 报告 miora 媒体通道是否开启（未调用过 SetMioraMedia 时默认开启）。
func (c *Client) MioraMediaEnabled() bool {
	if c == nil {
		return false
	}
	st := c.mioraState()
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.enabled
}

// MioraCapabilities 获取某账号的 miora 能力目录（按 uid 缓存 60s；并发同一 uid 单飞抓取，锁外执行网络 I/O）。
//   - 首次拉取失败或解析出 0 个图像与视频模型时返回错误，且错误退避 15s（15s 内重读不重复打上游）；
//   - 若已有过期旧目录而刷新失败，采用 stale-while-error：15s 内返回旧目录兜底可用，过期后再重试；
//   - 单飞收尾用 defer 保护在局部捕获的 entry 指针上：即便在途期间缓存被清理，也不会漏关或误关其他请求的 channel。
func (c *Client) MioraCapabilities(ctx context.Context, a *auth.Auth, force bool) (*MioraCatalog, error) {
	if c == nil || a == nil {
		return nil, errors.New("miora capabilities: nil client or account")
	}
	st := c.mioraState()
	uid := a.UID
	for {
		st.mu.Lock()
		if !st.enabled {
			st.mu.Unlock()
			return nil, errors.New("miora media disabled")
		}
		now := time.Now()
		e := st.byUID[uid]
		if e == nil {
			e = &mioraCacheEntry{}
			st.byUID[uid] = e
		}
		// force 只跳过「已完成缓存」的 TTL 复用，绝不并发重入同一 uid 的在途抓取。
		if e.fetching {
			ch := e.done
			st.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-ch:
			}
			// 在途那次抓取刚完成：与 leader 完全一致的返回语义——有目录（含 stale 兜底）就返回 (cat, nil)；
			// 首次失败无目录才返回 (nil, err)，保证同一 flight 的并发调用方结果一致。
			st.mu.Lock()
			cat, err := e.cat, e.err
			st.mu.Unlock()
			if cat != nil {
				return cat, nil
			}
			if err != nil {
				return nil, err
			}
			continue
		}
		if !force {
			if e.cat != nil && now.Before(e.expiresAt) {
				cat := e.cat
				st.mu.Unlock()
				return cat, nil
			}
			if e.cat == nil && e.err != nil && now.Before(e.expiresAt) {
				err := e.err
				st.mu.Unlock()
				return nil, err
			}
		}
		e.fetching = true
		myDone := make(chan struct{})
		e.done = myDone
		myEntry := e   // 局部捕获本次抓取自己的 entry 指针与专属 channel（收尾 close(myDone)，不回读共享字段槽）
		st.mu.Unlock() // 网络 I/O 必须在锁外执行

		// 用闭包 + defer 保证 myEntry 的 done 一定关闭且只关闭一次。
		cat, err := func() (rc *MioraCatalog, re error) {
			defer func() {
				if r := recover(); r != nil {
					rc, re = nil, fmt.Errorf("miora capabilities 抓取异常: %v", r)
				}
			}()
			return c.fetchMioraCapabilities(ctx, a)
		}()

		st.mu.Lock()
		doneAt := time.Now() // TTL/退避从抓取完成时刻起算（不被最多 8s 的抓取耗时吃掉）
		myEntry.fetching = false
		if err != nil {
			myEntry.err = err
			myEntry.expiresAt = doneAt.Add(mioraCapFailBackoff)
			if myEntry.cat != nil {
				// stale-while-error：保留旧目录供 15s 内兜底使用
				cat, err = myEntry.cat, nil
			}
		} else {
			myEntry.cat, myEntry.err = cat, nil
			myEntry.expiresAt = doneAt.Add(mioraCapCacheTTL)
		}
		close(myDone)
		if myEntry.done == myDone {
			myEntry.done = nil
		}
		// 清理长时间未访问且不在途的缓存项（容量上限 2048）
		if len(st.byUID) > 2048 {
			cutoff := time.Now().Add(-5 * time.Minute)
			for k, v := range st.byUID {
				if !v.fetching && v.expiresAt.Before(cutoff) {
					delete(st.byUID, k)
				}
			}
		}
		st.mu.Unlock()
		return cat, err
	}
}

func (c *Client) fetchMioraCapabilities(ctx context.Context, a *auth.Auth) (*MioraCatalog, error) {
	ctx, cancel := context.WithTimeout(ctx, mioraCapFetchTimeout)
	defer cancel()
	raw, _, err := c.mioraDo(ctx, a, http.MethodGet, mioraCapabilitiesPath, nil, nil, true)
	if err != nil {
		return nil, err
	}
	cat, err := parseMioraCapabilities(raw, a.Realm())
	if err != nil {
		return nil, err
	}
	// 写一份池级模型目录缓存（供 /v1/models、面板与显式 miora 模型名路由零网络开销查询）。
	c.stashMioraModels(a.Realm(), cat)
	return cat, nil
}

// mioraDo 发一次 miora 业务请求（走 chatBase + BillingHeaders + c.do(a) 账号代理与连接隔离）。
// 返回解包后的 data 原文（若信封有 data 字段则取 data，否则取整份对象）与完整响应原文。
// withDataEnvelope=true 时要求 code==0（兼容 code 缺省但 data 存在的情况仅在 HTTP 2xx 且解析出有效负载时）。
func (c *Client) mioraDo(ctx context.Context, a *auth.Auth, method, path string, body any, extraHeaders map[string]string, noRedirect bool) (json.RawMessage, []byte, error) {
	// rdr 始终非 nil：GET 无请求体时也传空 bytes.Reader，http.NewRequest 会置为非 nil 的 http.NoBody，
	// 避免下游 Transport / 测试 mock 直接 io.ReadAll(req.Body) 时 nil 指针 panic。
	var rdr io.Reader = bytes.NewReader(nil)
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, nil, err
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.chatBase(a), "/")+path, rdr)
	if err != nil {
		return nil, nil, err
	}
	c.BillingHeaders(req, a)
	req.Header.Set("Accept-Encoding", "gzip")
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	// 用 httptrace 记录请求体是否完整写出：只有 WroteRequest 成功才说明上游收到了本次请求；
	// 写请求前/写请求中断开（WroteRequest 未成功）属于明确未送达，可安全换号重试；
	// 写出成功后超时/断流一律标 NoReplay（上游可能已受理建任务）。
	wrote := &atomic.Bool{}
	trace := &httptrace.ClientTrace{
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				wrote.Store(true)
			}
		},
		GotFirstResponseByte: func() { wrote.Store(true) },
	}
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	resp, err := c.doMioraHTTP(req, a, noRedirect)
	if err != nil {
		if !wrote.Load() && ctx.Err() == nil {
			return nil, nil, &preSendWriteError{err: err}
		}
		return nil, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, nil, fmt.Errorf("miora read body: %w", err)
	}
	if raw, err = decodeResponseBody(resp, raw); err != nil {
		return nil, nil, err
	}
	return c.classifyMioraResponse(resp.StatusCode, resp.Header, raw)
}

// classifyMioraResponse 解析 miora 响应：HTTP 非 2xx 或信封 code!=0 时映射成 *upstream.Error。
// 返回值 (dataRaw, fullRaw, err)：成功时 dataRaw 为 data 字段（无 data 字段且顶层即对象时取顶层）。
func (c *Client) classifyMioraResponse(status int, hdr http.Header, raw []byte) (json.RawMessage, []byte, error) {
	var obj map[string]json.RawMessage
	_ = json.Unmarshal(raw, &obj)
	var codeNum int
	var codeStr string
	if v, ok := obj["code"]; ok {
		var n int
		if json.Unmarshal(v, &n) == nil {
			codeNum = n
		} else {
			_ = json.Unmarshal(v, &codeStr)
			if i, err := strconv.Atoi(codeStr); err == nil {
				codeNum = i
			}
		}
	}
	bizCode := codeNum != 0 || (codeStr != "" && codeStr != "0")
	if status >= 200 && status < 300 && !bizCode {
		if d, ok := obj["data"]; ok && len(d) > 0 {
			return d, raw, nil
		}
		return raw, raw, nil
	}
	ue := mioraErrorFromBody(status, hdr, raw)
	return nil, raw, ue
}

// mioraErrorFromBody 把 miora 错误体（含 error_code 字符串与数字 code）映射成标准 *Error。
// error_code 枚举参考真机与社区实现：QUOTA_EXCEEDED / RATE_LIMITED / CONCURRENCY_LIMITED /
// UPSTREAM_BUSY / UNAUTHENTICATED / CONTENT_REJECTED / INVALID_ARGUMENT / MODEL_NOT_AVAILABLE / ROUTE_NOT_FOUND。
func mioraErrorFromBody(status int, hdr http.Header, raw []byte) *Error {
	var obj map[string]any
	_ = json.Unmarshal(raw, &obj)
	lookup := func(k string) any {
		if v, ok := obj[k]; ok {
			return v
		}
		if e, ok := obj["error"].(map[string]any); ok {
			if v, ok := e[k]; ok {
				return v
			}
		}
		return nil
	}
	var codeStr string
	switch v := lookup("error_code").(type) {
	case string:
		codeStr = strings.ToUpper(strings.TrimSpace(v))
	case float64:
		if v != 0 {
			codeStr = strconv.FormatInt(int64(v), 10)
		}
	}
	if codeStr == "" {
		switch v := lookup("code").(type) {
		case float64:
			if v != 0 {
				codeStr = strconv.FormatInt(int64(v), 10)
			}
		case string:
			codeStr = strings.TrimSpace(v)
		}
	}
	msg := ""
	for _, k := range []string{"msg", "message"} {
		if s, ok := lookup(k).(string); ok && strings.TrimSpace(s) != "" {
			msg = strings.TrimSpace(s)
			break
		}
	}
	if msg == "" {
		msg = truncateOneLineLocal(string(raw), 220)
	}
	if codeStr != "" {
		msg = fmt.Sprintf("code=%s %s", codeStr, msg)
	}
	kind := mioraErrKind(status, codeStr, string(raw))
	ue := &Error{
		Kind:   kind,
		Status: status,
		Msg:    truncateOneLineLocal(msg, 260),
	}
	if codeNum, err := strconv.Atoi(codeStr); err == nil {
		ue.Code = codeNum
	}
	if kind == ErrServer && status == http.StatusInternalServerError {
		// 与 doJSONRaw 一致：无业务码裸 500 不喂熔断。
		ue.Bare500 = codeStr == "" || codeStr == "500"
	}
	if hdr != nil {
		if d, ok := ParseRetryAfter(hdr); ok && d > 0 {
			ue.RetryAfter = d
		}
	}
	if v, ok := lookup("retry_after_seconds").(float64); ok && v > 0 {
		ue.RetryAfter = time.Duration(v * float64(time.Second))
	}
	if codeStr == "404" {
		ue.Status = http.StatusNotFound
		if kind == ErrServer || kind == ErrUpstreamBusy {
			ue.Kind = ErrClient
		}
	} else if codeStr == "403" && ue.Status < 400 {
		ue.Status = http.StatusForbidden
	}
	if ue.Status < 400 && kind != ErrNone {
		// 业务错误包在 HTTP 200 里：给 Status 一个合理非 2xx，避免上层误判「上游拒绝状态码」。
		switch kind {
		case ErrSoftRate:
			ue.Status = http.StatusTooManyRequests
		case ErrHardCredit:
			ue.Status = http.StatusPaymentRequired
		case ErrSessionDead:
			ue.Status = http.StatusUnauthorized
		case ErrBadParams, ErrContentBlocked, ErrImageInvalid, ErrModelMissing, ErrModelBlocked:
			ue.Status = http.StatusBadRequest
		case ErrClient:
			ue.Status = http.StatusBadRequest
		case ErrUpstreamBusy:
			ue.Status = http.StatusTooManyRequests
		default:
			ue.Status = http.StatusBadGateway
		}
	}
	return ue
}

// MioraTaskFailureKind 把任务终态回执里的 error_code/code 与错误文案映射为标准 ErrKind（与提交阶段错误同一判据）。
func MioraTaskFailureKind(code, msg string) ErrKind {
	body := fmt.Sprintf(`{"code":%q,"msg":%q,"error_code":%q}`, code, msg, code)
	if code == "" {
		body = msg
	}
	return mioraErrKind(http.StatusBadRequest, strings.ToUpper(strings.TrimSpace(code)), body)
}

func mioraErrKind(status int, codeStr, body string) ErrKind {
	upper := strings.ToUpper(body)
	switch {
	case status == http.StatusPaymentRequired || codeStr == "14018" || codeStr == "QUOTA_EXCEEDED" ||
		codeStr == "INSUFFICIENT_CREDIT" || codeStr == "INSUFFICIENT_BALANCE" || codeStr == "BALANCE_NOT_ENOUGH":
		return ErrHardCredit
	case codeStr == "UNAUTHENTICATED" || codeStr == "UNAUTHORIZED" || codeStr == "TOKEN_EXPIRED" ||
		status == http.StatusUnauthorized || hasBusinessCode(body, "12153"):
		return ErrSessionDead
	case codeStr == "RATE_LIMITED" || codeStr == "CONCURRENCY_LIMITED" || codeStr == "TOO_MANY_REQUESTS" ||
		codeStr == "14003" || status == http.StatusTooManyRequests:
		return ErrSoftRate
	case codeStr == "UPSTREAM_BUSY" || codeStr == "BUSY" || codeStr == "QUEUE_FULL" ||
		codeStr == "OVERLOADED" || codeStr == "6020" || codeStr == "6021" || codeStr == "11134":
		return ErrUpstreamBusy
	case codeStr == "CONTENT_REJECTED" || codeStr == "CONTENT_FILTERED" || codeStr == "CONTENT_BLOCKED" ||
		codeStr == "RISK_REJECTED" || codeStr == "SAFETY_REJECTED" || codeStr == "AUDIT_REJECTED" ||
		codeStr == "11138" || codeStr == "11139" || codeStr == "11400":
		return ErrContentBlocked
	case codeStr == "INVALID_ARGUMENT" || codeStr == "INVALID_PARAMS" || codeStr == "INVALID_PARAMETER" ||
		codeStr == "INVALID_ARGUMENTS" || codeStr == "BAD_REQUEST" || codeStr == "INVALID_IMAGE" ||
		codeStr == "14407" || codeStr == "11101" || codeStr == "10001" || codeStr == "4001" ||
		codeStr == "14403" || codeStr == "14404":
		if strings.Contains(strings.ToLower(body), "image") && codeStr == "INVALID_IMAGE" {
			return ErrImageInvalid
		}
		return ErrBadParams
	case codeStr == "MODEL_NOT_AVAILABLE" || codeStr == "MODEL_NOT_FOUND" || codeStr == "MODEL_UNSUPPORTED" ||
		codeStr == "ROUTE_NOT_FOUND" || codeStr == "NO_ROUTE" || codeStr == "14401" || codeStr == "11102" ||
		codeStr == "SERVICE_NOT_FOUND":
		return ErrModelMissing
	}
	// 403 优先判渠道/权限/账号风控，再落通用 Classify。
	if status == http.StatusForbidden {
		if strings.Contains(upper, "FORBIDDEN") || strings.Contains(upper, "PERMISSION") ||
			codeStr == "11158" || codeStr == "MODEL_FORBIDDEN" {
			return ErrModelBlocked
		}
	}
	k := Classify(status, body)
	if k == ErrClient {
		switch codeStr {
		case "11158":
			return ErrModelBlocked
		case "14407", "11101", "10001", "4001", "INVALID_PARAMS", "PARAM_INVALID":
			return ErrBadParams
		}
	}
	return k
}

// preSendWriteError 请求体尚未完整写出到连接即失败（建连/DNS/TLS/连接池半死空闲连接写失败）。
// 上游未收到完整请求，不可能建任务扣费，允许换号重试。
type preSendWriteError struct{ err error }

func (e *preSendWriteError) Error() string { return e.err.Error() }
func (e *preSendWriteError) Unwrap() error { return e.err }

func truncateOneLineLocal(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// MioraArtifact 产物条目。
type MioraArtifact struct {
	MediaID   string
	Kind      string
	URL       string
	MimeType  string
	ExpiresAt int64 // 毫秒
	Width     int64
	Height    int64
	Expired   bool
}

// MioraTask 一次 miora 任务的归一化状态。
type MioraTask struct {
	TaskID          string
	Status          string // 小写：queued / running / succeeded / failed / cancelled ...
	Progress        int
	CreatedAt       int64 // 秒
	UpdatedAt       int64 // 秒
	NextPollAfterMs int
	Artifacts       []MioraArtifact
	ActualCredit    float64
	HasCredit       bool   // billing.actual_credit / actualCredit / credit 字段存在即为 true（含 0）
	Size            string // effective_params.size 或 artifacts 宽高
	Resolution      string // effective_params.resolution
	AspectRatio     string // effective_params.aspect_ratio
	Seconds         int64  // effective_params.seconds
	Model           string // effective_params.model 或回执 model（重启后收养补账模型名用）
	DurationMs      int64
	ErrorText       string
	ErrorCode       string
}

// Done 是否终态（succeeded / failed / cancelled / canceled / completed / success / error）。
func (t MioraTask) Done() bool { return MioraTerminalStatus(t.Status) }

// Succeeded 是否成功终态。
func (t MioraTask) Succeeded() bool {
	switch t.Status {
	case "succeeded", "completed", "success":
		return true
	}
	return false
}

// MioraTerminalStatus 终态状态字符串判据（小写）。
func MioraTerminalStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "succeeded", "completed", "success", "failed", "error", "cancelled", "canceled":
		return true
	}
	return false
}

// DurationSec 视频时长（秒）：优先 effective_params.seconds，缺失时用 duration_ms 兜底。
func (t MioraTask) DurationSec() int64 {
	if t.Seconds > 0 {
		return t.Seconds
	}
	if t.DurationMs > 0 {
		return t.DurationMs / 1000
	}
	return 0
}

// NextPollDelay 按上游 next_poll_after_ms 计算下次轮询等待时长：
// 实测 5000 → 5732 → 6493 → 7345 → 9165 动态变化；夹到 [500ms, 15000ms]，缺省 2000ms。
func (t MioraTask) NextPollDelay() time.Duration {
	ms := t.NextPollAfterMs
	if ms <= 0 {
		ms = 2000
	}
	d := time.Duration(ms) * time.Millisecond
	if d < 500*time.Millisecond {
		d = 500 * time.Millisecond
	}
	if d > 15*time.Second {
		d = 15 * time.Second
	}
	return d
}

// mioraFlexFloat 兼容字符串数字（"4.06"、"0"）与 JSON 数字（4.06、0）。
func mioraFlexFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case json.Number:
		f, err := x.Float64()
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	case int64:
		return float64(x), true
	case int:
		return float64(x), true
	}
	return 0, false
}

// ParseMioraTask 解析单条任务对象（兼容 data 直接是任务对象或 data.task 嵌套由调用方解包后传入）。
func ParseMioraTask(raw []byte) (MioraTask, error) {
	var obj map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&obj); err != nil || obj == nil {
		return MioraTask{}, errors.New("miora 任务响应不是 JSON 对象")
	}
	if sub, ok := obj["task"].(map[string]any); ok && obj["task_id"] == nil && obj["id"] == nil {
		obj = sub
	}
	return mioraTaskFromMap(obj), nil
}

func mioraTaskFromMap(obj map[string]any) MioraTask {
	t := MioraTask{Status: strings.ToLower(strings.TrimSpace(strAny(obj["status"])))}
	t.TaskID = strAny(obj["task_id"])
	if t.TaskID == "" {
		t.TaskID = strAny(obj["taskId"])
	}
	if t.TaskID == "" {
		t.TaskID = strAny(obj["id"])
	}
	t.Progress = int(numOrZero(obj["progress"]))
	t.CreatedAt = normEpochSec(numOrZero(obj["created_at"]))
	t.UpdatedAt = normEpochSec(numOrZero(obj["updated_at"]))
	if t.UpdatedAt == 0 {
		t.UpdatedAt = normEpochSec(numOrZero(obj["completed_at"]))
	}
	if v, ok := mioraFlexFloat(obj["next_poll_after_ms"]); ok {
		t.NextPollAfterMs = int(v)
	} else if v, ok := mioraFlexFloat(obj["nextPollAfterMs"]); ok {
		t.NextPollAfterMs = int(v)
	}
	if arr, ok := obj["artifacts"].([]any); ok {
		for _, it := range arr {
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			a := MioraArtifact{
				MediaID:  strAny(m["media_id"]),
				Kind:     strings.ToLower(strAny(m["kind"])),
				URL:      strings.TrimSpace(strAny(m["url"])), // 完整 URL，绝不截断 query/path
				MimeType: strings.ToLower(strAny(m["mime_type"])),
				Expired:  m["expired"] == true,
			}
			if a.MimeType == "" {
				a.MimeType = strings.ToLower(strAny(m["mimeType"]))
			}
			a.ExpiresAt = int64(numOrZero(m["expires_at"]))
			a.Width = int64(numOrZero(m["width"]))
			a.Height = int64(numOrZero(m["height"]))
			t.Artifacts = append(t.Artifacts, a)
		}
	}
	if b, ok := obj["billing"].(map[string]any); ok {
		for _, k := range []string{"actual_credit", "actualCredit", "credit"} {
			if rawVal, exists := b[k]; exists && rawVal != nil {
				if f, ok := mioraFlexFloat(rawVal); ok && f >= 0 {
					t.ActualCredit, t.HasCredit = f, true
					break
				}
			}
		}
	}
	// 兜底兼容 usage.credit（某些版本也会放这里）
	if !t.HasCredit {
		if u, ok := obj["usage"].(map[string]any); ok {
			if rawVal, exists := u["credit"]; exists && rawVal != nil {
				if f, ok := mioraFlexFloat(rawVal); ok && f >= 0 {
					t.ActualCredit, t.HasCredit = f, true
				}
			}
		}
	}
	if ep, ok := obj["effective_params"].(map[string]any); ok {
		t.Size = strAny(ep["size"])
		t.Resolution = strAny(ep["resolution"])
		t.AspectRatio = strAny(ep["aspect_ratio"])
		t.Seconds = int64(numOrZero(ep["seconds"]))
		t.Model = strAny(ep["model"])
	}
	if t.Size == "" {
		for _, a := range t.Artifacts {
			if a.Width > 0 && a.Height > 0 {
				t.Size = fmt.Sprintf("%dx%d", a.Width, a.Height)
				break
			}
		}
	}
	if t.Model == "" {
		t.Model = strAny(obj["model"])
	}
	t.DurationMs = int64(numOrZero(obj["duration_ms"]))
	t.ErrorText, t.ErrorCode = mioraTaskErrorText(obj)
	return t
}

func mioraTaskErrorText(obj map[string]any) (msg, code string) {
	if v, ok := obj["error"].(map[string]any); ok {
		msg = firstNonEmptyStr(strAny(v["message"]), strAny(v["msg"]))
		code = firstNonEmptyStr(strAny(v["code"]), strAny(v["error_code"]))
	} else if s := strAny(obj["error"]); s != "" {
		msg = s
	}
	if s := strAny(obj["error_code"]); s != "" {
		code = s
	}
	if msg == "" {
		msg = firstNonEmptyStr(strAny(obj["msg"]), strAny(obj["message"]), strAny(obj["fail_reason"]))
	}
	return strings.TrimSpace(msg), strings.TrimSpace(code)
}

// ImageURLs 提取图像产物 URL（kind=="image" 或 mime 为 image/*，排除 expired 项）。
func (t MioraTask) ImageURLs() []string {
	var out []string
	for _, a := range t.Artifacts {
		if a.URL == "" || a.Expired {
			continue
		}
		if a.Kind == "image" || a.Kind == "" || strings.HasPrefix(a.MimeType, "image/") {
			out = append(out, a.URL)
		}
	}
	return out
}

// VideoURLs 提取视频产物 URL（kind=="video" 或 mime 为 video/*；若无 kind 标且非图片则兜底）。
func (t MioraTask) VideoURLs() []string {
	var out []string
	for _, a := range t.Artifacts {
		if a.URL == "" || a.Expired {
			continue
		}
		if a.Kind == "video" || strings.HasPrefix(a.MimeType, "video/") ||
			(a.Kind == "" && !strings.HasPrefix(a.MimeType, "image/")) {
			out = append(out, a.URL)
		}
	}
	return out
}

// ToVideoTaskState 把 miora 视频任务映射成网关通用的 VideoTaskState。
func (t MioraTask) ToVideoTaskState(taskID string) VideoTaskState {
	status := t.Status
	if t.TaskID == "" {
		t.TaskID = taskID
	}
	switch status {
	case "succeeded", "success":
		status = "succeeded" // Done() 与 Succeeded() 均已支持 succeeded
	case "cancelled", "canceled":
		status = "failed" // 网关 VideoTaskState 终态只有 completed/failed/succeeded/success
	}
	created := t.CreatedAt
	if created == 0 {
		created = time.Now().Unix()
	}
	st := VideoTaskState{
		ID:          t.TaskID,
		Status:      status,
		CreatedAt:   created,
		CompletedAt: t.UpdatedAt,
		URLs:        t.VideoURLs(),
		Size:        t.Size,
		Duration:    t.DurationSec(),
		Credit:      t.ActualCredit,
		HasCredit:   t.HasCredit,
		Progress:    t.Progress,
		ErrorText:   t.ErrorText,
	}
	if st.Succeeded() && st.CompletedAt == 0 {
		st.CompletedAt = time.Now().Unix()
	}
	if st.Status == "failed" && st.ErrorText == "" {
		st.ErrorText = "上游视频任务失败或被取消"
	}
	if t.Resolution != "" && st.Size == "" {
		st.Size = t.Resolution
	}
	return st
}

func strAny(v any) string {
	switch s := v.(type) {
	case string:
		return s
	case json.Number:
		return s.String()
	}
	return ""
}

func numOrZero(v any) float64 {
	f, _ := mioraFlexFloat(v)
	return f
}

func normEpochSec(n float64) int64 {
	if n > 1e12 { // 毫秒时间戳
		return int64(n / 1000)
	}
	return int64(n)
}

func firstNonEmptyStr(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func strSlice(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	var out []string
	for _, it := range arr {
		if s := strAny(it); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func boolPtr(m map[string]any, k string) *bool {
	b, ok := m[k].(bool)
	if !ok {
		return nil
	}
	return &b
}

// parseMioraCapabilities 宽容解析 capabilities 响应（支持 data.capabilities 数组、顶层 capabilities 数组、
// capabilities 为 map、data.models 直接包裹等形态）。模型与能力外层约束合并。
func parseMioraCapabilities(dataRaw []byte, realm string) (*MioraCatalog, error) {
	// 入口传进来的 dataRaw 可能是已解包的 data（对象），也可能是完整信封 {code:0,data:{...}}。
	var root map[string]any
	if err := json.Unmarshal(dataRaw, &root); err != nil {
		return nil, fmt.Errorf("miora capabilities 非 JSON 对象: %w", err)
	}
	if codeV, ok := root["code"]; ok && root["data"] != nil {
		f, _ := mioraFlexFloat(codeV)
		if f != 0 {
			return nil, fmt.Errorf("miora capabilities code=%v", codeV)
		}
		if d, ok := root["data"].(map[string]any); ok {
			root = d
		}
	}
	cat := &MioraCatalog{Realm: realm, FetchedAt: time.Now()}

	// 收集能力块：key -> {default_model, models[], extraCaps}
	type rawCap struct {
		key      string
		defModel string
		models   []map[string]any
		extra    map[string]any
	}
	var blocks []rawCap

	collectBlock := func(key string, m map[string]any) {
		b := rawCap{key: key, defModel: firstNonEmptyStr(strAny(m["default_model"]), strAny(m["defaultModel"])), extra: m}
		switch ms := m["models"].(type) {
		case []any:
			for _, it := range ms {
				if mm, ok := it.(map[string]any); ok {
					b.models = append(b.models, mm)
				}
			}
		case map[string]any: // models 为 {modelId: caps}
			ids := make([]string, 0, len(ms))
			for id := range ms {
				ids = append(ids, id)
			}
			sort.Strings(ids)
			for _, id := range ids {
				mm := map[string]any{"model_id": id}
				if sub, ok := ms[id].(map[string]any); ok {
					for k, v := range sub {
						mm[k] = v
					}
				}
				b.models = append(b.models, mm)
			}
		}
		blocks = append(blocks, b)
	}

	var capList []any
	if v, ok := root["capabilities"].([]any); ok {
		capList = v
	} else if m, ok := root["capabilities"].(map[string]any); ok {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if mm, ok := m[k].(map[string]any); ok {
				if _, hasKey := mm["key"]; !hasKey {
					cp := map[string]any{}
					for kk, vv := range mm {
						cp[kk] = vv
					}
					cp["key"] = k
					mm = cp
				}
				capList = append(capList, mm)
			}
		}
	}
	for _, it := range capList {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		key := firstNonEmptyStr(strAny(m["key"]), strAny(m["capability"]), strAny(m["name"]))
		if key == "" {
			ct := strAny(m["content_type"])
			if ct == "image" || ct == "video" {
				key = ct + ".generate"
			}
		}
		if key != "" {
			collectBlock(key, m)
		}
	}
	// 兼容扁平 {data: {models: [{model_id, capability_keys: [...]}]}} 或 {data: {image: {models: [...]}}}
	if len(blocks) == 0 {
		if arr, ok := root["models"].([]any); ok {
			byKey := map[string][]map[string]any{}
			for _, it := range arr {
				m, ok := it.(map[string]any)
				if !ok {
					continue
				}
				keys := strSlice(m["capability_keys"])
				if len(keys) == 0 {
					ct := strAny(m["content_type"])
					if ct != "" {
						keys = []string{ct + ".generate"}
					}
				}
				for _, k := range keys {
					byKey[k] = append(byKey[k], m)
				}
			}
			keys := make([]string, 0, len(byKey))
			for k := range byKey {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				collectBlock(k, map[string]any{"models": byKey[k]})
			}
		}
	}

	for _, b := range blocks {
		g := &MioraCapabilityGroup{Key: b.key, DefaultModel: b.defModel, byID: map[string]*MioraModelSpec{}}
		for _, raw := range b.models {
			spec := parseMioraModelSpec(raw, b.key, b.extra, b.defModel)
			if spec.ID == "" {
				continue
			}
			if spec.Capability == "" {
				spec.Capability = b.key
			}
			g.Models = append(g.Models, spec)
			g.byID[spec.ID] = &spec
		}
		sort.Slice(g.Models, func(i, j int) bool { return g.Models[i].ID < g.Models[j].ID })
		// 若 default_model 不在 models 列表里，清空它避免默认路由指向不存在的模型；但保留原值供诊断——
		// DefaultModel() 已做 fallback（DefaultModel 不在 byID 时取 models[0]）。
		if g.DefaultModel != "" {
			if _, ok := g.byID[g.DefaultModel]; !ok {
				g.DefaultModel = ""
			}
		}
		switch b.key {
		case MioraImageCapability:
			cat.Image = g
		case MioraVideoCapability:
			cat.Video = g
		}
	}
	// 若默认模型为空但模型列表非空，DefaultModel() 会取第一个，这里补齐 DefaultModel 字段本身便于读取方一致。
	if cat.Image != nil && cat.Image.DefaultModel == "" && len(cat.Image.Models) > 0 {
		cat.Image.DefaultModel = cat.Image.Models[0].ID
	}
	if cat.Video != nil && cat.Video.DefaultModel == "" && len(cat.Video.Models) > 0 {
		cat.Video.DefaultModel = cat.Video.Models[0].ID
	}
	if (cat.Image == nil || len(cat.Image.Models) == 0) && (cat.Video == nil || len(cat.Video.Models) == 0) {
		return nil, errors.New("miora capabilities 未解析出任何 image.generate / video.generate 模型")
	}
	return cat, nil
}

func parseMioraModelSpec(raw map[string]any, capKey string, outer map[string]any, defModel string) MioraModelSpec {
	id := firstNonEmptyStr(strAny(raw["model_id"]), strAny(raw["id"]), strAny(raw["model"]))
	s := MioraModelSpec{
		ID:               id,
		Label:            firstNonEmptyStr(strAny(raw["label"]), strAny(raw["name"]), id),
		Capability:       capKey,
		IsDefault:        raw["default"] == true || (defModel != "" && id == defModel),
		AspectRatioSizes: map[string]map[string]string{},
		AllowedFormats:   map[string][]string{},
	}
	// 合并外层能力 constraints 与模型自身 capabilities（模型优先，外层补缺）。
	caps := map[string]any{}
	for k, v := range outer {
		caps[k] = v
	}
	if sub, ok := raw["capabilities"].(map[string]any); ok {
		for k, v := range sub {
			caps[k] = v
		}
	}
	if sub, ok := raw["spec"].(map[string]any); ok {
		for k, v := range sub {
			if _, exists := caps[k]; !exists {
				caps[k] = v
			}
		}
	}

	s.SupportsAsync = caps["supportsAsyncSubmit"] != false
	s.SupportedTools = strSlice(caps["supportedTools"])
	if len(s.SupportedTools) == 0 {
		s.SupportedTools = strSlice(caps["supported_tools"])
	}
	s.AllowedResolutions = strSlice(caps["allowedResolutions"])
	s.Resolutions = strSlice(caps["resolutions"])
	if len(s.AllowedResolutions) == 0 {
		s.AllowedResolutions = append([]string(nil), s.Resolutions...)
	}
	s.AspectRatios = strSlice(caps["aspectRatios"])
	if m, ok := caps["aspectRatioSizes"].(map[string]any); ok {
		for ratio, byResV := range m {
			if byRes, ok := byResV.(map[string]any); ok {
				row := map[string]string{}
				for res, sz := range byRes {
					if strAny(sz) != "" {
						row[strAny(res)] = strAny(sz)
					}
				}
				if len(row) > 0 {
					s.AspectRatioSizes[strings.TrimSpace(ratio)] = row
				}
			}
		}
	}
	s.AllowedSizes = strSlice(caps["allowedSizes"])
	s.DefaultResolution = firstNonEmptyStr(strAny(caps["defaultResolution"]), strAny(caps["default_resolution"]))
	s.DefaultAspectRatio = firstNonEmptyStr(strAny(caps["defaultAspectRatio"]), strAny(caps["default_aspect_ratio"]))
	s.DefaultSeconds = int(numOrZero(caps["defaultSeconds"]))
	if rng, ok := caps["secondsRange"].(map[string]any); ok {
		s.SecondsMin = int(numOrZero(rng["min"]))
		s.SecondsMax = int(numOrZero(rng["max"]))
	}
	if arr, ok := caps["allowedSeconds"].([]any); ok {
		for _, it := range arr {
			if f, ok := mioraFlexFloat(it); ok && f > 0 {
				s.AllowedSeconds = append(s.AllowedSeconds, int(f))
			}
		}
	}
	if m, ok := caps["allowedSecondsByResolution"].(map[string]any); ok {
		s.AllowedSecondsByRes = map[string][]int{}
		for res, arrV := range m {
			if arr, ok := arrV.([]any); ok {
				var list []int
				for _, it := range arr {
					if f, ok := mioraFlexFloat(it); ok && f > 0 {
						list = append(list, int(f))
					}
				}
				s.AllowedSecondsByRes[res] = list
			}
		}
	}

	if pre, ok := caps["referenceImagePreprocess"].(map[string]any); ok {
		s.RefImageMaxBytes = int64(numOrZero(pre["maxSizeBytes"]))
	}
	s.MaxReferenceImages = int(numOrZero(caps["maxReferenceImages"]))
	s.MinReferenceImages = int(numOrZero(caps["minReferenceImages"]))
	if rng, ok := caps["referenceImagesRange"].(map[string]any); ok {
		if s.MaxReferenceImages == 0 {
			s.MaxReferenceImages = int(numOrZero(rng["max"]))
		}
		if s.MinReferenceImages == 0 {
			s.MinReferenceImages = int(numOrZero(rng["min"]))
		}
	}
	s.SupportsRefImagesSet = false
	if b, ok := caps["supportsReferenceImages"].(bool); ok {
		s.SupportsRefImages, s.SupportsRefImagesSet = b, true
	} else {
		s.SupportsRefImages = s.MaxReferenceImages > 0
	}
	s.SupportsWatermark = caps["supportsWatermark"] == true
	if wm, ok := caps["watermarkFootnoteValues"].(map[string]any); ok {
		s.WatermarkEnable = strAny(wm["enable"])
		s.WatermarkDisable = strAny(wm["disable"])
	} else if wm, ok := caps["watermark_footnote_values"].(map[string]any); ok {
		s.WatermarkEnable = strAny(wm["enable"])
		s.WatermarkDisable = strAny(wm["disable"])
	}
	s.ConvertExtraToSize = caps["convertExtraParametersToSize"] == true
	s.RequireSizeForAspectRatio = caps["requireSizeForAspectRatio"] == true
	s.PromptLengthLimit = int64(numOrZero(caps["promptLengthLimit"]))
	s.MaxN = int(numOrZero(caps["maxN"]))
	if sc, ok := caps["sizeConstraint"].(map[string]any); ok {
		s.SizeConstraint = MioraSizeConstraint{
			MinPixels:     int64(numOrZero(sc["minPixels"])),
			MaxPixels:     int64(numOrZero(sc["maxPixels"])),
			MinEdge:       int64(numOrZero(sc["minEdge"])),
			MaxEdge:       int64(numOrZero(sc["maxEdge"])),
			PixelMultiple: int64(numOrZero(sc["pixelMultiple"])),
		}
	}

	s.SupportsTextToVideo = boolPtr(caps, "supportsTextToVideo")
	s.SupportsImageURL = boolPtr(caps, "supportsImageUrl")
	s.SupportsLastImageURL = boolPtr(caps, "supportsLastImageUrl")
	s.SupportsAspectRatioParam = boolPtr(caps, "supportsAspectRatioParam")
	s.SupportsAspectRatioWithFrames = boolPtr(caps, "supportsAspectRatioWithFrames")
	s.SupportsAudioControl = boolPtr(caps, "supportsAudioControl")
	s.SupportsReferenceImages = boolPtr(caps, "supportsReferenceImages")
	s.SupportsReferenceVideos = boolPtr(caps, "supportsReferenceVideos")
	s.SupportsReferenceAudios = boolPtr(caps, "supportsReferenceAudios")
	if rng, ok := caps["referenceImagesRange"].(map[string]any); ok {
		s.ReferenceImagesMin, s.ReferenceImagesMax = int(numOrZero(rng["min"])), int(numOrZero(rng["max"]))
	}
	if rng, ok := caps["referenceVideosRange"].(map[string]any); ok {
		s.ReferenceVideosMin, s.ReferenceVideosMax = int(numOrZero(rng["min"])), int(numOrZero(rng["max"]))
	}
	if rng, ok := caps["referenceAudiosRange"].(map[string]any); ok {
		s.ReferenceAudiosMin, s.ReferenceAudiosMax = int(numOrZero(rng["min"])), int(numOrZero(rng["max"]))
	}
	if arr, ok := caps["constraints"].([]any); ok {
		for _, it := range arr {
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			c := MioraVideoConstraint{Message: strAny(m["message"])}
			if w, ok := m["when"].(map[string]any); ok {
				c.When = w
				c.WhenTaskType = strAny(w["taskType"])
			}
			if th, ok := m["then"].(map[string]any); ok {
				c.Then = th
			}
			s.Constraints = append(s.Constraints, c)
		}
	}
	if fm, ok := caps["inputFileFormats"].(map[string]any); ok {
		for k, v := range fm {
			s.AllowedFormats[k] = strSlice(v)
		}
	}
	return s
}

// SupportsTool 判断模型是否支持工具：supportedTools 缺失/为空视为都支持（不拿缺字段当拒绝依据）。
func (s *MioraModelSpec) SupportsTool(tool string) bool {
	if s == nil {
		return false
	}
	if len(s.SupportedTools) == 0 {
		return true
	}
	for _, t := range s.SupportedTools {
		if strings.EqualFold(t, tool) {
			return true
		}
	}
	// 宽松兼容同义写法
	if tool == "edit_image" {
		for _, t := range s.SupportedTools {
			if strings.EqualFold(t, "image_to_image") || strings.EqualFold(t, "image.edit") || strings.EqualFold(t, "i2i") {
				return true
			}
		}
	}
	if tool == "text_to_image" {
		for _, t := range s.SupportedTools {
			if strings.EqualFold(t, "t2i") || strings.EqualFold(t, "image.generate") {
				return true
			}
		}
	}
	return false
}

// 池级 miora 模型留存：供 GenerationModels 把 miora 图像/视频模型合并进 /v1/models 与面板目录。
// 存 Client 实例上（mioraIdxMu 保护），按 capability + ":" + modelID 建键（避免同名图像/视频模型互相覆盖）。
func (c *Client) stashMioraModels(realm string, cat *MioraCatalog) {
	if c == nil || cat == nil {
		return
	}
	c.mioraIdxMu.Lock()
	defer c.mioraIdxMu.Unlock()
	if c.mioraModelsByRealm == nil {
		c.mioraModelsByRealm = map[string]map[string]MioraModelSpec{}
	}
	if c.mioraDefaultByRealm == nil {
		c.mioraDefaultByRealm = map[string]map[string]string{}
	}
	byID := c.mioraModelsByRealm[realm]
	if byID == nil {
		byID = map[string]MioraModelSpec{}
		c.mioraModelsByRealm[realm] = byID
	}
	defs := c.mioraDefaultByRealm[realm]
	if defs == nil {
		defs = map[string]string{}
		c.mioraDefaultByRealm[realm] = defs
	}
	for _, m := range cat.ImageModels() {
		byID[MioraImageCapability+":"+m.ID] = m
	}
	for _, m := range cat.VideoModels() {
		byID[MioraVideoCapability+":"+m.ID] = m
	}
	if defImg := cat.DefaultModel(MioraImageCapability); defImg != "" {
		defs[MioraImageCapability] = defImg
	}
	if defVid := cat.DefaultModel(MioraVideoCapability); defVid != "" {
		defs[MioraVideoCapability] = defVid
	}
}

// ImageModels 返回图像模型切片（可为 nil）。
func (c *MioraCatalog) ImageModels() []MioraModelSpec {
	if c == nil || c.Image == nil {
		return nil
	}
	return c.Image.Models
}

// VideoModels 返回视频模型切片（可为 nil）。
func (c *MioraCatalog) VideoModels() []MioraModelSpec {
	if c == nil || c.Video == nil {
		return nil
	}
	return c.Video.Models
}

// MioraModelInRealm 查询某域已缓存的指定能力（image.generate / video.generate）下的 miora 模型规格。
// capability 必填（精确区分图像与视频能力，避免跨能力同名误判）。
func (c *Client) MioraModelInRealm(realm, capability, bare string) (MioraModelSpec, bool) {
	if c == nil || bare == "" || capability == "" {
		return MioraModelSpec{}, false
	}
	c.mioraIdxMu.Lock()
	defer c.mioraIdxMu.Unlock()
	spec, ok := c.mioraModelsByRealm[realm][capability+":"+bare]
	return spec, ok
}

// mioraPutBytes 预签名直传：只带 upload.headers，绝不带业务 Authorization / X-* 头；
// 禁跟随 3xx（防签名或凭证泄漏到重定向目标）；走账号出口代理（与账号日常网络位置一致）。
func (c *Client) mioraPutBytes(ctx context.Context, a *auth.Auth, uploadURL, method string, headers map[string]string, data []byte) error {
	u, err := url.Parse(uploadURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("miora 上传地址无效")
	}
	if method == "" {
		method = http.MethodPut
	}
	method = strings.ToUpper(method)
	if method != http.MethodPut && method != http.MethodPost {
		return fmt.Errorf("miora 不支持的上传方法 %s", method)
	}
	req, err := http.NewRequestWithContext(ctx, method, uploadURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	for k, v := range headers {
		if strings.EqualFold(k, "Authorization") || strings.EqualFold(k, "Cookie") {
			continue // 防上游下发意外头覆盖安全边界
		}
		req.Header.Set(k, v)
	}
	resp, err := c.doMioraHTTP(req, a, true)
	if err != nil {
		return fmt.Errorf("miora 预签名上传失败: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("miora 预签名上传 HTTP %d", resp.StatusCode)
	}
	return nil
}
