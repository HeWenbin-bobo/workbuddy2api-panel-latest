package upstream

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// 测试夹具：按真机 2026-12-30 国际版 capabilities 关键字段构造（含 supportsAsyncSubmit:false、
// 720P 档、minPixels/pixelMultiple、convertExtraParametersToSize、secondsRange 等）。
const mioraTestCapabilitiesJSON = `{
  "code": 0,
  "msg": "ok",
  "data": {
    "capabilities": [
      {
        "key": "image.generate",
        "title": "生图",
        "billing": "modelhub",
        "default_model": "hy-image-3.5-official",
        "params_schema": {"type":"object","properties":{"footnote":{"type":"string"}}},
        "models": [
          {"model_id":"hy-image-3.5-official","label":"Hy Image3.5","capabilities":{
            "allowedResolutions":["2K"],"defaultResolution":"2K","defaultAspectRatio":"1:1",
            "aspectRatioSizes":{"1:1":{"2K":"2048x2048"},"16:9":{"2K":"2560x1440"}},
            "sizeConstraint":{"minPixels":3686400},"convertExtraParametersToSize":true,
            "maxReferenceImages":5,"supportsAsyncSubmit":false,"supportsWatermark":false,
            "watermarkFootnoteValues":{"enable":"","disable":""},
            "supportedTools":["text_to_image","edit_image"]
          }},
          {"model_id":"nano-banana-3","label":"Nano Banana 3","capabilities":{
            "allowedResolutions":["1K","2K","4K"],"defaultResolution":"1K",
            "maxReferenceImages":14,"supportsAsyncSubmit":false,
            "supportedTools":["text_to_image","edit_image"]
          }},
          {"model_id":"midjourney-v8.2","label":"Midjourney v8.2","capabilities":{
            "allowedResolutions":["720P"],"defaultResolution":"720P","defaultAspectRatio":"1:1",
            "maxReferenceImages":4,"supportsAsyncSubmit":false
          }},
          {"model_id":"gpt-image-2.6-sunburst-f","label":"GPT Image 2.6 Sunburst Free","capabilities":{
            "allowedResolutions":["1K","2K","4K"],"defaultResolution":"2K",
            "sizeConstraint":{"minPixels":655360,"pixelMultiple":16},
            "convertExtraParametersToSize":false,"supportsAsyncSubmit":false
          }}
        ]
      },
      {
        "key": "video.generate",
        "title": "生视频",
        "billing": "modelhub",
        "default_model": "minimax-h3",
        "models": [
          {"model_id":"minimax-h3","label":"MiniMax H3","capabilities":{
            "resolutions":["768P","2K"],"defaultResolution":"768P",
            "aspectRatios":["16:9","9:16","1:1"],"defaultAspectRatio":"16:9",
            "secondsRange":{"min":4,"max":15},"defaultSeconds":5,
            "supportsTextToVideo":true,"supportsImageUrl":true,"supportsLastImageUrl":true,
            "supportsAudioControl":true
          }},
          {"model_id":"pixverse-video-v7-f","label":"PixVerse V7 Free","capabilities":{
            "resolutions":["480P","720P","1080P","2K"],"defaultResolution":"720P",
            "aspectRatios":["16:9","9:16"],"defaultAspectRatio":"16:9",
            "secondsRange":{"min":3,"max":60},"defaultSeconds":5
          }},
          {"model_id":"wan-3.0","label":"Wan 3.0","capabilities":{
            "resolutions":["480P","720P","1080P"],"defaultResolution":"720P",
            "secondsRange":{"min":3,"max":15},"defaultSeconds":5
          }}
        ]
      }
    ]
  }
}`

type mioraRecordedReq struct {
	Method, Path, Host, Body, IdemKey, AuthHeader, UserID, Cookie string
	Header                                                        http.Header
}

type mioraTestBackend struct {
	mu     sync.Mutex
	reqs   []mioraRecordedReq
	onCall func(r mioraRecordedReq) (int, string)
	srv    *httptest.Server
}

func newMioraTestBackend(t *testing.T, onCall func(r mioraRecordedReq) (int, string)) *mioraTestBackend {
	t.Helper()
	b := &mioraTestBackend{onCall: onCall}
	b.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		rec := mioraRecordedReq{
			Method: r.Method, Path: r.URL.Path, Host: r.Host, Body: string(raw),
			IdemKey: r.Header.Get("Idempotency-Key"), AuthHeader: r.Header.Get("Authorization"),
			UserID: r.Header.Get("X-User-Id"), Cookie: r.Header.Get("Cookie"), Header: r.Header.Clone(),
		}
		b.mu.Lock()
		b.reqs = append(b.reqs, rec)
		b.mu.Unlock()
		status, body := 200, "{}"
		if b.onCall != nil {
			status, body = b.onCall(rec)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(b.srv.Close)
	return b
}

func (b *mioraTestBackend) snapshot() []mioraRecordedReq {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]mioraRecordedReq(nil), b.reqs...)
}

func (b *mioraTestBackend) countPath(path string) int {
	n := 0
	for _, r := range b.snapshot() {
		if r.Path == path {
			n++
		}
	}
	return n
}

func (b *mioraTestBackend) client() *Client {
	c := New()
	c.ChatBaseCN = b.srv.URL
	c.ChatBaseGlobal = b.srv.URL
	c.BillingBaseCN = b.srv.URL
	c.GlobalEnabled = true
	return c
}

func mioraTestAuth(uid string) *auth.Auth {
	return &auth.Auth{UID: uid, AccessToken: "at-" + uid, ExpiresAt: 9999999999, Domain: "www.workbuddy.ai"}
}

func TestMioraCapabilitiesParseAndCache(t *testing.T) {
	capsCalls := 0
	b := newMioraTestBackend(t, func(r mioraRecordedReq) (int, string) {
		if r.Path == "/miora/v1/capabilities" {
			capsCalls++
			return 200, mioraTestCapabilitiesJSON
		}
		return 404, `{"code":404,"msg":"unexpected"}`
	})
	c := b.client()
	a := mioraTestAuth("u1")

	cat, err := c.MioraCapabilities(context.Background(), a, false)
	if err != nil {
		t.Fatalf("capabilities 拉取失败：%v", err)
	}
	if got := cat.DefaultModel(MioraImageCapability); got != "hy-image-3.5-official" {
		t.Fatalf("图像默认模型=%q want hy-image-3.5-official", got)
	}
	if got := cat.DefaultModel(MioraVideoCapability); got != "minimax-h3" {
		t.Fatalf("视频默认模型=%q want minimax-h3", got)
	}
	if !cat.HasModel(MioraVideoCapability, "minimax-h3") || cat.HasModel(MioraVideoCapability, "minimax-video-h3") {
		t.Fatalf("视频目录模型判定错误（miora 是 minimax-h3 不是 minimax-video-h3）")
	}
	mj, ok := cat.Image.Model("midjourney-v8.2")
	if !ok || len(mj.AllowedResolutions) != 1 || mj.AllowedResolutions[0] != "720P" {
		t.Fatalf("midjourney-v8.2 分辨率档=%+v want [720P]", mj)
	}
	mm, _ := cat.Video.Model("minimax-h3")
	if mm.SecondsMin != 4 || mm.SecondsMax != 15 || mm.DefaultSeconds != 5 {
		t.Fatalf("minimax-h3 secondsRange=%d..%d default=%d want 4..15/5", mm.SecondsMin, mm.SecondsMax, mm.DefaultSeconds)
	}

	// 缓存命中：再次拉取不发 HTTP
	_, err = c.MioraCapabilities(context.Background(), a, false)
	if err != nil || capsCalls != 1 {
		t.Fatalf("缓存未命中：capsCalls=%d err=%v", capsCalls, err)
	}
	// 池级模型索引写入：GenerationModels 合并 miora 模型且标对 kind
	gmodels := c.GenerationModels(a.Realm())
	foundImg, foundVid := false, false
	for _, m := range gmodels {
		if m.ID == "hy-image-3.5-official" && m.GenerationKind == "image" {
			foundImg = true
		}
		if m.ID == "minimax-h3" && m.GenerationKind == "video" {
			foundVid = true
		}
	}
	if !foundImg || !foundVid {
		t.Fatalf("GenerationModels 未合并 miora 模型：%+v", gmodels)
	}
	// 关闭 miora 后 GenerationModels 不再列 miora 模型
	c.SetMioraMedia(false)
	for _, m := range c.GenerationModels(a.Realm()) {
		if m.ID == "hy-image-3.5-official" {
			t.Fatal("miora 关闭后 GenerationModels 不应再列 miora 模型")
		}
	}
}

func TestMioraCapabilitiesEmptyOrFailureBackoff(t *testing.T) {
	// 空模型列表必须视为失败（不能返回空目录让出图全灭）
	b := newMioraTestBackend(t, func(r mioraRecordedReq) (int, string) {
		return 200, `{"code":0,"data":{"capabilities":[{"key":"image.generate","models":[]}]}}`
	})
	c := b.client()
	_, err := c.MioraCapabilities(context.Background(), mioraTestAuth("u1"), false)
	if err == nil {
		t.Fatal("0 个模型应返回错误")
	}
	// 失败退避：15s 内第二次调用不重复打上游
	b2 := newMioraTestBackend(t, func(r mioraRecordedReq) (int, string) { return 502, `bad gateway` })
	c2 := b2.client()
	_, e1 := c2.MioraCapabilities(context.Background(), mioraTestAuth("u1"), false)
	_, e2 := c2.MioraCapabilities(context.Background(), mioraTestAuth("u1"), false)
	if e1 == nil || e2 == nil || b2.countPath("/miora/v1/capabilities") != 1 {
		t.Fatalf("失败退避失效：e1=%v e2=%v 请求数=%d want 1", e1, e2, b2.countPath("/miora/v1/capabilities"))
	}
}

func TestMioraImageSizePlannerMatrix(t *testing.T) {
	c := New()
	_ = c
	var cat *MioraCatalog
	// 直接解析测试目录
	cat, err := parseMioraCapabilities(json.RawMessage(mioraTestCapabilitiesJSON), "global")
	if err != nil {
		t.Fatal(err)
	}

	// 1) hy-image-3.5-official：客户端传 1024x1024（低于 minPixels 3.68M）→ 规划后必须满足约束且互斥
	hy, _ := cat.Image.Model("hy-image-3.5-official")
	sz, res, ratio, err := PlanMioraImageSize(hy, "1024x1024", "", "")
	if err != nil || sz == "" || res != "" || ratio != "" {
		t.Fatalf("低像素 size 应规划成合法 size：sz=%q res=%q ratio=%q err=%v", sz, res, ratio, err)
	}
	w, h, _ := parseSizeWH(sz)
	if w*h < hy.SizeConstraint.MinPixels {
		t.Fatalf("规划后像素 %d 仍小于 minPixels %d（size=%s）", w*h, hy.SizeConstraint.MinPixels, sz)
	}
	// 默认规划
	plan, err := BuildMioraImagePlan(hy, map[string]any{"prompt": "一只猫"})
	if err != nil {
		t.Fatalf("hy-image-3.5-official 默认规划失败：%v", err)
	}
	if plan.Params["size"] != nil && plan.Params["resolution"] != nil {
		t.Fatalf("size 与 resolution 绝不能同时出现：%v", plan.Params)
	}
	if plan.Params["size"] == nil && plan.Params["resolution"] == nil {
		t.Fatalf("hy-image-3.5-official 默认规划应给出尺寸或分辨率：%v", plan.Params)
	}

	// 2) gpt-image-2.6-sunburst-f：convertExtraParametersToSize=false → 直接给 size
	gp, _ := cat.Image.Model("gpt-image-2.6-sunburst-f")
	plan2, err := BuildMioraImagePlan(gp, map[string]any{"prompt": "x"})
	if err != nil {
		t.Fatal(err)
	}
	gpsz, _ := plan2.Params["size"].(string)
	if gpsz == "" || plan2.Params["resolution"] != nil {
		t.Fatalf("gpt-image convertExtra=false 应直接发 size：%v", plan2.Params)
	}
	gw, gh, _ := parseSizeWH(gpsz)
	if gw*gh < 655360 || gw%16 != 0 || gh%16 != 0 {
		t.Fatalf("gpt-image size=%s 不满足 minPixels/pixelMultiple=16", gpsz)
	}
	plan3, err := BuildMioraImagePlan(gp, map[string]any{"prompt": "x", "size": "1024x1024"})
	if err != nil || plan3.Params["size"] != "1024x1024" {
		t.Fatalf("显式 1024x1024 满足约束应原样保留：%v err=%v", plan3.Params, err)
	}

	// 3) midjourney-v8.2 只有 720P 档：不支持 2K 应在本地拒绝（零上游请求）
	mj, _ := cat.Image.Model("midjourney-v8.2")
	_, err = BuildMioraImagePlan(mj, map[string]any{"prompt": "x", "resolution": "2K"})
	if err == nil {
		t.Fatal("midjourney-v8.2 传 2K 应在本地拒绝")
	}
	var pe *MioraParamError
	if !errors.As(err, &pe) {
		t.Fatalf("期望 *MioraParamError，实得 %T", err)
	}

	// 4) size 与 resolution 同时传：本地互斥拒绝
	_, err = BuildMioraImagePlan(hy, map[string]any{"prompt": "x", "size": "2048x2048", "resolution": "2K"})
	if err == nil {
		t.Fatal("size 与 resolution 同时传必须本地拒绝")
	}
}

func TestMioraSyncTerminalConsumedWithoutBatchGet(t *testing.T) {
	fullURL := "https://cos.tj-global.qq.com/hy-image-3.5-oversea/2026/12/30/abcdef1234567890-full-path-no-truncate.png"
	// 两个子测试：actual_credit 4.06 与 "0"
	for _, tc := range []struct {
		name       string
		creditStr  string
		wantCredit float64
	}{
		{"paid_4_06", "4.06", 4.06},
		{"free_0", "0", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newMioraTestBackend(t, func(r mioraRecordedReq) (int, string) {
				switch r.Path {
				case "/miora/v1/tasks":
					// 真机形态：data 直接就是任务对象，status=succeeded，带 artifacts 与字符串 billing.actual_credit
					return 200, `{"code":0,"msg":"ok","data":{"task_id":"mmt_sync_1","status":"succeeded","progress":100,` +
						`"artifacts":[{"media_id":"mmf_1","kind":"image","url":"` + fullURL + `","mime_type":"image/png","width":2048,"height":2048,"expires_at":1798000000000}],` +
						`"billing":{"policy":"modelhub","estimated_credit":"0","actual_credit":"` + tc.creditStr + `","frozen":false},` +
						`"effective_params":{"size":"2048x2048"}}}`
				}
				return 500, `{"code":500,"msg":"unexpected path"}`
			})
			c := b.client()
			cat, err := c.MioraCapabilities(context.Background(), mioraTestAuth("u1"), false)
			// capabilities 在这个 backend 返回 500（上面 default 分支）→ 直接解析测试目录当 spec
			_ = cat
			_ = err
			specCat, err2 := parseMioraCapabilities(json.RawMessage(mioraTestCapabilitiesJSON), "global")
			if err2 != nil {
				t.Fatal(err2)
			}
			spec, _ := specCat.Image.Model("gpt-image-2.6-sunburst-f")
			plan, err := BuildMioraImagePlan(spec, map[string]any{"prompt": "一只猫"})
			if err != nil {
				t.Fatal(err)
			}
			task, err := c.RunMioraImage(context.Background(), mioraTestAuth("u1"), spec, plan, 30*time.Second)
			if err != nil {
				t.Fatalf("RunMioraImage 失败：%v", err)
			}
			// 核心断言 1：提交已是终态时 batch-get 调用次数必须为 0
			if n := b.countPath("/miora/v1/tasks/batch-get"); n != 0 {
				t.Fatalf("提交响应已终态时绝不能调 batch-get，实际调了 %d 次", n)
			}
			if task.ActualCredit != tc.wantCredit || !task.HasCredit {
				t.Fatalf("actual_credit 解析错误：got %v hasCredit=%v want %v true", task.ActualCredit, task.HasCredit, tc.wantCredit)
			}
			// 核心断言 2：URL 完整不截断
			urls := task.ImageURLs()
			if len(urls) != 1 || urls[0] != fullURL {
				t.Fatalf("产物 URL 被截断或丢失：%v want %s", urls, fullURL)
			}
			// 请求带了 Idempotency-Key 与 Bearer
			subReqs := b.snapshot()
			var sawSubmit bool
			for _, r := range subReqs {
				if r.Path == "/miora/v1/tasks" {
					sawSubmit = true
					if !strings.HasPrefix(r.IdemKey, "image-") || r.AuthHeader != "Bearer at-u1" {
						t.Fatalf("提交头缺失：idem=%q auth=%q", r.IdemKey, r.AuthHeader)
					}
				}
			}
			if !sawSubmit {
				t.Fatal("未发出 /miora/v1/tasks 提交")
			}
			// OpenAI 回执组装：actual_credit="0" 时 usage.credit 也是 0（不是省略）
			body, err := MioraImageOpenAIBody(task, "2048x2048")
			if err != nil {
				t.Fatal(err)
			}
			var obj map[string]any
			_ = json.Unmarshal(body, &obj)
			u := obj["usage"].(map[string]any)
			if u["credit"] != tc.wantCredit {
				t.Fatalf("OpenAI usage.credit=%v want %v", u["credit"], tc.wantCredit)
			}
		})
	}
}

func TestMioraAsyncPollDynamicIntervalAndTransientTolerance(t *testing.T) {
	// 替换包内轮询 sleep 为记录器（不真睡），验证 next_poll_after_ms 动态间隔被逐次采纳
	origSleep := sleepMioraPoll
	var mu sync.Mutex
	var sleeps []time.Duration
	sleepMioraPoll = func(ctx context.Context, d time.Duration) error {
		mu.Lock()
		sleeps = append(sleeps, d)
		mu.Unlock()
		return nil
	}
	t.Cleanup(func() { sleepMioraPoll = origSleep })

	pollCount := 0
	seenUsers := map[string]bool{}
	b := newMioraTestBackend(t, func(r mioraRecordedReq) (int, string) {
		switch r.Path {
		case "/miora/v1/tasks":
			// 异步模型提交返回 running，task_id 前缀 mmt_
			return 200, `{"code":0,"data":{"task_id":"mmt_async_1","status":"running","progress":5,"next_poll_after_ms":5000}}`
		case "/miora/v1/tasks/batch-get":
			pollCount++
			seenUsers[r.UserID] = true
			if r.Body != `{"task_ids":["mmt_async_1"]}` {
				return 400, `{"code":40001,"msg":"bad task_ids"}`
			}
			switch pollCount {
			case 1:
				return 200, `{"code":0,"data":{"tasks":[{"task_id":"mmt_async_1","status":"running","progress":20,"next_poll_after_ms":5732}]}}`
			case 2:
				return 502, `{"code":502,"msg":"transient bad gateway"}` // 瞬时 5xx 必须容忍，不能丢任务
			case 3:
				return 200, `{"code":0,"data":{"tasks":[{"task_id":"mmt_async_1","status":"running","progress":80,"next_poll_after_ms":9165}]}}`
			default:
				return 200, `{"code":0,"data":{"tasks":[{"task_id":"mmt_async_1","status":"succeeded","progress":100,` +
					`"artifacts":[{"kind":"image","url":"https://x.cos.ap-hongkong.myqcloud.com/a/b.png","mime_type":"image/png"}],` +
					`"billing":{"actual_credit":"2.18"}}]}}`
			}
		}
		return 404, `{"code":404}`
	})
	c := b.client()
	specCat, _ := parseMioraCapabilities(json.RawMessage(mioraTestCapabilitiesJSON), "global")
	spec, _ := specCat.Image.Model("nano-banana-3")
	plan, _ := BuildMioraImagePlan(spec, map[string]any{"prompt": "猫"})
	task, err := c.RunMioraImage(context.Background(), mioraTestAuth("owner-uid"), spec, plan, time.Minute)
	if err != nil {
		t.Fatalf("异步轮询应容忍瞬时 502 并跑完：%v", err)
	}
	if !task.Succeeded() || task.ActualCredit != 2.18 {
		t.Fatalf("终态结果不对：%+v", task)
	}
	if b.countPath("/miora/v1/tasks") != 1 {
		t.Fatalf("异步任务绝不能重复提交，实际 /tasks 调用 %d 次", b.countPath("/miora/v1/tasks"))
	}
	// 轮询始终用提交它的同一个账号
	if len(seenUsers) != 1 || !seenUsers["owner-uid"] {
		t.Fatalf("轮询中途换了账号：%v", seenUsers)
	}
	mu.Lock()
	gotSleeps := append([]time.Duration(nil), sleeps...)
	mu.Unlock()
	// 预期 sleep 序列：[5000ms, 5732ms, 5732*2ms(退避容错后，容许 ≥5732ms), 9165ms]
	if len(gotSleeps) < 4 {
		t.Fatalf("sleep 次数不足：%v", gotSleeps)
	}
	if gotSleeps[0] != 5*time.Second || gotSleeps[1] != 5732*time.Millisecond {
		t.Fatalf("前两次轮询间隔未按 next_poll_after_ms 动态采纳：%v", gotSleeps)
	}
	lastSleep := gotSleeps[len(gotSleeps)-1]
	if lastSleep != 9165*time.Millisecond {
		t.Fatalf("最后一次轮询间隔应为动态 9165ms，实得 %v（全序列 %v）", lastSleep, gotSleeps)
	}
}

func TestMioraSubmitNoReplayRedLines(t *testing.T) {
	cases := []struct {
		name string
		code int
		body string
	}{
		{"http_500", 500, `{"code":500,"msg":"internal error"}`},
		{"http_502", 502, `{"msg":"bad gateway"}`},
		{"missing_task_id_on_200", 200, `{"code":0,"data":{"status":"running"}}`},
		{"non_json_200", 200, `<html>proxy gateway page</html>`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := newMioraTestBackend(t, func(r mioraRecordedReq) (int, string) {
				return tc.code, tc.body
			})
			c := b.client()
			specCat, _ := parseMioraCapabilities(json.RawMessage(mioraTestCapabilitiesJSON), "global")
			spec, _ := specCat.Image.Model("hy-image-3.5-official")
			plan, _ := BuildMioraImagePlan(spec, map[string]any{"prompt": "猫"})
			_, err := c.RunMioraImage(context.Background(), mioraTestAuth("u1"), spec, plan, 10*time.Second)
			if err == nil {
				t.Fatal("应返回错误")
			}
			var tf *MioraTaskFailure
			if !errors.As(err, &tf) || tf.Submitted || !tf.NoReplay {
				t.Fatalf("红线被破坏：%s 场景应标 NoReplay=true 且 Submitted=false，实得 err=%v tf=%+v", tc.name, err, tf)
			}
			if n := b.countPath("/miora/v1/tasks"); n != 1 {
				t.Fatalf("提交不得重放：/tasks 调用 %d 次 want 1", n)
			}
		})
	}
	// 提交超时（客户端 ctx 到期）：也绝不重放
	slow := newMioraTestBackend(t, func(r mioraRecordedReq) (int, string) {
		time.Sleep(300 * time.Millisecond)
		return 200, `{"code":0,"data":{"task_id":"mmt_late","status":"succeeded"}}`
	})
	c := slow.client()
	specCat, _ := parseMioraCapabilities(json.RawMessage(mioraTestCapabilitiesJSON), "global")
	spec, _ := specCat.Image.Model("hy-image-3.5-official")
	plan, _ := BuildMioraImagePlan(spec, map[string]any{"prompt": "猫"})
	_, err := c.RunMioraImage(context.Background(), mioraTestAuth("u1"), spec, plan, 50*time.Millisecond)
	var tf *MioraTaskFailure
	if err == nil || !errors.As(err, &tf) || !tf.NoReplay {
		t.Fatalf("提交超时绝不可换号重放（NoReplay=true）：err=%v tf=%+v", err, tf)
	}
}

func TestMioraSubmitPreTaskRejectionAllowsFailoverWithNewIdemKey(t *testing.T) {
	var idemKeys []string
	subCalls := 0
	b := newMioraTestBackend(t, func(r mioraRecordedReq) (int, string) {
		if r.Path == "/miora/v1/tasks" {
			subCalls++
			idemKeys = append(idemKeys, r.IdemKey)
			if subCalls == 1 {
				return 429, `{"error_code":"RATE_LIMITED","msg":"too many requests","retry_after_seconds":5}`
			}
			return 200, `{"code":0,"data":{"task_id":"mmt_retry_ok","status":"succeeded","artifacts":[{"kind":"image","url":"https://a.cos.ap-hongkong.myqcloud.com/x.png"}],"billing":{"actual_credit":"4.06"}}}`
		}
		return 404, `{}`
	})
	c := b.client()
	specCat, _ := parseMioraCapabilities(json.RawMessage(mioraTestCapabilitiesJSON), "global")
	spec, _ := specCat.Image.Model("hy-image-3.5-official")
	plan, _ := BuildMioraImagePlan(spec, map[string]any{"prompt": "猫"})

	_, err1 := c.RunMioraImage(context.Background(), mioraTestAuth("u1"), spec, plan, 10*time.Second)
	var tf1 *MioraTaskFailure
	if err1 == nil || !errors.As(err1, &tf1) || tf1.Submitted || tf1.NoReplay {
		t.Fatalf("429 提交前拒绝应允许换号重试（NoReplay=false）：err=%v tf=%+v", err1, tf1)
	}
	task2, err2 := c.RunMioraImage(context.Background(), mioraTestAuth("u2"), spec, plan, 10*time.Second)
	if err2 != nil || !task2.Succeeded() {
		t.Fatalf("换号后应成功：err=%v", err2)
	}
	if len(idemKeys) != 2 || idemKeys[0] == "" || idemKeys[0] == idemKeys[1] {
		t.Fatalf("换号重试必须使用全新的 Idempotency-Key：%v", idemKeys)
	}
}

func TestMioraUploadPresignedNeverSendsBusinessHeaders(t *testing.T) {
	pngBytes := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	pngDataURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)

	b := &mioraTestBackend{}
	b.onCall = func(r mioraRecordedReq) (int, string) {
		switch r.Path {
		case "/miora/v1/uploads":
			return 200, `{"code":0,"data":{"file_key":"fk_test_1","reused":false,"upload":{` +
				`"url":"` + b.srv.URL + `/presigned-put","method":"PUT","headers":{"x-cos-meta-test":"v1","Content-Type":"image/png"}}}}`
		case "/presigned-put":
			if r.Method != http.MethodPut {
				return 400, "method not PUT"
			}
			return 200, "ok"
		case "/miora/v1/tasks":
			return 200, `{"code":0,"data":{"task_id":"mmt_edit1","status":"succeeded","artifacts":[{"kind":"image","url":"https://cos.tj-global.qq.com/out.png"}],"billing":{"actual_credit":"4.06"}}}`
		}
		return 404, `{}`
	}
	b.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		rec := mioraRecordedReq{
			Method: r.Method, Path: r.URL.Path, Host: r.Host, Body: string(raw),
			IdemKey: r.Header.Get("Idempotency-Key"), AuthHeader: r.Header.Get("Authorization"),
			UserID: r.Header.Get("X-User-Id"), Cookie: r.Header.Get("Cookie"), Header: r.Header.Clone(),
		}
		b.mu.Lock()
		b.reqs = append(b.reqs, rec)
		b.mu.Unlock()
		status, body := b.onCall(rec)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(b.srv.Close)

	c := b.client()
	specCat, _ := parseMioraCapabilities(json.RawMessage(mioraTestCapabilitiesJSON), "global")
	spec, _ := specCat.Image.Model("hy-image-3.5-official")
	plan, err := BuildMioraImagePlan(spec, map[string]any{"prompt": "改成蓝色", "image": []any{pngDataURL}})
	if err != nil {
		t.Fatalf("edit plan 失败：%v", err)
	}
	task, err := c.RunMioraImage(context.Background(), mioraTestAuth("u1"), spec, plan, 15*time.Second)
	if err != nil || !task.Succeeded() {
		t.Fatalf("改图任务失败：task=%+v err=%v", task, err)
	}
	// 检查 PUT 预签名上传：请求头里绝不能有 Authorization / X-User-Id / Cookie / Idempotency-Key，但必须带 upload.headers
	var putReq *mioraRecordedReq
	all := b.snapshot()
	for i := range all {
		if all[i].Path == "/presigned-put" {
			putReq = &all[i]
		}
	}
	if putReq == nil {
		t.Fatal("reused=false 时未发起预签名 PUT")
	}
	if putReq.AuthHeader != "" || putReq.Cookie != "" || putReq.UserID != "" || putReq.IdemKey != "" {
		t.Fatalf("预签名 PUT 泄漏了业务头！auth=%q user=%q cookie=%q idem=%q",
			putReq.AuthHeader, putReq.UserID, putReq.Cookie, putReq.IdemKey)
	}
	if putReq.Header.Get("x-cos-meta-test") != "v1" {
		t.Fatalf("预签名 PUT 未带 upload.headers：%v", putReq.Header)
	}
	if putReq.Body != string(pngBytes) {
		t.Fatalf("预签名 PUT body 不是原始图片字节")
	}
	// 提交任务的 references 里用了上传得到的 file_key，且图像 params 里没有 type 字段（type 是视频专属）
	var submitBody map[string]any
	for _, r := range b.snapshot() {
		if r.Path == "/miora/v1/tasks" {
			_ = json.Unmarshal([]byte(r.Body), &submitBody)
		}
	}
	params, _ := submitBody["params"].(map[string]any)
	if submitBody["capability"] != "image.generate" || submitBody["model"] != "hy-image-3.5-official" {
		t.Fatalf("提交信封不对：%v", submitBody)
	}
	if _, hasType := params["type"]; hasType {
		t.Fatalf("图像 params 不应带 type 字段：%v", params)
	}
	refs, _ := params["references"].([]any)
	if len(refs) != 1 {
		t.Fatalf("references 未带上上传 file_key：%v", params)
	}

	// reused=true 秒传时不应发 PUT
	putCountBefore := b.countPath("/presigned-put")
	b.onCall = func(r mioraRecordedReq) (int, string) {
		if r.Path == "/miora/v1/uploads" {
			return 200, `{"code":0,"data":{"file_key":"fk_cached","reused":true}}`
		}
		return 200, `{"code":0,"data":{"task_id":"mmt_edit2","status":"succeeded","artifacts":[{"kind":"image","url":"https://cos.tj-global.qq.com/o2.png"}]}}`
	}
	_, err = c.MioraUploadMedia(context.Background(), mioraTestAuth("u1"), spec, "reference_images", "image", pngDataURL)
	if err != nil || b.countPath("/presigned-put") != putCountBefore {
		t.Fatalf("秒传 reused=true 不应触发 PUT：err=%v put=%d", err, b.countPath("/presigned-put"))
	}
}

func TestMioraVideoPlanValidationAndParams(t *testing.T) {
	specCat, _ := parseMioraCapabilities(json.RawMessage(mioraTestCapabilitiesJSON), "global")
	mm, _ := specCat.Video.Model("minimax-h3")

	// 文生视频合法参数：必须带 type=text、resolution、seconds、aspect_ratio（与真机一致）
	plan, err := BuildMioraVideoPlan(mm, map[string]any{
		"prompt": "一只猫奔跑", "resolution": "768P", "seconds": float64(4), "aspect_ratio": "16:9",
	})
	if err != nil {
		t.Fatalf("合法文生视频被拒：%v", err)
	}
	p := plan.Params
	if p["type"] != "text" || p["seconds"] != 4 || p["resolution"] != "768P" || p["aspect_ratio"] != "16:9" {
		t.Fatalf("文生视频 params 形态不对：%v", p)
	}

	// 本地拒绝越界 seconds / 越界 resolution（防上游 14407 白打号）
	for _, bad := range []map[string]any{
		{"prompt": "x", "seconds": float64(1), "resolution": "768P"},  // min=4
		{"prompt": "x", "seconds": float64(99), "resolution": "768P"}, // max=15
		{"prompt": "x", "seconds": float64(4), "resolution": "1080P"}, // 不在 [768P,2K]
		{"prompt": "x", "seconds": "abc", "resolution": "768P"},
	} {
		if _, err := BuildMioraVideoPlan(mm, bad); err == nil {
			t.Fatalf("越界参数应被本地拒绝：%v", bad)
		}
	}

	// 首尾帧 vs 参考互斥、尾帧需首帧
	if _, err := BuildMioraVideoPlan(mm, map[string]any{"prompt": "x", "image": "data:image/png;base64,AA", "reference_images": []any{"data:image/png;base64,BB"}}); err == nil {
		t.Fatal("首尾帧与参考图同时传应本地拒绝")
	}
	if _, err := BuildMioraVideoPlan(mm, map[string]any{"prompt": "x", "last_image": "data:image/png;base64,AA"}); err == nil {
		t.Fatal("只有尾帧无首帧应本地拒绝")
	}
	// 首尾帧模式默认不带 aspect_ratio（比例由首帧决定），type=frames
	planF, err := BuildMioraVideoPlan(mm, map[string]any{"prompt": "x", "image": "fk_existing_123"})
	if err != nil || planF.Params["type"] != "frames" || planF.Params["aspect_ratio"] != nil {
		t.Fatalf("首尾帧参数形态不对：%v err=%v", planF, err)
	}

	// ToVideoTaskState：succeeded / cancelled 映射正确，0 积分保留 HasCredit
	succ := MioraTask{TaskID: "mmt_v1", Status: "succeeded", ActualCredit: 0, HasCredit: true,
		Artifacts: []MioraArtifact{{Kind: "video", URL: "https://cos.tj-global.qq.com/v.mp4"}}}
	vs := succ.ToVideoTaskState("mmt_v1")
	if !vs.Done() || !vs.Succeeded() || !vs.HasCredit || len(vs.URLs) != 1 {
		t.Fatalf("succeeded 视频状态映射错误：%+v", vs)
	}
	canc := MioraTask{TaskID: "mmt_v2", Status: "cancelled", ErrorText: "已取消"}
	cs := canc.ToVideoTaskState("mmt_v2")
	if !cs.Done() || cs.Succeeded() || cs.Status != "failed" {
		t.Fatalf("cancelled 应映射为网关终态 failed：%+v", cs)
	}
}

func TestMioraErrorCodeMapping(t *testing.T) {
	cases := map[string]ErrKind{
		"QUOTA_EXCEEDED":      ErrHardCredit,
		"RATE_LIMITED":        ErrSoftRate,
		"CONCURRENCY_LIMITED": ErrSoftRate,
		"UPSTREAM_BUSY":       ErrUpstreamBusy,
		"UNAUTHENTICATED":     ErrSessionDead,
		"CONTENT_REJECTED":    ErrContentBlocked,
		"INVALID_ARGUMENT":    ErrBadParams,
		"MODEL_NOT_AVAILABLE": ErrModelMissing,
		"ROUTE_NOT_FOUND":     ErrModelMissing,
	}
	for code, want := range cases {
		raw := []byte(`{"code":1,"error_code":"` + code + `","msg":"test error"}`)
		ue := mioraErrorFromBody(400, nil, raw)
		if ue.Kind != want {
			t.Errorf("error_code=%s 映射 Kind=%v want %v", code, ue.Kind, want)
		}
	}
	// HTTP 200 包业务错误 code!=0 也应映射成非 2xx Status（不污染上层状态码判断）
	c := New()
	_, _, err := c.classifyMioraResponse(200, nil, []byte(`{"code":14407,"msg":"unsupported video duration"}`))
	var ue *Error
	if err == nil || !errors.As(err, &ue) || ue.Status < 400 {
		t.Fatalf("HTTP 200 + code 14407 应映射为非 2xx *Error：err=%v ue=%+v", err, ue)
	}
}

// TestMioraPlanImageSizeAuto OpenAI 客户端默认 size:"auto" 视同未指定，走默认规划不报错。
func TestMioraPlanImageSizeAuto(t *testing.T) {
	specCat, _ := parseMioraCapabilities(json.RawMessage(mioraTestCapabilitiesJSON), "global")
	hy, _ := specCat.Image.Model("hy-image-3.5-official")
	plan, err := BuildMioraImagePlan(hy, map[string]any{"prompt": "x", "size": "auto"})
	if err != nil {
		t.Fatalf("size:auto 不应报错：%v", err)
	}
	if plan.Params["size"] == nil && plan.Params["resolution"] == nil {
		t.Fatalf("size:auto 应规划出合法尺寸/分辨率：%v", plan.Params)
	}
}

// TestMioraPollReconcileOnCancel 取消/超时前先 cancel 再做一次最终 batch-get 对账：
// 若任务刚好已 succeeded，直接返回成功结果（含 actual_credit）而不丢账。
func TestMioraPollReconcileOnCancel(t *testing.T) {
	origSleep := sleepMioraPoll
	sleepMioraPoll = func(ctx context.Context, d time.Duration) error { return context.Canceled } // 模拟取消时正在 sleep
	t.Cleanup(func() { sleepMioraPoll = origSleep })

	cancelCalls := 0
	b := newMioraTestBackend(t, func(r mioraRecordedReq) (int, string) {
		switch r.Path {
		case "/miora/v1/tasks/batch-get":
			return 200, `{"code":0,"data":{"tasks":[{"task_id":"mmt_just_done","status":"succeeded","progress":100,` +
				`"artifacts":[{"kind":"video","url":"https://cos.tj-global.qq.com/j.mp4","mime_type":"video/mp4"}],` +
				`"billing":{"actual_credit":"40.64"}}]}}`
		default:
			if strings.HasSuffix(r.Path, "/cancel") {
				cancelCalls++
				return 200, `{"code":0,"data":{}}`
			}
			return 200, `{}`
		}
	})
	c := b.client()
	snap := MioraTask{TaskID: "mmt_just_done", Status: "running", NextPollAfterMs: 5000}
	got, err := c.MioraPollTask(context.Background(), mioraTestAuth("u1"), "mmt_just_done", &snap, time.Minute)
	if err != nil || !got.Succeeded() || got.ActualCredit != 40.64 {
		t.Fatalf("取消前对账找回成功终态失败：got=%+v err=%v", got, err)
	}
	if cancelCalls != 1 {
		t.Fatalf("取消对账应先调一次 cancel：%d", cancelCalls)
	}
}

// TestMioraCapabilitiesConcurrentSingleflight 并发 24 个请求拉同一 uid 目录：只发 1 次 HTTP 且全部成功（-race 验证）。
func TestMioraCapabilitiesConcurrentSingleflight(t *testing.T) {
	var calls int32
	var mu sync.Mutex
	b := newMioraTestBackend(t, func(r mioraRecordedReq) (int, string) {
		mu.Lock()
		calls++
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		return 200, mioraTestCapabilitiesJSON
	})
	c := b.client()
	a := mioraTestAuth("u-conc")
	var wg sync.WaitGroup
	errs := make(chan error, 24)
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cat, err := c.MioraCapabilities(context.Background(), a, false)
			if err != nil || cat == nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatalf("并发拉取有失败：%v", e)
	}
	mu.Lock()
	gotCalls := calls
	mu.Unlock()
	if gotCalls != 1 {
		t.Fatalf("并发单飞失效：HTTP capabilities 请求 %d 次 want 1", gotCalls)
	}
}

// TestMioraSubmitUpstreamBusyNotNoReplay M7 回归：UPSTREAM_BUSY（HTTP 200 信封与 HTTP 400 外壳）是明确未接单拒绝，
// 应标 NoReplay=false 允许换号，Kind=ErrUpstreamBusy 不罚号。
func TestMioraSubmitUpstreamBusyNotNoReplay(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
	}{
		{"envelope_200", 200, `{"code":6020,"error_code":"UPSTREAM_BUSY","msg":"queue full"}`},
		{"http_400", 400, `{"error_code":"UPSTREAM_BUSY","msg":"busy"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newMioraTestBackend(t, func(r mioraRecordedReq) (int, string) { return tc.code, tc.body })
			c := b.client()
			specCat, _ := parseMioraCapabilities(json.RawMessage(mioraTestCapabilitiesJSON), "global")
			spec, _ := specCat.Image.Model("hy-image-3.5-official")
			plan, _ := BuildMioraImagePlan(spec, map[string]any{"prompt": "猫"})
			_, err := c.RunMioraImage(context.Background(), mioraTestAuth("u1"), spec, plan, 10*time.Second)
			var tf *MioraTaskFailure
			if err == nil || !errors.As(err, &tf) {
				t.Fatalf("应返回 MioraTaskFailure：%v", err)
			}
			if tf.NoReplay || tf.Submitted {
				t.Fatalf("UPSTREAM_BUSY 明确未接单，不应 NoReplay：tf=%+v err=%v", tf, err)
			}
			var ue *Error
			if !errors.As(err, &ue) || ue.Kind != ErrUpstreamBusy {
				t.Fatalf("Kind 应保留 ErrUpstreamBusy：ue=%+v", ue)
			}
			if b.countPath("/miora/v1/tasks") != 1 {
				t.Fatalf("单次 RunMioraImage 内部不得自动重放：%d 次", b.countPath("/miora/v1/tasks"))
			}
		})
	}
}

// TestMioraCapabilitiesForceJoinsInFlight M2 回归：在途 flight 存在时 force=true 必须加入等待而非覆盖 e.done，
// 否则原 waiter 的 channel 会被孤儿化漏关。
func TestMioraCapabilitiesForceJoinsInFlight(t *testing.T) {
	var calls int32
	var mu sync.Mutex
	b := newMioraTestBackend(t, func(r mioraRecordedReq) (int, string) {
		mu.Lock()
		calls++
		mu.Unlock()
		time.Sleep(80 * time.Millisecond)
		return 200, mioraTestCapabilitiesJSON
	})
	c := b.client()
	a := mioraTestAuth("u-force")

	var wg sync.WaitGroup
	errs := make(chan error, 3)
	for i, f := range []bool{false, false, true} {
		wg.Add(1)
		go func(force bool, idx int) {
			defer wg.Done()
			if idx > 0 {
				time.Sleep(15 * time.Millisecond) // 保证 G0 先占据在途 flight
			}
			cat, err := c.MioraCapabilities(context.Background(), a, force)
			if err != nil || cat == nil {
				errs <- err
			}
		}(f, i)
	}
	doneCh := make(chan struct{})
	go func() { wg.Wait(); close(doneCh) }()
	select {
	case <-doneCh:
	case <-time.After(3 * time.Second):
		t.Fatal("force=true 与在途 flight 并发导致有调用方挂死未返回！")
	}
	close(errs)
	for e := range errs {
		t.Fatalf("并发结果有失败：%v", e)
	}
	mu.Lock()
	got := calls
	mu.Unlock()
	if got != 1 {
		t.Fatalf("在途 flight 应被共享而非重复发起：HTTP 调用 %d 次 want 1", got)
	}
}

// TestMioraCapabilitiesStaleOnErrorConsistent M3 回归：已有旧目录过期后刷新 500，leader 与并发 waiter
// 都必须拿到 (旧目录, nil)，且只打一次刷新请求。
func TestMioraCapabilitiesStaleOnErrorConsistent(t *testing.T) {
	failMode := false
	var mu sync.Mutex
	calls := 0
	b := newMioraTestBackend(t, func(r mioraRecordedReq) (int, string) {
		mu.Lock()
		calls++
		fm := failMode
		mu.Unlock()
		if fm {
			time.Sleep(30 * time.Millisecond)
			return 500, `{"code":500,"msg":"miora down"}`
		}
		return 200, mioraTestCapabilitiesJSON
	})
	c := b.client()
	a := mioraTestAuth("u-stale")
	first, err := c.MioraCapabilities(context.Background(), a, false)
	if err != nil || first == nil {
		t.Fatalf("首次拉取失败：%v", err)
	}
	// 手动把缓存 TTL 置为已过期
	st := c.mioraState()
	st.mu.Lock()
	st.byUID[a.UID].expiresAt = time.Now().Add(-time.Second)
	st.mu.Unlock()

	mu.Lock()
	failMode = true
	mu.Unlock()

	const N = 16
	var wg sync.WaitGroup
	resCh := make(chan *MioraCatalog, N)
	errCh := make(chan error, N)
	for i := 0; i < N; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cat, e := c.MioraCapabilities(context.Background(), a, false)
			resCh <- cat
			errCh <- e
		}()
	}
	wg.Wait()
	close(resCh)
	close(errCh)
	for e := range errCh {
		if e != nil {
			t.Fatalf("stale-while-error 下调用方不应收到 error：%v", e)
		}
	}
	for cat := range resCh {
		if cat == nil || cat.DefaultModel(MioraImageCapability) != "hy-image-3.5-official" {
			t.Fatalf("stale-while-error 下所有调用方应拿到旧目录：%+v", cat)
		}
	}
	mu.Lock()
	total := calls
	mu.Unlock()
	if total != 2 { // 首次成功 1 次 + 单飞刷新失败 1 次（其余 15 路全部等待同一 flight）
		t.Fatalf("刷新必须单飞：总 HTTP 调用 %d 次 want 2", total)
	}
}

// TestMioraPollReconcileCancelledKeepsError L2 回归：对账拿到 cancelled 终态不应把超时/取消误报成 err=nil。
func TestMioraPollReconcileCancelledKeepsError(t *testing.T) {
	origSleep := sleepMioraPoll
	sleepMioraPoll = func(ctx context.Context, d time.Duration) error { return context.Canceled }
	t.Cleanup(func() { sleepMioraPoll = origSleep })

	b := newMioraTestBackend(t, func(r mioraRecordedReq) (int, string) {
		if strings.HasSuffix(r.Path, "/cancel") {
			return 200, `{"code":0,"data":{}}`
		}
		return 200, `{"code":0,"data":{"tasks":[{"task_id":"mmt_canc","status":"cancelled","error":{"message":"cancelled by user"}}]}}`
	})
	c := b.client()
	snap := MioraTask{TaskID: "mmt_canc", Status: "running", NextPollAfterMs: 5000}
	_, err := c.MioraPollTask(context.Background(), mioraTestAuth("u1"), "mmt_canc", &snap, time.Minute)
	if err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("对账为 cancelled 时必须保留原取消错误而非 nil：%v", err)
	}
}

// TestIsLegacyMediaModelColdStartMatrix 冷启动判据矩阵：cn:hy-image-3.5 走 miora、global:hy-image-3.5 保持 legacy。
func TestIsLegacyMediaModelColdStartMatrix(t *testing.T) {
	c := New()
	if c.IsLegacyMediaModel("cn", "hy-image-3.5", "image") {
		t.Fatal("冷启动 cn:hy-image-3.5 应判非 legacy（走 miora）")
	}
	if !c.IsLegacyMediaModel("global", "hy-image-3.5", "image") {
		t.Fatal("global:hy-image-3.5 应始终判 legacy（便宜已验证通道）")
	}
	if !c.IsLegacyMediaModel("global", "hunyuan-image-alpha", "image") {
		t.Fatal("显式 global:hunyuan-image-alpha 应保持 legacy 契约")
	}
}
