package upstream

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// TestRefreshNeverFollowsRedirect 刷新端点回 302 时绝不跟随跳转：
// 防止 X-Refresh-Token 自定义头被 Go 原样转发给跳转目标（niyouhub PR #277 同源安全边界）。
func TestRefreshNeverFollowsRedirect(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		_ = r.Header.Get("X-Refresh-Token")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":0,"data":{"accessToken":"leaked","refreshToken":"leaked"}}`))
	}))
	defer target.Close()

	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/steal", http.StatusFound)
	}))
	defer src.Close()

	c := New()
	c.HTTP = src.Client()
	c.ChatBaseCN = src.URL
	a := &auth.Auth{UID: "u-redir", AccessToken: "at-1", RefreshToken: "rt-secret-1", Domain: "www.workbuddy.cn"}
	err := c.RefreshToken(a)
	if err == nil {
		t.Fatal("refresh 收到 302 必须报错，不得跟随")
	}
	if got := targetHits.Load(); got != 0 {
		t.Fatalf("refresh 跟随了重定向并请求了目标 %d 次（RT 泄漏风险）", got)
	}
}

// TestErrorMessagesAreSingleLine 多行 HTML 错误页进入 *Error.Msg 时压成单行（日志/面板/冷却 reason 不碎行）。
func TestErrorMessagesAreSingleLine(t *testing.T) {
	if s := redactDeviceTokenSecret("load failed: token=v3:ABCDEFGHIJKLMNOPQRSTUVWXYZ012345 status 500"); strings.Contains(s, "ABCDEFGHIJ") || !strings.Contains(s, "<redacted>") {
		t.Fatalf("令牌脱敏失效: %q", s)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte("<html>\r\n  <head><title>401 Authorization Required</title></head>\n\t<body>\n    <center>openresty</center>\n  </body>\n</html>"))
	}))
	defer srv.Close()
	c := New()
	c.HTTP = srv.Client()
	c.ChatBaseCN = srv.URL
	a := &auth.Auth{UID: "u-html", AccessToken: "at", RefreshToken: "rt", Domain: "www.workbuddy.cn"}
	// 触发一次 refresh（401 非 HTML 解析 → 包装为 Error.Msg 经 truncate 压单行），或直接测包内 truncate。
	_ = c.RefreshToken(a)
	msg := truncate("<html>\r\n  <head><title>401</title></head>\n\t<body>Unauthorized</body>\n</html>", 200)
	if strings.ContainsAny(msg, "\r\n\t") {
		t.Fatalf("truncate 未压平多行错误: %q", msg)
	}
}
