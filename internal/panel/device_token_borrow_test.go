package panel

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// TestDeviceTokenPushBodyLimit128KiB 吸收 yreidev 1d0b6bdd：推送请求体上限 128 KiB，
// 32 KiB / 64 KiB 单令牌可正常推送，超 64 KiB 令牌与超 128 KiB body 拒绝。
func TestDeviceTokenPushBodyLimit128KiB(t *testing.T) {
	up := &upstream.Client{}
	p := New(Config{Upstream: up, Pool: pool.New(""), APIKey: "test-key"})
	put := func(tok string) int {
		raw, _ := json.Marshal(map[string]any{"token": tok})
		req := httptest.NewRequest(http.MethodPut, "/panel/api/device_token", strings.NewReader(string(raw)))
		req.Header.Set("Authorization", "Bearer test-key")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		p.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := put("v3:" + strings.Repeat("a", 32*1024)); code != http.StatusOK {
		t.Fatalf("32 KiB token push code=%d want 200（旧 16 KiB body 上限误拒）", code)
	}
	tok64 := "v3:" + strings.Repeat("b", upstream.DeviceTokenMaxLen-3)
	if code := put(tok64); code != http.StatusOK {
		t.Fatalf("64 KiB token push code=%d want 200", code)
	}
	overTok := "v3:" + strings.Repeat("c", upstream.DeviceTokenMaxLen-2)
	if code := put(overTok); code != http.StatusBadRequest {
		t.Fatalf("oversized token push code=%d want 400", code)
	}
	// 超大请求体（超 128 KiB）：LimitReader 直接拦下
	bigBody := strings.Repeat("x", 130*1024)
	req := httptest.NewRequest(http.MethodPut, "/panel/api/device_token", strings.NewReader(bigBody))
	req.Header.Set("Authorization", "Bearer test-key")
	rec := httptest.NewRecorder()
	p.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized body code=%d want 400", rec.Code)
	}
}

// TestAccountDeviceTokenStatusAPI 按号设备令牌状态查询：复用 upstream 判据同源解析，
// 返回脱敏来源与原因，不泄露完整令牌，未知 uid 返回 404，未鉴权返回 401。
func TestAccountDeviceTokenStatusAPI(t *testing.T) {
	up := &upstream.Client{}
	p := pool.New("")
	acct := &auth.Auth{UID: "u-dt1", AccessToken: "at", RefreshToken: "rt", DeviceToken: "v3:auth-secret-token-full"}
	p.Add(acct)
	pn := New(Config{Upstream: up, Pool: p, APIKey: "test-key"})

	req := httptest.NewRequest(http.MethodGet, "/panel/api/accounts/u-dt1/device_token_status", nil)
	rec := httptest.NewRecorder()
	pn.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth code=%d want 401", rec.Code)
	}

	doGet := func(uid string) (int, map[string]any, string) {
		r := httptest.NewRequest(http.MethodGet, "/panel/api/accounts/"+uid+"/device_token_status", nil)
		r.Header.Set("Authorization", "Bearer test-key")
		w := httptest.NewRecorder()
		pn.ServeHTTP(w, r)
		var m map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m, w.Body.String()
	}

	code, m, body := doGet("u-dt1")
	if code != http.StatusOK {
		t.Fatalf("get status code=%d body=%s", code, body)
	}
	if m["source"] != "account" || m["ready"] != true {
		t.Fatalf("expect source=account ready=true, got %v", m)
	}
	if strings.Contains(body, "auth-secret-token-full") {
		t.Fatalf("full device token leaked in response: %s", body)
	}

	// 按号推送后命中来源变为 push_uid
	up.SetPushedDeviceToken("u-dt1", "v3:pushed-uid-tok", 0)
	_, m, body = doGet("u-dt1")
	if m["source"] != "push_uid" {
		t.Fatalf("after push expect source=push_uid, got %v", m)
	}
	if strings.Contains(body, "pushed-uid-tok") {
		t.Fatalf("pushed full token leaked: %s", body)
	}

	if code, _, _ := doGet("does-not-exist"); code != http.StatusNotFound {
		t.Fatalf("unknown uid code=%d want 404", code)
	}
}
