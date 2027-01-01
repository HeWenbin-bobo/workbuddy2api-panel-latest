// miora_media.go miora 图像 / 视频生成的高层参数规划、媒体上传与任务状态机。
package upstream

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// 默认超时与轮询常量（真机实测参考：默认图 16s、免费图 61s；视频 100~110s、目录预估上限 500s）。
const (
	MioraImageTimeoutDefault = 180 * time.Second
	MioraImageTimeoutMin     = 30 * time.Second
	MioraImageTimeoutMax     = 600 * time.Second
	MioraVideoTimeoutDefault = 10 * time.Minute

	mioraDefaultImageMaxRefs = 5
	mioraDefaultUploadMaxImg = 20 << 20 // 20 MiB
	mioraMaxVideoImgBytes    = 30 << 20
	mioraMaxVideoVidBytes    = 300 << 20
	mioraMaxVideoAudBytes    = 50 << 20
	mioraMaxBatchPollErrors  = 5
)

// mioraAllowPrivateRefDownload 仅单测开启（允许参考图 URL 指向 127.0.0.1 的 httptest 服务）；
// 生产恒为 false，绝不放开 SSRF 内网限制。
var mioraAllowPrivateRefDownload = false

// MioraParamError 本地参数校验失败（尚未发起任何任务提交，不扣积分、不换号）。
type MioraParamError struct{ Msg string }

func (e *MioraParamError) Error() string { return e.Msg }

// ErrMioraUnsupportedMask 请求带了蒙版 mask：miora params 无 mask 字段，调用方应路由旧 /v2/images/edits。
var ErrMioraUnsupportedMask = errors.New("miora image.generate 不支持 mask 蒙版参数")

// MioraTaskFailure miora 图像/视频单账号执行失败。
//   - Submitted=true：已拿到 task_id（任务已在上游创建，可能已扣费）；
//   - UploadPhase=true：失败发生在「上传参考素材阶段」（尚未请求 /tasks 建任务，绝无计费任务产生）；
//   - NoReplay=true：虽然没拿到 task_id，但提交结果不确定（超时 / 5xx / 响应解析失败），
//     上游可能已受理——上层绝对禁止换号重提或回退 legacy 重发，只能报错给客户端。
type MioraTaskFailure struct {
	TaskID      string
	Submitted   bool
	UploadPhase bool
	NoReplay    bool
	Credit      float64
	HasCredit   bool
	Err         error
}

func (e *MioraTaskFailure) Error() string {
	if e.Err == nil {
		return "miora 任务失败"
	}
	msg := e.Err.Error()
	if e.TaskID != "" {
		return fmt.Sprintf("%s（miora task=%s，任务已提交，不会自动重提）", msg, e.TaskID)
	}
	if e.NoReplay {
		return msg + "（提交结果不确定，为防止重复扣费未自动重试）"
	}
	return msg
}

func (e *MioraTaskFailure) Unwrap() error { return e.Err }

// mioraNewIdempotencyKey 生成一次性幂等键（一次提交动作生成一次；换号重试必须换新键）。
func mioraNewIdempotencyKey(prefix string) string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	h := sha256.Sum256(b[:])
	return prefix + "-" + hex.EncodeToString(h[:])[:40]
}

// ---------------- 尺寸规划与图像参数 ----------------

// mioraResolutionRank 分辨率档位排序（用于把 "1440p"/"2K"/"1080P" 互相对齐）。
func mioraResolutionRank(s string) (int, bool) {
	k := strings.ToLower(strings.TrimSpace(s))
	switch k {
	case "480p", "480":
		return 480, true
	case "720p", "720":
		return 720, true
	case "1080p", "1080":
		return 1080, true
	case "1k":
		return 1000, true
	case "1.5k":
		return 1500, true
	case "2k":
		return 2000, true
	case "4k":
		return 4000, true
	case "8k":
		return 8000, true
	}
	num := strings.TrimSuffix(k, "p")
	if n, err := strconv.Atoi(num); err == nil && n > 0 {
		return n, true
	}
	return 0, false
}

// matchMioraChoice 在候选列表里按大小写 / 分辨率 rank 匹配目标值，返回目录原拼写。
func matchMioraChoice(val string, allowed []string, isResolution bool) (string, bool) {
	v := strings.TrimSpace(val)
	for _, a := range allowed {
		if strings.EqualFold(a, v) {
			return a, true
		}
	}
	if isResolution {
		if rk, ok := mioraResolutionRank(v); ok {
			for _, a := range allowed {
				if ar, ok2 := mioraResolutionRank(a); ok2 && ar == rk {
					return a, true
				}
			}
		}
	}
	// aspect_ratio 支持 "16：9" 全角冒号归一
	norm := func(s string) string {
		s = strings.ReplaceAll(strings.TrimSpace(s), "：", ":")
		return strings.ReplaceAll(s, " ", "")
	}
	for _, a := range allowed {
		if norm(a) == norm(v) {
			return a, true
		}
	}
	return "", false
}

// mioraSizeConstraintFromMap 解析 sizeConstraint：camelCase 优先，兼容蛇形/短横线/侧长别名。
func mioraSizeConstraintFromMap(sc map[string]any) MioraSizeConstraint {
	pickNum := func(keys ...string) int64 {
		for _, k := range keys {
			if v, ok := sc[k]; ok {
				if n := numOrZero(v); n > 0 {
					return int64(n)
				}
			}
		}
		return 0
	}
	return MioraSizeConstraint{
		MinPixels:     pickNum("minPixels", "min_pixels"),
		MaxPixels:     pickNum("maxPixels", "max_pixels"),
		MinEdge:       pickNum("minEdge", "min_edge", "minSide", "min_side"),
		MaxEdge:       pickNum("maxEdge", "max_edge", "maxSide", "max_side"),
		PixelMultiple: pickNum("pixelMultiple", "pixel_multiple"),
	}
}

func parseSizeWH(s string) (int64, int64, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.ReplaceAll(s, "×", "x")
	s = strings.ReplaceAll(s, "*", "x")
	parts := strings.Split(s, "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	w, err1 := strconv.ParseInt(strings.TrimSpace(parts[0]), 10, 64)
	h, err2 := strconv.ParseInt(strings.TrimSpace(parts[1]), 10, 64)
	if err1 != nil || err2 != nil || w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return w, h, true
}

// checkMioraSizeConstraint 校验尺寸是否落在 sizeConstraint 内。
func checkMioraSizeConstraint(w, h int64, c MioraSizeConstraint) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	pixels := w * h
	if c.MinPixels > 0 && pixels < c.MinPixels {
		return false
	}
	if c.MaxPixels > 0 && pixels > c.MaxPixels {
		return false
	}
	if c.MinEdge > 0 && (w < c.MinEdge || h < c.MinEdge) {
		return false
	}
	if c.MaxEdge > 0 && (w > c.MaxEdge || h > c.MaxEdge) {
		return false
	}
	if c.PixelMultiple > 1 && (w%c.PixelMultiple != 0 || h%c.PixelMultiple != 0) {
		return false
	}
	return true
}

// expandMioraCandidates 展开候选尺寸池（allowedSizes 与 aspectRatioSizes 的所有值）。
func expandMioraCandidates(s *MioraModelSpec) []string {
	seen := map[string]bool{}
	var out []string
	add := func(sz string) {
		sz = strings.TrimSpace(sz)
		if sz == "" || seen[sz] {
			return
		}
		if _, _, ok := parseSizeWH(sz); !ok {
			return
		}
		seen[sz] = true
		out = append(out, sz)
	}
	for _, sz := range s.AllowedSizes {
		add(sz)
	}
	// 固定顺序遍历 map 避免抖动
	ratios := make([]string, 0, len(s.AspectRatioSizes))
	for r := range s.AspectRatioSizes {
		ratios = append(ratios, r)
	}
	sortStrings(ratios)
	for _, r := range ratios {
		row := s.AspectRatioSizes[r]
		ress := make([]string, 0, len(row))
		for res := range row {
			ress = append(ress, res)
		}
		sortStrings(ress)
		for _, res := range ress {
			add(row[res])
		}
	}
	return out
}

func sortStrings(a []string) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

// scaleToConstraint 在保持宽高比的前提下把尺寸放大/缩小进 sizeConstraint 区间（并取整到 pixelMultiple）。
func scaleToConstraint(w, h int64, c MioraSizeConstraint) (int64, int64, bool) {
	if w <= 0 || h <= 0 {
		return 0, 0, false
	}
	scale := 1.0
	if c.MinPixels > 0 {
		if p := float64(w * h); p < float64(c.MinPixels) {
			scale = math.Max(scale, math.Sqrt(float64(c.MinPixels)/p))
		}
	}
	if c.MinEdge > 0 {
		mn := math.Min(float64(w), float64(h))
		if mn < float64(c.MinEdge) {
			scale = math.Max(scale, float64(c.MinEdge)/mn)
		}
	}
	if c.MaxPixels > 0 {
		if p := float64(w * h); p > float64(c.MaxPixels) {
			scale = math.Min(scale, math.Sqrt(float64(c.MaxPixels)/p))
		}
	}
	if c.MaxEdge > 0 {
		mx := math.Max(float64(w), float64(h))
		if mx > float64(c.MaxEdge) {
			scale = math.Min(scale, float64(c.MaxEdge)/mx)
		}
	}
	mult := c.PixelMultiple
	if mult <= 0 {
		mult = 1
	}
	// 约束区间非空时，先向上取整保证 min 满足，再确认不越过 max
	nw := int64(math.Ceil(float64(w)*scale/float64(mult))) * mult
	nh := int64(math.Ceil(float64(h)*scale/float64(mult))) * mult
	if checkMioraSizeConstraint(nw, nh, c) {
		return nw, nh, true
	}
	// 尝试 floor（某些浮点边界 ceil 会顶破 maxPixels）
	nw = int64(math.Floor(float64(w)*scale/float64(mult))) * mult
	nh = int64(math.Floor(float64(h)*scale/float64(mult))) * mult
	if checkMioraSizeConstraint(nw, nh, c) {
		return nw, nh, true
	}
	// 最后再扫一遍候选倍数附近
	for delta := int64(1); delta <= 4; delta++ {
		w2 := int64(math.Floor(float64(w)*scale/float64(mult)))*mult - delta*mult
		h2 := int64(math.Floor(float64(h)*scale/float64(mult)))*mult + delta*mult
		if checkMioraSizeConstraint(w2, h2, c) {
			return w2, h2, true
		}
	}
	return 0, 0, false
}

// defaultSizeForResolution 标准分辨率档位 → 给定宽高比下的像素尺寸（仅在换算表缺失时兜底用）。
func defaultSizeForResolution(res, ratio string) (string, bool) {
	rk, ok := mioraResolutionRank(res)
	if !ok || rk < 1000 {
		return "", false // 720P/480P 等 P 档不自动造 WxH，交 resolution 字段
	}
	rw, rh := 1.0, 1.0
	if ratio != "" {
		parts := strings.Split(strings.ReplaceAll(ratio, "：", ":"), ":")
		if len(parts) == 2 {
			if a, err1 := strconv.ParseFloat(parts[0], 64); err1 == nil && a > 0 {
				if b, err2 := strconv.ParseFloat(parts[1], 64); err2 == nil && b > 0 {
					rw, rh = a, b
				}
			}
		}
	}
	base := float64(rk)
	// 1K→1024，1.5K→1536，2K→2048，4K→4096，8K→8192（长边基准）
	longEdge := math.Round(base / 1000 * 1024)
	var w, h int64
	if rw >= rh {
		w = int64(longEdge)
		h = int64(math.Round(longEdge * rh / rw))
	} else {
		h = int64(longEdge)
		w = int64(math.Round(longEdge * rw / rh))
	}
	w = (w + 8) / 16 * 16
	h = (h + 8) / 16 * 16
	if w <= 0 || h <= 0 {
		return "", false
	}
	return fmt.Sprintf("%dx%d", w, h), true
}

// PlanMioraImageSize 规划图像的 size 或 resolution+aspect_ratio（二者互斥，绝不同时出现在结果里）。
// 返回 (plannedSize, resolution, aspectRatio, error)。
func PlanMioraImageSize(s *MioraModelSpec, sizeIn, resIn, ratioIn string) (string, string, string, error) {
	if s == nil {
		return "", "", "", &MioraParamError{"缺少模型能力描述"}
	}
	sizeIn = strings.TrimSpace(sizeIn)
	if strings.EqualFold(sizeIn, "auto") {
		sizeIn = "" // OpenAI 客户端常默认发 size:"auto"，按未指定尺寸规划（方案 4.2）
	}
	resIn = strings.TrimSpace(resIn)
	ratioIn = strings.ReplaceAll(strings.TrimSpace(ratioIn), "：", ":")
	if sizeIn != "" && (resIn != "" || ratioIn != "") {
		return "", "", "", &MioraParamError{"size 与 resolution/aspect_ratio 不能同时指定（上游互斥）"}
	}

	// A) 客户端显式给了 size：合法且满足约束则原样发；否则从候选池/等比缩放找满足约束的近似尺寸。
	if sizeIn != "" {
		w, h, ok := parseSizeWH(sizeIn)
		if !ok {
			return "", "", "", &MioraParamError{"size 必须是 WxH 像素尺寸（如 1024x1024）"}
		}
		if checkMioraSizeConstraint(w, h, s.SizeConstraint) {
			return fmt.Sprintf("%dx%d", w, h), "", "", nil
		}
		if best := pickBestMioraSizeCandidate(s, w, h); best != "" {
			return best, "", "", nil
		}
		if nw, nh, ok := scaleToConstraint(w, h, s.SizeConstraint); ok {
			return fmt.Sprintf("%dx%d", nw, nh), "", "", nil
		}
		return "", "", "", &MioraParamError{fmt.Sprintf("size %s 不满足模型 %s 的尺寸约束，且无满足约束的候选尺寸", sizeIn, s.ID)}
	}

	// 公共的分辨率与比例归一（显式给出且不在声明列表 → 本地拒绝，不白打上游）。
	matchRes := func(in string) (string, error) {
		if in == "" {
			def := s.DefaultResolution
			if def == "" && len(s.AllowedResolutions) > 0 {
				def = s.AllowedResolutions[0]
			}
			return def, nil
		}
		if len(s.AllowedResolutions) == 0 {
			return strings.ToUpper(in), nil
		}
		m, ok := matchMioraChoice(in, s.AllowedResolutions, true)
		if !ok {
			return "", &MioraParamError{fmt.Sprintf("模型 %s 不支持分辨率 %s，可选：%s", s.ID, in, strings.Join(s.AllowedResolutions, " / "))}
		}
		return m, nil
	}
	matchRatio := func(in string) (string, bool, error) {
		if in == "" {
			def := s.DefaultAspectRatio
			if def == "" && len(s.AspectRatios) > 0 {
				def = s.AspectRatios[0]
			}
			return def, false, nil
		}
		if len(s.AspectRatios) == 0 {
			return strings.ReplaceAll(in, " ", ""), true, nil
		}
		m, ok := matchMioraChoice(in, s.AspectRatios, false)
		if !ok {
			return "", false, &MioraParamError{fmt.Sprintf("模型 %s 不支持宽高比 %s，可选：%s", s.ID, in, strings.Join(s.AspectRatios, " / "))}
		}
		return m, true, nil
	}

	// B) 显式 resolution 或 aspect_ratio
	if resIn != "" || ratioIn != "" {
		res, err := matchRes(resIn)
		if err != nil {
			return "", "", "", err
		}
		ratio, ratioExplicit, err := matchRatio(ratioIn)
		if err != nil {
			return "", "", "", err
		}
		if res != "" {
			// convertExtraParametersToSize=false 的模型优先直接发 size（如 gpt-image-2.6-sunburst-f）
			if !s.ConvertExtraToSize {
				if sz := lookupAspectRatioSize(s, ratio, res); sz != "" {
					if pw, ph, ok := parseSizeWH(sz); ok {
						if checkMioraSizeConstraint(pw, ph, s.SizeConstraint) {
							return sz, "", "", nil
						}
						if nw, nh, ok3 := scaleToConstraint(pw, ph, s.SizeConstraint); ok3 {
							return fmt.Sprintf("%dx%d", nw, nh), "", "", nil
						}
					}
				}
				if sz, ok := defaultSizeForResolution(res, ratio); ok {
					if pw, ph, ok2 := parseSizeWH(sz); ok2 {
						if checkMioraSizeConstraint(pw, ph, s.SizeConstraint) {
							return sz, "", "", nil
						}
						if nw, nh, ok3 := scaleToConstraint(pw, ph, s.SizeConstraint); ok3 {
							return fmt.Sprintf("%dx%d", nw, nh), "", "", nil
						}
					}
				}
			}
			outRatio := ratio
			// 只有 ratio 未声明支持列表且非显式给出时，避免多塞无依据的 aspect_ratio
			if !ratioExplicit && len(s.AspectRatios) == 0 && s.DefaultAspectRatio == "" {
				outRatio = ""
			}
			return "", res, outRatio, nil
		}
		// 模型目录只有 aspect_ratio 可用（罕见）：发 aspect_ratio，不带 size
		if ratio != "" {
			return "", "", ratio, nil
		}
	}

	// C) 客户端未给尺寸/分辨率：跟随上游默认档位，并保证满足 sizeConstraint。
	defRes := s.DefaultResolution
	if defRes == "" && len(s.AllowedResolutions) > 0 {
		defRes = s.AllowedResolutions[0]
	}
	defRatio := s.DefaultAspectRatio
	if defRatio == "" && len(s.AspectRatios) > 0 {
		defRatio = s.AspectRatios[0]
	}
	if defRatio == "" {
		defRatio = "1:1"
	}
	// C1) 优先从官方换算表/标准档尺寸得到候选 size；满足约束就直接发 size（真机 hy-image-3.5-official 实测可用）
	if sz := lookupAspectRatioSize(s, defRatio, defRes); sz != "" {
		if w, h, ok := parseSizeWH(sz); ok {
			if checkMioraSizeConstraint(w, h, s.SizeConstraint) {
				return sz, "", "", nil
			}
			if nw, nh, ok3 := scaleToConstraint(w, h, s.SizeConstraint); ok3 {
				return fmt.Sprintf("%dx%d", nw, nh), "", "", nil
			}
		}
	}
	if sz, ok := defaultSizeForResolution(defRes, defRatio); ok {
		if w, h, ok2 := parseSizeWH(sz); ok2 {
			if checkMioraSizeConstraint(w, h, s.SizeConstraint) {
				return sz, "", "", nil
			}
			if nw, nh, ok3 := scaleToConstraint(w, h, s.SizeConstraint); ok3 {
				return fmt.Sprintf("%dx%d", nw, nh), "", "", nil
			}
		}
	}
	// C2) P 档（720P/480P 等无对应 K 档 size）或约束只能通过 resolution 满足时发 resolution
	if defRes != "" {
		outRatio := defRatio
		if len(s.AspectRatios) == 0 && s.DefaultAspectRatio == "" {
			outRatio = ""
		}
		return "", defRes, outRatio, nil
	}
	// C3) 有候选尺寸池但无默认 resolution：从满足约束的候选里挑 1:1
	if best := pickBestMioraSizeCandidate(s, 1, 1); best != "" {
		return best, "", "", nil
	}
	// C4) 目录未声明尺寸约束字段：不塞任何尺寸参数，交给上游用自己的默认值
	return "", "", "", nil
}

func lookupAspectRatioSize(s *MioraModelSpec, ratio, res string) string {
	if s == nil || len(s.AspectRatioSizes) == 0 {
		return ""
	}
	for r, row := range s.AspectRatioSizes {
		if !strings.EqualFold(strings.ReplaceAll(r, " ", ""), strings.ReplaceAll(ratio, " ", "")) {
			continue
		}
		if sz, ok := row[res]; ok && sz != "" {
			return sz
		}
		for rk, sz := range row {
			if strings.EqualFold(rk, res) {
				return sz
			}
		}
	}
	return ""
}

// pickBestMioraSizeCandidate 从满足约束的候选池里选「宽高比最接近且像素面积接近目标」的尺寸。
// 若候选池存在但无一满足约束，严格返回空串（绝不退回未过滤全集硬发越界尺寸）。
func pickBestMioraSizeCandidate(s *MioraModelSpec, targetW, targetH int64) string {
	cands := expandMioraCandidates(s)
	if len(cands) == 0 {
		return ""
	}
	targetArea := float64(targetW * targetH)
	best := ""
	bestScore := math.MaxFloat64
	for _, c := range cands {
		w, h, _ := parseSizeWH(c)
		if !checkMioraSizeConstraint(w, h, s.SizeConstraint) {
			continue
		}
		ratioDiff := math.Abs(float64(w)/float64(h)/(float64(targetW)/float64(targetH)) - 1)
		areaDiff := math.Abs(math.Log((float64(w * h)) / targetArea))
		score := ratioDiff*10 + areaDiff
		if score < bestScore {
			bestScore, best = score, c
		}
	}
	return best
}

// MioraImagePlan 一次图像生成的参数规划结果。
type MioraImagePlan struct {
	Params  map[string]any // 提交给 /miora/v1/tasks 的 params（不含 references，references 上传后补）
	RefURLs []string       // 待上传的参考图（data URL 或 http(s) URL 或 file_key）
	Size    string         // 规划后的尺寸（供本地预估与回显兜底）
}

// BuildMioraImagePlan 把客户端 OpenAI 图像请求转成 miora 参数规划（本地完成全部可静态判定的校验）。
func BuildMioraImagePlan(s *MioraModelSpec, req map[string]any) (*MioraImagePlan, error) {
	if s == nil {
		return nil, &MioraParamError{"缺少模型能力描述"}
	}
	prompt, _ := req["prompt"].(string)
	if strings.TrimSpace(prompt) == "" {
		return nil, &MioraParamError{"prompt is required"}
	}
	if s.PromptLengthLimit > 0 && int64(len([]rune(prompt))) > s.PromptLengthLimit {
		return nil, &MioraParamError{fmt.Sprintf("prompt 超过模型 %s 的长度上限 %d 字符", s.ID, s.PromptLengthLimit)}
	}
	// 参考图列表归一
	var refs []string
	if raw, ok := req["image"]; ok && raw != nil {
		switch v := raw.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				refs = append(refs, strings.TrimSpace(v))
			}
		case []any:
			for _, it := range v {
				if m, ok := it.(map[string]any); ok {
					if u := strAny(m["image_url"]); u != "" {
						refs = append(refs, u)
						continue
					}
					if u := strAny(m["url"]); u != "" {
						refs = append(refs, u)
						continue
					}
				}
				if strAny(it) != "" {
					refs = append(refs, strAny(it))
				}
			}
		}
	}
	hasRefs := len(refs) > 0
	tool := "text_to_image"
	if hasRefs {
		tool = "edit_image"
	}
	if !s.SupportsTool(tool) {
		action := "文生图"
		if hasRefs {
			action = "图生图（参考图）"
		}
		return nil, &MioraParamError{fmt.Sprintf("模型 %s 不支持%s", s.ID, action)}
	}
	if hasRefs {
		if s.SupportsRefImagesSet && !s.SupportsRefImages {
			return nil, &MioraParamError{fmt.Sprintf("模型 %s 不支持参考图片", s.ID)}
		}
		if s.MaxReferenceImages > 0 && len(refs) > s.MaxReferenceImages {
			return nil, &MioraParamError{fmt.Sprintf("模型 %s 最多支持 %d 张参考图片，当前 %d 张", s.ID, s.MaxReferenceImages, len(refs))}
		}
		if s.MinReferenceImages > 0 && len(refs) < s.MinReferenceImages {
			return nil, &MioraParamError{fmt.Sprintf("模型 %s 至少需要 %d 张参考图片，当前 %d 张", s.ID, s.MinReferenceImages, len(refs))}
		}
	}
	// mask 不能静默丢弃：交给上层走 legacy edits
	if m, ok := req["mask"]; ok && m != nil {
		if sMask, ok := m.(string); ok && strings.TrimSpace(sMask) != "" {
			return nil, ErrMioraUnsupportedMask
		}
		if arr, ok := m.([]any); ok && len(arr) > 0 {
			return nil, ErrMioraUnsupportedMask
		}
	}
	// n：miora params 契约不支持稳定多图；maxN 声明了才可传，未声明时 n>1 拒绝（上层已先拒 n>1，这里兜底）
	if n, ok := numberToIntAny(req["n"]); ok && n != 1 {
		if s.MaxN < 1 || n < 1 || n > s.MaxN {
			return nil, &MioraParamError{fmt.Sprintf("模型 %s 单次最多生成 %d 张图片", s.ID, max(1, s.MaxN))}
		}
	}

	sizeIn := strings.TrimSpace(strAny(req["size"]))
	resIn := strings.TrimSpace(strAny(req["resolution"]))
	ratioIn := strings.TrimSpace(strAny(req["aspect_ratio"]))
	size, res, ratio, err := PlanMioraImageSize(s, sizeIn, resIn, ratioIn)
	if err != nil {
		return nil, err
	}

	params := map[string]any{"prompt": prompt}
	if size != "" {
		params["size"] = size
	} else {
		if res != "" {
			params["resolution"] = res
		}
		if ratio != "" {
			params["aspect_ratio"] = ratio
		}
	}
	if size == "" {
		size = res
	}

	// 背景透明：仅模型显式声明 supportsBackground=true 时接受（hy-image-3.5 等未开放模型本地拒绝，不静默忽略）。
	if bg := strings.TrimSpace(strAny(req["background"])); bg != "" {
		if !strings.EqualFold(bg, "transparent") {
			return nil, &MioraParamError{"background 仅支持 transparent"}
		}
		if !s.SupportsBackground {
			return nil, &MioraParamError{"该模型未声明支持透明背景（supportsBackground=false），不支持 background=transparent"}
		}
		params["background"] = "transparent"
	}
	// output_format：显式传了绝不静默丢弃（默认会无提示出 PNG）。jpg 归一 jpeg，枚举校验。
	if of := strings.TrimSpace(strAny(req["output_format"])); of != "" {
		switch strings.ToLower(of) {
		case "png":
			params["output_format"] = "png"
		case "jpeg", "jpg":
			params["output_format"] = "jpeg"
		case "webp":
			params["output_format"] = "webp"
		default:
			return nil, &MioraParamError{"output_format 仅支持 png / jpeg / webp"}
		}
	}
	if q := strings.TrimSpace(strAny(req["quality"])); q != "" {
		// 仅在非标准质量词时透传（low/medium/high 在部分模型由 size 档替代，直接透传原值给上游判）
		params["quality"] = q
	}

	// 水印 footnote：只在非空值时传；不传默认上游保留可见水印。
	if fnRaw, hasFn := req["footnote"]; hasFn && fnRaw != nil {
		switch v := fnRaw.(type) {
		case bool:
			if !v {
				params["footnote"] = "0"
			} else if s.WatermarkEnable != "" {
				params["footnote"] = s.WatermarkEnable
			}
		case string:
			vv := strings.TrimSpace(v)
			switch strings.ToLower(vv) {
			case "false", "off", "no", "0":
				params["footnote"] = "0"
			case "true", "on", "yes", "1":
				if s.WatermarkEnable != "" {
					params["footnote"] = s.WatermarkEnable
				}
			case "":
				// 空串省略
			default:
				params["footnote"] = vv
			}
		}
	} else if wm, ok := req["watermark"].(bool); ok && !wm {
		// 显式 watermark:false：原生无水印模型（supportsWatermark=false）省略即可；
		// 支持 footnote 的模型优先用官方 disable 值，空值退回官方 params_schema 明写的 "0"。
		if s.SupportsWatermark {
			d := s.WatermarkDisable
			if d == "" {
				d = "0"
			}
			params["footnote"] = d
		}
	}
	// footnote 长度与控制字符护栏（codebuddy2api 同口径：≤32 字符且不含控制字符，防超长/控制注入）。
	if fnv, ok := params["footnote"].(string); ok {
		if len([]rune(fnv)) > 32 {
			return nil, &MioraParamError{"footnote 自定义文本不能超过 32 个字符"}
		}
		for _, r := range fnv {
			if unicode.IsControl(r) {
				return nil, &MioraParamError{"footnote 不能包含控制字符"}
			}
		}
	}
	return &MioraImagePlan{Params: params, RefURLs: refs, Size: size}, nil
}

func numberToIntAny(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	case string:
		i, err := strconv.Atoi(strings.TrimSpace(n))
		return i, err == nil
	case int:
		return n, true
	}
	return 0, false
}

// ---------------- 视频参数校验与组装 ----------------

// MioraVideoMediaField 一个媒体字段上传后的归属。
type MioraVideoMediaField struct {
	Field string // first_frame / last_frame / reference_images / reference_videos / reference_audios
	Kind  string // image / video / audio
	Refs  []string
}

// MioraVideoPlan 一次视频生成的参数规划。
type MioraVideoPlan struct {
	Mode       string         // text / frames / reference
	Params     map[string]any // 不含媒体 file_key 部分
	Media      []MioraVideoMediaField
	Seconds    int
	Resolution string
	Aspect     string
}

// BuildMioraVideoPlan 把客户端视频请求校验并转换为 miora video.generate 规划。
// 所有本地可判定的越界（seconds 超出 secondsRange、resolution 不在列表、模式与模型能力冲突、
// 首尾帧与参考互斥等）都在这里拒绝，绝不发给上游撞 14407 白打号或白扣费。
func BuildMioraVideoPlan(s *MioraModelSpec, req map[string]any) (*MioraVideoPlan, error) {
	if s == nil {
		return nil, &MioraParamError{"缺少模型能力描述"}
	}
	prompt := strings.TrimSpace(strAny(req["prompt"]))
	if s.PromptLengthLimit > 0 && int64(len([]rune(prompt))) > s.PromptLengthLimit {
		return nil, &MioraParamError{fmt.Sprintf("prompt 超过模型 %s 的长度上限 %d 字符", s.ID, s.PromptLengthLimit)}
	}

	// 首尾帧解析：兼容 image / image_url / first_frame 与 last_image / last_image_url / last_frame / input_reference
	first := firstNonEmptyStr(strAny(req["first_frame"]), strAny(req["image"]), strAny(req["image_url"]))
	last := firstNonEmptyStr(strAny(req["last_frame"]), strAny(req["last_image"]), strAny(req["last_image_url"]))
	if ref, ok := req["input_reference"].(map[string]any); ok {
		if first == "" {
			first = strAny(ref["image_url"])
		}
	}
	refImgs := collectRefStrings(req["reference_images"])
	refVids := collectRefStrings(req["reference_videos"])
	refAuds := collectRefStrings(req["reference_audios"])
	hasFrames := first != "" || last != ""
	hasRefs := len(refImgs) > 0 || len(refVids) > 0 || len(refAuds) > 0
	if hasFrames && hasRefs {
		return nil, &MioraParamError{"首帧/尾帧与参考素材不能同时提供"}
	}
	if last != "" && first == "" {
		return nil, &MioraParamError{"提供尾帧（last_image/last_frame）时必须同时提供首帧"}
	}
	mode := "text"
	switch {
	case hasFrames:
		mode = "frames"
	case hasRefs:
		mode = "reference"
	}
	if prompt == "" && mode == "text" {
		return nil, &MioraParamError{"prompt is required（文生视频必填；图生视频若不带首帧也需提示词）"}
	}
	// 网关入口惯例要求 prompt 非空（HTTP 层已先拦空 prompt）；这里允许 frames 模式下 prompt 为空但提示
	if prompt == "" {
		prompt = strAny(req["prompt"])
	}

	// 模式与模型能力校验
	switch mode {
	case "text":
		if s.SupportsTextToVideo != nil && !*s.SupportsTextToVideo {
			return nil, &MioraParamError{fmt.Sprintf("模型 %s 不支持文生视频", s.ID)}
		}
	case "frames":
		if s.SupportsImageURL != nil && !*s.SupportsImageURL {
			return nil, &MioraParamError{fmt.Sprintf("模型 %s 不支持首帧图片输入", s.ID)}
		}
		if last != "" && s.SupportsLastImageURL != nil && !*s.SupportsLastImageURL {
			return nil, &MioraParamError{fmt.Sprintf("模型 %s 不支持尾帧图片输入", s.ID)}
		}
	case "reference":
		if len(refImgs) > 0 {
			if s.SupportsReferenceImages != nil && !*s.SupportsReferenceImages {
				return nil, &MioraParamError{fmt.Sprintf("模型 %s 不支持参考图片", s.ID)}
			}
			if err := checkRefRange(s.ReferenceImagesMin, s.ReferenceImagesMax, len(refImgs), "参考图片"); err != nil {
				return nil, err
			}
		}
		if len(refVids) > 0 {
			if s.SupportsReferenceVideos != nil && !*s.SupportsReferenceVideos {
				return nil, &MioraParamError{fmt.Sprintf("模型 %s 不支持参考视频", s.ID)}
			}
			if err := checkRefRange(s.ReferenceVideosMin, s.ReferenceVideosMax, len(refVids), "参考视频"); err != nil {
				return nil, err
			}
		}
		if len(refAuds) > 0 {
			if s.SupportsReferenceAudios != nil && !*s.SupportsReferenceAudios {
				return nil, &MioraParamError{fmt.Sprintf("模型 %s 不支持参考音频", s.ID)}
			}
			if err := checkRefRange(s.ReferenceAudiosMin, s.ReferenceAudiosMax, len(refAuds), "参考音频"); err != nil {
				return nil, err
			}
		}
	}

	// 分辨率：优先显式 resolution，其次 size 推导档位（如 "720P" / "1920x1080" → 1080P），最后 defaultResolution
	res := strings.TrimSpace(strAny(req["resolution"]))
	if res == "" {
		if sz := strings.TrimSpace(strAny(req["size"])); sz != "" {
			res = videoResolutionFromSize(sz)
		}
	}
	if res == "" {
		res = s.DefaultResolution
	}
	allowedRes := s.Resolutions
	if len(allowedRes) == 0 {
		allowedRes = s.AllowedResolutions
	}
	if res != "" && len(allowedRes) > 0 {
		matched, ok := matchMioraChoice(res, allowedRes, true)
		if !ok {
			return nil, &MioraParamError{fmt.Sprintf("模型 %s 不支持分辨率 %s，可选：%s", s.ID, res, strings.Join(allowedRes, " / "))}
		}
		res = matched
	}

	// 时长 seconds：越界本地拒绝（防 14407）
	seconds := s.DefaultSeconds
	if seconds <= 0 {
		seconds = 5
	}
	if v, ok := req["seconds"]; ok && v != nil {
		isEmptyStr := false
		if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
			isEmptyStr = true
		}
		if !isEmptyStr {
			f, ok := mioraFlexFloat(v)
			if !ok || f != math.Trunc(f) || f <= 0 {
				return nil, &MioraParamError{"seconds 必须是正整数"}
			}
			seconds = int(f)
		}
	}
	lo, hi := s.SecondsMin, s.SecondsMax
	if lo > 0 && seconds < lo || hi > 0 && seconds > hi {
		return nil, &MioraParamError{fmt.Sprintf("模型 %s 的 seconds 必须在 %d 到 %d 秒之间（当前 %d）", s.ID, lo, hi, seconds)}
	}
	if len(s.AllowedSeconds) > 0 && !containsInt(s.AllowedSeconds, seconds) {
		return nil, &MioraParamError{fmt.Sprintf("模型 %s 的 seconds 仅支持 %v", s.ID, s.AllowedSeconds)}
	}
	if s.AllowedSecondsByRes != nil {
		if list := s.AllowedSecondsByRes[res]; len(list) > 0 && !containsInt(list, seconds) {
			return nil, &MioraParamError{fmt.Sprintf("模型 %s 在 resolution=%s 时 seconds 仅支持 %v", s.ID, res, list)}
		}
	}

	// 宽高比：首尾帧模式若不显式给则不传（比例由首帧决定）；若模型禁止带帧传 aspect_ratio 且显式给了则拒
	ratio := strings.TrimSpace(strAny(req["aspect_ratio"]))
	explicitRatio := ratio != ""
	if !explicitRatio {
		if sz := strings.TrimSpace(strAny(req["size"])); sz != "" {
			ratio = aspectFromSizeStr(sz)
			explicitRatio = ratio != ""
		}
	}
	if ratio != "" {
		if s.SupportsAspectRatioParam != nil && !*s.SupportsAspectRatioParam {
			return nil, &MioraParamError{fmt.Sprintf("模型 %s 不支持 aspect_ratio 参数", s.ID)}
		}
		if mode == "frames" && s.SupportsAspectRatioWithFrames != nil && !*s.SupportsAspectRatioWithFrames {
			return nil, &MioraParamError{fmt.Sprintf("模型 %s 在首尾帧模式下不支持 aspect_ratio 参数", s.ID)}
		}
		if len(s.AspectRatios) > 0 {
			matched, ok := matchMioraChoice(ratio, s.AspectRatios, false)
			if !ok {
				return nil, &MioraParamError{fmt.Sprintf("模型 %s 不支持宽高比 %s，可选：%s", s.ID, ratio, strings.Join(s.AspectRatios, " / "))}
			}
			ratio = matched
		}
	} else if mode == "text" {
		ratio = s.DefaultAspectRatio
		if ratio == "" && len(s.AspectRatios) > 0 {
			ratio = s.AspectRatios[0]
		}
	}

	// conditional constraints（when.taskType 等）
	taskType := "text_to_video"
	if mode == "frames" {
		taskType = "image_to_video"
		if last != "" {
			taskType = "first_last_frame_to_video"
		}
	} else if mode == "reference" {
		taskType = "reference_to_video"
	}
	paramLookup := func(k string) any {
		switch k {
		case "taskType":
			return taskType
		case "aspectRatio", "aspect_ratio":
			if ratio != "" {
				return ratio
			}
			return nil
		case "resolution":
			if res != "" {
				return res
			}
			return nil
		}
		return req[k]
	}
	for _, c := range s.Constraints {
		match := true
		for wk, wv := range c.When {
			got := paramLookup(wk)
			if arr, ok := wv.([]any); ok {
				found := false
				for _, item := range arr {
					if fmt.Sprint(item) == fmt.Sprint(got) {
						found = true
						break
					}
				}
				if !found {
					match = false
					break
				}
			} else if fmt.Sprint(wv) != fmt.Sprint(got) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		for tk, tv := range c.Then {
			allowed, ok := tv.([]any)
			if !ok {
				continue
			}
			got := paramLookup(tk)
			found := false
			for _, item := range allowed {
				if fmt.Sprint(item) == fmt.Sprint(got) {
					found = true
					break
				}
			}
			if !found && got != nil {
				msg := c.Message
				if msg == "" {
					msg = fmt.Sprintf("模型 %s 在当前模式下不支持 %s=%v，可选 %v", s.ID, tk, got, allowed)
				}
				return nil, &MioraParamError{msg}
			}
		}
	}

	params := map[string]any{"type": mode}
	if prompt != "" {
		params["prompt"] = prompt
	}
	params["seconds"] = seconds
	if res != "" {
		params["resolution"] = res
	}
	// 真机文生视频实测参数 {type:"text", prompt, resolution:"768P", seconds:4, aspect_ratio:"16:9"} 带 aspect_ratio；
	// 首尾帧未显式给比例时不塞 aspect_ratio（比例跟首帧走）。
	if ratio != "" && !(mode == "frames" && !explicitRatio) {
		params["aspect_ratio"] = ratio
	}
	// 音频控制：客户端 enable_audio / audio 显式给出且模型支持时才传 audio 布尔值
	if v, ok := req["audio"]; ok && v != nil {
		if b, ok := v.(bool); ok {
			if s.SupportsAudioControl != nil && !*s.SupportsAudioControl {
				return nil, &MioraParamError{fmt.Sprintf("模型 %s 不支持音频控制参数 audio", s.ID)}
			}
			params["audio"] = b
		}
	} else if v, ok := req["enable_audio"]; ok && v != nil {
		if b, ok := v.(bool); ok && s.SupportsAudioControl != nil && *s.SupportsAudioControl {
			params["audio"] = b
		}
	}

	plan := &MioraVideoPlan{Mode: mode, Params: params, Seconds: seconds, Resolution: res, Aspect: ratio}
	if first != "" {
		plan.Media = append(plan.Media, MioraVideoMediaField{Field: "first_frame", Kind: "image", Refs: []string{first}})
	}
	if last != "" {
		plan.Media = append(plan.Media, MioraVideoMediaField{Field: "last_frame", Kind: "image", Refs: []string{last}})
	}
	if len(refImgs) > 0 {
		plan.Media = append(plan.Media, MioraVideoMediaField{Field: "reference_images", Kind: "image", Refs: refImgs})
	}
	if len(refVids) > 0 {
		plan.Media = append(plan.Media, MioraVideoMediaField{Field: "reference_videos", Kind: "video", Refs: refVids})
	}
	if len(refAuds) > 0 {
		plan.Media = append(plan.Media, MioraVideoMediaField{Field: "reference_audios", Kind: "audio", Refs: refAuds})
	}
	return plan, nil
}

func collectRefStrings(v any) []string {
	switch x := v.(type) {
	case string:
		if strings.TrimSpace(x) != "" {
			return []string{strings.TrimSpace(x)}
		}
	case []any:
		var out []string
		for _, it := range x {
			switch s := it.(type) {
			case string:
				if strings.TrimSpace(s) != "" {
					out = append(out, strings.TrimSpace(s))
				}
			case map[string]any:
				u := firstNonEmptyStr(strAny(s["url"]), strAny(s["image_url"]), strAny(s["video_url"]), strAny(s["audio_url"]), strAny(s["file_key"]))
				if u != "" {
					out = append(out, u)
				}
			}
		}
		return out
	}
	return nil
}

func checkRefRange(lo, hi, n int, label string) error {
	if n == 0 {
		return nil
	}
	if lo <= 0 {
		lo = 1
	}
	if hi <= 0 {
		hi = 100
	}
	if n < lo || n > hi {
		return &MioraParamError{fmt.Sprintf("%s数量必须在 %d 到 %d 个之间（当前 %d）", label, lo, hi, n)}
	}
	return nil
}

func containsInt(list []int, v int) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func videoResolutionFromSize(sz string) string {
	low := strings.ToLower(strings.TrimSpace(sz))
	if strings.HasSuffix(low, "p") || strings.HasSuffix(low, "k") {
		return strings.ToUpper(low)
	}
	_, h, ok := parseSizeWH(low)
	if !ok {
		return ""
	}
	switch {
	case h >= 2000:
		return "2K"
	case h >= 1000:
		return "1080P"
	case h >= 700:
		return "720P"
	case h >= 450:
		return "480P"
	}
	return ""
}

func aspectFromSizeStr(s string) string {
	w, h, ok := parseSizeWH(s)
	if !ok || w <= 0 || h <= 0 {
		return ""
	}
	switch {
	case w == h:
		return "1:1"
	case w*9 == h*16:
		return "16:9"
	case w*16 == h*9:
		return "9:16"
	case w > h:
		return "16:9"
	default:
		return "9:16"
	}
}

// ---------------- 媒体输入解码、嗅探与上传 ----------------

// sniffMioraMedia 魔数嗅探媒体真实格式与 MIME（不信客户端声明的 Content-Type）。
func sniffMioraMedia(data []byte) (format, mime string) {
	if len(data) == 0 {
		return "", ""
	}
	if len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n" {
		return "png", "image/png"
	}
	if len(data) >= 3 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF {
		return "jpeg", "image/jpeg"
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "webp", "image/webp"
	}
	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		brand := string(data[8:12])
		if strings.HasPrefix(brand, "qt") {
			return "mov", "video/quicktime"
		}
		return "mp4", "video/mp4"
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WAVE" {
		return "wav", "audio/wav"
	}
	if len(data) >= 3 && string(data[:3]) == "ID3" {
		return "mp3", "audio/mpeg"
	}
	if len(data) >= 4 && data[0] == 0xFF && (data[1]&0xE0) == 0xE0 {
		ver := (data[1] >> 3) & 0x03
		layer := (data[1] >> 1) & 0x03
		brIdx := (data[2] >> 4) & 0x0F
		srIdx := (data[2] >> 2) & 0x03
		if ver != 0x01 && layer == 0x01 && brIdx != 0 && brIdx != 0x0F && srIdx != 0x03 {
			return "mp3", "audio/mpeg"
		}
	}
	return "", ""
}

func mioraAllowedFormatsForKind(kind string) map[string]bool {
	switch kind {
	case "image":
		return map[string]bool{"png": true, "jpeg": true, "webp": true}
	case "video":
		return map[string]bool{"mp4": true, "mov": true}
	case "audio":
		return map[string]bool{"mp3": true, "wav": true}
	}
	return nil
}

func mioraMaxBytesForKind(kind string) int64 {
	switch kind {
	case "image":
		return mioraMaxVideoImgBytes
	case "video":
		return mioraMaxVideoVidBytes
	case "audio":
		return mioraMaxVideoAudBytes
	}
	return mioraDefaultUploadMaxImg
}

func mioraFormatKeyForField(field string) []string {
	switch field {
	case "first_frame":
		return []string{"firstFrameImage"}
	case "last_frame":
		return []string{"lastFrameImage"}
	case "reference_images":
		return []string{"referenceImage", "referenceImages"}
	case "reference_videos":
		return []string{"referenceVideo", "referenceVideos"}
	case "reference_audios":
		return []string{"referenceAudio", "referenceAudios"}
	}
	return nil
}

// MioraUploadMedia 解析一个参考媒体（data URL / http(s) URL / 已上传 file_key），上传到 miora 拿 file_key。
// formatKey 用于 inputFileFormats 约束匹配（传 "" 时取 kind 对应默认键）。
func (c *Client) MioraUploadMedia(ctx context.Context, a *auth.Auth, s *MioraModelSpec, field, kind, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", &MioraParamError{"参考素材为空"}
	}
	// 已上传 file_key 直用
	if strings.HasPrefix(ref, "fk_") && !strings.Contains(ref, "://") && !strings.Contains(ref, ",") {
		return ref, nil
	}
	maxBytes := mioraMaxBytesForKind(kind)
	if s != nil && kind == "image" && s.RefImageMaxBytes > 0 && s.RefImageMaxBytes < maxBytes {
		maxBytes = s.RefImageMaxBytes
	}
	var data []byte
	var err error
	if strings.HasPrefix(strings.ToLower(ref), "data:") {
		data, err = decodeMioraDataURI(ref, maxBytes)
	} else if strings.HasPrefix(strings.ToLower(ref), "http://") || strings.HasPrefix(strings.ToLower(ref), "https://") {
		data, err = downloadMioraRefURL(ctx, ref, maxBytes)
	} else {
		// 兼容裸 base64（无 data: 前缀）
		compact := strings.Join(strings.Fields(ref), "")
		if b, berr := base64.StdEncoding.DecodeString(compact); berr == nil && len(b) > 0 && int64(len(b)) <= maxBytes {
			data = b
		} else {
			return "", &MioraParamError{"参考素材必须是 data URL、http(s) URL 或 file_key"}
		}
	}
	if err != nil {
		return "", err
	}
	if len(data) == 0 {
		return "", &MioraParamError{"参考素材内容为空"}
	}
	fmtID, mime := sniffMioraMedia(data)
	if fmtID == "" {
		return "", &MioraParamError{"参考素材格式不受支持（仅支持 PNG/JPEG/WebP 图片、MP4/MOV 视频、MP3/WAV 音频，按文件魔数判定）"}
	}
	if !mioraAllowedFormatsForKind(kind)[fmtID] {
		return "", &MioraParamError{fmt.Sprintf("素材格式 %s 与该字段要求的类型 %s 不匹配", mime, kind)}
	}
	if s != nil && len(s.AllowedFormats) > 0 {
		for _, fk := range mioraFormatKeyForField(field) {
			if list, ok := s.AllowedFormats[fk]; ok && len(list) > 0 {
				okFmt := false
				for _, f := range list {
					nf := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(f), "."))
					if nf == "jpg" {
						nf = "jpeg"
					}
					if nf == fmtID {
						okFmt = true
						break
					}
				}
				if !okFmt {
					return "", &MioraParamError{fmt.Sprintf("模型 %s 的 %s 不支持格式 %s", s.ID, field, fmtID)}
				}
			}
		}
	}

	digest := sha256.Sum256(data)
	uCtx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	dataRaw, _, err := c.mioraDo(uCtx, a, http.MethodPost, mioraUploadsPath, map[string]any{
		"mime_type": mime,
		"bytes":     len(data),
		"sha256":    hex.EncodeToString(digest[:]),
	}, nil, true)
	if err != nil {
		return "", fmt.Errorf("miora 上传初始化失败: %w", err)
	}
	var reply struct {
		FileKey string `json:"file_key"`
		Reused  bool   `json:"reused"`
		Upload  *struct {
			URL     string            `json:"url"`
			Method  string            `json:"method"`
			Headers map[string]string `json:"headers"`
		} `json:"upload"`
	}
	if err := json.Unmarshal(dataRaw, &reply); err != nil || reply.FileKey == "" {
		return "", errors.New("miora 上传响应缺少 file_key")
	}
	if reply.Reused {
		return reply.FileKey, nil
	}
	if reply.Upload == nil || strings.TrimSpace(reply.Upload.URL) == "" {
		return "", errors.New("miora 上传响应缺少 upload.url")
	}
	if err := c.mioraPutBytes(uCtx, a, reply.Upload.URL, reply.Upload.Method, reply.Upload.Headers, data); err != nil {
		return "", err
	}
	return reply.FileKey, nil
}

func decodeMioraDataURI(ref string, maxBytes int64) ([]byte, error) {
	head, body, ok := strings.Cut(ref, ",")
	if !ok || !strings.Contains(strings.ToLower(head), ";base64") {
		return nil, &MioraParamError{"data URI 必须使用 base64 编码"}
	}
	if int64(len(body)) > maxBytes*2+64 {
		return nil, &MioraParamError{fmt.Sprintf("参考素材超过大小上限（%d 字节）", maxBytes)}
	}
	compact := strings.Join(strings.Fields(body), "")
	data, err := base64.StdEncoding.DecodeString(compact)
	if err != nil {
		return nil, &MioraParamError{"data URI base64 解码失败"}
	}
	if int64(len(data)) > maxBytes {
		return nil, &MioraParamError{fmt.Sprintf("参考素材超过大小上限（%d 字节）", maxBytes)}
	}
	return data, nil
}

// downloadMioraRefURL 安全下载参考媒体 URL：
//   - 只允许 http/https，拒绝 userinfo；
//   - DNS 解析全部 IP 并逐个校验为公网单播（拒绝回环/私网/链路本地/CGNAT/元数据/组播），DialContext 固定拨已验证 IP 防 DNS rebinding；
//   - 手动处理最多 2 次重定向，每跳重新走完整校验；
//   - 字节上限严格 LimitReader（超限报错不截断），总超时 60s。
func downloadMioraRefURL(ctx context.Context, rawURL string, maxBytes int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	current := strings.TrimSpace(rawURL)
	for hop := 0; hop <= 2; hop++ {
		u, err := url.Parse(current)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
			return nil, &MioraParamError{"参考素材 URL 无效（仅支持无登录信息的 http/https 地址）"}
		}
		ips, err := resolvePublicIPs(ctx, u.Hostname())
		if err != nil {
			return nil, &MioraParamError{"参考素材 URL 主机地址不合法或不可解析"}
		}
		pinned := ips[0].String()
		port := u.Port()
		if port == "" {
			if u.Scheme == "https" {
				port = "443"
			} else {
				port = "80"
			}
		}
		dialAddr := net.JoinHostPort(pinned, port)
		dialer := &net.Dialer{Timeout: 10 * time.Second}
		tr := &http.Transport{
			DisableCompression: true,
			DialContext: func(dctx context.Context, network, _ string) (net.Conn, error) {
				return dialer.DialContext(dctx, network, dialAddr)
			},
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 20 * time.Second,
		}
		hc := &http.Client{
			Transport:     tr,
			Timeout:       60 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, current, nil)
		if err != nil {
			tr.CloseIdleConnections()
			return nil, err
		}
		resp, err := hc.Do(req)
		if err != nil {
			tr.CloseIdleConnections()
			return nil, fmt.Errorf("下载参考素材失败：%w", err)
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			loc := resp.Header.Get("Location")
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			tr.CloseIdleConnections()
			if loc == "" {
				return nil, &MioraParamError{"参考素材重定向缺少 Location"}
			}
			next, rerr := u.Parse(loc)
			if rerr != nil {
				return nil, &MioraParamError{"参考素材重定向地址无效"}
			}
			current = next.String()
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			tr.CloseIdleConnections()
			return nil, fmt.Errorf("下载参考素材失败（HTTP %d）", resp.StatusCode)
		}
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		resp.Body.Close()
		tr.CloseIdleConnections()
		if rerr != nil {
			return nil, fmt.Errorf("读取参考素材失败：%w", rerr)
		}
		if int64(len(raw)) > maxBytes {
			return nil, &MioraParamError{fmt.Sprintf("参考素材超过大小上限（%d 字节）", maxBytes)}
		}
		return raw, nil
	}
	return nil, &MioraParamError{"参考素材重定向次数过多（上限 2 次）"}
}

func resolvePublicIPs(ctx context.Context, host string) ([]netip.Addr, error) {
	var addrs []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{ip}
	} else {
		r := &net.Resolver{}
		ips, err := r.LookupIP(ctx, "ip", host)
		if err != nil || len(ips) == 0 {
			return nil, errors.New("DNS 解析失败")
		}
		for _, ip := range ips {
			if a, ok := netip.AddrFromSlice(ip); ok {
				addrs = append(addrs, a.Unmap())
			}
		}
	}
	cgnat := netip.MustParsePrefix("100.64.0.0/10")
	for _, a := range addrs {
		a = a.Unmap()
		if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
			a.IsMulticast() || a.IsUnspecified() || cgnat.Contains(a) {
			if mioraAllowPrivateRefDownload && a.IsLoopback() {
				continue
			}
			return nil, errors.New("目标解析到非公网地址")
		}
	}
	return addrs, nil
}

// ---------------- 任务提交 / 批量查询 / 取消 ----------------

// isPreSendWriteErr 判定错误是否为「请求体尚未完整写出到连接」（MioraSubmitTask 判 NoReplay 用）。
func isPreSendWriteErr(err error) bool {
	var ps *preSendWriteError
	return errors.As(err, &ps)
}

// MioraSubmitTask 提交一次 miora 任务。
// 红线：只要解析出 task_id 就视为已提交（Submitted=true 由调用方按返回 MioraTask.TaskID 非空判断）；
// 未拿到 task_id 的 5xx / 超时 / 解析失败属于「结果不确定」，绝不自动重放同一 body。
func (c *Client) MioraSubmitTask(ctx context.Context, a *auth.Auth, capability, model string, params map[string]any, idempotencyKey string) (MioraTask, error) {
	if idempotencyKey == "" {
		idempotencyKey = mioraNewIdempotencyKey("miora")
	}
	body := map[string]any{
		"capability": capability,
		"params":     params,
	}
	if model != "" {
		body["model"] = model
	}
	dataRaw, _, err := c.mioraDo(ctx, a, http.MethodPost, mioraTasksPath, body,
		map[string]string{"Idempotency-Key": idempotencyKey}, true)
	if err != nil {
		var ue *Error
		if errors.As(err, &ue) {
			// 明确的 HTTP/业务拒绝（4xx 与明确的排队/容量拒绝 ErrUpstreamBusy）发生在建任务之前，可换号。
			// 只有 HTTP 5xx（ErrServer）结果不确定（上游可能已接单），绝不重放。
			noReplay := ue.Status >= 500 || ue.Kind == ErrServer
			return MioraTask{}, &MioraTaskFailure{Submitted: false, NoReplay: noReplay, Err: ue}
		}
		// 传输层错误：若请求在 ctx 已取消前根本没连上（dial / DNS 失败）可安全换号；其余超时/断流不重放。
		if isPreSendWriteErr(err) && ctx.Err() == nil {
			return MioraTask{}, &MioraTaskFailure{Submitted: false, NoReplay: false, Err: err}
		}
		return MioraTask{}, &MioraTaskFailure{Submitted: false, NoReplay: true,
			Err: fmt.Errorf("miora 提交响应未确认（网络中断或超时）: %w", err)}
	}
	task, perr := ParseMioraTask(dataRaw)
	if perr != nil || task.TaskID == "" {
		return MioraTask{}, &MioraTaskFailure{Submitted: false, NoReplay: true,
			Err: errors.New("miora 提交响应缺少 task_id 或无法解析（可能已受理，不重放）")}
	}
	// 提交响应已带终态（同步模型常见）：直接返回，调用方绝不进 batch-get
	return task, nil
}

// MioraBatchGet 批量查询任务：POST /miora/v1/tasks/batch-get {"task_ids":[...]}。
func (c *Client) MioraBatchGet(ctx context.Context, a *auth.Auth, taskIDs []string) (map[string]MioraTask, error) {
	dataRaw, _, err := c.mioraDo(ctx, a, http.MethodPost, mioraBatchGetPath, map[string]any{"task_ids": taskIDs}, nil, true)
	if err != nil {
		return nil, err
	}
	// data 正常是 {"tasks":[...]}，兼容 data 直接是数组
	var wrapper struct {
		Tasks []json.RawMessage `json:"tasks"`
	}
	out := map[string]MioraTask{}
	if err := json.Unmarshal(dataRaw, &wrapper); err == nil && wrapper.Tasks != nil {
		for _, raw := range wrapper.Tasks {
			t, perr := ParseMioraTask(raw)
			if perr == nil && t.TaskID != "" {
				out[t.TaskID] = t
			}
		}
		return out, nil
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(dataRaw, &arr); err == nil {
		for _, raw := range arr {
			t, perr := ParseMioraTask(raw)
			if perr == nil && t.TaskID != "" {
				out[t.TaskID] = t
			}
		}
		return out, nil
	}
	return nil, errors.New("miora batch-get 响应缺少 tasks 列表")
}

// MioraCancelTask 尽力取消任务（独立 5s 超时，不继承可能已取消的 ctx）。失败写脱敏日志不静默吞掉。
func (c *Client) MioraCancelTask(a *auth.Auth, taskID string) error {
	if c == nil || a == nil || strings.TrimSpace(taskID) == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	path := mioraTasksPath + "/" + url.PathEscape(taskID) + "/cancel"
	_, _, err := c.mioraDo(ctx, a, http.MethodPost, path, map[string]any{}, nil, true)
	if err != nil {
		uid := a.UID
		if len(uid) > 8 {
			uid = uid[:8]
		}
		log.Printf("WARN: miora cancel task=%s uid=%s 取消请求未确认成功（任务仍可能继续计费）: %v", taskID, uid, err)
	}
	return err
}

// cancelAndReconcile 取消任务并做一次独立 5s 的最终 batch-get 对账：
// 防止「取消前一毫秒刚好出片成功」的任务在网关账本里记成 0 扣费。返回最终看到的任务状态。
func (c *Client) cancelAndReconcile(a *auth.Auth, taskID string, last MioraTask) MioraTask {
	_ = c.MioraCancelTask(a, taskID)
	rctx, rcancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer rcancel()
	got, err := c.MioraBatchGet(rctx, a, []string{taskID})
	if err == nil {
		if fin, ok := got[taskID]; ok {
			if fin.TaskID == "" {
				fin.TaskID = taskID
			}
			return fin
		}
	}
	return last
}

// sleepMioraPoll 可中断睡眠（尊重 ctx 取消，测试可替换为只记录不真睡）。
var sleepMioraPoll = func(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// mioraPollTransientError 判断查询失败是否可在同账号原地重查。
// 仅传输层、5xx、429/408、软限流/排队；其它 4xx、401、内容/模型拒绝均非瞬时。
func mioraPollTransientError(err error) bool {
	var ue *Error
	if !errors.As(err, &ue) {
		return true
	}
	if ue.Kind == ErrSessionDead || ue.Status == http.StatusUnauthorized {
		return false
	}
	if (ue.Status >= 400 && ue.Status < 500 && ue.Status != http.StatusTooManyRequests && ue.Status != http.StatusRequestTimeout &&
		ue.Kind != ErrSoftRate && ue.Kind != ErrUpstreamBusy) || ue.Kind == ErrContentBlocked || ue.Kind == ErrModelMissing {
		return false
	}
	return true
}

// MioraPollTask 用提交任务的同一账号轮询任务到终态（按 next_poll_after_ms 动态 sleep）。
// submitSnapshot 非 nil 且已是终态时直接返回（batch-get 调用 0 次）。
// timeout 为从调用起的总轮询超时；超时或 ctx 取消时尽力 cancel 止损。
// batch-get 瞬时失败（网络/5xx/429）有界容忍连续 5 次，避免一次抖动丢掉已扣费任务。
func (c *Client) MioraPollTask(ctx context.Context, a *auth.Auth, taskID string, submitSnapshot *MioraTask, timeout time.Duration) (MioraTask, error) {
	if submitSnapshot != nil && submitSnapshot.TaskID == taskID && submitSnapshot.Done() {
		return *submitSnapshot, nil // 真机红线：终态直接消费提交响应，batch-get 次数必须为 0（唯一短路实现）
	}
	if timeout <= 0 {
		timeout = MioraVideoTimeoutDefault
	}
	// 若外层 ctx 已带更早的截止时间（RunMioraImage 的单次总预算），以更早者为准
	pollTimeout := timeout
	if dl, ok := ctx.Deadline(); ok {
		if rem := time.Until(dl); rem < pollTimeout {
			pollTimeout = rem
		}
	}
	pollCtx, cancel := context.WithTimeout(ctx, pollTimeout)
	defer cancel()

	last := MioraTask{TaskID: taskID, Status: "running", NextPollAfterMs: 2000}
	if submitSnapshot != nil {
		last = *submitSnapshot
	}
	deadline := time.Now().Add(timeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	failCount := 0
	reauthTried := false
	for {
		delay := last.NextPollDelay()
		if rem := time.Until(deadline); rem < delay {
			delay = rem
		}
		if delay > 0 {
			if err := sleepMioraPoll(pollCtx, delay); err != nil {
				last = c.cancelAndReconcile(a, taskID, last)
				if last.Succeeded() {
					return last, nil
				}
				return last, &MioraTaskFailure{TaskID: taskID, Submitted: true,
					Credit: last.ActualCredit, HasCredit: last.HasCredit,
					Err: fmt.Errorf("等待 miora 任务超时或已尝试请求取消: %w", err)}
			}
		}
		got, err := c.MioraBatchGet(pollCtx, a, []string{taskID})
		if err != nil {
			if pollCtx.Err() != nil || time.Now().After(deadline) {
				last = c.cancelAndReconcile(a, taskID, last)
				if last.Succeeded() {
					return last, nil
				}
				cause := err
				if ctxErr := pollCtx.Err(); ctxErr != nil {
					cause = ctxErr
				}
				return last, &MioraTaskFailure{TaskID: taskID, Submitted: true,
					Credit: last.ActualCredit, HasCredit: last.HasCredit,
					Err: fmt.Errorf("miora 轮询超时或查询失败: %w", cause)}
			}
			// 非超时查询失败按错误性质分流（官方 describeMioraError 处置表 + dsh #586 口径）：
			// 401/会话失效与参数/审核/下线/额度等非瞬时 4xx 不代表「查询抖动」，绝不能在重试后主动 cancel
			// 上游可能正在正常生成且已扣费的任务；只有网络错、5xx、429/408 才走下方瞬时容忍与超时取消。
			var ue *Error
			if errors.As(err, &ue) {
				if ue.Kind == ErrSessionDead || ue.Status == http.StatusUnauthorized {
					if !reauthTried {
						reauthTried = true
						// AT 被上游提前作废时往往 ExpiresAt 未到期，必须用强制刷新（非 NeedsRefresh 门控）换票；
						// 刷新瞬时失败但原 AT 非空仍可带当前最新 AT 原地再查一次。
						if rerr := c.RefreshToken(a); rerr == nil || a.AccessTokenValue() != "" {
							failCount = 0
							last.NextPollAfterMs = 500
							continue
						}
					}
					return last, &MioraTaskFailure{TaskID: taskID, Submitted: true,
						Credit: last.ActualCredit, HasCredit: last.HasCredit,
						Err: fmt.Errorf("miora 轮询鉴权失败，保留上游在跑任务未取消: %w", err)}
				}
				// 非瞬时 4xx 排除包装成 HTTP 400 的软限流/排队（ErrSoftRate/ErrUpstreamBusy：如 400+code:6021），
				// 它们属于瞬时容量抖动必须走下方有界退避重查；ErrBadParams 只在真 HTTP 4xx 下判非瞬时
				// （避免 200 信封 code=10001 这类通用业务错误被当永久参数错误放弃在跑任务）。
				if (ue.Status >= 400 && ue.Status < 500 && ue.Status != http.StatusTooManyRequests && ue.Status != http.StatusRequestTimeout &&
					ue.Kind != ErrSoftRate && ue.Kind != ErrUpstreamBusy) || ue.Kind == ErrContentBlocked || ue.Kind == ErrModelMissing {
					return last, &MioraTaskFailure{TaskID: taskID, Submitted: true,
						Credit: last.ActualCredit, HasCredit: last.HasCredit,
						Err: fmt.Errorf("miora 任务查询返回非瞬时拒绝，保留上游在跑任务未取消: %w", err)}
				}
			}
			failCount++
			if failCount > mioraMaxBatchPollErrors {
				last = c.cancelAndReconcile(a, taskID, last)
				if last.Succeeded() {
					return last, nil
				}
				return last, &MioraTaskFailure{TaskID: taskID, Submitted: true,
					Credit: last.ActualCredit, HasCredit: last.HasCredit,
					Err: fmt.Errorf("连续 %d 次查询任务失败，已尝试请求取消任务: %w", failCount, err)}
			}
			// 瞬时抖动继续按退避间隔重查
			last.NextPollAfterMs = int((time.Duration(last.NextPollDelay()) * time.Duration(1+failCount)).Milliseconds())
			continue
		}
		failCount = 0
		next, ok := got[taskID]
		if !ok {
			last.NextPollAfterMs = 2000
		} else {
			last = next
			if last.TaskID == "" {
				last.TaskID = taskID
			}
			if last.NextPollAfterMs <= 0 {
				last.NextPollAfterMs = 2000
			}
		}
		if last.Done() {
			return last, nil
		}
		if time.Now().After(deadline) {
			last = c.cancelAndReconcile(a, taskID, last)
			if last.Succeeded() {
				return last, nil
			}
			return last, &MioraTaskFailure{TaskID: taskID, Submitted: true,
				Credit: last.ActualCredit, HasCredit: last.HasCredit,
				Err: fmt.Errorf("miora 任务超过 %s 未完成，已尝试请求取消", timeout)}
		}
	}
}
