package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// R5-A1：Responses input_file 携带图片 file_data 时不能被静默丢成纯文本字符串（模型根本收不到图）。
func TestResponsesInputFileImageNotSilentlyDropped(t *testing.T) {
	const pngURI = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	var lastUpstreamContent any
	up := newFakeUpstream(t, func(string) (int, string, bool) { return 200, okChatSSE, true })
	origRT := up.HTTP.Transport
	upWrap := up.HTTP
	upWrap.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		var obj map[string]any
		_ = json.Unmarshal(b, &obj)
		if msgs, ok := obj["messages"].([]any); ok {
			for _, m := range msgs {
				mm := m.(map[string]any)
				if mm["role"] == "user" {
					lastUpstreamContent = mm["content"]
				}
			}
		}
		r2 := r.Clone(r.Context())
		r2.Body = io.NopCloser(strings.NewReader(string(b)))
		return origRT.RoundTrip(r2)
	})

	h := NewHandler(Config{Pool: testPoolWith(&auth.Auth{UID: "u1", AccessToken: "at", ExpiresAt: 9999999999}), Upstream: up})
	body := `{"model":"glm-5.2","stream":false,"input":[{"role":"user","content":[` +
		`{"type":"input_text","text":"描述这张图"},` +
		`{"type":"input_file","filename":"a.png","file_data":"` + pngURI + `"}` +
		`]}]}`
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	parts, ok := lastUpstreamContent.([]any)
	if !ok {
		t.Fatalf("上游收到的 user content 应是含图片的多模态数组，实际被压成了纯字符串（图片丢失）：%T %v", lastUpstreamContent, lastUpstreamContent)
	}
	foundImg := false
	for _, p := range parts {
		if m, ok := p.(map[string]any); ok && m["type"] == "image_url" {
			foundImg = true
		}
	}
	if !foundImg {
		t.Fatalf("上游 content 数组里缺 image_url 图片段：%v", parts)
	}
}
