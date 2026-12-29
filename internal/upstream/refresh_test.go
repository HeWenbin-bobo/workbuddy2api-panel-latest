package upstream

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

const refreshOKBody = `{"code":0,"msg":"ok","data":{"accessToken":"newat","refreshToken":"newrt","expiresIn":3600}}`

func refreshAuth(uid, rt string, ttl time.Duration) *auth.Auth {
	return &auth.Auth{
		UID:          uid,
		AccessToken:  "at",
		RefreshToken: rt,
		ExpiresAt:    time.Now().Add(ttl).Unix(),
	}
}

func withRefreshGrace(t *testing.T, d time.Duration) {
	t.Helper()
	old := refreshGrace
	refreshGrace = d
	t.Cleanup(func() { refreshGrace = old })
}

// TestRefreshTokenIfNeededSingleFlight 同一个 RT 的两个按需刷新并发时，
// 只允许一个 leader 打上游；另一个等结果，不得重复消费 RT。
func TestRefreshTokenIfNeededSingleFlight(t *testing.T) {
	withRefreshGrace(t, 60*time.Second)

	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	c := testClient(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		once.Do(func() { close(started) })
		<-release
		return jsonResp(200, refreshOKBody), nil
	})

	a := refreshAuth("u1", "r1", time.Minute)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- c.RefreshTokenIfNeeded(a, 10*time.Minute)
		}()
	}
	<-started
	time.Sleep(50 * time.Millisecond) // 让第二个 goroutine 进入在途等待
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("refresh: %v", err)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("upstream refresh calls=%d want 1", got)
	}
	if a.AccessToken != "newat" || a.RefreshToken != "newrt" {
		t.Fatalf("tokens=%q/%q want newat/newrt", a.AccessToken, a.RefreshToken)
	}
}

// TestRefreshForcedAndNeededShareCall keepalive 的强制刷新与请求路径的按需刷新
// 撞在一起时，同样只花一次 RT：强制调用等 leader 的结果，不额外发请求。
func TestRefreshForcedAndNeededShareCall(t *testing.T) {
	withRefreshGrace(t, 60*time.Second)

	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	c := testClient(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		once.Do(func() { close(started) })
		<-release
		return jsonResp(200, refreshOKBody), nil
	})

	a := refreshAuth("u1", "r1", time.Minute)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		errs <- c.RefreshToken(a)
	}()
	go func() {
		defer wg.Done()
		errs <- c.RefreshTokenIfNeeded(a, 10*time.Minute)
	}()
	<-started
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("refresh: %v", err)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("upstream refresh calls=%d want 1", got)
	}
}

// TestRefreshGraceReusesResult 刷新成功后 60 秒内，拿着旧 RT 的调用方直接复用
// 结果，不再发请求；旧快照也要被合并成新 token（对应插件的 renewed 宽限）。
func TestRefreshGraceReusesResult(t *testing.T) {
	withRefreshGrace(t, 60*time.Second)

	var calls atomic.Int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return jsonResp(200, refreshOKBody), nil
	})

	a := refreshAuth("u1", "r1", time.Minute)
	if err := c.RefreshToken(a); err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	old := refreshAuth("u1", "r1", time.Minute)
	if err := c.RefreshTokenIfNeeded(old, 10*time.Minute); err != nil {
		t.Fatalf("grace refresh: %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("upstream refresh calls=%d want 1 (grace reuse)", got)
	}
	if old.AccessToken != "newat" || old.RefreshToken != "newrt" {
		t.Fatalf("old snapshot not merged: %q/%q", old.AccessToken, old.RefreshToken)
	}
}

// TestRefreshGraceExpires 宽限窗口外，旧 RT 的调用会重新打上游（用于确认
// 60 秒只是并发窗口，不是长期缓存）。
func TestRefreshGraceExpires(t *testing.T) {
	withRefreshGrace(t, 0)

	var calls atomic.Int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return jsonResp(200, refreshOKBody), nil
	})

	a := refreshAuth("u1", "r1", time.Minute)
	if err := c.RefreshToken(a); err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	old := refreshAuth("u1", "r1", time.Minute)
	if err := c.RefreshTokenIfNeeded(old, 10*time.Minute); err != nil {
		t.Fatalf("second refresh: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("upstream refresh calls=%d want 2 after grace", got)
	}
}

// TestRefreshForcedBypassesGrace 强制刷新（keepalive）必须真正问上游：它承担
// 12153 连续失败计数，不能吃按需刷新的 60 秒宽限，否则上游不换 RT 时会把后续
// 真失败掩盖成成功。并发场景仍由在途共享保护（见上一个用例）。
func TestRefreshForcedBypassesGrace(t *testing.T) {
	withRefreshGrace(t, 60*time.Second)

	var calls atomic.Int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		// 未轮换 RT 时，强制求证不能把上一次成功当作本次成功。
		return jsonResp(200, `{"code":0,"data":{"accessToken":"newat","refreshToken":"r1","expiresIn":3600}}`), nil
	})

	a := refreshAuth("u1", "r1", time.Minute)
	if err := c.RefreshTokenIfNeeded(a, 10*time.Minute); err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	old := refreshAuth("u1", "r1", time.Minute)
	if err := c.RefreshToken(old); err != nil {
		t.Fatalf("forced refresh: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("upstream refresh calls=%d want 2 (forced bypasses grace)", got)
	}
}

func TestVerifySessionJoinsRotatedRefreshInsteadOfReusingSpentToken(t *testing.T) {
	withRefreshGrace(t, time.Minute)
	var calls atomic.Int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		if calls.Add(1) > 1 {
			return jsonResp(401, `{"code":12153,"msg":"invalid_grant"}`), nil
		}
		return jsonResp(200, refreshOKBody), nil
	})
	a := refreshAuth("u1", "r1", time.Minute)
	older := refreshAuth("u1", "r1", time.Minute)
	if err := c.RefreshTokenIfNeeded(a, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := c.VerifySessionAlive(older); err != nil {
		t.Errorf("rotated snapshot was treated as a dead session: %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("refresh calls = %d, want 1", got)
	}
	if older.AccessToken != a.AccessToken || older.RefreshToken != a.RefreshToken {
		t.Error("stale snapshot did not receive the rotated pair")
	}
}

func TestRefreshPublishesBeforeSignallingWaiters(t *testing.T) {
	a := refreshAuth("u1", "r1", time.Minute)
	started, release := make(chan struct{}), make(chan struct{})
	c := testClient(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-release
		return jsonResp(200, refreshOKBody), nil
	})
	done := make(chan error, 1)
	go func() { done <- c.RefreshToken(a) }()
	<-started
	c.refreshMu.Lock()
	call := c.refreshing[refreshKey(a, "r1")]
	c.refreshMu.Unlock()
	if call == nil {
		close(release)
		t.Fatal("missing refresh flight")
	}
	// Hold the account at the write-back boundary. The flight must still
	// be visible until the result has been applied to this account.
	a.Lock()
	close(release)
	select {
	case <-call.done:
		t.Error("waiters were signalled before the new pair was published")
	case <-time.After(100 * time.Millisecond):
	}
	a.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// TestRefreshLoserNotSessionDead 并发落败方拿到 12153 时，如果共享 Auth 已经被
// 另一个刷新换新，应返回 nil 而不是 ErrSessionDead（避免误禁用账号）。
func TestRefreshLoserNotSessionDead(t *testing.T) {
	c := testClient(func(r *http.Request) (*http.Response, error) {
		return jsonResp(200, refreshOKBody), nil
	})
	a := &auth.Auth{UID: "u1", AccessToken: "newat", RefreshToken: "newrt"}
	lost := &refreshResult{
		err: &Error{Kind: ErrSessionDead, Status: 401, Msg: "12153: refresh token is invalid"},
		at:  time.Now(),
	}
	if err := c.applyRefresh(a, lost, "at", "r1"); err != nil {
		t.Fatalf("concurrent loser must not surface session-dead: %v", err)
	}

	// 反例：token 没变时，真正的 12153 仍要透出。
	b := &auth.Auth{UID: "u1", AccessToken: "at", RefreshToken: "r1"}
	if err := c.applyRefresh(b, lost, "at", "r1"); err == nil {
		t.Fatal("real session-dead must surface")
	}
}

// TestRefreshIfNeededSkipsFresh 新鲜 token 不应触发任何上游请求。
func TestRefreshIfNeededSkipsFresh(t *testing.T) {
	var calls atomic.Int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return jsonResp(200, refreshOKBody), nil
	})
	a := refreshAuth("u1", "r1", time.Hour)
	if err := c.RefreshTokenIfNeeded(a, 10*time.Minute); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if got := calls.Load(); got != 0 {
		t.Fatalf("upstream refresh calls=%d want 0", got)
	}
}

// TestRefreshPanicReleasesWaiters leader 在刷新中 panic 时，等待者必须被释放并
// 拿到错误，而不是永久挂在 done 上。
func TestRefreshPanicReleasesWaiters(t *testing.T) {
	withRefreshGrace(t, 60*time.Second)

	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	c := testClient(func(r *http.Request) (*http.Response, error) {
		once.Do(func() { close(started) })
		<-release
		panic("boom")
	})

	a := refreshAuth("u1", "r1", time.Minute)
	leader := make(chan any, 1)
	go func() {
		defer func() { leader <- recover() }()
		_ = c.RefreshToken(a)
	}()
	<-started

	waiter := make(chan error, 1)
	go func() { waiter <- c.RefreshTokenIfNeeded(a, 10*time.Minute) }()
	time.Sleep(20 * time.Millisecond) // 让 waiter 进入在途等待
	close(release)

	if r := <-leader; r == nil {
		t.Fatal("leader should panic")
	}
	select {
	case err := <-waiter:
		if err == nil || !strings.Contains(err.Error(), "refresh panic") {
			t.Fatalf("waiter err=%v want refresh panic", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waiter hung after leader panic")
	}
}

// 刷新响应兼容 snake_case（access_token / refresh_token / expires_in，对照 workbuddy-checkin
// wb.py::normalize_token）：只认 camelCase 会把成功响应当成「no accessToken」失败。
func TestRefreshSnakeCaseResponse(t *testing.T) {
	c := testClient(func(r *http.Request) (*http.Response, error) {
		return jsonResp(200, `{"code":0,"data":{"access_token":"newat","refresh_token":"newrt","expires_in":3600}}`), nil
	})
	a := &auth.Auth{AccessToken: "at", RefreshToken: "rt", ExpiresAt: 1}
	if err := c.RefreshToken(a); err != nil {
		t.Fatalf("snake_case 刷新应成功: %v", err)
	}
	if a.AccessToken != "newat" || a.RefreshToken != "newrt" {
		t.Fatalf("tokens=%q/%q want newat/newrt", a.AccessToken, a.RefreshToken)
	}
	if a.ExpiresAt <= time.Now().Unix()+3000 {
		t.Fatalf("expiresAt=%d 应按 expires_in 推进", a.ExpiresAt)
	}
}

// 缺 expiresIn 时用 JWT exp 兜底：旧实现保留旧 ExpiresAt，旧值已过则每次请求都触发刷新风暴。
func TestRefreshFallsBackToJWTExp(t *testing.T) {
	exp := time.Now().Add(2 * time.Hour).Unix()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d,"iat":%d}`, exp, exp-7200)))
	at := header + "." + payload + ".sig"
	c := testClient(func(r *http.Request) (*http.Response, error) {
		return jsonResp(200, fmt.Sprintf(`{"code":0,"data":{"accessToken":%q}}`, at)), nil
	})
	a := &auth.Auth{AccessToken: "oldat", RefreshToken: "rt", ExpiresAt: 1}
	if err := c.RefreshToken(a); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if a.ExpiresAt != exp {
		t.Fatalf("expiresAt=%d want JWT exp=%d", a.ExpiresAt, exp)
	}
}

// JWT 也没有 exp / 非 JWT：保留旧 ExpiresAt（不写 0、不推进到未来）。
func TestRefreshNoExpiresInNoJWTExpPreservesExpiry(t *testing.T) {
	c := testClient(func(r *http.Request) (*http.Response, error) {
		return jsonResp(200, `{"code":0,"data":{"accessToken":"not-a-jwt"}}`), nil
	})
	a := &auth.Auth{AccessToken: "at", RefreshToken: "rt", ExpiresAt: 1753600000}
	if err := c.RefreshToken(a); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if a.ExpiresAt != 1753600000 {
		t.Fatalf("expiresAt should be preserved, got %d", a.ExpiresAt)
	}
}

// 脏 expiresIn（>10 年）：保留旧值（不把 ExpiresAt 推到荒谬未来）。
func TestRefreshDirtyExpiresInPreservesExpiry(t *testing.T) {
	c := testClient(func(r *http.Request) (*http.Response, error) {
		return jsonResp(200, `{"code":0,"data":{"accessToken":"newat","expiresIn":999999999}}`), nil
	})
	a := &auth.Auth{AccessToken: "at", RefreshToken: "rt", ExpiresAt: 1753600000}
	if err := c.RefreshToken(a); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if a.ExpiresAt != 1753600000 {
		t.Fatalf("脏 expiresIn 应保留旧 expiresAt，got %d", a.ExpiresAt)
	}
}

// JWT exp 已在过去：不写（保持旧值），避免写出一个已过期时间。
func TestRefreshJWTExpInPastIgnored(t *testing.T) {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"exp":%d}`, time.Now().Add(-time.Hour).Unix())))
	at := header + "." + payload + ".sig"
	c := testClient(func(r *http.Request) (*http.Response, error) {
		return jsonResp(200, fmt.Sprintf(`{"code":0,"data":{"accessToken":%q}}`, at)), nil
	})
	a := &auth.Auth{AccessToken: "oldat", RefreshToken: "rt", ExpiresAt: 1753600000}
	if err := c.RefreshToken(a); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if a.ExpiresAt != 1753600000 {
		t.Fatalf("过期 JWT exp 不应写入，got %d", a.ExpiresAt)
	}
}
