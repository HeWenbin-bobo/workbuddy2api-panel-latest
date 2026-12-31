package server

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// TestNonChatApplyErrorPolicyUsesRawBody401WWWAuth
// 上游裸 HTML 401 + WWW-Authenticate 含 "revoked"，但 refresh 接口返回 200 正常签发（会话其实活着）：
// doJSONRaw 会把 WWW-Authenticate 拼进 ue.Msg 尾部，若 applyErrorPolicy 传 ue.Msg 会命中 "revoked"
// 铁证直禁（绕过 VerifySessionByRefresh 求证），把活号永久禁用并触发 1h 域暂停。
// 传 ue.RawBody() 时 body 只是 HTML 不含 revoked，必须走 refresh 求证且活号不被禁用。
func TestNonChatApplyErrorPolicyUsesRawBody401WWWAuth(t *testing.T) {
	p := testPoolWith(
		&auth.Auth{UID: "rc1", AccessToken: "at-rc1", RefreshToken: "rt-rc1", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"},
		&auth.Auth{UID: "rc2", AccessToken: "at-rc2", RefreshToken: "rt-rc2", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"},
		&auth.Auth{UID: "rc3", AccessToken: "at-rc3", RefreshToken: "rt-rc3", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"},
	)
	var refreshCalls atomic.Int32
	up := &upstream.Client{
		HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			hdr := http.Header{"Content-Type": []string{"application/json"}}
			code := 200
			body := `{"code":0,"data":{"accessToken":"at-renewed-valid","refreshToken":"rt-renewed-valid","expiresIn":7200}}`
			if strings.HasSuffix(r.URL.Path, "/plugin/auth/token/refresh") {
				refreshCalls.Add(1)
			} else if strings.HasSuffix(r.URL.Path, "/images/generations") {
				code = http.StatusUnauthorized
				hdr.Set("Content-Type", "text/html")
				hdr.Set("WWW-Authenticate", `Bearer realm="copilot", error="invalid_token", error_description="Session has been revoked"`)
				body = `<html><head><title>401 Authorization Required</title></head><body>openresty</body></html>`
			}
			return &http.Response{StatusCode: code, Header: hdr, Body: io.NopCloser(strings.NewReader(body))}, nil
		})},
		ChatBaseCN: "https://cn.example", BillingBaseCN: "https://cn.example",
	}
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 3})
	h.SetMioraMedia(false, "", "", 0)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(`{"model":"hunyuan-image-alpha","prompt":"test"}`)))

	t.Logf("HTTP status=%d body=%s refreshCalls=%d disabledCN=%d", rec.Code, rec.Body.String(), refreshCalls.Load(), p.RealmHealth("cn").Disabled)
	if refreshCalls.Load() == 0 {
		t.Fatalf("裸 HTML 401 不应绕过 refresh 求证直接判铁证死（applyErrorPolicy 不能喂含 WWW-Authenticate 头的 ue.Msg）：refreshCalls=0, disabledCN=%d", p.RealmHealth("cn").Disabled)
	}
	if dis := p.RealmHealth("cn").Disabled; dis != 0 {
		t.Fatalf("refresh 200 正常签发说明会话仍活，绝不应 Disable 账号：disabledCN=%d", dis)
	}
	if h.HoldsActive("cn") {
		t.Fatal("refresh 求证会话仍活，不应触发 401 失效潮域级暂停 hold401")
	}
}

// TestNonChatLong11140BodyStillDisables
// 403 响应体前 200+ 字节全是长 requestId，真正的 "code":11140 与 "request illegal" 落在 ue.Msg
// 200 字节截断点之后：传给 applyErrorPolicy 的若是 ue.Msg 则 IsAccountRestriction/硬禁用判据漏判，
// 只落普通软冷却；传 ue.RawBody() 必须与 chat 一样正确 Disable。
func TestNonChatLong11140BodyStillDisables(t *testing.T) {
	p := testPoolWith(
		&auth.Auth{UID: "lc1", AccessToken: "at-lc1", RefreshToken: "rt-lc1", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"},
		&auth.Auth{UID: "lc2", AccessToken: "at-lc2", RefreshToken: "rt-lc2", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"},
	)
	raw11140 := `{"requestId":"req-` + strings.Repeat("0", 230) + `","code":11140,"msg":"request illegal"}`
	up := &upstream.Client{
		HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusForbidden,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(raw11140)),
			}, nil
		})},
		ChatBaseCN: "https://cn.example", BillingBaseCN: "https://cn.example",
	}
	h := NewHandler(Config{Pool: p, Upstream: up, MaxRotate: 3})
	h.SetMioraMedia(false, "", "", 0)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader(`{"model":"hunyuan-image-alpha","prompt":"test"}`)))
	if dis := p.RealmHealth("cn").Disabled; dis == 0 {
		t.Fatalf("超长 requestId 后带 code=11140 request illegal 必须硬禁用账号（不能因 ue.Msg 200 字节截断漏判），实际 Disabled=%d status=%d", dis, rec.Code)
	}
}

// AST 守卫：非测试代码调用 applyErrorPolicy 时，第 3 个实参（原始报文体）禁止直接传某对象的 .Msg 字段
// （.Msg 是格式化/截断/拼 WWW-Authenticate 的摘要；一律传 ue.RawBody() 或原始响应字节串）。
func TestApplyErrorPolicyNeverTakesMsgFieldAST(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	foundCalls := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatalf("解析 %s 失败：%v", f, err)
		}
		ast.Inspect(af, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) < 3 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "applyErrorPolicy" {
				return true
			}
			foundCalls++
			if argSel, ok := call.Args[2].(*ast.SelectorExpr); ok && argSel.Sel.Name == "Msg" {
				pos := fset.Position(call.Pos())
				t.Errorf("%s:%d applyErrorPolicy 第 3 参数禁止传 %s.Msg（摘要串不可作判据），改传 RawBody() 或原始响应体", pos.Filename, pos.Line, argSel.X)
			}
			return true
		})
	}
	if foundCalls < 20 {
		// 确认测试跑在了 internal/server 目录下且真的扫到了调用点，不是 glob 空目录假绿
		t.Fatalf("applyErrorPolicy AST 扫描只命中 %d 处（预期 ≥20），工作目录可能不对: %s", foundCalls, mustWd(t))
	}
}

func mustWd(t *testing.T) string {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return wd
}
