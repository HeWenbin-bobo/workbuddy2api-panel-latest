package panel

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/misakano7545/workbuddy2api-panel/internal/proxypool"
)

func (p *Panel) proxySnapshot() any {
	if p.cfg.ProxyPool == nil {
		return nil
	}
	return p.cfg.ProxyPool.Snapshot()
}

func (p *Panel) proxyRoutes() {
	p.mux.HandleFunc("GET /panel/api/proxies", p.proxies)
	p.mux.HandleFunc("POST /panel/api/proxies", p.proxyImport)
	p.mux.HandleFunc("PATCH /panel/api/proxies/{id}", p.proxyUpdate)
	p.mux.HandleFunc("DELETE /panel/api/proxies/{id}", p.proxyDelete)
	p.mux.HandleFunc("POST /panel/api/proxies/check", p.proxyCheck)
	p.mux.HandleFunc("POST /panel/api/proxies/{id}/check", p.proxyCheck)
	p.mux.HandleFunc("PUT /panel/api/proxies/health", p.proxyHealth)
	p.mux.HandleFunc("PUT /panel/api/accounts/{uid}/proxy", p.accountProxy)
	p.mux.HandleFunc("PUT /panel/api/proxies/realm/{realm}", p.realmProxy)
	// 批量分配：把（一批）账号摊到可用节点上，写成固定绑定。
	p.mux.HandleFunc("POST /panel/api/proxies/distribute", p.proxyDistribute)
	// 订阅：列表 / 增删改 / 立即刷新。URL 是秘密，列表只回脱敏形态。
	p.mux.HandleFunc("GET /panel/api/subscriptions", p.subscriptions)
	p.mux.HandleFunc("POST /panel/api/subscriptions", p.subscriptionAdd)
	p.mux.HandleFunc("PATCH /panel/api/subscriptions/{id}", p.subscriptionUpdate)
	p.mux.HandleFunc("DELETE /panel/api/subscriptions/{id}", p.subscriptionDelete)
	p.mux.HandleFunc("POST /panel/api/subscriptions/{id}/refresh", p.subscriptionRefresh)
}

func (p *Panel) proxyReady(w http.ResponseWriter) bool {
	if p.cfg.ProxyPool == nil {
		writeErr(w, http.StatusNotImplemented, "proxy pool not available")
		return false
	}
	return true
}

func proxyBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid proxy request body")
		return false
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		writeErr(w, http.StatusBadRequest, "proxy request body must contain one JSON value")
		return false
	}
	return true
}

func proxyError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	if errors.Is(err, proxypool.ErrNotFound) {
		status = http.StatusNotFound
	} else if errors.Is(err, proxypool.ErrBound) {
		status = http.StatusConflict
	}
	writeErr(w, status, err.Error())
}

func (p *Panel) proxies(w http.ResponseWriter, r *http.Request) {
	if p.proxyReady(w) {
		writeJSON(w, http.StatusOK, p.proxySnapshot())
	}
}

func (p *Panel) proxyImport(w http.ResponseWriter, r *http.Request) {
	if !p.proxyReady(w) {
		return
	}
	var body struct {
		Lines string `json:"lines"`
	}
	if !proxyBody(w, r, &body) {
		return
	}
	results, err := p.cfg.ProxyPool.Import(body.Lines)
	if err != nil {
		proxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "results": results})
}

func (p *Panel) proxyUpdate(w http.ResponseWriter, r *http.Request) {
	if !p.proxyReady(w) {
		return
	}
	var body proxypool.Input
	if !proxyBody(w, r, &body) {
		return
	}
	if err := p.cfg.ProxyPool.Update(r.PathValue("id"), body); err != nil {
		proxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (p *Panel) proxyDelete(w http.ResponseWriter, r *http.Request) {
	if !p.proxyReady(w) {
		return
	}
	if err := p.cfg.ProxyPool.Delete(r.PathValue("id")); err != nil {
		proxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (p *Panel) proxyCheck(w http.ResponseWriter, r *http.Request) {
	if !p.proxyReady(w) {
		return
	}
	if err := p.cfg.ProxyPool.RequestCheck(r.PathValue("id")); err != nil {
		proxyError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "queued": true})
}

func (p *Panel) proxyHealth(w http.ResponseWriter, r *http.Request) {
	if !p.proxyReady(w) {
		return
	}
	var body proxypool.Settings
	if !proxyBody(w, r, &body) {
		return
	}
	if err := p.cfg.ProxyPool.Configure(body); err != nil {
		proxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// realmProxy 设置 realm 级默认出口（issue #39 P3）：账号未显式绑定时取它。
func (p *Panel) realmProxy(w http.ResponseWriter, r *http.Request) {
	if !p.proxyReady(w) {
		return
	}
	p.proxyAccountMu.Lock()
	defer p.proxyAccountMu.Unlock()
	realm := r.PathValue("realm")
	if realm != "cn" && realm != "global" {
		writeErr(w, http.StatusBadRequest, "realm must be cn or global")
		return
	}
	var body proxypool.Binding
	if !proxyBody(w, r, &body) {
		return
	}
	if err := p.cfg.ProxyPool.BindRealm(realm, body); err != nil {
		proxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (p *Panel) accountProxy(w http.ResponseWriter, r *http.Request) {
	if !p.proxyReady(w) {
		return
	}
	p.proxyAccountMu.Lock()
	defer p.proxyAccountMu.Unlock()
	uid := r.PathValue("uid")
	if p.cfg.Pool.AuthByUID(uid) == nil {
		writeErr(w, http.StatusNotFound, "account not found")
		return
	}
	var body proxypool.Binding
	if !proxyBody(w, r, &body) {
		return
	}
	if err := p.cfg.ProxyPool.Bind(uid, body); err != nil {
		proxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// proxyDistribute 批量把账号摊到可用代理节点上（POST /panel/api/proxies/distribute）。
//
// body：{"realm":"cn"|"global"|""（全部）,"overwrite":bool,"uids":[...]（省略 = 全部账号）}
//
// 账号清单以**服务端账号池**为准，不接受前端传来的「当前页」：面板默认只渲染一页，
// 让前端报数会把「分配」变成「只分配我看得见的那 25 个」，而这类静默的半生效正是
// 本项目最忌讳的失败形态。uids 只用于「只分配选中的这几个」。
func (p *Panel) proxyDistribute(w http.ResponseWriter, r *http.Request) {
	if !p.proxyReady(w) {
		return
	}
	var body struct {
		Realm     string   `json:"realm"`
		Overwrite bool     `json:"overwrite"`
		UIDs      []string `json:"uids"`
	}
	if !proxyBody(w, r, &body) {
		return
	}
	p.proxyAccountMu.Lock()
	defer p.proxyAccountMu.Unlock()
	only := map[string]bool{}
	for _, uid := range body.UIDs {
		only[uid] = true
	}
	var targets []proxypool.Target
	for _, s := range p.cfg.Pool.List() {
		if len(only) > 0 && !only[s.UID] {
			continue
		}
		targets = append(targets, proxypool.Target{UID: s.UID, Realm: s.Realm})
	}
	res, err := p.cfg.ProxyPool.Distribute(targets, body.Realm, body.Overwrite)
	if err != nil {
		proxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": res})
}

// ── 订阅 ────────────────────────────────────────────────────────────────

// subscriptions 订阅列表（URL 只回脱敏形态）。
func (p *Panel) subscriptions(w http.ResponseWriter, r *http.Request) {
	if !p.proxyReady(w) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"subscriptions": p.cfg.ProxyPool.SubscriptionsSnapshot(),
	})
}

func (p *Panel) subscriptionAdd(w http.ResponseWriter, r *http.Request) {
	if !p.proxyReady(w) {
		return
	}
	var body struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	if !proxyBody(w, r, &body) {
		return
	}
	id, err := p.cfg.ProxyPool.AddSubscription(body.Name, body.URL)
	if err != nil {
		proxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

// subscriptionUpdate 改名字 / 地址 / 启用状态。url 留空 = 保持原值
// （URL 是秘密，面板回显的是脱敏形态，不能拿它回填）。
func (p *Panel) subscriptionUpdate(w http.ResponseWriter, r *http.Request) {
	if !p.proxyReady(w) {
		return
	}
	var body struct {
		Name    string `json:"name"`
		URL     string `json:"url"`
		Enabled *bool  `json:"enabled"`
	}
	if !proxyBody(w, r, &body) {
		return
	}
	if err := p.cfg.ProxyPool.UpdateSubscription(r.PathValue("id"), body.Name, body.URL, body.Enabled); err != nil {
		proxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (p *Panel) subscriptionDelete(w http.ResponseWriter, r *http.Request) {
	if !p.proxyReady(w) {
		return
	}
	if err := p.cfg.ProxyPool.DeleteSubscription(r.PathValue("id")); err != nil {
		proxyError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// subscriptionRefresh 排队一次立即拉取。拉取最长 20s，不阻塞 handler——
// 返回 202，页面 5 秒轮询会自己刷出结果（与 proxyCheck 同款）。
func (p *Panel) subscriptionRefresh(w http.ResponseWriter, r *http.Request) {
	if !p.proxyReady(w) {
		return
	}
	if err := p.cfg.ProxyPool.RequestSubscriptionRefresh(r.PathValue("id")); err != nil {
		proxyError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "queued": true})
}
