package upstream

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// 借鉴 ithtelab/workbuddy-manager #626 (0116)：HTTP 408 超时不作为会话失效证据。
func TestClassify408NotSessionDead(t *testing.T) {
	bodies := []string{
		`{"code":12153,"msg":"Offline user session not found"}`,
		`Offline user session not found`,
		`{"code":12153,"msg":"token expired"}`,
	}
	for _, b := range bodies {
		if got := Classify(http.StatusRequestTimeout, b); got == ErrSessionDead {
			t.Fatalf("HTTP 408 不应判为 ErrSessionDead（body=%s）", b)
		}
	}
	// 对照：401 与 403 的 12153 仍按 session dead 判据处理。
	if got := Classify(http.StatusUnauthorized, bodies[0]); got != ErrSessionDead {
		t.Fatalf("HTTP 401 + code=12153 应判 ErrSessionDead，实际 %v", got)
	}
	if isSessionDeadBody(http.StatusRequestTimeout, bodies[0]) {
		t.Fatal("isSessionDeadBody 对 408 应返回 false")
	}
}

// 上游 PR #453 小项：chat_stream 非 2xx WARN 日志补打 WWW-Authenticate（401 HTML 页里只有该头能区分吊销原因）。
func TestChatStreamWarnIncludesWWWAuthenticate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token", error_description="Session has been revoked"`)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte("<html>401 Unauthorized</html>"))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), ChatBaseCN: srv.URL}

	var mu sync.Mutex
	var buf bytes.Buffer
	mu.Lock()
	orig := log.Writer()
	log.SetOutput(&buf)
	mu.Unlock()
	defer func() {
		mu.Lock()
		log.SetOutput(orig)
		mu.Unlock()
	}()

	_, _, _, _ = c.ChatStreamContext(t.Context(),
		&auth.Auth{UID: "u401", AccessToken: "at-test", ExpiresAt: time.Now().Add(time.Hour).Unix()},
		[]byte(`{"model":"glm-5.2","messages":[{"role":"user","content":"hi"}],"stream":true}`),
		"", ChatMeta{}, nil)

	mu.Lock()
	out := buf.String()
	mu.Unlock()
	if !strings.Contains(out, "chat_stream") || !strings.Contains(out, `WWW-Authenticate: Bearer error="invalid_token"`) {
		t.Fatalf("chat_stream WARN 日志应包含 WWW-Authenticate 质询头，实际日志:\n%s", out)
	}
}
