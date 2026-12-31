package server

import (
	"net/http/httptest"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// B-M3：视频轮询命中节流缓存或限流快照兜底时客户端拿到 HTTP 200 正常任务快照，
// /metrics 不得把这类正常轮询计入 failed（对齐 3D 节流缓存回执口径）。
func TestVideoPollCachedResponsesCountAsPromSuccess(t *testing.T) {
	_, f := newPollModeFake("running")
	h := NewHandler(Config{Pool: imagePool(), Upstream: f.client()})
	const model = "m-prom-video-throttle-case"
	h.videoLedger.put("vid-prom-1", "c1", "cn", model)
	h.videoLedger.noteState("vid-prom-1", upstream.VideoTaskState{Status: "running"})

	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, httptest.NewRequest("GET", "/v1/videos/vid-prom-1", nil))
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest("GET", "/v1/videos/vid-prom-1", nil)) // 3s 内再查 → 命中 pollWait 节流缓存
	if rec1.Code != 200 || rec2.Code != 200 {
		t.Fatalf("两次查询均应 200：r1=%d r2=%d", rec1.Code, rec2.Code)
	}
	snap := MetricsSnapshotOf()
	for _, m := range snap.Models {
		if m.Model == model {
			if m.Success != 2 || m.Failed != 0 {
				t.Fatalf("两次正常 200 快照轮询应记 success=2 failed=0，实际 success=%d failed=%d", m.Success, m.Failed)
			}
			return
		}
	}
	t.Fatalf("快照中未找到模型 %s 的指标行", model)
}
