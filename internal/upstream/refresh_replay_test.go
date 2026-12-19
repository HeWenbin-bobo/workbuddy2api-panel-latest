// refreshToken 一次性重放吊销防护（对照 yreidev 10dc388）：
//   - 刷新成功拿到新令牌后立即原子落盘（不依赖调用方随后 SaveAtomicRetry）；
//   - 12153 时回读磁盘，磁盘 RT 已被另一进程 rotate 过则采纳并重试一次（单调到期守卫）；
//   - 仅发包前失败（DNS/拨号/TLS 握手）标 preSendRefreshError，IsSafeRefreshRetry 放行；
//     请求已写出后的 502/503/超时不重放旧 RT。
package upstream

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

// writeAuthFile 写一份嵌套形 auth 文件并返回路径。
func writeAuthFile(t *testing.T, dir, uid, at, rt string, exp int64) string {
	t.Helper()
	fp := filepath.Join(dir, "workbuddy-"+uid+".json")
	raw := `{"auth":{"accessToken":"` + at + `","refreshToken":"` + rt + `","expiresAt":` +
		strconv.FormatInt(exp, 10) + `,"domain":"copilot.tencent.com","realm":"cn"},"account":{"uid":"` + uid + `"}}`
	if err := os.WriteFile(fp, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	return fp
}

// TestRefreshPersistsNewTokensImmediately 刷新成功即落盘：调用方不再 SaveAtomic 也能从
// 磁盘读回新 RT（一次性轮换下，落盘失败或进程退出会留下「内存新、磁盘旧」）。
func TestRefreshPersistsNewTokensImmediately(t *testing.T) {
	withRefreshGrace(t, 0)
	dir := t.TempDir()
	fp := writeAuthFile(t, dir, "u1", "old-at", "old-rt", 1)
	a := &auth.Auth{UID: "u1", AccessToken: "old-at", RefreshToken: "old-rt", ExpiresAt: 1, FilePath: fp}

	c := testClient(func(r *http.Request) (*http.Response, error) {
		return jsonResp(200, refreshOKBody), nil
	})
	if err := c.RefreshToken(a); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	raw, err := os.ReadFile(fp)
	if err != nil {
		t.Fatal(err)
	}
	disk, err := auth.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if disk.AccessToken != "newat" || disk.RefreshToken != "newrt" {
		t.Fatalf("磁盘未立即写入新令牌: at=%q rt=%q", disk.AccessToken, disk.RefreshToken)
	}
	if a.RefreshTokenValue() != "newrt" {
		t.Fatalf("内存未更新: %q", a.RefreshTokenValue())
	}
}

// TestRefreshPersistFailureKeepsMemoryTokensAndLogs 落盘失败（FileMode 只读目录/非法路径）时
// 新令牌仍保留在内存（不能因写盘失败丢掉已轮换的 RT），并打 ERR 日志。
func TestRefreshPersistFailureKeepsMemoryTokensAndLogs(t *testing.T) {
	withRefreshGrace(t, 0)
	// 用一个不可能成功写盘的 FilePath（目录不存在，safefile 建临时文件失败）。
	badPath := filepath.Join(t.TempDir(), "no-such-dir", "workbuddy-u2.json")
	a := &auth.Auth{UID: "u2", AccessToken: "old-at", RefreshToken: "old-rt", ExpiresAt: 1, FilePath: badPath}

	c := testClient(func(r *http.Request) (*http.Response, error) {
		return jsonResp(200, refreshOKBody), nil
	})
	var buf strings.Builder
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)

	if err := c.RefreshToken(a); err != nil {
		t.Fatalf("refresh 应成功（落盘失败不应让刷新失败）: %v", err)
	}
	if a.AccessTokenValue() != "newat" || a.RefreshTokenValue() != "newrt" {
		t.Fatalf("落盘失败时新令牌必须保留在内存: at=%q rt=%q", a.AccessTokenValue(), a.RefreshTokenValue())
	}
	if !strings.Contains(buf.String(), "新令牌写盘失败") {
		t.Fatalf("落盘失败必须打 ERR 日志，实际: %q", buf.String())
	}
}

// TestRefreshAdoptsNewerDiskTokenAfterSessionDead 12153 时磁盘 RT 已被另一进程 rotate：
// 采纳磁盘令牌重试一次并成功，不把账号误判为 session dead。
func TestRefreshAdoptsNewerDiskTokenAfterSessionDead(t *testing.T) {
	withRefreshGrace(t, 0)
	dir := t.TempDir()
	fp := writeAuthFile(t, dir, "u3", "at-disk", "rt-disk", 1999999999)

	var seen []string
	c := testClient(func(r *http.Request) (*http.Response, error) {
		rt := r.Header.Get("X-Refresh-Token")
		seen = append(seen, rt)
		if rt != "rt-disk" {
			return jsonResp(401, `{"code":12153,"msg":"refresh token is invalid"}`), nil
		}
		return jsonResp(200, `{"code":0,"data":{"accessToken":"at2","refreshToken":"rt2","expiresIn":3600}}`), nil
	})
	a := &auth.Auth{UID: "u3", AccessToken: "at0", RefreshToken: "rt0", ExpiresAt: 1, FilePath: fp}

	if err := c.RefreshToken(a); err != nil {
		t.Fatalf("应采纳磁盘令牌重试成功: %v", err)
	}
	if len(seen) != 2 || seen[0] != "rt0" || seen[1] != "rt-disk" {
		t.Fatalf("refresh 尝试序列=%v want [rt0 rt-disk]", seen)
	}
	if a.AccessTokenValue() != "at2" || a.RefreshTokenValue() != "rt2" {
		t.Fatalf("重试成功后令牌=%q/%q", a.AccessTokenValue(), a.RefreshTokenValue())
	}
}

// TestRefreshDoesNotAdoptOlderDiskToken 单调守卫：磁盘 RT 与内存不同但更旧（ExpiresAt 更小，
// 说明磁盘是此前写盘失败遗留的旧凭证）→ 不采纳，只打一次上游，原样返回 12153。
func TestRefreshDoesNotAdoptOlderDiskToken(t *testing.T) {
	withRefreshGrace(t, 0)
	dir := t.TempDir()
	fp := writeAuthFile(t, dir, "u4", "at-old", "rt-old", 1000)

	var calls atomic.Int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return jsonResp(401, `{"code":12153,"msg":"refresh token revoked"}`), nil
	})
	a := &auth.Auth{UID: "u4", AccessToken: "at-cur", RefreshToken: "rt-cur", ExpiresAt: 2000, FilePath: fp}
	err := c.RefreshToken(a)
	if err == nil || !isSessionDeadErr(err) {
		t.Fatalf("want ErrSessionDead, got %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("磁盘更旧时不得重试: calls=%d want 1", got)
	}
	if a.RefreshTokenValue() != "rt-cur" {
		t.Fatalf("不得倒退回旧 RT: %q", a.RefreshTokenValue())
	}
}

// TestRefreshDiskFallbackNoRetryWhenUnchanged 磁盘 RT 与内存一致（无跨进程刷新）→ 12153 原样返回，
// 不重试。
func TestRefreshDiskFallbackNoRetryWhenUnchanged(t *testing.T) {
	withRefreshGrace(t, 0)
	dir := t.TempDir()
	fp := writeAuthFile(t, dir, "u5", "at0", "rt0", 1)
	var calls atomic.Int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return jsonResp(401, `{"code":12153,"msg":"refresh token is invalid"}`), nil
	})
	a := &auth.Auth{UID: "u5", AccessToken: "at0", RefreshToken: "rt0", ExpiresAt: 1, FilePath: fp}
	if err := c.RefreshToken(a); !isSessionDeadErr(err) {
		t.Fatalf("want ErrSessionDead, got %v", err)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("calls=%d want 1", got)
	}
}

// TestRefreshDiskFallbackUnreadable 凭证文件不存在/损坏 → 不重试，原样回 12153。
func TestRefreshDiskFallbackUnreadable(t *testing.T) {
	withRefreshGrace(t, 0)
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, fp := range []string{filepath.Join(dir, "missing.json"), bad} {
		var calls atomic.Int32
		c := testClient(func(r *http.Request) (*http.Response, error) {
			calls.Add(1)
			return jsonResp(401, `{"code":12153,"msg":"refresh token is invalid"}`), nil
		})
		a := &auth.Auth{UID: "u6", AccessToken: "at0", RefreshToken: "rt0", ExpiresAt: 1, FilePath: fp}
		if err := c.RefreshToken(a); !isSessionDeadErr(err) {
			t.Errorf("%s: want ErrSessionDead, got %v", fp, err)
		}
		if got := calls.Load(); got != 1 {
			t.Errorf("%s: calls=%d want 1", fp, got)
		}
	}
}

// TestIsSafeRefreshRetry 安全重试判定：仅放行发包前网络错与 429，拒绝 5xx / 12153 / 路由错 / 发包后超时。
func TestIsSafeRefreshRetry(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"发包前拨号错", &preSendRefreshError{err: &net.OpError{Op: "dial", Err: errors.New("refused")}}, true},
		{"429 软限流", &Error{Kind: ErrSoftRate, Status: http.StatusTooManyRequests, Msg: "rate limit"}, true},
		{"500 服务端错", &Error{Kind: ErrServer, Status: http.StatusInternalServerError, Msg: "boom"}, false},
		{"503 网关错", &Error{Kind: ErrServer, Status: http.StatusServiceUnavailable, Msg: "503"}, false},
		{"12153 会话失效", &Error{Kind: ErrSessionDead, Status: http.StatusUnauthorized, Msg: "12153"}, false},
		{"主动取消", context.Canceled, false},
		{"发包后超时", context.DeadlineExceeded, false},
	}
	for _, tc := range cases {
		if got := IsSafeRefreshRetry(tc.err); got != tc.want {
			t.Errorf("%s: IsSafeRefreshRetry = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestRefreshPostSendTimeoutNotMarkedPreSend 请求已写出后的读超时/断流不标 preSendRefreshError
// （一次性 RT 可能已被上游消费，重放旧 RT 会触发 12153 吊销）。
func TestRefreshPostSendTimeoutNotMarkedPreSend(t *testing.T) {
	withRefreshGrace(t, 0)
	c := testClient(func(r *http.Request) (*http.Response, error) {
		// 模拟「请求已写出、读响应时连接被重置」：带 GetConn/GotConn/WroteRequest 之外的
		// 普通网络错误（非 dial 阶段），且 WroteRequest 未标记 —— 走 doJSON 后得到的是
		// 普通错误而非 preSendRefreshError。
		return nil, errors.New("read tcp: connection reset by peer")
	})
	a := &auth.Auth{UID: "u7", AccessToken: "at0", RefreshToken: "rt0", ExpiresAt: 1}
	err := c.RefreshToken(a)
	if err == nil {
		t.Fatal("want error")
	}
	var ps *preSendRefreshError
	if errors.As(err, &ps) {
		t.Fatalf("已写出后的错误不应标 preSendRefreshError: %v", err)
	}
	if IsSafeRefreshRetry(err) {
		t.Fatalf("已写出后的错误不应允许重试: %v", err)
	}
}

// TestRefreshPreSendDialFailureMarkedPreSend 发包前拨号失败（DNS/拨号阶段，未写出任何字节）
// 标 preSendRefreshError，IsSafeRefreshRetry 放行。
func TestRefreshPreSendDialFailureMarkedPreSend(t *testing.T) {
	withRefreshGrace(t, 0)
	c := testClient(func(r *http.Request) (*http.Response, error) {
		// httptrace 在本 fake Transport 下不会触发 GetConn/GotConn：靠 isPreSendNetError
		// 的 dial 判定路径（net.OpError Op=="dial"）。
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	})
	a := &auth.Auth{UID: "u8", AccessToken: "at0", RefreshToken: "rt0", ExpiresAt: 1}
	err := c.RefreshToken(a)
	if err == nil {
		t.Fatal("want error")
	}
	var ps *preSendRefreshError
	if !errors.As(err, &ps) {
		t.Fatalf("拨号失败应标 preSendRefreshError: %v", err)
	}
	if !IsSafeRefreshRetry(err) {
		t.Fatalf("发包前拨号失败应允许安全重试: %v", err)
	}
}

// TestRefreshHTTP503NotPreSend 刷新接口返回 502/503（请求已写出）不标 preSendRefreshError。
func TestRefreshHTTP503NotPreSend(t *testing.T) {
	withRefreshGrace(t, 0)
	c := testClient(func(r *http.Request) (*http.Response, error) {
		return jsonResp(503, `{"code":503,"msg":"service unavailable"}`), nil
	})
	a := &auth.Auth{UID: "u9", AccessToken: "at0", RefreshToken: "rt0", ExpiresAt: 1}
	err := c.RefreshToken(a)
	if err == nil {
		t.Fatal("want error")
	}
	var ps *preSendRefreshError
	if errors.As(err, &ps) {
		t.Fatalf("HTTP 503 不应标 preSendRefreshError: %v", err)
	}
	if IsSafeRefreshRetry(err) {
		t.Fatalf("HTTP 503 不应允许重试: %v", err)
	}
}

// TestRefreshTokenIfNeededSkipsFreshToken 令牌已新鲜时不重复打 /token/refresh。
func TestRefreshTokenIfNeededSkipsFreshToken(t *testing.T) {
	var hits atomic.Int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		hits.Add(1)
		return jsonResp(200, `{"code":0,"data":{"accessToken":"at1","refreshToken":"rt1","expiresIn":7200}}`), nil
	})
	a := &auth.Auth{UID: "uid-fresh", AccessToken: "at0", RefreshToken: "rt0", ExpiresAt: 1}
	if err := c.RefreshTokenIfNeeded(a, 5*time.Minute); err != nil {
		t.Fatalf("first: %v", err)
	}
	if err := c.RefreshTokenIfNeeded(a, 5*time.Minute); err != nil {
		t.Fatalf("second: %v", err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("refresh hits = %d, want 1", got)
	}
}

// TestRefreshReturnsHTTPBodyFor12153AfterDiskRetryFails 磁盘 RT 重试后仍 12153：返回
// ErrSessionDead（不是 preSend），不重复第三次。
func TestRefreshReturnsHTTPBodyFor12153AfterDiskRetryFails(t *testing.T) {
	withRefreshGrace(t, 0)
	dir := t.TempDir()
	fp := writeAuthFile(t, dir, "u10", "at-disk", "rt-disk", 1999999999)
	var calls atomic.Int32
	c := testClient(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		return jsonResp(401, `{"code":12153,"msg":"refresh token revoked"}`), nil
	})
	a := &auth.Auth{UID: "u10", AccessToken: "at0", RefreshToken: "rt0", ExpiresAt: 1, FilePath: fp}
	err := c.RefreshToken(a)
	if !isSessionDeadErr(err) {
		t.Fatalf("want ErrSessionDead, got %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("calls=%d want 2（原 RT + 磁盘 RT 各一次）", got)
	}
}
