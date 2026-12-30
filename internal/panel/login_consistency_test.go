package panel

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// 登录三腿（auth/state → auth/token → login/account）与落盘必须共用同一枚设备令牌：
// feeder / 环境在轮询间隙轮换令牌时，绝不能出现「state 绑 A 令牌、token 换 B 令牌」的错配。
func TestLoginDeviceTokenConsistentAcrossLegs(t *testing.T) {
	t.Setenv("CODEBUDDY_LOGIN_DEVICE_TOKEN", "v3:token-A-initial-123456")
	t.Setenv("CODEBUDDY_LOGIN_DEVICE_TOKEN_FILE", "")

	oldHTTP := loginHTTP
	legTokens := map[string][]string{}
	loginHTTP = &http.Client{Transport: panelRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		tok := r.Header.Get("X-Device-Token")
		path := r.URL.Path
		var body string
		switch {
		case strings.Contains(path, "auth/state"):
			legTokens["state"] = append(legTokens["state"], tok)
			// 模拟 feeder 在 state 签发后立即轮换令牌：后续三腿若重新解析就会拿到 B。
			_ = os.Setenv("CODEBUDDY_LOGIN_DEVICE_TOKEN", "v3:token-B-rotated-987654")
			body = `{"code":0,"data":{"state":"st-dt-1","authUrl":"https://www.workbuddy.cn/login?state=st-dt-1"}}`
		case strings.Contains(path, "auth/token"):
			legTokens["token"] = append(legTokens["token"], tok)
			body = `{"code":0,"data":{"accessToken":"at-login","refreshToken":"rt-login","expiresIn":3600}}`
		case strings.Contains(path, "login/account"):
			legTokens["account"] = append(legTokens["account"], tok)
			body = `{"code":0,"data":{"uid":"u-login-dt","nickname":"测试号"}}`
		default:
			body = `{"code":0,"msg":"OK","data":{}}`
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	defer func() { loginHTTP = oldHTTP }()

	up := &upstream.Client{
		HTTP: &http.Client{Transport: panelRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"code":0,"msg":"今天已签到","data":{"credit":100}}`))}, nil
		})},
		ChatBaseCN: "https://cn.example", BillingBaseCN: "https://cn.example",
	}
	p := pool.New("")
	pn := New(Config{Pool: p, Upstream: up, AuthDir: t.TempDir()})

	recStart := doPanelJSON(pn, "POST", "/panel/api/login/start", `{}`)
	if recStart.Code != 200 {
		t.Fatalf("login/start code=%d body=%s", recStart.Code, recStart.Body.String())
	}
	recPoll := doPanelJSON(pn, "GET", "/panel/api/login/poll?state=st-dt-1", "")
	if recPoll.Code != 200 {
		t.Fatalf("login/poll code=%d body=%s", recPoll.Code, recPoll.Body.String())
	}
	var pollBody map[string]any
	_ = json.Unmarshal(recPoll.Body.Bytes(), &pollBody)
	if pollBody["done"] != true {
		t.Fatalf("login/poll 应完成登录 done=true，实际 body=%s", recPoll.Body.String())
	}

	want := "v3:token-A-initial-123456"
	if len(legTokens["state"]) != 1 || legTokens["state"][0] != want {
		t.Fatalf("auth/state 携带令牌 = %v want [%s]", legTokens["state"], want)
	}
	if len(legTokens["token"]) != 1 || legTokens["token"][0] != want {
		t.Fatalf("auth/token 应沿用登录发起时同一枚令牌 %s，实际 %v（中途发生了令牌漂移）", want, legTokens["token"])
	}
	if len(legTokens["account"]) != 1 || legTokens["account"][0] != want {
		t.Fatalf("login/account 应沿用同一枚令牌 %s，实际 %v", want, legTokens["account"])
	}
	if la := p.AuthByUID("u-login-dt"); la == nil || la.DeviceToken != want {
		got := "<nil>"
		if la != nil {
			got = la.DeviceToken
		}
		t.Fatalf("落盘凭证 DeviceToken=%s want %s", got, want)
	}
}

type panelRoundTripFunc func(*http.Request) (*http.Response, error)

func (f panelRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func doPanelJSON(p *Panel, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	p.ServeHTTP(rec, req)
	return rec
}

// 前端 pollLogin 迟到响应归属竞态（hub PR #290 同族）：用户在登录 A 在飞时关闭弹窗并开启登录 B，
// A 迟到的 done / 410 不得停掉 B 的轮询或关闭 B 的弹窗。
func TestAppJSPollLoginIgnoresStaleResponse(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	script := `const fs = require('fs');
const vm = require('vm');
const src = fs.readFileSync(process.argv[2], 'utf8');
const start = src.indexOf('async function pollLogin()');
if (start < 0) throw new Error('pollLogin not found');
let end = src.indexOf('\nfunction closeAdd(', start);
if (end < 0) throw new Error('end of pollLogin not found');
const code = src.slice(start, end);

async function runCase(mode) {
  let pollCalls = 0, stopPollCalls = 0, closeAddCalls = 0, timersSet = 0;
  const els = {};
  const mkEl = () => ({ hidden: true, textContent: '' });
  const ctx = {
    loginState: 'st-A', loginStartAt: Date.now(), pollFails: 0, loginTimer: null, POLL_MAX_FAILS: 5,
    setTimeout: (fn, ms) => { timersSet++; return 1; },
    clearTimeout: () => {},
    stopPoll: () => { stopPollCalls++; },
    closeAdd: () => { closeAddCalls++; },
    invalidatePackages: () => {},
    loadOverview: () => {},
    remarkText: (u, n) => n || u,
    api: (path) => {
      pollCalls++;
      if (mode === 'stale_done') {
        return new Promise(res => {
          setImmediate(() => { ctx.loginState = 'st-B'; res({ done: true, uid: 'u-old', nickname: 'old' }); });
        });
      }
      if (mode === 'stale_410') {
        return new Promise((_, rej) => {
          setImmediate(() => { ctx.loginState = 'st-B'; const e = new Error('gone'); e.status = 410; rej(e); });
        });
      }
      return Promise.resolve({ done: true, uid: 'u-ok', nickname: 'ok' });
    },
    $: (id) => { if (!els[id]) els[id] = mkEl(); return els[id]; },
  };
  vm.createContext(ctx);
  vm.runInContext(code + '\nthis.pollLogin = pollLogin;', ctx);
  const p = ctx.pollLogin();
  await p;
  await new Promise(r => setImmediate(r));
  return { pollCalls, stopPollCalls, closeAddCalls, timersSet, doneHidden: els['addDone'] ? els['addDone'].hidden : null, errHidden: els['addErr'] ? els['addErr'].hidden : true, loginState: ctx.loginState };
}
(async () => {
  const out = {
    staleDone: await runCase('stale_done'),
    stale410: await runCase('stale_410'),
    normal: await runCase('normal'),
  };
  process.stdout.write(JSON.stringify(out));
})().catch(e => { console.error(e); process.exit(1); });`
	f, err := os.CreateTemp(t.TempDir(), "poll-login-*.cjs")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.Name(), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, f.Name(), appJSSourcePath(t))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node vm test failed: %v\n%s", err, out)
	}
	var res struct {
		StaleDone struct{ StopPollCalls, CloseAddCalls, TimersSet int }
		Stale410  struct{ StopPollCalls int }
		Normal    struct {
			StopPollCalls, TimersSet int
			DoneHidden               bool
		}
	}
	// 直接解析通用 map 断言字段名（JS 字段为驼峰）
	var m map[string]map[string]any
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatalf("parse node output: %v raw=%s", err, out)
	}
	_ = res
	if m["staleDone"]["stopPollCalls"].(float64) != 0 || m["staleDone"]["timersSet"].(float64) != 0 {
		t.Fatalf("旧登录会话 A 的迟到 done 不得停掉新会话轮询或排关窗 timer：%v", m["staleDone"])
	}
	if v, isBool := m["staleDone"]["doneHidden"].(bool); isBool && !v {
		t.Fatalf("旧登录会话 A 的迟到 done 不得改写当前弹窗为成功态：%v", m["staleDone"])
	}
	if m["stale410"]["stopPollCalls"].(float64) != 0 || m["stale410"]["errHidden"].(bool) != true {
		t.Fatalf("旧登录会话 A 的迟到 410 不得停掉新会话轮询或弹错误：%v", m["stale410"])
	}
	if m["normal"]["stopPollCalls"].(float64) != 1 || m["normal"]["doneHidden"].(bool) != false {
		t.Fatalf("当前会话正常 done 仍应正常停轮询并展示成功：%v", m["normal"])
	}
}

func appJSSourcePath(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("app.js")
	if err != nil {
		t.Fatal(err)
	}
	return p
}
