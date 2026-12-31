// redact.go 出站 prompt 双向脱敏（issue #378）：发给上游的 messages 里命中敏感值时
// 换成 {{KIND_<32 位十六进制>}} 占位符，回复（流式 SSE / 非流式聚合）里的占位符再换回原值。
// 原值只留在本请求的 RedactSession 内存里（不落盘、不进日志、不跨请求）；占位符是
// 值的 sha256 前 16 字节（128 位），同一值恒定同占位符（不破坏上游前缀缓存），
// 但还原时只认**本请求自己登记过**的占位符（跨请求隔离）。
package upstream

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
)

// redactConfig 出站脱敏配置快照（features.redact_words / redact_allow）。
// 开关关闭时 redactCfg 为 nil（出站零改写）；装载后热生效。
type redactConfig struct {
	words []string
	allow []string
}

var redactCfg atomic.Pointer[redactConfig]

// SetRedact 装载出站脱敏配置；enabled=false 关闭出站替换（已建会话的占位符还原照常）。
func SetRedact(enabled bool, words, allow []string) {
	if !enabled {
		redactCfg.Store(nil)
		return
	}
	cfg := &redactConfig{}
	for _, w := range words {
		if w = strings.TrimSpace(w); len([]rune(w)) >= 2 {
			cfg.words = append(cfg.words, w)
		}
	}
	for _, a := range allow {
		if a = strings.TrimSpace(a); a != "" {
			cfg.allow = append(cfg.allow, a)
		}
	}
	redactCfg.Store(cfg)
}

// redactTokenRe 占位符形态：{{KIND_<32 位小写十六进制>}}（sha256 前 16 字节 = 128 位）。
// 占位符长度固定（4+len(KIND)+1+32+2，最长 40），fragmentRestorer 的尾巴上限据此取。
var redactTokenRe = regexp.MustCompile(`\{\{[A-Z][A-Z0-9_]*_[0-9a-f]{32}\}\}`)

const redactTokenMax = 40

type redactRule struct {
	kind  string
	re    *regexp.Regexp
	group int // 真正要替换的捕获组序号；0 = 整个匹配
}

// redactRules 按顺序应用。顺序有意义：私钥块最先（内部可能含 sk- 之类的片段），
// 具体前缀（API_KEY）先于通用的 键=值（SECRET）赋值规则。
var redactRules = []redactRule{
	{"PRIVATE_KEY", regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`), 0},
	{"API_KEY", regexp.MustCompile(`(sk-ant-[A-Za-z0-9_-]{20,}|sk-(?:or-|proj-)?[A-Za-z0-9_-]{20,}|sk_(?:live|test)_[A-Za-z0-9]{16,}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|glpat-[A-Za-z0-9_-]{20,}|xox[abprs]-[A-Za-z0-9-]{10,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{30,}|hf_[A-Za-z0-9]{20,}|npm_[A-Za-z0-9]{20,}|oc_sk_[A-Za-z0-9_-]{16,}|ck_t_[A-Za-z0-9_-]{16,}|xai-[A-Za-z0-9]{16,}|pplx-[A-Za-z0-9]{16,})`), 1},
	{"TOKEN", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`), 0},
	{"TOKEN", regexp.MustCompile(`(?i)\bBearer\s+([A-Za-z0-9._~+/=-]{16,})`), 1},
	{"PASSWORD", regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://[^/\s:@]+:)([^@\s/]+)(@)`), 2},
	{"SECRET", regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|client_secret|api[_-]?key|access[_-]?key|auth[_-]?token|token)["']?\s*[:=]\s*["']?([^\s"',;}\])]{6,})`), 2},
}

const redactStoreMax = 8192

// RedactSession 单次客户端请求的脱敏会话：占位符 → 原值的映射**只在本请求内有效**。
//
// 为什么不做进程级全局表：同一进程服务多个客户端时，A 的敏感值一旦登记进全局表，
// B 的回复里只要出现同一占位符（模型复述 / 提示注入 / 日志回放）就会被还原成 A 的
// 原值——跨请求泄露。按请求建会话后，回复侧只能还原「本请求自己发出去的占位符」。
// 同一请求的换号 / 续写 / 重试共享同一个会话（占位符由值哈希决定，同值同占位符，
// 不破坏上游前缀缓存）。
type RedactSession struct {
	mu  sync.Mutex
	m   map[string]string
	has atomic.Bool
}

// NewRedactSession 新建一个请求级脱敏会话。
func NewRedactSession() *RedactSession {
	return &RedactSession{m: map[string]string{}}
}

// active 报告本会话是否登记过占位符（未登记时回复侧零扫描）。nil 安全。
func (s *RedactSession) active() bool { return s != nil && s.has.Load() }

// placeholder 把值登记进本会话并返回占位符：sha256 前 16 字节（128 位）十六进制。
// 同一值恒定得到同一占位符（跨轮次 / 跨请求文本一致，不破坏上游前缀缓存），
// 但只有登记它的这个会话能把它还原回原值（跨请求隔离）。
func (s *RedactSession) placeholder(kind, value string) string {
	h := sha256.Sum256([]byte(value))
	tok := "{{" + kind + "_" + hex.EncodeToString(h[:16]) + "}}"
	s.mu.Lock()
	if len(s.m) >= redactStoreMax {
		// shortcut: 表满整表清空（旧占位符从此不再还原）；单请求几千个不同敏感值才会到
		s.m = map[string]string{}
	}
	s.m[tok] = value
	s.mu.Unlock()
	s.has.Store(true)
	return tok
}

func (s *RedactSession) lookup(tok string) (string, bool) {
	if s == nil {
		return "", false
	}
	s.mu.Lock()
	v, ok := s.m[tok]
	s.mu.Unlock()
	return v, ok
}

// isDottedIdent 报告 s 是否为点分标识符（cfg.Password / os.environ.get / TOKEN）。
func isDottedIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c == '_', c == '.':
		case c >= '0' && c <= '9':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// isShellVar 报告 val 是否是 shell 变量引用（$TOKEN / ${TOKEN}），而不是以 $ 开头的字面量。
func isShellVar(val string) bool {
	if len(val) < 2 || val[0] != '$' {
		return false
	}
	body := val[1:]
	if strings.HasPrefix(body, "{") && strings.HasSuffix(body, "}") {
		body = body[1 : len(body)-1]
	}
	if body == "" {
		return false
	}
	for i := 0; i < len(body); i++ {
		c := body[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || (i > 0 && c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

// isAnglePlaceholder 报告 val 是否整值被尖括号包住且内容是占位符形态（<your-key>）。
func isAnglePlaceholder(val string) bool {
	if len(val) < 3 || val[0] != '<' || val[len(val)-1] != '>' {
		return false
	}
	for i := 1; i < len(val)-1; i++ {
		c := val[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.' || c == ':') {
			return false
		}
	}
	return true
}

// isCodeIdentifier 报告 val 是否是代码里的变量/属性引用（cfg.Password / os.environ.get /
// DB_PASSWORD）：点分标识符（含 "."）或全大写常量名。仅用于 SECRET 键值规则的豁免——
// 裸小写字面量（hunter2）不豁免，照样脱敏。
func isCodeIdentifier(s string) bool {
	if !isDottedIdent(s) {
		return false
	}
	if strings.Contains(s, ".") {
		return true
	}
	return s == strings.ToUpper(s) && s != strings.ToLower(s)
}

// isTemplateRef 报告值是否是明显的代码 / 模板引用（不是字面量凭据），只在**整值**
// 明确是引用时才跳过：
//   - shell 变量：$TOKEN / ${TOKEN}；
//   - 占位模板：<your-key>（整值被尖括号包住，内容为标识符字符）；
//   - 函数调用片段：os.Getenv( / getpass(（SECRET 规则的捕获组在 "(" 处截断）。
//
// 不能再用「值里任意位置出现 $ ( ) < > 就跳过」的宽判据：真实密码 / token 中间带
// 这些字符很常见（Sup3r$ecret），宽判据会把它们原样发给上游（脱敏绕过）。
func isTemplateRef(val string) bool {
	if isShellVar(val) {
		return true
	}
	if isAnglePlaceholder(val) {
		return true
	}
	if strings.HasSuffix(val, "(") && isDottedIdent(val[:len(val)-1]) {
		return true
	}
	return false
}

func redactWorthy(val string, allow []string, kind string) bool {
	if val == "" || strings.Contains(val, "{{") || strings.Contains(val, "}}") {
		return false
	}
	for _, a := range allow {
		if val == a {
			return false
		}
	}
	switch strings.ToLower(val) {
	case "null", "true", "false", "none", "nil", "undefined":
		return false
	}
	// 代码/模板引用不是字面量凭据（password = cfg.Password / $TOKEN / <your-key>）。
	// 只跳过整值明确的引用形态；凭据中间带 $ ( ) < > 不再豁免（那是脱敏绕过）。
	if isTemplateRef(val) {
		return false
	}
	// SECRET 键值规则的捕获组常是代码里的变量名（password = cfg.Password / DB_PASSWORD）：
	// 点分标识符或全大写常量整值才跳过——裸小写字面量（hunter2）不豁免；
	// 其它规则（JWT/API_KEY）可能是同形字符，不能跳。
	if kind == "SECRET" && isCodeIdentifier(val) {
		return false
	}
	return true
}

// applyRule 只替换命中的那个捕获组，其余字节原样保留。
func applyRule(s string, r redactRule, allow []string, sess *RedactSession) string {
	locs := r.re.FindAllStringSubmatchIndex(s, -1)
	if locs == nil {
		return s
	}
	var b strings.Builder
	last := 0
	hit := false
	for _, m := range locs {
		gs, ge := m[2*r.group], m[2*r.group+1]
		if gs < 0 || ge < gs {
			continue
		}
		val := s[gs:ge]
		if !redactWorthy(val, allow, r.kind) {
			continue
		}
		b.WriteString(s[last:gs])
		b.WriteString(sess.placeholder(r.kind, val))
		last = ge
		hit = true
	}
	if !hit {
		return s
	}
	b.WriteString(s[last:])
	return b.String()
}

// maskPromptText 对一段 prompt 文本应用全部规则与脱敏词。
func maskPromptText(cfg *redactConfig, s string, sess *RedactSession) string {
	if cfg == nil || s == "" || sess == nil {
		return s
	}
	for _, r := range redactRules {
		s = applyRule(s, r, cfg.allow, sess)
	}
	if len(cfg.words) > 0 {
		s = maskRedactWords(s, cfg, sess)
	}
	return s
}

func maskRedactWords(s string, cfg *redactConfig, sess *RedactSession) string {
	// 已生成的占位符段原样跳过（脱敏词 "API" 之类不能把占位符本身改坏）
	var b strings.Builder
	last := 0
	for _, span := range redactTokenRe.FindAllStringIndex(s, -1) {
		b.WriteString(maskWordsIn(s[last:span[0]], cfg, sess))
		b.WriteString(s[span[0]:span[1]])
		last = span[1]
	}
	b.WriteString(maskWordsIn(s[last:], cfg, sess))
	return b.String()
}

func maskWordsIn(s string, cfg *redactConfig, sess *RedactSession) string {
	if s == "" {
		return s
	}
	for _, w := range cfg.words {
		if w == "" || strings.Contains(w, "{{") {
			continue
		}
		allowed := false
		for _, a := range cfg.allow {
			if w == a {
				allowed = true
				break
			}
		}
		if allowed {
			continue
		}
		if idx := strings.Index(s, w); idx >= 0 {
			tok := sess.placeholder("TERM", w)
			s = strings.ReplaceAll(s, w, tok)
		}
	}
	return s
}

// maskOutboundMessages 对出站请求体的 messages 做占位符替换（issue #378）。
// 只动 messages 里的文本（content / reasoning / tool_calls.arguments）；工具定义与
// 其它顶层字段原样发出。未开启 / 无会话时零改写。
func maskOutboundMessages(obj map[string]any, sess *RedactSession) {
	cfg := redactCfg.Load()
	if cfg == nil {
		return
	}
	if sess == nil {
		// 没有调用方会话（导出辅助入口 / 内部探针）：用一次性会话登记，出站照样替换，
		// 但没人能还原——绝不落进跨请求共享的表。
		sess = NewRedactSession()
	}
	msgs, ok := obj["messages"].([]any)
	if !ok {
		return
	}
	for _, raw := range msgs {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if c, ok := m["content"]; ok {
			v, _ := mapContentText(c, func(s string) string { return maskPromptText(cfg, s, sess) })
			m["content"] = v
		}
		for _, k := range []string{"reasoning_content", "reasoning"} {
			if s, ok := m[k].(string); ok {
				m[k] = maskPromptText(cfg, s, sess)
			}
		}
		if tcs, ok := m["tool_calls"].([]any); ok {
			for _, tci := range tcs {
				tc, _ := tci.(map[string]any)
				if tc == nil {
					continue
				}
				fn, ok := tc["function"].(map[string]any)
				if !ok {
					continue
				}
				if args, ok := fn["arguments"].(string); ok {
					fn["arguments"] = maskJSONArgs(args, cfg, sess)
				}
			}
		}
	}
}

// maskJSONArgs 对字符串化的 JSON（arguments）按字符串值脱敏；解析不了就当纯文本处理。
func maskJSONArgs(s string, cfg *redactConfig, sess *RedactSession) string {
	if s == "" {
		return s
	}
	f := func(x string) string { return maskPromptText(cfg, x, sess) }
	var v any
	if json.Unmarshal([]byte(s), &v) == nil {
		mapJSONStringsValue(v, f)
		if out, err := json.Marshal(v); err == nil {
			return string(out)
		}
	}
	return f(s)
}

// mapJSONStringsValue 递归地对 JSON 树里每个字符串值应用 f。
func mapJSONStringsValue(v any, f func(string) string) {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if s, ok := val.(string); ok {
				x[k] = f(s)
			} else {
				mapJSONStringsValue(val, f)
			}
		}
	case []any:
		for i, val := range x {
			if s, ok := val.(string); ok {
				x[i] = f(s)
			} else {
				mapJSONStringsValue(val, f)
			}
		}
	}
}

// restoreText 把文本里的占位符换回原值（未登记的占位符原样保留）。
func restoreText(s string, sess *RedactSession) string {
	if !sess.active() || !strings.Contains(s, "{{") {
		return s
	}
	return redactTokenRe.ReplaceAllStringFunc(s, func(tok string) string {
		if v, ok := sess.lookup(tok); ok {
			return v
		}
		return tok
	})
}

// jsonEscapeContent 按 JSON 字符串内容的规则转义（不含两侧引号）。
// 用于往 inner-JSON 文本（tool_call arguments）里塞回原值。
func jsonEscapeContent(s string) string {
	b, err := json.Marshal(s)
	if err != nil || len(b) < 2 {
		return s
	}
	return string(b[1 : len(b)-1])
}

// restoreTextJSON 非合法 inner-JSON（截断的 arguments 等）里的占位符还原：按字符串转义。
func restoreTextJSON(s string, sess *RedactSession) string {
	return redactTokenRe.ReplaceAllStringFunc(s, func(tok string) string {
		if v, ok := sess.lookup(tok); ok {
			return jsonEscapeContent(v)
		}
		return tok
	})
}

// restoreJSONArgs 对完整 inner-JSON 文本还原：解码后逐字符串值替换再编码，转义由
// json.Marshal 负责（原值含引号/反斜杠也对得上）。
func restoreJSONArgs(s string, sess *RedactSession) string {
	if !sess.active() || !strings.Contains(s, "{{") {
		return s
	}
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return restoreTextJSON(s, sess)
	}
	mapJSONStringsValue(v, func(x string) string { return restoreText(x, sess) })
	out, err := json.Marshal(v)
	if err != nil {
		return s
	}
	return string(out)
}

// restoreAggregateMessage 对非流式聚合出来的 message 还原占位符（仅本会话登记过的）。
func restoreAggregateMessage(message map[string]any, sess *RedactSession) {
	if !sess.active() {
		return
	}
	for _, k := range []string{"content", "reasoning_content", "reasoning", "refusal"} {
		if s, ok := message[k].(string); ok {
			message[k] = restoreText(s, sess)
		}
	}
	for _, key := range []string{"tool_calls"} {
		tcs, ok := message[key].([]map[string]any)
		if !ok {
			continue
		}
		for _, tc := range tcs {
			fn, _ := tc["function"].(map[string]any)
			if fn == nil {
				continue
			}
			if a, ok := fn["arguments"].(string); ok {
				fn["arguments"] = restoreJSONArgs(a, sess)
			}
		}
	}
	if tcs, ok := message["tool_calls"].([]any); ok {
		for _, tci := range tcs {
			tc, _ := tci.(map[string]any)
			if tc == nil {
				continue
			}
			fn, _ := tc["function"].(map[string]any)
			if fn == nil {
				continue
			}
			if a, ok := fn["arguments"].(string); ok {
				fn["arguments"] = restoreJSONArgs(a, sess)
			}
		}
	}
}

// fragmentRestorer 跨 chunk 片段还原：占位符可能被上游按 token 切在多个 delta 里。
// 只扣住「可能是占位符开头」的尾巴（最多 40 字节），其余立即放行。
type fragmentRestorer struct {
	tail string
}

func redactPartialToken(s string) bool {
	if len(s) > redactTokenMax || !strings.HasPrefix(s, "{{") {
		return false
	}
	body := s[2:]
	if strings.HasSuffix(body, "}") {
		body = body[:len(body)-1]
	}
	for i := 0; i < len(body); i++ {
		c := body[i]
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

func (f *fragmentRestorer) feed(s string, esc func(string) string, sess *RedactSession) string {
	if esc == nil {
		esc = func(x string) string { return x }
	}
	buf := f.tail + s
	f.tail = ""
	if !sess.active() {
		return buf
	}
	var b strings.Builder
	for len(buf) > 0 {
		i := strings.Index(buf, "{{")
		if i < 0 {
			if strings.HasSuffix(buf, "{") {
				b.WriteString(buf[:len(buf)-1])
				f.tail = "{"
			} else {
				b.WriteString(buf)
			}
			break
		}
		b.WriteString(buf[:i])
		rest := buf[i:]
		j := strings.Index(rest, "}}")
		if j < 0 {
			if redactPartialToken(rest) {
				f.tail = rest
			} else {
				b.WriteString(rest)
			}
			break
		}
		tok := rest[:j+2]
		if v, ok := sess.lookup(tok); ok {
			b.WriteString(esc(v))
			buf = rest[j+2:]
			continue
		}
		// 不是本会话登记的占位符（普通模板文本 / 其它请求的占位符）：写出 "{{" 后继续
		b.WriteString("{{")
		buf = rest[2:]
	}
	return b.String()
}

func (f *fragmentRestorer) takeTail() string {
	t := f.tail
	f.tail = ""
	return t
}

// streamRestore 流式还原状态：按 choice/字段（及 tool_call index）各自保留尾巴。
type streamRestore struct {
	text map[string]*fragmentRestorer
	args map[string]*fragmentRestorer
	sess *RedactSession
}

func newStreamRestore(sess *RedactSession) *streamRestore {
	return &streamRestore{text: map[string]*fragmentRestorer{}, args: map[string]*fragmentRestorer{}, sess: sess}
}

func (s *streamRestore) textFor(key string) *fragmentRestorer {
	r := s.text[key]
	if r == nil {
		r = &fragmentRestorer{}
		s.text[key] = r
	}
	return r
}

func (s *streamRestore) argsFor(key string) *fragmentRestorer {
	r := s.args[key]
	if r == nil {
		r = &fragmentRestorer{}
		s.args[key] = r
	}
	return r
}

func (s *streamRestore) apply(obj map[string]any) {
	chs, ok := obj["choices"].([]any)
	if !ok {
		return
	}
	for _, ci := range chs {
		c, _ := ci.(map[string]any)
		if c == nil {
			continue
		}
		ciIdx := 0
		if v, ok := c["index"].(float64); ok {
			ciIdx = int(v)
		}
		pre := itoa(ciIdx) + "|"
		if d, ok := c["delta"].(map[string]any); ok {
			s.applyFields(pre, d)
			if fr, _ := c["finish_reason"].(string); fr != "" {
				s.flushChoice(pre, d)
			}
		}
		if m, ok := c["message"].(map[string]any); ok {
			s.applyFields(pre+"m|", m)
		}
	}
}

func (s *streamRestore) applyFields(pre string, d map[string]any) {
	for _, field := range []string{"content", "reasoning_content", "reasoning", "refusal"} {
		if v, ok := d[field].(string); ok && v != "" {
			d[field] = s.textFor(pre+field).feed(v, nil, s.sess)
		}
	}
	if tcs, ok := d["tool_calls"].([]any); ok {
		for _, tci := range tcs {
			tc, _ := tci.(map[string]any)
			if tc == nil {
				continue
			}
			idx := 0
			if v, ok := tc["index"].(float64); ok {
				idx = int(v)
			}
			fn, ok := tc["function"].(map[string]any)
			if !ok {
				continue
			}
			if a, ok := fn["arguments"].(string); ok && a != "" {
				fn["arguments"] = s.argsFor(pre+"tc|"+itoa(idx)).feed(a, jsonEscapeContent, s.sess)
			}
		}
	}
}

// flushChoice 收到 finish_reason 帧时把残留尾巴灌回同一帧的 delta，别留在流尾。
func (s *streamRestore) flushChoice(pre string, d map[string]any) {
	for _, field := range []string{"content", "reasoning_content", "reasoning", "refusal"} {
		r := s.text[pre+field]
		if r == nil {
			continue
		}
		if tail := r.takeTail(); tail != "" {
			cur, _ := d[field].(string)
			d[field] = cur + tail
		}
	}
	prefix := pre + "tc|"
	for key, r := range s.args {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		if tail := r.takeTail(); tail != "" {
			idx := atoi(strings.TrimPrefix(key, prefix))
			appendArgsFragment(d, idx, tail)
		}
	}
}

func appendArgsFragment(d map[string]any, idx int, tail string) {
	tcs, _ := d["tool_calls"].([]any)
	for _, tci := range tcs {
		tc, _ := tci.(map[string]any)
		if tc == nil {
			continue
		}
		if v, ok := tc["index"].(float64); ok && int(v) == idx {
			if fn, ok := tc["function"].(map[string]any); ok {
				cur, _ := fn["arguments"].(string)
				fn["arguments"] = cur + tail
				return
			}
		}
	}
	d["tool_calls"] = append(tcs, map[string]any{
		"index":    float64(idx),
		"function": map[string]any{"arguments": tail},
	})
}

// drain 流结束时把所有未收尾的残留尾巴打包成帧（上游没给 finish_reason 的形态）。
func (s *streamRestore) drain() []map[string]any {
	byChoice := map[int]map[string]any{}
	get := func(ci int) map[string]any {
		d := byChoice[ci]
		if d == nil {
			d = map[string]any{}
			byChoice[ci] = d
		}
		return d
	}
	for key, r := range s.text {
		tail := r.takeTail()
		if tail == "" {
			continue
		}
		parts := strings.SplitN(key, "|", 2)
		if len(parts) != 2 {
			continue
		}
		d := get(atoi(parts[0]))
		field := strings.TrimPrefix(parts[1], "m|")
		cur, _ := d[field].(string)
		d[field] = cur + tail
	}
	for key, r := range s.args {
		tail := r.takeTail()
		if tail == "" {
			continue
		}
		parts := strings.Split(key, "|")
		if len(parts) != 3 {
			continue
		}
		appendArgsFragment(get(atoi(parts[0])), atoi(parts[2]), tail)
	}
	if len(byChoice) == 0 {
		return nil
	}
	idxs := make([]int, 0, len(byChoice))
	for ci := range byChoice {
		idxs = append(idxs, ci)
	}
	// 帧顺序固定（小到大），避免 map 遍历顺序造成流输出不稳定
	for i := 1; i < len(idxs); i++ {
		for j := i; j > 0 && idxs[j-1] > idxs[j]; j-- {
			idxs[j-1], idxs[j] = idxs[j], idxs[j-1]
		}
	}
	frames := make([]map[string]any, 0, len(idxs))
	for _, ci := range idxs {
		frames = append(frames, map[string]any{
			"object": "chat.completion.chunk",
			"choices": []any{map[string]any{
				"index": float64(ci),
				"delta": byChoice[ci],
			}},
		})
	}
	return frames
}

// itoa/atoi 避免为热点路径引入 fmt（流式每帧都会走到）。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func atoi(s string) int {
	n, neg := 0, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if i == 0 && c == '-' {
			neg = true
			continue
		}
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	if neg {
		return -n
	}
	return n
}
