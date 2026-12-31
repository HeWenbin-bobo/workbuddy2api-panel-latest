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
	"sync"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// 积分构成页对无 CN 个人包体系的账号（国际版/企业版/静态 API Key）不得请求 CN 包端点拿到空包假 0，
// 应返回池内真实余额快照 + note 说明，前端渲染快照卡片而不是「0 个包」误导用户。
func TestPackagesGateNonPersonalUsesSnapshotNote(t *testing.T) {
	up := &upstream.Client{
		HTTP: &http.Client{Transport: fakeRoundTripper(func(r *http.Request) (*http.Response, error) {
			if strings.Contains(r.URL.Path, "get-user-resource") {
				body := `{"code":0,"data":{"Response":{"Data":{"Accounts":[` +
					`{"PackageName":"CN Pack A","CapacityRemain":5,"CapacitySize":10,"CapacityUnit":"credit"},` +
					`{"PackageName":"CN Pack B","CapacityRemain":7,"CapacitySize":10,"CapacityUnit":"credit"}` +
					`]}}}}`
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}},
					Body: io.NopCloser(strings.NewReader(body))}, nil
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(`{"code":0,"data":{}}`))}, nil
		})},
		ChatBaseCN: "https://cn.example", BillingBaseCN: "https://cn.example",
		ChatBaseGlobal: "https://gl.example", BillingBaseGlobal: "https://gl.example",
	}

	// 用自定义 transport 记录 Authorization，精确核实非 CN 个人号 0 次 CN 包查询
	var mu sync.Mutex
	cnPkgAuthTokens := []string{}
	innerRT := up.HTTP.Transport
	up.HTTP.Transport = fakeRoundTripper(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "get-user-resource") {
			mu.Lock()
			cnPkgAuthTokens = append(cnPkgAuthTokens, r.Header.Get("Authorization"))
			mu.Unlock()
		}
		return innerRT.RoundTrip(r)
	})

	p := pool.New("")
	g := &auth.Auth{UID: "g-p", AccessToken: "gl-at-token", ExpiresAt: 9999999999, Domain: "www.workbuddy.ai"}
	if _, err := auth.BackfillRealmFor(g, "global"); err != nil {
		t.Fatal(err)
	}
	p.Add(&auth.Auth{UID: "cn-p", AccessToken: "cn-at-token", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"})
	p.Add(g)
	p.Add(&auth.Auth{UID: "ent-p", AccessToken: "ent-at-token", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn", EnterpriseID: "ent-1"})
	p.Add(&auth.Auth{UID: "ak-p", AccessToken: "ck_test_apikey_123456789", ExpiresAt: 9999999999, Domain: "www.codebuddy.cn"})
	p.SetCreditsSnapshot("g-p", pool.CreditsSnapshot{Remain: 777, Total: 800})
	p.SetCreditsSnapshot("ent-p", pool.CreditsSnapshot{Remain: 666, Total: 1000})
	p.SetCreditsSnapshot("ak-p", pool.CreditsSnapshot{Remain: 555, Total: 1000})

	pn := New(Config{Version: "test", APIKey: "k", Pool: p, Upstream: up})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/panel/api/packages?refresh=1", nil)
	req.Header.Set("Authorization", "Bearer k")
	pn.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Accounts []struct {
			UID      string `json:"uid"`
			Remain   int64  `json:"remain"`
			Note     string `json:"note"`
			Packages []any  `json:"packages"`
		} `json:"accounts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("响应非预期 JSON: %v body=%s", err, rec.Body.String())
	}
	byUID := map[string]struct {
		Remain int64
		Note   string
		PkgLen int
	}{}
	for _, a := range resp.Accounts {
		byUID[a.UID] = struct {
			Remain int64
			Note   string
			PkgLen int
		}{a.Remain, a.Note, len(a.Packages)}
	}
	for uid, wantRem := range map[string]int64{"g-p": 777, "ent-p": 666, "ak-p": 555} {
		row, ok := byUID[uid]
		if !ok {
			t.Fatalf("响应缺账号 %s", uid)
		}
		if row.Note == "" || row.Remain != wantRem || row.PkgLen != 0 {
			t.Fatalf("%s 应返回池内快照 remain=%d + note 说明且无假包列表，实际 remain=%d note=%q pkgLen=%d",
				uid, wantRem, row.Remain, row.Note, row.PkgLen)
		}
	}
	if cn, ok := byUID["cn-p"]; !ok || cn.Note != "" || cn.Remain != 12 || cn.PkgLen != 2 {
		t.Fatalf("CN 个人号应照常拉真实包 remain=12 共 2 包，实际 %+v", cn)
	}
	mu.Lock()
	defer mu.Unlock()
	for _, tok := range cnPkgAuthTokens {
		if tok != "Bearer cn-at-token" {
			t.Fatalf("非 CN 个人号 %s 不应请求 CN 包端点，实际请求 token=%s（全部=%v）", tok, tok, cnPkgAuthTokens)
		}
	}
}

func TestAppJSRenderPackagesNoteCard(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed; renderPackages note card test skipped")
	}
	script := `const fs = require('fs');
const vm = require('vm');
const assert = require('assert');
const src = fs.readFileSync(process.argv[2], 'utf8');
const start = src.indexOf('function renderPackages(');
const end = src.indexOf("if ($('pkDetail'))");
assert.ok(start >= 0 && end > start, 'renderPackages slice not found');
const host = { pkSummary: { innerHTML: '' }, pkDetail: { innerHTML: '' }, pkNote: { textContent: '' } };
const ctx = {
  Math, Number, String, Array, Object,
  $: id => host[id] || null,
  esc: s => String(s == null ? '' : s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;'),
  remarkName: (uid, fallback) => fallback,
  fmtTok: n => String(Math.round(Number(n) || 0)),
  pkBySource: () => [],
  pkColor: () => '#000',
  renderExpiryMatrix: () => {},
  pkDetailGroups: () => ({ visible: [], rest: [], used: [], restSize: 0, restRemain: 0, usedSize: 0, usedRemain: 0 }),
  pkDetailLimitValue: () => 5,
  PLAN_LABELS: {},
};
vm.createContext(ctx);
vm.runInContext(src.slice(start, end) + '\nthis.renderPackages = renderPackages;', ctx);
ctx.renderPackages({ accounts: [
  { uid: 'g1abcd123', nickname: '国际号G', realm: 'global', remain: 777, size: 777, packages: [], note: '国际版无 CN 逐包口径，显示池内快照' },
  { uid: 'c1', nickname: '国内号C', realm: 'cn', remain: 50, size: 50, packages: [{ name: '包A', size: 50, remain: 50 }] },
] }, 5);
const cards = host.pkSummary.innerHTML.split('<div class="pk-card">');
const gCard = cards.find(c => c.includes('国际号G'));
assert.ok(gCard, '缺少 global 账号卡片');
assert.ok(gCard.includes('777') && gCard.includes('国际版无 CN 逐包口径'), 'global 卡片应显示池内快照与说明: ' + gCard);
assert.ok(!gCard.includes('mixbar') && !gCard.includes('个包'), 'note 快照卡片不得渲染 0 个包假 mixbar: ' + gCard);
const cCard = cards.find(c => c.includes('国内号C'));
assert.ok(cCard && cCard.includes('个包') && cCard.includes('50'), 'CN 个人号卡片应照常显示逐包统计: ' + cCard);
assert.ok(!host.pkDetail.innerHTML.includes('国际号G'), 'note 快照账号不应在下方渲染空逐包明细表');
process.stdout.write('OK');`
	path := filepath.Join(t.TempDir(), "pknote.cjs")
	if err := os.WriteFile(path, []byte(script), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, path, "app.js").CombinedOutput(); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
}
