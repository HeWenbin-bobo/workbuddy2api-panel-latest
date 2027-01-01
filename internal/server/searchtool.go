// searchtool.go /v1/messages 的 web_search 服务端工具执行（上游 issue #195 的 B 形态）。
//
// Anthropic 的 web_search 是**服务端工具**：客户端（Claude Code 等）只声明
// {"type":"web_search_20250305","name":"web_search"}，检索由服务方执行、结果以
// server_tool_use / web_search_tool_result 块回报。本网关此前把它与 code_execution /
// bash_* 一起丢掉并在 system 里写「不可用」；这里补上执行器，分三步：
//
//  1. 探测：把 web_search 当普通 function 工具加进请求，非流式聚合
//     （upstream.Aggregate）——让**模型自己写检索词**，比拿用户原话去搜准得多；
//  2. 执行：命中 tool_call 就调官方 /agenttool/v1/search（见 upstream/search.go），
//     取标题/URL/摘要（**URL 是让模型能引用的关键**）；
//  3. 出答案：把检索结果作为一条 user 消息追加到原始 messages 尾部，再走既有
//     chatCompletions 流式管道——客户端拿到的仍是正常 Anthropic SSE 流，
//     流式机器一行未改，也不存在把服务端工具的 tool_use 泄漏给客户端的可能。
//
// 失败一律降级：探测/检索不可用时按普通对话继续（返回 nil 表示不注入），联网是加分项，
// 不该让整轮请求失败；同时打 WARN 让面板日志能看到。
//
// shortcut: 探测轮与最终答案各占一次上游调用（模型没打算搜索时白多一次）；
// 不向客户端回发 server_tool_use/web_search_tool_result 块（搜索过程对客户端不可见）。
// 升级路径是「流里嗅探 tool_call → 原地续跑」，代价要动流式机器。
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"

	"github.com/misakano7545/workbuddy2api-panel/internal/logfmt"
	"github.com/misakano7545/workbuddy2api-panel/internal/ratelimit"
	"github.com/misakano7545/workbuddy2api-panel/internal/session"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

var errModelNotAllowed = errors.New("model_not_allowed")

const (
	// webSearchToolName 官方服务端工具的固定名（客户端声明里也用它）。
	webSearchToolName = "web_search"
	// webSearchMaxUses 客户端未给 max_uses 时的检索次数上限（延迟优先：每轮都是一次
	// 完整上游调用 + 一次检索，Claude Code 自己也会给 max_uses）。
	webSearchMaxUses = 3
	// webSearchPickTries 探测/检索的取号重试次数（尽力而为，不参与 chat 的失败处置链）。
	webSearchPickTries = 3
)

// serverSearchTool 客户端声明且本网关有执行器的服务端工具。
type serverSearchTool struct {
	Name    string
	MaxUses int
}

// toolProbeFunction 服务端工具声明 → 上游认的 function 工具（模型据此自己写参数：
// web_search 的检索词、image_generation 的提示词）。
func toolProbeFunction(name string) map[string]any {
	// 参数名随工具走：image_generation 的描述要的是 prompt，schema 若还写 query 就前后矛盾，
	// 只靠 toolCalls 两个键都认才勉强对上；这里让 schema 与描述一致。
	param, desc := "query", "Search query"
	if name == imageToolName {
		param, desc = "prompt", "Detailed visual prompt for the image"
	}
	return map[string]any{"type": "function", "function": map[string]any{
		"name":        name,
		"description": probeFunctionDescription(name),
		"parameters": map[string]any{
			"type": "object",
			"properties": map[string]any{
				param: map[string]any{"type": "string", "description": desc},
			},
			"required": []string{param},
		},
	}}
}

// searchAugment 探测→检索→注入。返回 nil body 表示没有可注入的内容（探测失败、模型没用
// 搜索、检索全部失败），调用方按普通对话继续；prelude 是给 Anthropic 客户端回报的
// server_tool_use / web_search_tool_result 块（Responses 侧暂不合成等价 output item）。
// searchAugment 探测→检索→注入。err 用于政策拒绝，调用方不得降级成普通对话继续。
func (h *Handler) searchAugment(ctx context.Context, chat []byte, tool serverSearchTool) ([]byte, []any, error) {
	// features.hosted_web_search_enabled=false：客户端声明了托管 web_search 也不探测/
	// 不检索/不注入，直接按普通对话跑（探测轮每轮多打一次上游，issue #396）。
	if h.loadLive().WebSearchOff {
		return nil, nil, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(chat, &obj); err != nil {
		return nil, nil, nil
	}
	originalModel, hasOriginalModel := obj["model"].(string)
	msgs, _ := obj["messages"].([]any)
	if len(msgs) == 0 {
		return nil, nil, nil
	}
	if _, _, ok := h.resolveHostedModel(obj); !ok {
		return nil, nil, errModelNotAllowed
	}
	limit := tool.MaxUses
	if limit <= 0 || limit > webSearchMaxUses {
		limit = webSearchMaxUses
	}
	probeMsgs := append([]any{}, msgs...)
	var items []string
	var done []searchDone
	for uses := 0; uses < limit; {
		calls, next, realm, bare, err := h.hostedProbe(ctx, obj, probeMsgs, tool.Name)
		if err != nil {
			log.Printf("WARN: [messages] web_search 探测失败，降级为普通对话: %v", err)
			return nil, nil, nil
		}
		if len(calls) == 0 {
			break // 模型自己决定不搜了
		}
		probeMsgs = next
		for _, c := range calls {
			if uses >= limit {
				break
			}
			uses++
			text, results, ok := h.searchText(ctx, realm, bare, c.Query)
			if !ok {
				// 检索失败：把失败如实告诉模型，别让它以为「网上没有」
				text = "检索「" + c.Query + "」失败（上游检索接口不可用）。"
			}
			items = append(items, text)
			if ok {
				done = append(done, searchDone{Query: c.Query, Results: results})
			}
			probeMsgs = append(probeMsgs, toolResultMsg(c.ID, text))
		}
	}
	if len(items) == 0 {
		return nil, nil, nil
	}
	out := map[string]any{}
	for k, v := range obj {
		out[k] = v
	}
	// realm:bare 只是辅助执行的批准目标；主请求仍按客户端原名走 alias/modelEcho。
	out["model"] = originalModel
	if !hasOriginalModel {
		delete(out, "model")
	}
	out["messages"] = append(append([]any{}, msgs...), map[string]any{
		"role":    "user",
		"content": webSearchContext(items),
	})
	b, err := json.Marshal(out)
	if err != nil {
		return nil, nil, nil
	}
	return b, searchPrelude(tool.Name, done), nil
}

// resolveHostedModel 在主请求政策之前解析一次托管工具允许使用的模型。
// alias/routes 已给出目标时不再套 bare_realm；输出模型带域前缀供后续各轮共用。
func (h *Handler) resolveHostedModel(obj map[string]any) (string, string, bool) {
	model := strings.TrimSpace(asString(obj["model"]))
	if model == "" {
		model = "auto"
	}
	realm, bare := resolveModel(model)
	bareFromClient := bare == model
	routed, aliased := false, false
	if bareFromClient && bare != "auto" {
		if target, ok := h.routeModelTarget(bare); ok && target != "" {
			realm, bare = resolveModel(target)
			routed = true
		}
	}
	if !routed {
		if target, ok := h.modelAlias(realm, bare); ok && target != "" {
			realm, bare = resolveModel(target)
			aliased = true
		}
	}
	if bareFromClient && !routed && !aliased {
		realm = h.bareRealmRoute(bare)
	}
	if bare == "" || !h.allowedModel(realm, bare) || h.hiddenModel(realm, bare) || h.cfg.Upstream.ModelGone(realm, bare) {
		return "", "", false
	}
	if tr := h.cfg.ModelLimits; tr != nil {
		for hop := 0; hop <= modelLimitDegradeHops; hop++ {
			d := tr.Decide(realm, bare)
			if d.Action == ratelimit.ActionHold {
				return "", "", false
			}
			if d.Action != ratelimit.ActionDegrade {
				break
			}
			_, target := resolveModel(d.Target)
			if target == "" || explicitCrossRealm(d.Target, realm) || target == bare ||
				!h.allowedModel(realm, target) || h.hiddenModel(realm, target) || h.cfg.Upstream.ModelGone(realm, target) {
				return "", "", false
			}
			bare = target
		}
		if tr.Decide(realm, bare).Action != "" {
			return "", "", false
		}
	}
	obj["model"] = realm + ":" + bare
	return realm, bare, true
}

// probeFunctionDescription 探测工具的描述：两种托管工具各一句，模型才知道该写什么参数。
func probeFunctionDescription(name string) string {
	if name == imageToolName {
		return "Generate one image from a detailed text prompt. Call it whenever the user " +
			"asks for a picture, poster, illustration or photo; write a self-contained " +
			"visual prompt (subject, style, composition, colors)."
	}
	return "Search the public web for up-to-date information. Returns web pages with " +
		"title, url and snippet. Use it when the answer depends on recent or external facts."
}

// hostedProbe 一轮「让模型自己写参数」的非流式探测：把托管工具声明成 function 送上去，
// 取回它对本工具的调用（web_search / image_generation 共用）。err 非 nil 表示探测失败，
// 调用方降级为普通对话；calls 为空表示模型这一轮没打算用该工具。
func (h *Handler) hostedProbe(ctx context.Context, obj map[string]any, msgs []any, toolName string) (calls []searchCall, probeMsgs []any, realm, bare string, err error) {
	// 调用方先把 model 解析为批准的 [realm:]model；辅助调用只在该域内执行。
	realm, bare = resolveModel(asString(obj["model"]))
	tools, _ := obj["tools"].([]any)
	probeTools := append(append([]any{}, tools...), toolProbeFunction(toolName))
	probe := map[string]any{"model": bare, "messages": msgs, "tools": probeTools, "stream": false}
	for _, k := range []string{"temperature", "top_p", "max_tokens", "reasoning_effort", "tool_choice"} {
		if v, ok := obj[k]; ok {
			probe[k] = v
		}
	}
	pb, err := json.Marshal(probe)
	if err != nil {
		return nil, nil, realm, bare, err
	}
	msg, usedRealm, err := h.probeOnce(ctx, []string{realm}, bare, pb)
	if err != nil {
		return nil, nil, realm, bare, err
	}
	return toolCalls(msg, toolName), append(append([]any{}, msgs...), msg), usedRealm, bare, nil
}

func auxiliaryRealms(original, realm string) []string {
	if strings.HasPrefix(original, "cn:") || strings.HasPrefix(original, "global:") {
		return []string{realm}
	}
	if realm == "global" {
		return []string{"global", "cn"}
	}
	return []string{"cn", "global"}
}

// toolResultMsg 探测轮里的一条工具结果（回填给模型看的那一半）。
func toolResultMsg(callID, text string) map[string]any {
	return map[string]any{"role": "tool", "tool_call_id": callID, "content": text}
}

// searchDone 一次成功的检索（回报给客户端用）。
type searchDone struct {
	Query   string
	Results []upstream.SearchResult
}

// searchPrelude 组装 Anthropic 的服务端工具块：每次检索一对
// server_tool_use（模型发起）+ web_search_tool_result（网关执行结果）。
// 只在真检索成功时回报——失败的检索没有结果块可发（客户端可见的失败仍走文本）。
//
// web_search_result 的字段必须补齐（见 webSearchResult）：官方响应里
// encrypted_content 是**必填字符串**（官方 SDK 的 WebSearchResultBlock 把它写成
// encrypted_content: string，无 ?），page_age 是**可空**（string | null）。
// 少给 encrypted_content，整条结果块在客户端解析阶段就被判非法，表现为
// 「联网搜索这次调用直接失败」——比缺内容严重得多。
func searchPrelude(name string, done []searchDone) []any {
	if len(done) == 0 {
		return nil
	}
	out := make([]any, 0, 2*len(done))
	for _, d := range done {
		id := "srvtoolu_" + session.NewMessageID()
		out = append(out, map[string]any{
			"type": "server_tool_use", "id": id, "name": name,
			"input": map[string]any{"query": d.Query},
		})
		content := make([]any, 0, len(d.Results))
		for _, r := range d.Results {
			content = append(content, webSearchResult(r))
		}
		out = append(out, map[string]any{
			"type": "web_search_tool_result", "tool_use_id": id, "content": content,
		})
	}
	return out
}

// searchCall 模型要的一次检索。
type searchCall struct{ ID, Query string }

// webSearchResult 单条检索结果 → Anthropic 的 web_search_result 块。
//
// 字段纪律（照官方 /v1/messages + web_search 的响应实况，也与官方 SDK 的
// WebSearchResultBlock 一一对应）：
//   - type/url/title：原样带；
//   - encrypted_content：**必填 string**（SDK 类型无 ?），官方拿它做多轮引用回传
//     校验（官方文档：缺了或被改过，把结果回传的后续请求会 400）。网关的检索结果
//     来自官方 agenttool 明文，没有可回传的密文，故给空串——「不加密的空内容」
//     在协议上是合法值。**不能省略**：客户端 schema 是 required，缺字段会让
//     整条 web_search_tool_result 块判非法、本次联网调用直接失败；
//   - page_age：可空（SDK 类型是 string | null，客户端 schema 为 nullish）。上游
//     agenttool 不提供该信息，故显式给 null —— 与官方对「未知更新时间」的回法一致，
//     也让出站块形状固定、便于排查。
func webSearchResult(r upstream.SearchResult) map[string]any {
	return map[string]any{
		"type":              "web_search_result",
		"url":               r.URL,
		"title":             r.Title,
		"encrypted_content": "",
		"page_age":          nil,
	}
}

// toolCalls 取出本轮里对 name 工具的调用（参数非法/无 query 的丢弃）。
func toolCalls(msg map[string]any, name string) []searchCall {
	var out []searchCall
	for _, t := range anySlice(msg["tool_calls"]) {
		m, ok := t.(map[string]any)
		if !ok {
			continue
		}
		fn, _ := m["function"].(map[string]any)
		if asString(fn["name"]) != name {
			continue
		}
		// 两种托管工具的参数名不同：web_search 用 query，image_generation 用 prompt。
		var args struct {
			Query  string `json:"query"`
			Prompt string `json:"prompt"`
		}
		if err := json.Unmarshal([]byte(asString(fn["arguments"])), &args); err != nil {
			continue
		}
		q := strings.TrimSpace(args.Query)
		if q == "" {
			q = strings.TrimSpace(args.Prompt)
		}
		if q != "" {
			out = append(out, searchCall{ID: asString(m["id"]), Query: q})
		}
	}
	return out
}

// anySlice 归一上游给的数组形态：Aggregate 的 tool_calls 是 []map[string]any
// （直接构造），而经 JSON 往返的是 []any——两种都要能遍历。
func anySlice(v any) []any {
	switch s := v.(type) {
	case []any:
		return s
	case []map[string]any:
		out := make([]any, 0, len(s))
		for _, m := range s {
			out = append(out, m)
		}
		return out
	}
	return nil
}

// probeOnce 一次非流式探测（托管工具探测轮共用）：上游只认流式，故按 SSE 聚合成整条响应后取
// choices[0].message（与 /v1/chat/completions 的 stream:false 同径）。
func (h *Handler) probeOnce(ctx context.Context, realms []string, model string, body []byte) (map[string]any, string, error) {
	tried := map[string]bool{}
	var lastErr error
	attempts := 0
	for _, realm := range realms {
		for attempts < webSearchPickTries {
			attempts++
			a := h.cfg.Pool.PickExcludingForRealm(tried, model, realm)
			if a == nil {
				break
			}
			tried[a.UID] = true
			// AgentType=auxiliary：web_search 工具的内部探测调用（非用户主对话）。
			// 每次探测单独建脱敏会话：出站替换与聚合还原只在这轮探测内配对。
			sess := upstream.NewRedactSession()
			rc, _, _, err := h.cfg.Upstream.ChatStreamContext(ctx, a, body, "", upstream.ChatMeta{AgentType: upstream.AgentTypeAuxiliary, Redact: sess}, nil)
			if err != nil {
				lastErr = err
				var ue *upstream.Error
				if errors.As(err, &ue) {
					h.applyErrorPolicy(a.UID, ue.Kind, ue.RawBody(), model, ue)
					if h.noteRestriction(a, ue.Kind, ue.RawBody()) {
						return nil, realm, ue // 11140 就地停手，不再探测下一个号
					}
					// 请求级错误（11129 工具定义不合规、11128 内容拦截等）错在探测体本身，换号必然
					// 同样被拒：再试两个号只是多打两次上游、多记两笔渠道拦截。
					if _, ok := requestErrorCodes[ue.Kind]; ok {
						return nil, realm, ue
					}
				}
				continue
			}
			obj, aerr := upstream.AggregateWithSession(rc, sess)
			_ = rc.Close()
			if aerr != nil {
				lastErr = aerr
				continue
			}
			if m := firstChoiceMessage(obj); m != nil {
				return m, realm, nil
			}
			lastErr = errors.New("上游响应无 choices[0].message")
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("没有可用的 %s 账号", strings.Join(realms, "/"))
	}
	return nil, "", lastErr
}

func firstChoiceMessage(obj map[string]any) map[string]any {
	ch, _ := obj["choices"].([]any)
	if len(ch) == 0 {
		return nil
	}
	c, _ := ch[0].(map[string]any)
	m, _ := c["message"].(map[string]any)
	return m
}

// searchText 执行一次检索，返回注入用的文本与结构化结果；失败返回 false（调用方降级）。
func (h *Handler) searchText(ctx context.Context, realm, model, query string) (string, []upstream.SearchResult, bool) {
	tried := map[string]bool{}
	for i := 0; i < webSearchPickTries; i++ {
		a := h.cfg.Pool.PickExcludingForRealm(tried, model, realm)
		if a == nil {
			break
		}
		tried[a.UID] = true
		raw, err := h.cfg.Upstream.Search(ctx, a, query, upstream.WebSearchDefaultMaxResults)
		if err != nil {
			var ue *upstream.Error
			if errors.As(err, &ue) {
				// 检索接口没有 chat 模型冷却维度：429 等失败不能误写成该模型额度耗尽。
				h.applyErrorPolicy(a.UID, ue.Kind, ue.RawBody(), "", ue)
				if h.noteRestriction(a, ue.Kind, ue.RawBody()) {
					return "", nil, false // 11140 就地停手，不再换号检索
				}
			}
			log.Printf("WARN: [messages] web_search %s: %v", logfmt.Label(a.UID, a.NicknameValue()), err)
			continue
		}
		var rs upstream.SearchResponse
		if err := json.Unmarshal(raw, &rs); err != nil || len(rs.Results) == 0 {
			continue
		}
		return formatSearchResults(rs), rs.Results, true
	}
	return "", nil, false
}

// formatSearchResults 检索结果 → 注入文本（URL 必带：模型要靠它引用来源）。
func formatSearchResults(rs upstream.SearchResponse) string {
	var b strings.Builder
	fmt.Fprintf(&b, "检索「%s」的结果：", rs.Query)
	for i, r := range rs.Results {
		fmt.Fprintf(&b, "\n%d. %s\n   %s\n   %s", i+1, r.Title, r.URL, r.Snippet)
	}
	return b.String()
}

// webSearchContext 注入用上下文：说清这是网关代执行的联网结果、引用要给 URL。
func webSearchContext(items []string) string {
	return "[联网检索结果｜由网关代为执行，共 " + strconv.Itoa(len(items)) + " 次]\n" +
		"以下是外部网页检索结果，引用时请给出 URL；" +
		"检索不到或互相矛盾的细节不要当成事实。\n\n" +
		strings.Join(items, "\n\n")
}
