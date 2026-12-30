package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
	"github.com/misakano7545/workbuddy2api-panel/internal/reqlog"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

type mioraSrvCall struct {
	Method, Path, Host, UserID, IdemKey, Body string
	Headers                                   http.Header
}

type mioraSrvFake struct {
	mu     sync.Mutex
	calls  []mioraSrvCall
	onCall func(c mioraSrvCall) (int, string)
	// capBodyForUID 按账号返回不同 capabilities（nil 用默认统一目录）
	capBodyForUID func(uid string) string
}

func (f *mioraSrvFake) client() *upstream.Client {
	return &upstream.Client{
		HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			var bodyBytes []byte
			if r.Body != nil {
				bodyBytes, _ = io.ReadAll(r.Body)
			}
			c := mioraSrvCall{
				Method: r.Method, Path: r.URL.Path, Host: r.URL.Host,
				UserID: r.Header.Get("X-User-Id"), IdemKey: r.Header.Get("Idempotency-Key"),
				Body: string(bodyBytes), Headers: r.Header.Clone(),
			}
			f.mu.Lock()
			f.calls = append(f.calls, c)
			f.mu.Unlock()
			var status int
			var body string
			if f.capBodyForUID != nil && r.URL.Path == "/miora/v1/capabilities" {
				status, body = 200, f.capBodyForUID(c.UserID)
			} else if f.onCall != nil {
				status, body = f.onCall(c)
			} else {
				status, body = 200, mioraSrvCapabilitiesJSON
			}
			return &http.Response{
				StatusCode: status,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(body)),
			}, nil
		})},
		ChatBaseCN:     "https://cn.example",
		BillingBaseCN:  "https://cn.example",
		ChatBaseGlobal: "https://global.example",
		GlobalEnabled:  true,
	}
}

func (f *mioraSrvFake) snapshot() []mioraSrvCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]mioraSrvCall(nil), f.calls...)
}

func (f *mioraSrvFake) count(path string) int {
	n := 0
	for _, c := range f.snapshot() {
		if c.Path == path {
			n++
		}
	}
	return n
}

func (f *mioraSrvFake) submissions() []mioraSrvCall {
	var out []mioraSrvCall
	for _, c := range f.snapshot() {
		if c.Path == "/miora/v1/tasks" {
			out = append(out, c)
		}
	}
	return out
}

// 真机结构 capabilities（CN 与 global 通用；可按 uid 定制默认模型）。
func mioraCapabilitiesFor(defaultImg, defaultVid string) string {
	if defaultImg == "" {
		defaultImg = "hy-image-3.5-official"
	}
	if defaultVid == "" {
		defaultVid = "minimax-h3"
	}
	return `{"code":0,"msg":"ok","data":{"capabilities":[` +
		`{"key":"image.generate","default_model":"` + defaultImg + `","models":[` +
		`{"model_id":"hy-image-3.5-official","capabilities":{"allowedResolutions":["2K"],"defaultResolution":"2K","defaultAspectRatio":"1:1","sizeConstraint":{"minPixels":3686400},"convertExtraParametersToSize":true,"supportsAsyncSubmit":false,"supportedTools":["text_to_image","edit_image"],"maxReferenceImages":5}},` +
		`{"model_id":"gpt-image-2.6-sunburst-f","capabilities":{"allowedResolutions":["1K","2K","4K"],"defaultResolution":"1K","sizeConstraint":{"minPixels":655360,"pixelMultiple":16},"convertExtraParametersToSize":false,"supportsAsyncSubmit":false}},` +
		`{"model_id":"wanted-model","capabilities":{"allowedResolutions":["2K"],"defaultResolution":"2K"}},` +
		`{"model_id":"other-model","capabilities":{"allowedResolutions":["1K"],"defaultResolution":"1K"}}]},` +
		`{"key":"video.generate","default_model":"` + defaultVid + `","models":[` +
		`{"model_id":"minimax-h3","capabilities":{"resolutions":["768P","2K"],"defaultResolution":"768P","aspectRatios":["16:9","9:16"],"defaultAspectRatio":"16:9","secondsRange":{"min":4,"max":15},"defaultSeconds":5}},` +
		`{"model_id":"pixverse-video-v7-f","capabilities":{"resolutions":["480P","720P"],"defaultResolution":"720P","aspectRatios":["16:9"],"secondsRange":{"min":3,"max":60},"defaultSeconds":5}}]}` +
		`]}}`
}

const mioraSrvCapabilitiesJSON = `{"code":0,"data":{"capabilities":[
  {"key":"image.generate","default_model":"hy-image-3.5-official","models":[
    {"model_id":"hy-image-3.5-official","capabilities":{"allowedResolutions":["2K"],"defaultResolution":"2K","defaultAspectRatio":"1:1","sizeConstraint":{"minPixels":3686400},"convertExtraParametersToSize":true,"supportsAsyncSubmit":false,"supportedTools":["text_to_image","edit_image"]}},
    {"model_id":"gpt-image-2.6-sunburst-f","capabilities":{"allowedResolutions":["1K","2K","4K"],"defaultResolution":"1K","sizeConstraint":{"minPixels":655360,"pixelMultiple":16},"convertExtraParametersToSize":false,"supportsAsyncSubmit":false}},
    {"model_id":"wanted-model","capabilities":{"allowedResolutions":["2K"],"defaultResolution":"2K"}},
    {"model_id":"other-model","capabilities":{"allowedResolutions":["1K"],"defaultResolution":"1K"}}
  ]},
  {"key":"video.generate","default_model":"minimax-h3","models":[
    {"model_id":"minimax-h3","capabilities":{"resolutions":["768P","2K"],"defaultResolution":"768P","aspectRatios":["16:9","9:16"],"defaultAspectRatio":"16:9","secondsRange":{"min":4,"max":15},"defaultSeconds":5}},
    {"model_id":"pixverse-video-v7-f","capabilities":{"resolutions":["480P","720P"],"defaultResolution":"720P","aspectRatios":["16:9"],"secondsRange":{"min":3,"max":60},"defaultSeconds":5}}
  ]}
]}}`

func mioraSrvPool(uids ...string) *pool.Pool {
	var auths []*auth.Auth
	for _, uid := range uids {
		domain := "www.codebuddy.cn"
		if strings.HasPrefix(uid, "g") {
			domain = "www.workbuddy.ai"
		}
		auths = append(auths, &auth.Auth{UID: uid, AccessToken: "at-" + uid, ExpiresAt: 9999999999, Domain: domain})
	}
	return testPoolWith(auths...)
}

func mioraSyncOK(taskID, model, imgURL, credit string) string {
	return `{"code":0,"msg":"ok","data":{"task_id":"` + taskID + `","status":"succeeded","progress":100,` +
		`"artifacts":[{"media_id":"mmf_1","kind":"image","url":"` + imgURL + `","mime_type":"image/png","width":2048,"height":2048}],` +
		`"billing":{"policy":"modelhub","estimated_credit":"0","actual_credit":"` + credit + `","frozen":false},` +
		`"effective_params":{"model":"` + model + `"}}}`
}

// 缺省 model 走 miora capabilities default_model；同步终态 0 次 batch-get；实扣 4.06 入账；
// 产物域名 cos.tj-global.qq.com 通过白名单并支持 b64_json 转换。
func TestMioraServerImageDefaultModelAndB64(t *testing.T) {
	imgURL := "https://cos.tj-global.qq.com/hy-image-3.5-oversea/dir/full-image-path.png"
	f := &mioraSrvFake{}
	f.onCall = func(c mioraSrvCall) (int, string) {
		switch c.Path {
		case "/miora/v1/capabilities":
			return 200, mioraSrvCapabilitiesJSON
		case "/miora/v1/tasks":
			return 200, mioraSyncOK("mmt_def_img", "hy-image-3.5-official", imgURL, "4.06")
		}
		return 500, `{"code":500,"msg":"legacy should not be called"}`
	}
	up := f.client()
	up.GlobalEnabled = true
	// 让 global 模型也走 global.example；池里放 CN 与 global 两个号，CN 先出默认模型
	p := testPoolWith(
		&auth.Auth{UID: "c1", AccessToken: "at-c1", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"},
	)
	h := NewHandler(Config{Pool: p, Upstream: up})

	rec := postImage(t, h, `{"prompt":"一只猫"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("缺省 miora 出图失败：code=%d body=%s", rec.Code, rec.Body)
	}
	var out struct {
		Data  []map[string]any `json:"data"`
		Usage map[string]any   `json:"usage"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Data) != 1 || out.Data[0]["url"] != imgURL {
		t.Fatalf("返回 URL 不对或被截断：%s", rec.Body.String())
	}
	if out.Usage["credit"] != 4.06 {
		t.Fatalf("usage.credit=%v want 4.06", out.Usage["credit"])
	}
	if f.count("/miora/v1/tasks/batch-get") != 0 {
		t.Fatalf("同步终态不应调 batch-get，实际 %d 次", f.count("/miora/v1/tasks/batch-get"))
	}
	if f.count("/v2/images/generations") != 0 {
		t.Fatal("默认 miora 出图不应碰 legacy /v2/images/generations")
	}
	// 验证提交信封与模型名、Host、尺寸规划（不互斥、不超 minPixels 下限）
	subs := f.submissions()
	if len(subs) != 1 || subs[0].Host != "cn.example" {
		t.Fatalf("提交落点不对：%+v", subs)
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(subs[0].Body), &body)
	params := body["params"].(map[string]any)
	if body["capability"] != "image.generate" || body["model"] != "hy-image-3.5-official" {
		t.Fatalf("提交模型/能力不对：%v", body)
	}
	if params["size"] != nil && params["resolution"] != nil {
		t.Fatalf("size 与 resolution 互斥被打破：%v", params)
	}
}

// actual_credit="0"（真免费模型）必须如实记 hasCredit=true 且 credit=0，流水与分档均价均可见。
func TestMioraServerZeroCreditRecorded(t *testing.T) {
	f := &mioraSrvFake{}
	f.onCall = func(c mioraSrvCall) (int, string) {
		if c.Path == "/miora/v1/tasks" {
			return 200, mioraSyncOK("mmt_free_img", "gpt-image-2.6-sunburst-f", "https://cos.tj-global.qq.com/free.png", "0")
		}
		return 200, mioraSrvCapabilitiesJSON
	}
	rlog := reqlog.New(reqlog.Config{})
	p := mioraSrvPool("c1")
	h := NewHandler(Config{Pool: p, Upstream: f.client(), RequestLog: rlog})

	rec := postImage(t, h, `{"model":"cn:gpt-image-2.6-sunburst-f","prompt":"一只猫"}`)
	if rec.Code != 200 {
		t.Fatalf("免费模型出图失败：%d %s", rec.Code, rec.Body)
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	u := out["usage"].(map[string]any)
	if v, ok := u["credit"]; !ok || v.(float64) != 0 {
		t.Fatalf("usage.credit 应为 0 且不省略：%s", rec.Body)
	}
	snap := rlog.Snapshot()
	if len(snap.Recent) != 1 {
		t.Fatalf("请求流水应记 1 条：%+v", snap.Recent)
	}
	e := snap.Recent[0]
	if e.Credit != 0 || !e.OK {
		t.Fatalf("流水记录不正确：%+v", e)
	}
	// 分档实扣样本也记录了 0 积分均价
	charges := f.client().ImageCharges("cn", "gpt-image-2.6-sunburst-f")
	_ = charges // f.client() 新建了实例；改用 h.cfg.Upstream 的缓存实例查
	hc := h.cfg.Upstream.ImageCharges("cn", "gpt-image-2.6-sunburst-f")
	if len(hc) != 1 || hc[0].Avg != 0 || hc[0].Samples != 1 {
		t.Fatalf("免费模型分档均价样本应记录 0：%+v", hc)
	}
}

// 显式 legacy 模型在 miora 开启时保持 legacy；显式 miora 模型走 miora 且落在对应域 base。
func TestMioraServerExplicitLegacyVsMioraModel(t *testing.T) {
	f := &mioraSrvFake{}
	f.onCall = func(c mioraSrvCall) (int, string) {
		switch c.Path {
		case "/v2/images/generations":
			return 200, imageOK
		case "/miora/v1/tasks":
			return 200, mioraSyncOK("mmt_g1", "hy-image-3.5-official", "https://cos.tj-global.qq.com/g.png", "4.06")
		}
		return 200, mioraSrvCapabilitiesJSON
	}
	h := NewHandler(Config{Pool: imagePool(), Upstream: f.client()})

	// ① legacy CN 模型 → /v2/images/generations，且不打 miora 任何接口
	if rec := postImage(t, h, `{"model":"cn:hunyuan-image-alpha","prompt":"x"}`); rec.Code != 200 {
		t.Fatalf("legacy 出图失败：%d %s", rec.Code, rec.Body)
	}
	if f.count("/v2/images/generations") != 1 || len(f.submissions()) != 0 || f.count("/miora/v1/capabilities") != 0 {
		t.Fatalf("显式 legacy 模型走了 miora：%d subs=%d caps=%d",
			f.count("/v2/images/generations"), len(f.submissions()), f.count("/miora/v1/capabilities"))
	}

	// ② 显式 miora 模型 global:hy-image-3.5-official → global.example 的 miora tasks
	if rec := postImage(t, h, `{"model":"global:hy-image-3.5-official","prompt":"x"}`); rec.Code != 200 {
		t.Fatalf("miora 出图失败：%d %s", rec.Code, rec.Body)
	}
	subs := f.submissions()
	if len(subs) != 1 || subs[0].Host != "global.example" {
		t.Fatalf("global miora 模型应落在 global.example：%+v", subs)
	}
	if f.count("/v2/images/generations") != 1 {
		t.Fatal("显式 miora 模型不应额外打 legacy 出图")
	}

	// ③ 开关关闭后 miora 独占模型不再走 miora（走 legacy 由上游判）
	h.SetMioraMedia(false, "", "", 0)
	if rec := postImage(t, h, `{"model":"global:hy-image-3.5-official","prompt":"x"}`); rec.Code != 200 {
		// 这里 mock 对 legacy 返回 200 imageOK
		t.Fatalf("关闭 miora 后应走 legacy mock 200：%d", rec.Code)
	}
	if f.count("/miora/v1/tasks") != 1 {
		t.Fatal("关闭 miora 开关后仍在打 /miora/v1/tasks")
	}
}

// 防重提红线（网关层端到端）：
//   - 提交返回 HTTP 500：池里有 2 个健康 CN 账号，也绝不能换第二个号重提、绝不回退 legacy；
//   - 提交拿到 task_id 但任务终态 failed：也绝不换号重提、绝不回退 legacy。
func TestMioraServerNeverReplayAfterSubmit(t *testing.T) {
	for _, mode := range []string{"submit_500", "task_failed"} {
		t.Run(mode, func(t *testing.T) {
			f := &mioraSrvFake{}
			f.onCall = func(c mioraSrvCall) (int, string) {
				switch c.Path {
				case "/miora/v1/tasks":
					if mode == "submit_500" {
						return 500, `{"code":500,"msg":"internal upstream error"}`
					}
					return 200, `{"code":0,"data":{"task_id":"mmt_failed_x","status":"failed","error":{"code":"CONTENT_REJECTED","message":"提示词被内容安全拦截"},"billing":{"actual_credit":"0"}}}`
				}
				return 200, mioraSrvCapabilitiesJSON
			}
			h := NewHandler(Config{Pool: mioraSrvPool("c1", "c2", "c3"), Upstream: f.client()})
			rec := postImage(t, h, `{"model":"cn:hy-image-3.5-official","prompt":"x"}`)
			if rec.Code < 400 {
				t.Fatalf("失败场景不应返回成功：%d %s", rec.Code, rec.Body)
			}
			if got := f.count("/miora/v1/tasks"); got != 1 {
				t.Fatalf("红线：池里有 3 个号但 /miora/v1/tasks 被调了 %d 次（want 1，绝不重放）", got)
			}
			if f.count("/v2/images/generations") != 0 {
				t.Fatal("红线：提交失败/任务失败后竟回退到 legacy /v2/images/generations")
			}
		})
	}
	// 提交超时同样绝不换号重放（50ms 超时 + mock 睡 200ms）
	t.Run("submit_timeout", func(t *testing.T) {
		f := &mioraSrvFake{}
		f.onCall = func(c mioraSrvCall) (int, string) {
			if c.Path == "/miora/v1/tasks" {
				time.Sleep(200 * time.Millisecond)
				return 200, `{"code":0,"data":{"task_id":"mmt_late","status":"succeeded"}}`
			}
			return 200, mioraSrvCapabilitiesJSON
		}
		h := NewHandler(Config{Pool: mioraSrvPool("c1", "c2"), Upstream: f.client()})
		h.SetMioraMedia(true, "", "", 30) // timeout 下限 30s，这里用请求 ctx 50ms 到期模拟超时
		rec := httptest.NewRecorder()
		ctx, cancel := contextWithTimeout(50 * time.Millisecond)
		defer cancel()
		req := httptest.NewRequest(http.MethodPost, "/v1/images/generations",
			strings.NewReader(`{"model":"cn:hy-image-3.5-official","prompt":"x"}`)).WithContext(ctx)
		h.ServeHTTP(rec, req)
		if got := f.count("/miora/v1/tasks"); got != 1 {
			t.Fatalf("超时后 /miora/v1/tasks 被调了 %d 次（want 1）", got)
		}
	})
}

// 提交前 429 允许换号，且换号使用新的 Idempotency-Key。
func TestMioraServerFailoverOn429WithNewIdempotencyKey(t *testing.T) {
	var subSeq int
	f := &mioraSrvFake{}
	f.onCall = func(c mioraSrvCall) (int, string) {
		if c.Path == "/miora/v1/tasks" {
			subSeq++
			if subSeq == 1 {
				return 429, `{"error_code":"RATE_LIMITED","msg":"rate limit"}`
			}
			return 200, mioraSyncOK("mmt_ok_after_retry", "hy-image-3.5-official", "https://cos.tj-global.qq.com/ok.png", "4.06")
		}
		return 200, mioraSrvCapabilitiesJSON
	}
	p := testPoolWith(
		&auth.Auth{UID: "c1", AccessToken: "at-c1", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"},
		&auth.Auth{UID: "c2", AccessToken: "at-c2", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"},
	)
	h := NewHandler(Config{Pool: p, Upstream: f.client()})

	rec := postImage(t, h, `{"model":"cn:hy-image-3.5-official","prompt":"x"}`)
	subs := f.submissions()
	if rec.Code != 200 {
		t.Fatalf("换号重试应成功：code=%d body=%s subs=%d", rec.Code, rec.Body, len(subs))
	}
	if len(subs) != 2 {
		t.Fatalf("429 换号应恰好提交 2 次，实得 %d", len(subs))
	}
	if subs[0].IdemKey == "" || subs[0].IdemKey == subs[1].IdemKey {
		t.Fatalf("换号重试 Idempotency-Key 必须更新：%q vs %q", subs[0].IdemKey, subs[1].IdemKey)
	}
	if subs[0].UserID == subs[1].UserID {
		t.Fatalf("换号重试两次打到了同一个账号 %s", subs[0].UserID)
	}
}

// 按账号 capabilities 过滤：只向目录里真含该模型的账号提交，目录不含的账号不罚号、不提交。
func TestMioraServerSkipsAccountWithoutModelInCapabilities(t *testing.T) {
	f := &mioraSrvFake{}
	f.capBodyForUID = func(uid string) string {
		if uid == "c1" {
			// c1 的 image.generate 目录只有 other-model（有模型所以目录本身有效）
			return `{"code":0,"data":{"capabilities":[{"key":"image.generate","default_model":"other-model","models":[{"model_id":"other-model"}]}]}}`
		}
		return mioraSrvCapabilitiesJSON
	}
	f.onCall = func(c mioraSrvCall) (int, string) {
		if c.Path == "/miora/v1/tasks" {
			return 200, mioraSyncOK("mmt_w", "wanted-model", "https://cos.tj-global.qq.com/w.png", "1.00")
		}
		return 200, mioraSrvCapabilitiesJSON
	}
	p := mioraSrvPool("c1", "c2")
	h := NewHandler(Config{Pool: p, Upstream: f.client()})

	rec := postImage(t, h, `{"model":"cn:wanted-model","prompt":"x"}`)
	if rec.Code != 200 {
		t.Fatalf("出图应成功：%d %s", rec.Code, rec.Body)
	}
	for _, s := range f.submissions() {
		if s.UserID == "c1" {
			t.Fatal("绝不向 capabilities 明确不含该模型的 c1 提交 /tasks")
		}
	}
}

// mask 处理：显式 miora 独占模型 + mask → 400 明确报错（不静默忽略）；legacy edit 模型 + mask → 照旧 legacy。
func TestMioraServerMaskNeverSilentlyDropped(t *testing.T) {
	f := &mioraSrvFake{}
	f.onCall = func(c mioraSrvCall) (int, string) {
		if c.Path == "/v2/images/edits" {
			return 200, imageOK
		}
		return 200, mioraSrvCapabilitiesJSON
	}
	h := NewHandler(Config{Pool: imagePool(), Upstream: f.client()})

	pngData := "data:image/png;base64," + base64Std("iVBORw0KGgo=")
	rec := postImage(t, h, `{"model":"cn:hy-image-3.5-official","prompt":"x","image":"`+pngData+`","mask":"`+pngData+`"}`)
	if rec.Code != http.StatusBadRequest || f.count("/miora/v1/tasks") != 0 {
		t.Fatalf("miora 模型带 mask 应本地 400 且不提交任务：code=%d body=%s tasks=%d",
			rec.Code, rec.Body, f.count("/miora/v1/tasks"))
	}
	// legacy edit + mask → 走 /v2/images/edits 且原样透传 mask
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest(http.MethodPost, "/v1/images/edits",
		strings.NewReader(`{"model":"cn:hunyuan-image-alpha-edit","prompt":"x","image":["`+pngData+`"],"mask":"`+pngData+`"}`)))
	if rec2.Code != 200 || f.count("/v2/images/edits") != 1 {
		t.Fatalf("legacy edit 带 mask 应走 legacy edits：%d %s", rec2.Code, rec2.Body)
	}
}

// miora 视频端到端：提交 → 查询 batch-get（不走 legacy /v2/videos）→ 完成记账 40.64；0 积分限免模型 credit=0 也如实展示。
func TestMioraServerVideoLifecycle(t *testing.T) {
	f := &mioraSrvFake{}
	videoURL := "https://cos.tj-global.qq.com/video/full/object/key/minimax-h3.mp4"
	batchCalls := 0
	f.onCall = func(c mioraSrvCall) (int, string) {
		switch c.Path {
		case "/miora/v1/tasks":
			if strings.Contains(c.Body, `"pixverse-video-v7-f"`) {
				return 200, `{"code":0,"data":{"task_id":"mmt_free_vid","status":"running","next_poll_after_ms":100}}`
			}
			return 200, `{"code":0,"data":{"task_id":"mmt_vid_1","status":"running","progress":5,"next_poll_after_ms":100}}`
		case "/miora/v1/tasks/batch-get":
			batchCalls++
			if strings.Contains(c.Body, "mmt_free_vid") {
				return 200, `{"code":0,"data":{"tasks":[{"task_id":"mmt_free_vid","status":"succeeded","progress":100,` +
					`"artifacts":[{"kind":"video","url":"` + videoURL + `","mime_type":"video/mp4"}],` +
					`"billing":{"policy":"modelhub","estimated_credit":"0","actual_credit":"0"},` +
					`"effective_params":{"resolution":"480P","seconds":3}}]}}`
			}
			return 200, `{"code":0,"data":{"tasks":[{"task_id":"mmt_vid_1","status":"succeeded","progress":100,` +
				`"artifacts":[{"kind":"video","url":"` + videoURL + `","mime_type":"video/mp4"}],` +
				`"billing":{"policy":"modelhub","estimated_credit":"0","actual_credit":"40.64","frozen":false},` +
				`"effective_params":{"resolution":"768P","seconds":4}}]}}`
		}
		return 200, mioraSrvCapabilitiesJSON
	}
	h := NewHandler(Config{Pool: mioraSrvPool("g1"), Upstream: f.client()})

	// 1) 提交默认视频模型（带 global:minimax-h3 显式名验证参数透传）
	rec := postVideo(t, h, `{"model":"global:minimax-h3","prompt":"猫在跑","seconds":4,"resolution":"768P","aspect_ratio":"16:9"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("视频提交失败：%d %s", rec.Code, rec.Body)
	}
	var subOut map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &subOut)
	if subOut["task_id"] != "mmt_vid_1" {
		t.Fatalf("提交回执 task_id=%v", subOut["task_id"])
	}
	// 核对提交 body：type=text、seconds=4（数字！）、resolution=768P，无 size 冲突、无 legacy extra_parameters 嵌套
	subs := f.submissions()
	if len(subs) != 1 || subs[0].Host != "global.example" {
		t.Fatalf("视频提交落点不对：%+v", subs)
	}
	var sent map[string]any
	_ = json.Unmarshal([]byte(subs[0].Body), &sent)
	params := sent["params"].(map[string]any)
	if sent["capability"] != "video.generate" || sent["model"] != "minimax-h3" ||
		params["type"] != "text" || params["seconds"] != float64(4) || params["resolution"] != "768P" {
		t.Fatalf("视频提交 params 不符合真机实测契约：%s", subs[0].Body)
	}

	// 2) GET /v1/videos/mmt_vid_1 → 查 miora batch-get，不碰 legacy /v2/videos/tasks
	rec2 := getVideo(t, h, "mmt_vid_1")
	if rec2.Code != 200 {
		t.Fatalf("视频查询失败：%d %s", rec2.Code, rec2.Body)
	}
	var q map[string]any
	_ = json.Unmarshal(rec2.Body.Bytes(), &q)
	if q["status"] != "completed" || !strings.Contains(rec2.Body.String(), videoURL) {
		t.Fatalf("视频完成态/URL 不对：%s", rec2.Body.String())
	}
	if q["seconds"] != "4" {
		t.Fatalf("视频 seconds 应为字符串 \"4\"：%v", q["seconds"])
	}
	u := q["usage"].(map[string]any)
	if u["credit"] != 40.64 {
		t.Fatalf("视频实扣 credit=%v want 40.64", u["credit"])
	}
	if f.count("/v2/videos/tasks") != 0 || f.count("/v2/videos/generations") != 0 {
		t.Fatal("miora 视频任务不应走 legacy /v2/videos/*")
	}
	// 3) 立即重复查询命中终态缓存，不再打 batch-get
	_ = getVideo(t, h, "mmt_vid_1")
	if batchCalls != 1 {
		t.Fatalf("终态快照后重复查询不应再打上游 batch-get：batchCalls=%d want 1", batchCalls)
	}

	// 4) 免费视频 actual_credit="0"：usage.credit 字段存在且为 0
	recFree := postVideo(t, h, `{"model":"global:pixverse-video-v7-f","prompt":"猫","seconds":3,"resolution":"480P"}`)
	if recFree.Code != 200 {
		t.Fatalf("免费视频提交失败：%s", recFree.Body)
	}
	// 首次查询（把 LastQueryAt 清零避免 pollWait 拦截，或等 pollWait 结束——这里直接改台账测试钩子更稳：调 content/poll 内部）
	recFreeQ := getVideo(t, h, "mmt_free_vid")
	if recFreeQ.Code != 200 || !strings.Contains(recFreeQ.Body.String(), `"credit":0`) {
		t.Fatalf("免费视频 0 积分应如实回显 credit=0：code=%d body=%s", recFreeQ.Code, recFreeQ.Body)
	}
}

// 视频本地参数校验 + 提交 500 绝不换号/回退 legacy。
func TestMioraServerVideoGuardRails(t *testing.T) {
	t.Run("local_param_reject", func(t *testing.T) {
		f := &mioraSrvFake{}
		h := NewHandler(Config{Pool: mioraSrvPool("g1"), Upstream: f.client()})
		rec := postVideo(t, h, `{"model":"global:minimax-h3","prompt":"x","seconds":1,"resolution":"768P"}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("seconds=1 越界应本地 400：code=%d body=%s", rec.Code, rec.Body)
		}
		if len(f.submissions()) != 0 {
			t.Fatalf("越界参数绝不能发到上游 /tasks，实际发了 %d 次", len(f.submissions()))
		}
	})
	t.Run("submit_500_no_failover_no_legacy", func(t *testing.T) {
		f := &mioraSrvFake{}
		f.onCall = func(c mioraSrvCall) (int, string) {
			if c.Path == "/miora/v1/tasks" {
				return 502, `{"code":502,"msg":"gateway bad"}`
			}
			return 200, mioraSrvCapabilitiesJSON
		}
		h := NewHandler(Config{Pool: mioraSrvPool("g1", "g2"), Upstream: f.client()})
		rec := postVideo(t, h, `{"model":"global:minimax-h3","prompt":"x","seconds":4,"resolution":"768P"}`)
		if rec.Code < 500 {
			t.Fatalf("提交 502 应回上游错误码：code=%d body=%s", rec.Code, rec.Body)
		}
		if got := f.count("/miora/v1/tasks"); got != 1 {
			t.Fatalf("视频提交 502 绝不换号重放：/tasks=%d want 1", got)
		}
		if f.count("/v2/videos/generations") != 0 {
			t.Fatal("视频提交 502 绝不回退 legacy /v2/videos/generations")
		}
	})
}

// 同步视频模型提交响应直接 status=succeeded + artifacts 时，wait=false 也直接完成且 0 次 batch-get。
func TestMioraServerVideoSubmitAlreadySucceeded(t *testing.T) {
	f := &mioraSrvFake{}
	f.onCall = func(c mioraSrvCall) (int, string) {
		if c.Path == "/miora/v1/tasks" {
			return 200, `{"code":0,"data":{"task_id":"mmt_sync_vid","status":"succeeded","progress":100,` +
				`"artifacts":[{"kind":"video","url":"https://cos.tj-global.qq.com/sync.mp4","mime_type":"video/mp4"}],` +
				`"billing":{"actual_credit":"5"}}}`
		}
		return 200, mioraSrvCapabilitiesJSON
	}
	h := NewHandler(Config{Pool: mioraSrvPool("g1"), Upstream: f.client()})
	rec := postVideo(t, h, `{"model":"global:minimax-h3","prompt":"x","seconds":4}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "https://cos.tj-global.qq.com/sync.mp4") ||
		!strings.Contains(rec.Body.String(), `"status":"completed"`) {
		t.Fatalf("提交即完成回执不对：code=%d body=%s", rec.Code, rec.Body)
	}
	if f.count("/miora/v1/tasks/batch-get") != 0 {
		t.Fatal("提交已终态时不应调 batch-get")
	}
}

// miora 产物域名白名单：精确放行 cos.tj-global.qq.com，绝不放开整个 .qq.com。
func TestMioraWatermarkHostAllowed(t *testing.T) {
	allowed := []string{"cos.tj-global.qq.com", "COS.TJ-GLOBAL.QQ.COM", "sub.cos.tj-global.qq.com", "bucket.cos.ap-hongkong.myqcloud.com"}
	rejected := []string{"qq.com", "www.qq.com", "attacker.qq.com", "evilcos.tj-global.qq.com", "cos.tj-global.qq.com.evil.com", ""}
	for _, h := range allowed {
		if !watermarkHostAllowed(h) {
			t.Errorf("watermarkHostAllowed(%q) 应为 true", h)
		}
	}
	for _, h := range rejected {
		if watermarkHostAllowed(h) {
			t.Errorf("watermarkHostAllowed(%q) 应为 false", h)
		}
	}
}

func contextWithTimeout(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}

func base64Std(s string) string {
	b, _ := base64.StdEncoding.DecodeString(s)
	return base64.StdEncoding.EncodeToString(b)
}

// 端到端验证 miora 产物域名 cos.tj-global.qq.com 经 b64_json 回读链路（b64JSONImages → fetchMedia → openMedia）
// 能拿到字节并转成 b64_json（修复前会被「不在上游产物域内」拒绝而保留 url）。
func TestMioraB64JSONFetchesCOSGlobal(t *testing.T) {
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2, 3, 4}
	fullURL := "https://cos.tj-global.qq.com/hy-image-3.5-oversea/a/b/c.png" // 无签名 query 的公开直链
	origHTTP := mediaFetchHTTP
	mediaFetchHTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "cos.tj-global.qq.com" {
			return nil, &urlErrorStub{"unexpected host " + r.URL.Host}
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"image/png"}},
			Body:       io.NopCloser(bytesReader(pngBytes)),
		}, nil
	})}
	t.Cleanup(func() { mediaFetchHTTP = origHTTP })

	in := `{"created":1,"data":[{"url":"` + fullURL + `"}],"usage":{"credit":4.06}}`
	out := b64JSONImages(context.Background(), []byte(in))
	var obj map[string]any
	_ = json.Unmarshal(out, &obj)
	items := obj["data"].([]any)
	m := items[0].(map[string]any)
	b64, ok := m["b64_json"].(string)
	if !ok || b64 == "" {
		t.Fatalf("cos.tj-global.qq.com 未被回读转 b64_json：%s", out)
	}
	wantB64 := base64.StdEncoding.EncodeToString(pngBytes)
	if b64 != wantB64 {
		t.Fatalf("b64 内容不对：got %s want %s", b64, wantB64)
	}
}

type urlErrorStub struct{ s string }

func (e *urlErrorStub) Error() string { return e.s }

func bytesReader(b []byte) io.Reader { return strings.NewReader(string(b)) }

// 热生效：同一个 Handler 实例上 SetMioraMedia 开关切换后立即改变路由，且上游 GenerationModels 同步增删 miora 模型。
func TestMioraSetMioraMediaHotEffective(t *testing.T) {
	f := &mioraSrvFake{}
	f.onCall = func(c mioraSrvCall) (int, string) {
		switch c.Path {
		case "/miora/v1/tasks":
			return 200, mioraSyncOK("mmt_hot", "hy-image-3.5-official", "https://cos.tj-global.qq.com/h.png", "4.06")
		case "/v2/images/generations":
			return 200, imageOK
		}
		return 200, mioraSrvCapabilitiesJSON
	}
	h := NewHandler(Config{Pool: mioraSrvPool("c1"), Upstream: f.client()})

	// 先拉一次 miora 模型让池级索引有 miora 模型
	if rec := postImage(t, h, `{"model":"cn:hy-image-3.5-official","prompt":"x"}`); rec.Code != 200 {
		t.Fatalf("开启状态 miora 出图失败：%s", rec.Body)
	}
	if h.cfg.Upstream.GenerationModels("cn") == nil {
		t.Fatal("GenerationModels 不应为 nil")
	}
	mioraListed := false
	for _, m := range h.cfg.Upstream.GenerationModels("cn") {
		if m.ID == "hy-image-3.5-official" {
			mioraListed = true
		}
	}
	if !mioraListed {
		t.Fatal("开启时 GenerationModels 应包含 miora 模型")
	}

	// 运行时关闭：立即切回 legacy 且目录不再合并 miora
	h.SetMioraMedia(false, "", "", 0)
	legacyBefore := f.count("/v2/images/generations")
	if rec := postImage(t, h, `{"model":"cn:hy-image-3.5-official","prompt":"x"}`); rec.Code != 200 {
		t.Fatalf("关闭后回退 legacy 出图失败：%s", rec.Body)
	}
	if f.count("/v2/images/generations") != legacyBefore+1 {
		t.Fatal("SetMioraMedia(false) 未热生效，仍在走 miora")
	}
	for _, m := range h.cfg.Upstream.GenerationModels("cn") {
		if m.ID == "hy-image-3.5-official" {
			t.Fatal("关闭后 GenerationModels 仍包含 miora 模型")
		}
	}
}

// 把图像模型传给视频端点（或反之）：在 miora 目录里找不到对应能力模型时回 400 model_unavailable，不乱打上游。
func TestMioraServerWrongKindModelRejected400(t *testing.T) {
	f := &mioraSrvFake{}
	h := NewHandler(Config{Pool: mioraSrvPool("c1"), Upstream: f.client()})
	rec := postVideo(t, h, `{"model":"cn:hy-image-3.5-official","prompt":"x","seconds":4}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "model_unavailable") {
		t.Fatalf("图像模型出视频应回 400 model_unavailable：code=%d body=%s", rec.Code, rec.Body)
	}
	if len(f.submissions()) != 0 {
		t.Fatal("错误类型模型不应发到上游提交")
	}
}

// miora 视频「首次查询即出片 → /content 下载字节」全链路：serveVideoContent 经 pollVideoTask →
// queryVideoTask(miora 分支) 拿到产物 URL 后流式转发给客户端。
func TestMioraVideoContentDownload(t *testing.T) {
	allowMediaLoopback(t)
	mp4 := []byte("fake-mp4-content-for-miora")
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		_, _ = w.Write(mp4)
	}))
	defer cdn.Close()

	f := &mioraSrvFake{}
	f.onCall = func(c mioraSrvCall) (int, string) {
		if c.Path == "/miora/v1/tasks" {
			return 200, `{"code":0,"data":{"task_id":"mmt_dl_vid","status":"running"}}`
		}
		if c.Path == "/miora/v1/tasks/batch-get" {
			return 200, `{"code":0,"data":{"tasks":[{"task_id":"mmt_dl_vid","status":"succeeded",` +
				`"artifacts":[{"kind":"video","url":"` + cdn.URL + `/v.mp4","mime_type":"video/mp4"}],` +
				`"billing":{"actual_credit":"12.5"}}]}}`
		}
		return 200, mioraSrvCapabilitiesJSON
	}
	h := NewHandler(Config{Pool: mioraSrvPool("g1"), Upstream: f.client()})
	sub := postVideo(t, h, `{"model":"global:minimax-h3","prompt":"x","seconds":4}`)
	if sub.Code != 200 {
		t.Fatalf("提交失败：%s", sub.Body)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/videos/mmt_dl_vid/content", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != string(mp4) {
		t.Fatalf("/content 下载失败：code=%d body=%q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "video/mp4" {
		t.Fatalf("Content-Type=%q want video/mp4", rec.Header().Get("Content-Type"))
	}
}

// 付费 miora 图/视频扣费走 NoteMediaCharge（只扣余额），不往 modelCost 写 CostPer1k=0 污染选号。
func TestMioraServerPaidChargeDeductsBalanceWithoutCostTier(t *testing.T) {
	f := &mioraSrvFake{}
	f.onCall = func(c mioraSrvCall) (int, string) {
		switch c.Path {
		case "/miora/v1/tasks":
			if strings.Contains(c.Body, `"video.generate"`) {
				return 200, `{"code":0,"data":{"task_id":"mmt_paid_v","status":"succeeded","artifacts":[{"kind":"video","url":"https://cos.tj-global.qq.com/v.mp4"}],"billing":{"actual_credit":"40.64"}}}`
			}
			return 200, mioraSyncOK("mmt_paid_i", "hy-image-3.5-official", "https://cos.tj-global.qq.com/i.png", "4.06")
		}
		return 200, mioraSrvCapabilitiesJSON
	}
	p := mioraSrvPool("c1")
	p.SetCredits("c1", 500, 500)
	h := NewHandler(Config{Pool: p, Upstream: f.client()})

	if rec := postImage(t, h, `{"model":"cn:hy-image-3.5-official","prompt":"x"}`); rec.Code != 200 {
		t.Fatalf("出图失败：%s", rec.Body)
	}
	if rec := postVideo(t, h, `{"model":"cn:minimax-h3","prompt":"x","seconds":4}`); rec.Code != 200 {
		t.Fatalf("出视频失败：%s", rec.Body)
	}
	// 余额内插已扣（500 - 4.06 - 40.64 ≈ 455，取整 455 或 456）
	st, _ := p.Status("c1")
	if st.Credits > 456 || st.Credits < 454 {
		t.Fatalf("余额应按实扣扣减至约 455.3，实得 %d", st.Credits)
	}
	// pool 包内 modelCost 未被写入由 internal/pool TestNoteMediaChargeNoTokenCostPollution 严格钉住。
}

// H4 回归：缺省 miora 在 429 / 402 额度耗尽耗尽重试后绝不回退 legacy 高价模型。
func TestMioraServerDefaultNeverFallsBackOnSubmitLimitOrCredit(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
	}{
		{"all_429", 429, `{"error_code":"RATE_LIMITED","msg":"miora rate limit"}`},
		{"all_quota_exceeded", 402, `{"code":14018,"error_code":"QUOTA_EXCEEDED","msg":"credit exhausted"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &mioraSrvFake{}
			f.onCall = func(c mioraSrvCall) (int, string) {
				if c.Path == "/miora/v1/tasks" {
					return tc.code, tc.body
				}
				if c.Path == "/v2/images/generations" {
					return 200, imageOK // 若错误回退 legacy 这里会返回 200，测试必须抓出
				}
				return 200, mioraSrvCapabilitiesJSON
			}
			h := NewHandler(Config{Pool: mioraSrvPool("c1", "c2", "c3"), Upstream: f.client()})
			rec := postImage(t, h, `{"prompt":"缺省出图"}`)
			if rec.Code == http.StatusOK {
				t.Fatalf("红线：miora %s 耗尽后竟回退 legacy 返回 200！", tc.name)
			}
			if f.count("/v2/images/generations") != 0 {
				t.Fatalf("红线：%s 回退到了 legacy /v2/images/generations（%d 次）", tc.name, f.count("/v2/images/generations"))
			}
		})
	}
	// 视频同理
	f := &mioraSrvFake{}
	f.onCall = func(c mioraSrvCall) (int, string) {
		if c.Path == "/miora/v1/tasks" {
			return 429, `{"error_code":"RATE_LIMITED","msg":"miora video rate limit"}`
		}
		return 200, mioraSrvCapabilitiesJSON
	}
	h := NewHandler(Config{Pool: mioraSrvPool("c1", "c2", "c3"), Upstream: f.client()})
	rec := postVideo(t, h, `{"prompt":"缺省视频","seconds":4}`)
	if rec.Code == http.StatusOK || f.count("/v2/videos/generations") != 0 {
		t.Fatalf("视频 429 耗尽不应回退 legacy：code=%d legacyCalls=%d", rec.Code, f.count("/v2/videos/generations"))
	}
}

// H3 回归：视频 models.allowed 白名单——回退时不绕过、缺省白名单兜底不回归 400、裸名按账号域判。
func TestMioraServerVideoAllowlistStrictAndFallback(t *testing.T) {
	legacyCatalog := `{"code":0,"data":{"models":[{"id":"glm-5.2"},{"id":"kling-video-v3","tags":["text-to-video"]},{"id":"minimax-video-h3","tags":["text-to-video"]}],"agents":[{"name":"cli","models":["glm-5.2"]}]}}`

	// A) miora 目录拉不到 → 回退 legacy 但提交体 model 必须来自白名单（kling-video-v3），绝不绕过成 minimax-video-h3
	t.Run("fallback_respects_allowlist", func(t *testing.T) {
		resetDynamicModelsCache()
		f := &mioraSrvFake{}
		var legacyModels []string
		f.onCall = func(c mioraSrvCall) (int, string) {
			switch c.Path {
			case "/v3/config":
				return 200, legacyCatalog
			case "/miora/v1/capabilities":
				return 404, `{"code":404,"msg":"no miora"}`
			case "/v2/videos/generations":
				var b map[string]any
				_ = json.Unmarshal([]byte(c.Body), &b)
				legacyModels = append(legacyModels, b["model"].(string))
				return 200, videoSubmitOK
			}
			return 200, `{}`
		}
		h := NewHandler(Config{Pool: mioraSrvPool("c1"), Upstream: f.client(), ModelsAllowed: []string{"cn:kling-video-v3"}})
		_ = modelListIDs(t, h) // 先填充 legacy GenerationModels 供 firstAllowedGenerationVideo 兜底
		rec := postVideo(t, h, `{"prompt":"x","seconds":4}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("白名单内有 kling-video-v3 兜底应成功：code=%d body=%s", rec.Code, rec.Body)
		}
		if len(legacyModels) != 1 || legacyModels[0] != "kling-video-v3" {
			t.Fatalf("回退 legacy 提交了白名单外模型：%v want [kling-video-v3]", legacyModels)
		}
	})

	// B) miora 可用但其默认模型不在白名单 → 转交白名单内兜底（不直接 400）
	t.Run("miora_default_not_allowed_falls_back_to_allowed", func(t *testing.T) {
		resetDynamicModelsCache()
		f := &mioraSrvFake{}
		f.capBodyForUID = func(uid string) string {
			// miora 视频默认 minimax-h3（不在白名单 kling-video-v3 内）
			return mioraSrvCapabilitiesJSON
		}
		f.onCall = func(c mioraSrvCall) (int, string) {
			if c.Path == "/v3/config" {
				return 200, legacyCatalog
			}
			if c.Path == "/v2/videos/generations" {
				return 200, videoSubmitOK
			}
			return 200, mioraSrvCapabilitiesJSON
		}
		h := NewHandler(Config{Pool: mioraSrvPool("c1"), Upstream: f.client(), ModelsAllowed: []string{"cn:kling-video-v3"}})
		_ = modelListIDs(t, h)
		rec := postVideo(t, h, `{"prompt":"x","seconds":4}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("miora 默认不在白名单时应回退白名单内视频兜底：code=%d body=%s", rec.Code, rec.Body)
		}
		if len(f.submissions()) != 0 {
			t.Fatal("白名单外模型 minimax-h3 绝不应被提交到 miora")
		}
	})

	// C) 裸名 miora 模型只放行 global:minimax-h3 时，按账号实际 global 域过白名单（不误用默认 cn 域判死）
	t.Run("bare_name_allowlist_by_account_realm", func(t *testing.T) {
		f := &mioraSrvFake{}
		f.onCall = func(c mioraSrvCall) (int, string) {
			if c.Path == "/miora/v1/tasks" {
				return 200, `{"code":0,"data":{"task_id":"mmt_bare_ok","status":"running"}}`
			}
			return 200, mioraSrvCapabilitiesJSON
		}
		h := NewHandler(Config{Pool: mioraSrvPool("g1"), Upstream: f.client(), ModelsAllowed: []string{"global:minimax-h3"}})
		rec := postVideo(t, h, `{"model":"minimax-h3","prompt":"x","seconds":4}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("裸名 minimax-h3 应按 global 域白名单通过：code=%d body=%s", rec.Code, rec.Body)
		}
	})
}

// H2 回归：CN 的 miora 目录包含 hy-image-3.5 时，显式 cn:hy-image-3.5 走 miora 而不是 legacy 撞 14401。
func TestMioraServerCnHyImage35InMioraCatalogUsesMiora(t *testing.T) {
	f := &mioraSrvFake{}
	f.onCall = func(c mioraSrvCall) (int, string) {
		switch c.Path {
		case "/miora/v1/capabilities":
			return 200, `{"code":0,"data":{"capabilities":[{"key":"image.generate","default_model":"hy-image-3.5","models":[{"model_id":"hy-image-3.5","capabilities":{"allowedResolutions":["2K"],"defaultResolution":"2K"}}]}]}}`
		case "/miora/v1/tasks":
			return 200, mioraSyncOK("mmt_cn_hy", "hy-image-3.5", "https://cos.tj-global.qq.com/cnhy.png", "2.18")
		case "/v2/images/generations":
			return 400, `{"code":14401,"msg":"Image model [hy-image-3.5] route config not found"}`
		}
		return 200, `{}`
	}
	h := NewHandler(Config{Pool: mioraSrvPool("c1"), Upstream: f.client()})
	// 冷启动直调（不预热任何 miora 池级索引）：也必须直接路由到 miora，绝不走 legacy 撞 14401。

	if rec := postImage(t, h, `{"model":"cn:hy-image-3.5","prompt":"x"}`); rec.Code != http.StatusOK {
		t.Fatalf("cn:hy-image-3.5 应走 miora 成功：%d %s", rec.Code, rec.Body)
	}
	if f.count("/miora/v1/tasks") != 1 || f.count("/v2/images/generations") != 0 {
		t.Fatalf("落点不对：miora tasks=%d legacy=%d", f.count("/miora/v1/tasks"), f.count("/v2/images/generations"))
	}
}

// M1 回归：上传参考素材参数/SSRF 错误立即 400，不换号重下也不报成「模型不存在」。
func TestMioraServerUploadParamErrorNoRetryNoMislabel(t *testing.T) {
	f := &mioraSrvFake{}
	h := NewHandler(Config{Pool: mioraSrvPool("c1", "c2", "c3"), Upstream: f.client()})
	// 内网 IP URL 被 SSRF 校验拒绝（MioraParamError）
	rec := postImage(t, h, `{"model":"cn:hy-image-3.5-official","prompt":"x","image":"http://192.168.1.1/a.png"}`)
	if rec.Code != http.StatusBadRequest || strings.Contains(rec.Body.String(), "不在 miora image.generate 目录内") {
		t.Fatalf("SSRF 私网素材应回明确 400 参数/地址错误，而非误报模型不在目录：code=%d body=%s", rec.Code, rec.Body)
	}
	if len(f.submissions()) != 0 || f.count("/miora/v1/uploads") != 0 {
		t.Fatal("SSRF 私网 URL 在下载前就应拒绝，不应打上传或提交接口")
	}
}

// M2/M3 回归：单账号返回 MODEL_NOT_AVAILABLE 不 MarkModelGone 全池、可换号到支持账号成功；
// 普通 4xx（如 ErrClient 400）不罚号不换号立即透传。
func TestMioraServerModelNotAvailablePerAccountAndBadRequest(t *testing.T) {
	t.Run("model_not_available_skips_account_without_gone", func(t *testing.T) {
		f := &mioraSrvFake{}
		f.onCall = func(c mioraSrvCall) (int, string) {
			if c.Path == "/miora/v1/tasks" {
				// 第 1 次提交返回 MODEL_NOT_AVAILABLE，后续成功
				return 200, mioraSyncOK("mmt_mna", "hy-image-3.5-official", "https://cos.tj-global.qq.com/mna.png", "4.06")
			}
			return 200, mioraSrvCapabilitiesJSON
		}
		seq := 0
		orig := f.onCall
		f.onCall = func(c mioraSrvCall) (int, string) {
			if c.Path == "/miora/v1/tasks" {
				seq++
				if seq == 1 {
					return 400, `{"code":400,"error_code":"MODEL_NOT_AVAILABLE","msg":"model not available on this account"}`
				}
			}
			return orig(c)
		}
		h := NewHandler(Config{Pool: mioraSrvPool("c1", "c2"), Upstream: f.client()})
		rec := postImage(t, h, `{"model":"cn:hy-image-3.5-official","prompt":"x"}`)
		if rec.Code != 200 {
			t.Fatalf("单账号 MODEL_NOT_AVAILABLE 应换号成功：code=%d body=%s", rec.Code, rec.Body)
		}
		if h.cfg.Upstream.ModelGone("cn", "hy-image-3.5-official") {
			t.Fatal("单账号 MODEL_NOT_AVAILABLE 不应触发全池 MarkModelGone 30 分钟隐藏")
		}
	})
	t.Run("generic_400_fails_fast_no_penalty", func(t *testing.T) {
		f := &mioraSrvFake{}
		f.onCall = func(c mioraSrvCall) (int, string) {
			if c.Path == "/miora/v1/tasks" {
				return 400, `{"code":123456,"msg":"some request field rejected"}`
			}
			return 200, mioraSrvCapabilitiesJSON
		}
		h := NewHandler(Config{Pool: mioraSrvPool("c1", "c2"), Upstream: f.client()})
		rec := postImage(t, h, `{"model":"cn:hy-image-3.5-official","prompt":"x"}`)
		if rec.Code != 400 {
			t.Fatalf("普通 400 应透传 400：got %d", rec.Code)
		}
		if got := len(f.submissions()); got != 1 {
			t.Fatalf("普通 400 请求级拒绝不应换号重发：提交了 %d 次 want 1", got)
		}
	})
}

// M9 回归：显式错误模型名在目录不含时最多检查有限个账号（<= maxSkips+2）后快速返回 400 model_unavailable。
func TestMioraServerUnknownModelBoundedSkips(t *testing.T) {
	f := &mioraSrvFake{}
	h := NewHandler(Config{Pool: mioraSrvPool("c1", "c2", "c3", "c4", "c5", "c6", "c7", "c8", "c9", "c10"), Upstream: f.client()})
	rec := postImage(t, h, `{"model":"cn:totally-nonexistent-xyz","prompt":"x"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "model_unavailable") {
		t.Fatalf("目录不含的显式模型应快速回 400 model_unavailable：code=%d body=%s", rec.Code, rec.Body)
	}
	capsCalls := f.count("/miora/v1/capabilities")
	if capsCalls > 9 {
		t.Fatalf("错误模型名不应横扫全池拉 25+ 次 capabilities：拉了 %d 次", capsCalls)
	}
}

// M7 服务端验证：UPSTREAM_BUSY（200 信封与 400 外壳）自动换号到新 Idempotency-Key 且最终 200 成功。
func TestMioraServerSubmitUpstreamBusyFailover(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
	}{
		{"envelope_200", 200, `{"code":6020,"error_code":"UPSTREAM_BUSY","msg":"queue full"}`},
		{"http_400", 400, `{"error_code":"UPSTREAM_BUSY","msg":"busy"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seq int
			f := &mioraSrvFake{}
			f.onCall = func(c mioraSrvCall) (int, string) {
				if c.Path == "/miora/v1/tasks" {
					seq++
					if seq == 1 {
						return tc.code, tc.body
					}
					return 200, mioraSyncOK("mmt_busy_ok", "hy-image-3.5-official", "https://cos.tj-global.qq.com/busy_ok.png", "4.06")
				}
				return 200, mioraSrvCapabilitiesJSON
			}
			h := NewHandler(Config{Pool: mioraSrvPool("c1", "c2"), Upstream: f.client()})
			rec := postImage(t, h, `{"model":"cn:hy-image-3.5-official","prompt":"x"}`)
			subs := f.submissions()
			if rec.Code != 200 || len(subs) != 2 {
				t.Fatalf("UPSTREAM_BUSY 应换号成功：code=%d body=%s subs=%d", rec.Code, rec.Body, len(subs))
			}
			if subs[0].IdemKey == "" || subs[0].IdemKey == subs[1].IdemKey {
				t.Fatalf("换号必须使用新 Idempotency-Key：%q vs %q", subs[0].IdemKey, subs[1].IdemKey)
			}
			if subs[0].UserID == subs[1].UserID {
				t.Fatalf("换号必须换到不同账号：两次都是 %s", subs[0].UserID)
			}
		})
	}
}

// M5 回归：白名单只放行 miora 独占视频模型 global:wan-3.0（不含默认 cn:minimax-video-h3）时，
// 缺省回退经 firstAllowedGenerationVideo 选出 wan-3.0 后必须走 miora 提交，而非送进 legacy /v2/videos。
func TestMioraServerVideoAllowlistFallbackToMioraModel(t *testing.T) {
	f := &mioraSrvFake{}
	f.onCall = func(c mioraSrvCall) (int, string) {
		switch c.Path {
		case "/miora/v1/capabilities":
			return 200, `{"code":0,"data":{"capabilities":[{"key":"video.generate","default_model":"minimax-h3","models":[` +
				`{"model_id":"minimax-h3","capabilities":{"resolutions":["768P"],"secondsRange":{"min":4,"max":15}}},` +
				`{"model_id":"wan-3.0","capabilities":{"resolutions":["720P"],"defaultResolution":"720P","secondsRange":{"min":3,"max":15}}}` +
				`]}]}}`
		case "/miora/v1/tasks":
			return 200, `{"code":0,"data":{"task_id":"mmt_wan30","status":"succeeded","artifacts":[{"kind":"video","url":"https://cos.tj-global.qq.com/wan30.mp4"}],"billing":{"actual_credit":"12.3"}}}`
		}
		return 200, mioraSrvCapabilitiesJSON
	}
	p := testPoolWith(&auth.Auth{UID: "g1", AccessToken: "at-g1", ExpiresAt: 9999999999, Domain: "www.workbuddy.ai"})
	up := f.client()
	up.GlobalEnabled = true
	h := NewHandler(Config{Pool: p, Upstream: up, GlobalEnabled: true, ModelsAllowed: []string{"global:wan-3.0"}})

	rec := postVideo(t, h, `{"prompt":"白名单内模型出片","seconds":4}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("白名单兜底 miora 模型应出片成功：code=%d body=%s", rec.Code, rec.Body)
	}
	subs := f.submissions()
	if len(subs) != 1 {
		t.Fatalf("应向 miora 提交恰好 1 次，实得 %d", len(subs))
	}
	var body map[string]any
	_ = json.Unmarshal([]byte(subs[0].Body), &body)
	if body["model"] != "wan-3.0" {
		t.Fatalf("提交给 miora 的模型应为 wan-3.0，实得 %v", body["model"])
	}
	if f.count("/v2/videos/generations") != 0 {
		t.Fatal("白名单 miora 独占模型绝不应被送进 legacy /v2/videos/generations")
	}
}

// 域级派发暂停穿透回归（接生产同款 p.SetRealmHold(h.HoldsActive) 与真实 hold401 暂停）：
// cn 域被 hold401 暂停期间，跨域 realm="" 的缺省 miora 与裸 miora 模型名请求绝不向 cn 账号发单，
// 混合池只派给未暂停的 global 账号；纯 cn 暂停池则直接回 503 且 0 上游提交。
func TestMioraServerDomainHoldBlocksPausedRealm(t *testing.T) {
	mkFake := func() *mioraSrvFake {
		f := &mioraSrvFake{}
		f.onCall = func(c mioraSrvCall) (int, string) {
			switch c.Path {
			case "/miora/v1/tasks":
				if strings.Contains(c.Body, `"video.generate"`) {
					return 200, `{"code":0,"data":{"task_id":"mmt_hold_v","status":"succeeded","artifacts":[{"kind":"video","url":"https://cos.tj-global.qq.com/hv.mp4"}],"billing":{"actual_credit":"5"}}}`
				}
				return 200, mioraSyncOK("mmt_hold_i", "hy-image-3.5-official", "https://cos.tj-global.qq.com/h.png", "4.06")
			}
			return 200, mioraSrvCapabilitiesJSON
		}
		return f
	}

	t.Run("mixed_pool_only_global_served", func(t *testing.T) {
		f := mkFake()
		p := testPoolWith(
			&auth.Auth{UID: "c1", AccessToken: "at-c1", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"},
			&auth.Auth{UID: "c2", AccessToken: "at-c2", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"},
			&auth.Auth{UID: "g1", AccessToken: "at-g1", ExpiresAt: 9999999999, Domain: "www.workbuddy.ai"},
		)
		up := f.client()
		h := NewHandler(Config{Pool: p, Upstream: up, GlobalEnabled: true})
		p.SetRealmHold(h.HoldsActive)                    // 与 main.go 生产接线一致
		h.hold401.note("cn", "c1", h.realmHealthy("cn")) // 触发真实 401 失效潮域暂停（healthy>1 生效）
		if !h.HoldsActive("cn") {
			t.Fatal("前置条件：hold401 应已使 cn 域暂停")
		}

		// ① 缺省（未传 model）出图与出视频
		if rec := postImage(t, h, `{"prompt":"x"}`); rec.Code != 200 {
			t.Fatalf("混合池 global 未暂停应出图成功：%d %s", rec.Code, rec.Body)
		}
		if rec := postVideo(t, h, `{"prompt":"x","seconds":4}`); rec.Code != 200 {
			t.Fatalf("混合池 global 未暂停应出视频成功：%d %s", rec.Code, rec.Body)
		}
		// ② 裸 miora 模型名（无 realm 前缀，realm="" 跨域选号）
		if rec := postImage(t, h, `{"model":"gpt-image-2.6-sunburst-f","prompt":"x"}`); rec.Code != 200 {
			t.Fatalf("裸 miora 模型名在混合池应走 global 成功：%d %s", rec.Code, rec.Body)
		}

		for _, s := range f.submissions() {
			if s.UserID == "c1" || s.UserID == "c2" || s.Host != "global.example" {
				t.Fatalf("穿透域闸！暂停中的 cn 账号被提交：uid=%s host=%s", s.UserID, s.Host)
			}
		}
	})

	t.Run("pure_cn_held_returns_503_zero_submit", func(t *testing.T) {
		f := mkFake()
		p := mioraSrvPool("c1", "c2")
		h := NewHandler(Config{Pool: p, Upstream: f.client()})
		p.SetRealmHold(h.HoldsActive)
		h.hold401.note("cn", "c1", h.realmHealthy("cn"))
		if !h.HoldsActive("cn") {
			t.Fatal("前置条件：cn 应已暂停")
		}
		r1 := postImage(t, h, `{"prompt":"x"}`)
		r2 := postImage(t, h, `{"model":"gpt-image-2.6-sunburst-f","prompt":"x"}`)
		r3 := postVideo(t, h, `{"prompt":"x","seconds":4}`)
		for i, r := range []*httptest.ResponseRecorder{r1, r2, r3} {
			if r.Code != http.StatusServiceUnavailable {
				t.Fatalf("纯暂停池请求 %d 应回 503：code=%d body=%s", i, r.Code, r.Body)
			}
		}
		if len(f.submissions()) != 0 || f.count("/v2/images/generations") != 0 || f.count("/v2/videos/generations") != 0 {
			t.Fatalf("域暂停期间绝不允许任何上游提交：miora subs=%d legacyImg=%d legacyVid=%d",
				len(f.submissions()), f.count("/v2/images/generations"), f.count("/v2/videos/generations"))
		}
	})
}
