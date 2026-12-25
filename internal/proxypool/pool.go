// Package proxypool manages persistent account routes and independently probed proxies.
package proxypool

import (
	cryptorand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/safefile"
)

var (
	ErrNotFound = errors.New("proxy not found")
	ErrBound    = errors.New("proxy is bound to accounts; remove bindings first")
)

// Error identifies a route failure without exposing proxy credentials.
type Error struct {
	ProxyID string
	Reason  string
	cause   error
}

func (e *Error) Error() string { return "proxy route: " + e.Reason }
func (e *Error) Unwrap() error { return e.cause }

func IsError(err error) bool {
	var e *Error
	return errors.As(err, &e)
}

type Settings struct {
	URL              string `json:"url"`
	IntervalSeconds  int    `json:"interval_seconds"`
	TimeoutSeconds   int    `json:"timeout_seconds"`
	FailureThreshold int    `json:"failure_threshold"`
	SuccessThreshold int    `json:"success_threshold"`
	// LeaseMinutes 「随机」绑定的出口租约时长（分钟）：期内同一账号固定走同一条
	// 节点，到期才换一条。
	//
	// 用 *int 而不是 int（与 upstream.auth_hold_enabled 同一范式）：裸 int 的
	// 零值是 0，老配置里没有这个键就会被当成「租约 0 分钟 = 每个请求重抽」，
	// 升级即回归到本次要修的毛病。缺键 = 默认 30 分钟，面板显式改才覆盖。
	LeaseMinutes *int `json:"lease_minutes"`
	// MaxAccountsPerNode 单条节点最多承担几个账号（0 = 不限）。Distribute 与
	// RepairSwitches 挑节点时**跳过**已达上限的；全满时报错让运维加节点，不静默超额。
	MaxAccountsPerNode int `json:"max_accounts_per_node"`
	// PreferredCountries 出口国家偏好（ISO 两位码，如 JP/SG）。非空时优先挑命中的节点；
	// 出口画像未知（proxy_exit_lookup 关着或 ip-api 查不到）的节点**跳过**——
	// 不知道在哪就不算命中，避免「配了偏好等于没配」。
	PreferredCountries []string `json:"preferred_countries"`
	// MaxAccountsPerExitIP 单个出口 IP 最多承担几个账号（0 = 不启用，保持兼容）。
	// 只在出口画像新鲜（proxy_exit_lookup 有数据）时生效；画像未知的节点不排除。
	MaxAccountsPerExitIP int `json:"max_accounts_per_exit_ip,omitempty"`
	// PreferDistinctExitIP 换线时排除与旧节点相同出口 IP 的候选（默认 false；
	// 只在出口画像新鲜时生效，开启后画像参与选号，不再只是观测）。
	PreferDistinctExitIP bool `json:"prefer_distinct_exit_ip,omitempty"`
	// ProbeURLs 多探针 URL；空 = 只用 URL（老配置行为不变）。
	ProbeURLs []string `json:"probe_urls,omitempty"`
	// ProbeMode 多探针成功语义："any"（默认，任一成功即健康）/ "all"（全部成功才健康）。
	ProbeMode string `json:"probe_mode,omitempty"`
	// MaxBindingsPerProxy 每个代理最多绑定几个账号（0 = 不限）。只约束按地区自动分配；
	// 显式指定节点不设上限，调低上限也不会挪走已经绑着的号。
	MaxBindingsPerProxy int `json:"max_bindings_per_proxy"`
	// RebindMinutes 代理连续不可用超过多少分钟后，把自动分配的账号改绑到同地区
	// 绑号最少的可用代理（0 = 关闭，默认关）。手工指定的固定绑定不参与改绑。
	RebindMinutes int `json:"rebind_minutes"`
}

// probeURLs 实际参与健康检查的 URL 列表：ProbeURLs 为空时回落 [URL]。
func (s Settings) probeURLs() []string {
	if len(s.ProbeURLs) == 0 {
		return []string{s.URL}
	}
	out := make([]string, 0, len(s.ProbeURLs))
	for _, u := range s.ProbeURLs {
		if u = strings.TrimSpace(u); u != "" {
			out = append(out, u)
		}
	}
	if len(out) == 0 {
		return []string{s.URL}
	}
	return out
}

// probeAll 报告多探针是否要求全部成功（"all"）；默认/空/非法值都是 "any"。
func (s Settings) probeAll() bool {
	return strings.EqualFold(strings.TrimSpace(s.ProbeMode), "all")
}

// validateProbeURL 单个探针 URL 的校验：http(s)、有主机名、无凭据/片段。
func validateProbeURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" {
		return errors.New("health URL must be an HTTP(S) URL without credentials or fragment")
	}
	return nil
}

func DefaultSettings() Settings {
	// timeout 30s：hub#63 同款教训——探测预算必须大于资源最坏情况，否则测出来的是
	// 「我们没耐心」而不是「节点坏了」。默认 10s 对跨境 TLS 握手 + TTFB 太紧，
	// 慢节点会因探测超时连续 3 次被误判 unhealthy 出轮转。
	return Settings{URL: "https://www.workbuddy.cn/", IntervalSeconds: 60, TimeoutSeconds: 30,
		FailureThreshold: 3, SuccessThreshold: 2, LeaseMinutes: intp(DefaultLeaseMinutes)}
}

func (s Settings) validate() error {
	if err := validateProbeURL(s.URL); err != nil {
		return err
	}
	for _, u := range s.ProbeURLs {
		if err := validateProbeURL(u); err != nil {
			return err
		}
	}
	if m := strings.ToLower(strings.TrimSpace(s.ProbeMode)); m != "" && m != "any" && m != "all" {
		return errors.New("probe_mode must be any or all")
	}
	if s.IntervalSeconds < 1 || s.IntervalSeconds > 86400 || s.TimeoutSeconds < 1 || s.TimeoutSeconds > 300 ||
		s.FailureThreshold < 1 || s.FailureThreshold > 100 || s.SuccessThreshold < 1 || s.SuccessThreshold > 100 {
		return errors.New("health interval must be 1-86400s, timeout 1-300s, thresholds 1-100")
	}
	if v := s.leaseMinutes(); v < 0 || v > 10080 {
		return errors.New("lease_minutes must be 0-10080 (0 disables the lease)")
	}
	if s.MaxAccountsPerNode < 0 {
		return errors.New("max_accounts_per_node must be >= 0 (0 = unlimited)")
	}
	if s.MaxAccountsPerExitIP < 0 {
		return errors.New("max_accounts_per_exit_ip must be >= 0 (0 = disabled)")
	}
	for _, c := range s.PreferredCountries {
		if len(strings.TrimSpace(c)) != 2 {
			return errors.New("preferred_countries entries must be ISO 3166-1 alpha-2 codes (e.g. JP, SG)")
		}
	}
	if s.MaxBindingsPerProxy < 0 || s.MaxBindingsPerProxy > 1000 {
		return errors.New("max_bindings_per_proxy must be 0-1000 (0 = unlimited)")
	}
	if s.RebindMinutes < 0 || s.RebindMinutes > 10080 {
		return errors.New("rebind_minutes must be 0-10080 (0 = disabled)")
	}
	return nil
}

// sameSettings 按值比较两份设置（Settings 含 *int，== 会比指针）。
//
// ⚠️ 新增 Settings 字段**必须同步本函数**：Configure 用它判「没变」就直接 return，
// 漏一个字段的表现是「面板显示保存成功，但磁盘与运行期都没变」——静默半生效，
// 与踩坑 2 同族。加字段时顺手在这里加一行比较。
func sameSettings(a, b Settings) bool {
	return a.URL == b.URL && sameStrings(a.ProbeURLs, b.ProbeURLs) &&
		strings.EqualFold(strings.TrimSpace(a.ProbeMode), strings.TrimSpace(b.ProbeMode)) &&
		a.IntervalSeconds == b.IntervalSeconds && a.TimeoutSeconds == b.TimeoutSeconds &&
		a.FailureThreshold == b.FailureThreshold && a.SuccessThreshold == b.SuccessThreshold &&
		a.leaseMinutes() == b.leaseMinutes() &&
		a.MaxAccountsPerNode == b.MaxAccountsPerNode && sameStrings(a.PreferredCountries, b.PreferredCountries) &&
		a.MaxAccountsPerExitIP == b.MaxAccountsPerExitIP && a.PreferDistinctExitIP == b.PreferDistinctExitIP &&
		a.MaxBindingsPerProxy == b.MaxBindingsPerProxy && a.RebindMinutes == b.RebindMinutes
}

// intp 取 *int 的便捷构造（Settings 默认值用）。
func intp(v int) *int { return &v }

// leaseMinutes 实际生效的租约时长；缺键（老配置）返回默认 30。
func (s Settings) leaseMinutes() int {
	if s.LeaseMinutes == nil {
		return DefaultLeaseMinutes
	}
	return *s.LeaseMinutes
}

type Binding struct {
	Mode    string `json:"mode"`
	ProxyID string `json:"proxy_id,omitempty"`
	// Auto 是自动挑选/按地区自动分配出来的绑定：旧式 fixed+auto 会在开启
	// settings.rebind_minutes 时被改绑；region 模式始终带 Auto。
	Auto bool `json:"auto,omitempty"`
	// Region 是「固定地区」绑定的地区键（如 HK、CN|广东）。region 模式下持久化，
	// ProxyID 记录当前节点；节点不健康时只在本地区内换节点，不跨地区。
	Region string `json:"region,omitempty"`
}

// realmKey 把 realm 归一化成配置键；只有 cn / global 合法，其余返回空（= 不匹配）。
func realmKey(realm string) string {
	if realm == "cn" || realm == "global" {
		return realm
	}
	return ""
}

type node struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
	// Source 订阅 ID；空 = 手工导入，订阅刷新永远不会动它。
	Source string `json:"source,omitempty"`
	// Retired 订阅里已经没有这条了。保留记录只是为了让旧绑定还有对象可指：
	// 不能直接删——Delete 对已绑节点返回 ErrBound，而删掉会变成「孤儿绑定」，
	// AutoRepair 会立刻把它迁走（不限次、不看订阅），静默绕开每日换线额度。
	// 退役节点恒为 Enabled=false，所以所有候选集（Distribute / PickForLogin /
	// acquireLeaseLocked / 探测 due 判断）天然排除它，无需另加判断。
	Retired bool `json:"retired,omitempty"`
	// Priority 选节点时的优先级，越大越先被挑中（默认 0 = 平等）。
	// 只影响「挑哪个节点」，不影响「能不能用」：优先级低的节点不是备用，是排在后面。
	// 与 MaxAccountsPerNode 一起构成分配/换线的候选排序键（见 pickBest）。
	Priority int `json:"priority,omitempty"`
}

// subscription 一条订阅定义（面板维护，落 proxy-pool.json）。
//
// URL 是秘密：机场订阅链接里带 token。它不进任何响应体、日志或错误串
// （面板只回 maskSubURL 的脱敏形态）。
type subscription struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
	// 运行状态：每次刷新回写，面板据此显示「上次拉取 / 结果」。
	LastFetchAt time.Time `json:"last_fetch_at,omitempty"`
	LastError   string    `json:"last_error,omitempty"` // 已脱敏（不含 URL）
	LastNodes   int       `json:"last_nodes,omitempty"` // 本次订阅给出的可用节点数
}

// switchRec 某账号当日的换线记账。
//
// 必须落盘：额度要跨重启存活，否则重启一次就多换一次，每日限次形同虚设。
type switchRec struct {
	Day   string    `json:"day"` // cst.Day(now)，UTC+8 自然日
	Count int       `json:"count"`
	At    time.Time `json:"at,omitempty"`
	From  string    `json:"from,omitempty"` // 迁出节点 ID（诊断用）
	To    string    `json:"to,omitempty"`   // 迁入节点 ID
	// Reason 最近一次换线的原因：retired（订阅下线）/ unhealthy（持续不可用）/ manual（手动修复）。
	Reason string `json:"reason,omitempty"`
}

// SwitchSummary 最近一次 RepairSwitches 的分类计数（面板与告警展示用）。
type SwitchSummary struct {
	RetiredPending     int `json:"retired_pending"`
	UnhealthyPending   int `json:"unhealthy_pending"`
	BlockedCap         int `json:"blocked_cap"`
	BlockedNoCandidate int `json:"blocked_no_candidate"`
	BlockedNoCapacity  int `json:"blocked_no_capacity"`
	BlockedMassOutage  int `json:"blocked_mass_outage"`
	BlockedCountry     int `json:"blocked_country"`
	// BlockedSamples 本轮真正被阻塞的账号 UID（最多 5 个，稳定排序），只给告警
	// 展示用，不写盘、不暴露到面板快照。此前告警从 Switches 里挑当天已换线的号，
	// 会把成功迁走的号误报成阻塞样本。
	BlockedSamples []string `json:"-"`
}

// noteBlockedSample 记录一个本轮阻塞账号（去重，最多 5 个，供 SwitchBlockedAlert）。
func (s *SwitchSummary) noteBlockedSample(uid string) {
	if uid == "" || len(s.BlockedSamples) >= 5 {
		return
	}
	for _, v := range s.BlockedSamples {
		if v == uid {
			return
		}
	}
	s.BlockedSamples = append(s.BlockedSamples, uid)
	sort.Strings(s.BlockedSamples)
}

// addBlocked 按 pickBest 的排除原因累计对应分类；原因不明时归 no_candidate。
func (s *SwitchSummary) addBlocked(reason string) {
	switch reason {
	case "capacity_full":
		s.BlockedNoCapacity++
	case "country_filter":
		s.BlockedCountry++
	case "no_healthy":
		s.BlockedNoCandidate++
	case "exit_ip_full":
		s.BlockedNoCapacity++
	case "exit_ip_same", "no_candidate":
		s.BlockedNoCandidate++
	default:
		s.BlockedNoCandidate++
	}
}

type disk struct {
	Nodes    []node             `json:"proxies"`
	Bindings map[string]Binding `json:"bindings"`
	// Realms realm 级默认出口（issue #39 P3）：cn/global → 绑定，账号没有显式
	// 绑定时取它。cn/global 的上游域名与网络环境不同，运维通常要两个出口。
	Realms   map[string]Binding `json:"realms,omitempty"`
	Settings Settings           `json:"health"`
	// Subscriptions 订阅定义（omitempty：未用该功能的部署，文件与以前逐字节一致）。
	Subscriptions []subscription `json:"subscriptions,omitempty"`
	// Switches 每账号每日换线记账（同上 omitempty）。
	Switches map[string]switchRec `json:"switches,omitempty"`
}

type health struct {
	status      string
	failures    int
	successes   int
	checkedAt   time.Time
	attemptedAt time.Time
	latencyMS   int64
	lastError   string
	// unhealthySince 首次达到失败阈值判为 unhealthy 的时刻（成功时清零）。
	// 换线判定要「持续不可用」而不是「刚失败一次」——一次探测抖动不该烧掉
	// 当天唯一一次换线额度（见 switchUnhealthyGrace）。
	unhealthySince time.Time
	// downSince 连续不可用的起点（首次失败时记下，成功清零）。只在开启
	// settings.rebind_minutes 时用于自动改绑的时间判据。
	downSince time.Time
}

type View struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	URL         string    `json:"url"`
	Protocol    string    `json:"protocol"`
	PasswordSet bool      `json:"password_set"`
	Enabled     bool      `json:"enabled"`
	Status      string    `json:"status"`
	Checking    bool      `json:"checking"`
	LatencyMS   int64     `json:"latency_ms"`
	CheckedAt   time.Time `json:"checked_at"`
	LastError   string    `json:"last_error"`
	Failures    int       `json:"failures"`
	Successes   int       `json:"successes"`
	BoundCount  int       `json:"bound_count"`
	// Source 订阅 ID（空 = 手工导入）；Retired 订阅里已下线。
	// 面板据此显示「订阅已下线」而不是误报成「手动禁用」（踩坑 19）。
	Source  string `json:"source,omitempty"`
	Retired bool   `json:"retired,omitempty"`
	// Priority 选节点优先级（大者先）。
	Priority int `json:"priority"`
	// Exit 出口画像（国家 / 住宅或机房 / ISP / ASN）。空字段 = 不知道，不是「没问题」。
	Exit ExitInfo `json:"exit"`
	// RegionKey / RegionLabel 由 Exit 推导的自动分组键与显示名；空键归「未知地区」。
	RegionKey   string `json:"region_key"`
	RegionLabel string `json:"region_label"`
}

// SubscriptionView 面板可见的订阅视图。**只有脱敏后的 URL**：原始 URL 带 token，
// 不进任何响应体、日志或错误串。
type SubscriptionView struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	URLMask     string    `json:"url_mask"`
	Enabled     bool      `json:"enabled"`
	LastFetchAt time.Time `json:"last_fetch_at"`
	LastError   string    `json:"last_error,omitempty"`
	LastNodes   int       `json:"last_nodes"`
	Nodes       int       `json:"nodes"` // 当前归它名下的节点数（含已退役）
}

type Snapshot struct {
	Proxies  []View             `json:"proxies"`
	Bindings map[string]Binding `json:"bindings"`
	Realms   map[string]Binding `json:"realms"`
	Health   Settings           `json:"health"`
	// Subscriptions / Switches：订阅列表与今日换线记账（面板展示用）。
	Subscriptions []SubscriptionView    `json:"subscriptions,omitempty"`
	Switches      map[string]switchRec  `json:"switches,omitempty"`
	// 生效中的订阅策略回显（真源在 config.json，这里只读展示，供面板显示
	// 「每 N 小时自动拉取 · SSRF：strict」这类只读提示）。
	RefreshHours    int    `json:"refresh_hours,omitempty"`
	SSRFMode        string `json:"ssrf_mode,omitempty"`
	// MaxSwitchPerDay **不加 omitempty**：0 是合法值（= 关闭自动换线），必须原样
	// 返回，否则前端会把缺省当成 1（踩坑：界面显示与实际执行不一致）。
	MaxSwitchPerDay    int           `json:"max_switch_per_day"`
	AutoSwitchEnabled  bool          `json:"auto_switch_enabled"`
	SwitchSummary      SwitchSummary `json:"switch_summary"`
	CapacityHeadroom   int           `json:"capacity_headroom"`
	// SwitchGraceMinutes 节点「持续不健康」多久才允许迁走账号（防抖时长）。
	SwitchGraceMinutes int `json:"switch_unhealthy_grace_minutes,omitempty"`
}

type Input struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	Password string `json:"password"`
	Enabled  *bool  `json:"enabled"`
	// Priority 选节点优先级（大者先），见 node.Priority。
	Priority *int `json:"priority,omitempty"`
}

type ImportResult struct {
	Line   int    `json:"line"`
	Status string `json:"status"`
	ID     string `json:"id,omitempty"`
	Error  string `json:"error,omitempty"`
	// Name 订阅里给这个节点的名字（Clash 的 name / URI 的 #fragment）。仅作展示：
	// 面板据此告诉用户「这条被跳过的是哪个节点」，比只报行号有用得多。
	Name string `json:"name,omitempty"`
}

type Manager struct {
	mu         sync.Mutex
	path       string
	data       disk
	health     map[string]health
	generation map[string]uint64
	checking   map[string]bool
	requested  map[string]bool
	transports map[string]*http.Transport
	// warps 每节点一份 WARP 隧道（见 warp.go），惰性创建，reset/Close 时关设备。
	warps   map[string]*warpTunnel
	base    *http.Transport
	dialer  *net.Dialer
	tlsOver TLSOverFunc // 经代理的 HTTPS 用它在隧道上握手（SetTLSOver）；nil = net/http 原生握手
	closed  bool
	wake    chan struct{}
	// Shared by periodic and manual probes, including concurrent HTTP handlers.
	slots chan struct{}
	// exit 每个节点的出口画像（ip / 国家 / 住宅或机房 / ISP），见 intel.go。
	// 持久化不必要：重启后第一次探测会重新取。
	exit map[string]ExitInfo
	// exitLookupOn 是否在健康探测时查出口画像；缺省关闭（见 SetExitLookup）。
	exitLookupOn bool
	// leases random 绑定的出口租约（uid → 节点），见 lease.go。只存内存：
	// 重启后重新挑，与健康状态同口径。
	leases map[string]lease
	// lastAutoRepair 上次自动修复（迁走绑到已删节点的号）的时刻，节流用。
	lastAutoRepair time.Time
	// subCfg 订阅策略（刷新周期 / SSRF 模式 / 允许主机 / 每日换线上限）。
	// 只存内存：真源是 config.json，两边都存必然漂移（见 ConfigureSubscriptions）。
	subCfg SubscriptionConfig
	// subWake 手动「立即刷新」唤醒订阅循环。**不能复用 m.wake**：那是 Run（探测）
	// 的唤醒通道，两者共用会让一次订阅刷新顺带触发一轮探测节拍重排。
	subWake chan struct{}
	// firstProbe 首轮 CheckAll 结束时关闭；probeStarted/probeDone 记它的起止（issue #340）。
	// 重启头几秒全池都还没探过，经代理的出站必须等这一轮，否则「进程刚起」会被当成
	// 「没有可用线路」直接 503。只有 CheckAll 真的跑过才等——测试里从不探测的池不等。
	firstProbe   chan struct{}
	probeStarted bool
	probeDone    bool
	// switchSummary 最近一次 RepairSwitches 的分类计数（受 m.mu 保护）。
	switchSummary SwitchSummary
	// lastCheckReq 按需探测去抖：节点 → 上次 requestCheckLocked 的时刻。
	// 请求路径持锁触发探测只唤醒 Run 循环，不在锁内做网络 I/O（见 requestCheckLocked）。
	lastCheckReq map[string]time.Time
}

func New(path string, base *http.Transport, dialer *net.Dialer) (*Manager, error) {
	if base == nil {
		base = http.DefaultTransport.(*http.Transport)
	}
	if dialer == nil {
		dialer = &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 15 * time.Second}
	}
	m := &Manager{
		path: path, base: base.Clone(), dialer: dialer,
		data:   disk{Nodes: []node{}, Bindings: map[string]Binding{}, Realms: map[string]Binding{}, Settings: DefaultSettings()},
		health: map[string]health{}, generation: map[string]uint64{}, checking: map[string]bool{}, requested: map[string]bool{},
		transports: map[string]*http.Transport{}, warps: map[string]*warpTunnel{}, wake: make(chan struct{}, 1), slots: make(chan struct{}, 8),
		exit: map[string]ExitInfo{}, leases: map[string]lease{}, firstProbe: make(chan struct{}),
		subCfg: DefaultSubscriptionConfig(), subWake: make(chan struct{}, 1),
		lastCheckReq: map[string]time.Time{},
	}
	if path != "" {
		raw, err := safefile.Read(path, nil)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		if err == nil {
			if err := json.Unmarshal(raw, &m.data); err != nil {
				return nil, fmt.Errorf("parse proxy pool: %w", err)
			}
		}
	}
	if err := m.data.Settings.validate(); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for i := range m.data.Nodes {
		n := &m.data.Nodes[i]
		u, err := parseURL(n.URL)
		if err != nil || n.ID == "" || m.generation[n.ID] != 0 || seen[uString(u)] {
			return nil, errors.New("invalid or duplicate proxy in stored pool")
		}
		n.URL = u.String()
		seen[n.URL] = true
		m.generation[n.ID] = 1
	}
	if m.data.Bindings == nil {
		m.data.Bindings = map[string]Binding{}
	}
	// Switches 是老文件里没有的新段：nil map 写入会 panic，必须在第一次换线前建好。
	// 不校验 Source 是否指向存在的订阅——删订阅只让节点退役，节点比订阅记录活得久。
	if m.data.Switches == nil {
		m.data.Switches = map[string]switchRec{}
	}
	// 启动校验只拒「配置本身写坏了」（mode 拼错、fixed 却没有 proxy_id）。
	// **fixed 指向已不存在的节点不算坏**：订阅更新会整条换掉节点（URL 变了就是
	// 新 ID），旧绑定必然悬空——那是正常的运营常态，不是损坏。原来这里直接
	// Fatal，于是「订阅更新后重启」会整个起不来（2026-12-04 端到端实测命中）。
	// 悬空绑定交给 AutoRepair 迁到现有节点；迁不动（池里没节点）时该号的请求
	// 会明确报「no healthy proxy available」，运维看得见。
	for _, b := range m.data.Bindings {
		if b.Mode == "fixed" && b.ProxyID == "" {
			return nil, errors.New("stored binding is fixed but has no proxy_id")
		}
		if b.Mode == "random" || b.Mode == "direct" {
			if b.ProxyID != "" || b.Region != "" || b.Auto {
				return nil, errors.New("stored binding: proxy_id is only valid in fixed mode")
			}
			continue
		}
		if b.Mode == "region" {
			if strings.TrimSpace(b.Region) == "" || b.ProxyID == "" {
				return nil, errors.New("stored region binding requires region and proxy_id")
			}
			continue
		}
		if b.Mode != "fixed" {
			return nil, errors.New("stored binding mode must be random, direct, fixed or region")
		}
	}
	return m, nil
}

func uString(u *url.URL) string {
	if u == nil {
		return ""
	}
	return u.String()
}

func parseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil {
		return nil, errors.New("invalid proxy URL")
	}
	u.Scheme = strings.ToLower(u.Scheme)
	defaultPort := map[string]string{"http": "80", "https": "443", "socks5": "1080", "socks5h": "1080", "warp": warpEndpointPort}[u.Scheme]
	if defaultPort == "" || u.Hostname() == "" || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		(u.Path != "" && u.Path != "/") || (u.User != nil && u.User.Username() == "") {
		return nil, errors.New("proxy URL requires http/https/socks5/socks5h/warp, host and optional credentials; paths and queries are unsupported")
	}
	port := u.Port()
	if port == "" {
		port = defaultPort
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return nil, errors.New("proxy port must be 1-65535")
	}
	u.Host = net.JoinHostPort(strings.ToLower(u.Hostname()), strconv.Itoa(n))
	u.Path, u.RawPath = "", ""
	if u.Scheme == "warp" {
		if err := validateWarpUser(u); err != nil {
			return nil, err
		}
	}
	return u, nil
}

func (m *Manager) copyLocked() disk {
	d := m.data
	d.Nodes = append([]node{}, d.Nodes...)
	d.Bindings = make(map[string]Binding, len(m.data.Bindings))
	for k, v := range m.data.Bindings {
		d.Bindings[k] = v
	}
	// Realms 必须深拷贝（2026-12-03 持久化审查 H1）：Snapshot() 会把这几个 map
	// 交给调用方**在锁外** JSON 序列化，而 BindRealm 在持锁时原地 delete/insert
	// 同一个 map。漏拷贝 → 面板 5 秒轮询与「改分区默认出口」并发时触发
	// "concurrent map iteration and map write"，Go 运行时直接 fatal，recover 不住。
	d.Realms = make(map[string]Binding, len(m.data.Realms))
	for k, v := range m.data.Realms {
		d.Realms[k] = v
	}
	// Subscriptions / Switches 同理必须深拷贝：Snapshot() 把 Switches 交给面板在锁外
	// 序列化，而 RepairSwitches 在持锁时写它——漏拷贝就是上面那条 fatal 的翻版。
	d.Subscriptions = append([]subscription{}, d.Subscriptions...)
	d.Switches = make(map[string]switchRec, len(m.data.Switches))
	for k, v := range m.data.Switches {
		d.Switches[k] = v
	}
	return d
}

func (m *Manager) commitLocked(d disk) error {
	if m.closed {
		return errors.New("proxy pool is closed")
	}
	if m.path != "" {
		raw, err := json.MarshalIndent(d, "", "  ")
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(m.path), 0o700); err != nil {
			return err
		}
		if err := safefile.WriteKeep(m.path, raw, 0o600); err != nil {
			return err
		}
	}
	m.data = d
	m.signal()
	return nil
}

func (m *Manager) signal() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Manager) Snapshot() Snapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.copyLocked()
	now := time.Now()
	summary := m.switchSummary
	summary.RetiredPending, summary.UnhealthyPending = pendingSwitchCounts(d, m.health, now, m.graceLocked())
	s := Snapshot{Proxies: []View{}, Bindings: d.Bindings, Realms: d.Realms, Health: d.Settings,
		Switches: d.Switches, RefreshHours: int(m.subCfg.RefreshInterval / time.Hour),
		SSRFMode: m.subCfg.SSRFMode, MaxSwitchPerDay: m.subCfg.MaxSwitchPerDay,
		AutoSwitchEnabled:  m.subCfg.MaxSwitchPerDay > 0,
		SwitchSummary:      summary,
		CapacityHeadroom:   capacityHeadroom(d, m.health),
		SwitchGraceMinutes: int(m.subCfg.SwitchUnhealthyGrace / time.Minute)}
	counts := map[string]int{}
	for _, b := range d.Bindings {
		if b.Mode == "fixed" || b.Mode == "region" {
			counts[b.ProxyID]++
		}
	}
	perSub := map[string]int{}
	for _, n := range d.Nodes {
		h := m.health[n.ID]
		status := h.status
		if status == "" {
			status = "pending"
		}
		if !n.Enabled {
			status = "disabled"
		}
		// 退役优先于「手动禁用」：否则面板会把「订阅里没有了」说成「你手动关的」，
		// 是谎报（踩坑 19）。退役节点恒为 Enabled=false，所以必须放在上一行之后。
		if n.Retired {
			status = "retired"
		}
		if n.Source != "" {
			perSub[n.Source]++
		}
		u, _ := parseURL(n.URL)
		passwordSet := false
		if u.User != nil {
			_, passwordSet = u.User.Password()
			u.User = url.User(u.User.Username())
		}
		s.Proxies = append(s.Proxies, View{
			ID: n.ID, Name: n.Name, URL: u.String(), Protocol: u.Scheme, PasswordSet: passwordSet,
			Enabled: n.Enabled, Status: status, Checking: m.checking[n.ID], LatencyMS: h.latencyMS,
			CheckedAt: h.checkedAt, LastError: h.lastError, Failures: h.failures, Successes: h.successes, BoundCount: counts[n.ID],
			Source: n.Source, Retired: n.Retired, Priority: n.Priority,
			Exit: m.exit[n.ID], RegionKey: m.exit[n.ID].RegionKey(), RegionLabel: m.exit[n.ID].RegionLabel(),
		})
	}
	for _, sub := range d.Subscriptions {
		s.Subscriptions = append(s.Subscriptions, SubscriptionView{
			ID: sub.ID, Name: sub.Name, URLMask: maskSubURL(sub.URL), Enabled: sub.Enabled,
			LastFetchAt: sub.LastFetchAt, LastError: sub.LastError, LastNodes: sub.LastNodes,
			Nodes: perSub[sub.ID],
		})
	}
	return s
}

func (m *Manager) Import(text string) ([]ImportResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.copyLocked()
	seen := map[string]string{}
	for _, n := range d.Nodes {
		seen[n.URL] = n.ID
	}
	results := []ImportResult{}
	var added []string
	// 订阅归一化（subscription.go）：明文 URI / 整段 base64 / Clash YAML 三种形态
	// 都在这里变成「一行一个受支持的 URL」。认不出的条目带 Reason 回来，按
	// unsupported / invalid 逐条报账——**不静默丢弃**，否则用户粘了 200 个节点
	// 只进来 3 个却不知道为什么。
	entries, err := ParseSubscription(text)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		r := ImportResult{Line: entry.Line, Name: entry.Name}
		if entry.URL == "" {
			// 认得出来但协议不支持 → unsupported（面板不计入「无效」，也不把整段
			// 订阅原样回填到输入框：那对用户没有意义）。真认不出的 → invalid。
			r.Status = "invalid"
			if entry.Unsupported {
				r.Status = "unsupported"
			}
			r.Error = entry.Reason
			results = append(results, r)
			continue
		}
		r.Status = "invalid"
		u, err := parseURL(entry.URL)
		if err != nil {
			r.Error = err.Error()
		} else if id := seen[u.String()]; id != "" {
			r.Status, r.ID = "duplicate", id
		} else {
			var b [16]byte
			if _, err := cryptorand.Read(b[:]); err != nil {
				return nil, err
			}
			id := hex.EncodeToString(b[:])
			d.Nodes = append(d.Nodes, node{ID: id, Name: nodeName(u.Host, entry.Name), URL: u.String(), Enabled: true})
			seen[u.String()] = id
			added = append(added, id)
			r.Status, r.ID = "added", id
		}
		results = append(results, r)
	}
	if len(added) > 0 {
		if err := m.commitLocked(d); err != nil {
			return nil, err
		}
		for _, id := range added {
			m.generation[id] = 1
		}
	}
	return results, nil
}

// nodeName 节点显示名：订阅给了名字就用它（最多 128 字节，与 Update 的长度上限
// 一致），否则沿用 host。截断按字节做而不是按 rune——上限本来就是字节语义
// （Update 里 len(in.Name) > 128），两个入口必须同一把尺子。
func nodeName(host, want string) string {
	name := strings.TrimSpace(want)
	if name == "" {
		return host
	}
	if len(name) > 128 {
		name = name[:128]
	}
	return name
}

func (m *Manager) Update(id string, in Input) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.copyLocked()
	for i, n := range d.Nodes {
		if n.ID != id {
			continue
		}
		u, _ := parseURL(n.URL)
		if in.URL != "" {
			var err error
			u, err = parseURL(in.URL)
			if err != nil {
				return err
			}
			if u.User != nil {
				old, _ := parseURL(n.URL)
				_, supplied := u.User.Password()
				if !supplied && old.User != nil {
					if password, ok := old.User.Password(); ok {
						u.User = url.UserPassword(u.User.Username(), password)
					}
				}
			}
		}
		if in.Password != "" {
			if u.User == nil {
				return errors.New("password requires a username in the proxy URL")
			}
			u.User = url.UserPassword(u.User.Username(), in.Password)
		}
		for _, other := range d.Nodes {
			if other.ID != id && other.URL == u.String() {
				return errors.New("duplicate proxy URL")
			}
		}
		if in.Name != "" {
			if len(in.Name) > 128 {
				return errors.New("proxy name must not exceed 128 bytes")
			}
			d.Nodes[i].Name = strings.TrimSpace(in.Name)
		}
		d.Nodes[i].URL = u.String()
		if in.Enabled != nil {
			d.Nodes[i].Enabled = *in.Enabled
		}
		if in.Priority != nil {
			d.Nodes[i].Priority = *in.Priority
		}
		reset := d.Nodes[i].URL != n.URL || d.Nodes[i].Enabled != n.Enabled
		if err := m.commitLocked(d); err != nil {
			return err
		}
		if reset {
			m.resetLocked(id)
		}
		return nil
	}
	return ErrNotFound
}

func (m *Manager) resetLocked(id string) {
	m.generation[id]++
	delete(m.health, id)
	delete(m.exit, id) // 换了地址就是换了出口，旧画像不能留着
	m.dropLease(id) // 租约同理：节点换了地址或停用，不能再按旧租约往上打
	// 按前缀清：transports 的键是 nodeID 或 nodeID+"\x00"+凭据键（见 transportKey）。
	// 只删裸 id 会把按账号分出来的池留在 map 里——它们还指着旧地址的拨号器，
	// 节点改地址/密码后对已用过的账号不生效，删节点则永远泄漏。
	for k, tr := range m.transports {
		if k == id || strings.HasPrefix(k, id+"\x00") {
			tr.CloseIdleConnections()
			delete(m.transports, k)
		}
	}
	if t := m.warps[id]; t != nil {
		t.close()
		delete(m.warps, id)
	}
}

func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, b := range m.data.Bindings {
		if (b.Mode == "fixed" || b.Mode == "region") && b.ProxyID == id {
			return ErrBound
		}
	}
	for _, b := range m.data.Realms {
		if b.Mode == "fixed" && b.ProxyID == id {
			return ErrBound
		}
	}
	d := m.copyLocked()
	for i, n := range d.Nodes {
		if n.ID == id {
			d.Nodes = append(d.Nodes[:i], d.Nodes[i+1:]...)
			if err := m.commitLocked(d); err != nil {
				return err
			}
			m.resetLocked(id)
			return nil
		}
	}
	return ErrNotFound
}

func (m *Manager) validateBindingLocked(b Binding) error {
	switch b.Mode {
	case "random", "direct":
		if b.ProxyID != "" || b.Region != "" || b.Auto {
			return errors.New("proxy_id is only valid in fixed mode")
		}
	case "fixed":
		if b.Region != "" {
			return errors.New("region is only valid in region mode")
		}
		for _, n := range m.data.Nodes {
			if n.ID == b.ProxyID {
				return nil
			}
		}
		return ErrNotFound
	case "region":
		if !b.Auto {
			return errors.New("region mode requires auto")
		}
		if strings.TrimSpace(b.Region) == "" {
			return errors.New("region is required")
		}
		if b.ProxyID == "" {
			return errors.New("proxy_id is required for region mode")
		}
		for _, n := range m.data.Nodes {
			if n.ID == b.ProxyID {
				if region := m.exit[b.ProxyID].RegionKey(); region != "" && region != b.Region {
					return errors.New("proxy does not belong to region")
				}
				return nil
			}
		}
		return ErrNotFound
	default:
		return errors.New("proxy mode must be random, direct, fixed or region")
	}
	return nil
}

func (m *Manager) Bind(uid string, b Binding) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b.Auto = false // 手工绑定不参与自动改绑；自动分配走 BindAutoByRegion
	if err := m.validateBindingLocked(b); err != nil {
		return err
	}
	d := m.copyLocked()
	if b.Mode == "random" {
		delete(d.Bindings, uid)
	} else {
		d.Bindings[uid] = b
	}
	if err := m.commitLocked(d); err != nil {
		return err
	}
	// 改绑定等于「该号该走哪条出口」有了新答案，旧租约作废：留着会让
	// acquireLeaseLocked 的 used 计数把一条其实没人用的节点当成「被租着」，
	// 其它账号轮换时避开它，最长一个租约期分布偏斜（2026-12-04 审查命中）。
	// 对 random（Unbind）同样清：它下一轮本来就要重挑。
	delete(m.leases, uid)
	return nil
}

func (m *Manager) Unbind(uid string) error { return m.Bind(uid, Binding{Mode: "random"}) }

// BindRealm 设置 realm 级默认出口（issue #39 P3）。random = 恢复「随机池」，
// 等价于删掉这条默认；direct = 该域直连。账号级绑定优先于它。
func (m *Manager) BindRealm(realm string, b Binding) error {
	if realmKey(realm) == "" {
		return errors.New("realm must be cn or global")
	}
	if b.Mode == "region" {
		return errors.New("realm does not support region mode")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b.Auto = false
	if err := m.validateBindingLocked(b); err != nil {
		return err
	}
	d := m.copyLocked()
	if d.Realms == nil {
		d.Realms = map[string]Binding{}
	}
	if b.Mode == "random" {
		delete(d.Realms, realmKey(realm))
	} else {
		d.Realms[realmKey(realm)] = b
	}
	if err := m.commitLocked(d); err != nil {
		return err
	}
	// 分区默认出口变了，该域的租约全部作废：老租约是按旧口径挑的，
	// 留着会让「刚改的默认出口」对已租出去的号不生效（静默半生效）。
	for uid, l := range m.leases {
		if l.realm == realmKey(realm) {
			delete(m.leases, uid)
		}
	}
	return nil
}

// RequestCheck queues probes on the service lifecycle, independent of browser disconnects.
// An empty ID requests all nodes, including manually disabled nodes.
func (m *Manager) RequestCheck(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	found := id == ""
	for _, n := range m.data.Nodes {
		if id == "" || n.ID == id {
			m.requested[n.ID] = true
			found = true
		}
	}
	if !found {
		return ErrNotFound
	}
	m.signal()
	return nil
}

func (m *Manager) Configure(s Settings) error {
	if err := s.validate(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	// 国家偏好依赖出口画像：proxy_exit_lookup 关着时所有节点画像都未知，而
	// pickBest 对画像未知的节点是**硬性排除** —— 配了偏好等于一个候选都没有，
	// 批量分配/自动换线/加号全部报错。在这里拒绝（而不是静默忽略偏好），
	// 让运维当场知道该先打开哪个开关。面板保存与启动装配都经本函数。
	if len(s.PreferredCountries) > 0 && !m.exitLookupOn {
		return errors.New("preferred_countries 需要先打开 features.proxy_exit_lookup（出口画像默认关闭，未知画像的节点会被排除，否则一个候选都没有）")
	}
	// 同出口 IP 防护同样只在出口画像新鲜时生效：开关关着时配了等于静默无效，
	// 与偏好同口径拒绝（界面显示与实际执行一致）。
	if (s.MaxAccountsPerExitIP > 0 || s.PreferDistinctExitIP) && !m.exitLookupOn {
		return errors.New("max_accounts_per_exit_ip / prefer_distinct_exit_ip 需要先打开 features.proxy_exit_lookup（出口画像默认关闭，画像未知时不会做同 IP 防护）")
	}
	d := m.copyLocked()
	// Settings 里有 *int（LeaseMinutes），不能再用 == 比较：比的是指针，
	// 每次面板保存都会判成「变了」→ 清空全部租约 → 所有账号重挑出口。
	// 那正好是「出口漂移」要避免的（2026-12-04 自查命中）。
	if sameSettings(d.Settings, s) {
		return nil
	}
	d.Settings = s
	if err := m.commitLocked(d); err != nil {
		return err
	}
	for _, n := range d.Nodes {
		m.resetLocked(n.ID)
	}
	m.leases = map[string]lease{} // 测活设置变了，重新探测前不该按旧租约继续用
	return nil
}

// unprobedLocked 是否还有启用中的节点一次都没探过（重启头几秒全池都是这种）。
func (m *Manager) unprobedLocked() bool {
	for _, n := range m.data.Nodes {
		if n.Enabled && m.health[n.ID].status == "" {
			return true
		}
	}
	return false
}

func (m *Manager) selectLocked(uid, realm string) (node, bool, error) {
	if m.closed {
		return node{}, false, &Error{Reason: "pool closed"}
	}
	b := m.data.Bindings[uid]
	// 账号没有显式绑定时取 realm 默认出口（issue #39 P3）：查表顺序
	// 账号绑定 > realm 默认 > 随机池 > 直连。显式 direct 依旧赢过 realm 默认。
	if _, bound := m.data.Bindings[uid]; !bound {
		if rb, ok := m.data.Realms[realmKey(realm)]; ok {
			b = rb
		}
	}
	// 随机绑定下「一条启用中的代理都没有」= 直连：原来只看节点条数，代理全部被手工
	// 停用时仍进抽签、count==0，于是每个请求都 503「no healthy proxy available」
	// （issue #150）。停用即关闭，与「一条代理都没配」同义。
	// 只对非 fixed 生效：显式钉住的代理不可用时静默直连，等于把本机 IP 暴露给上游。
	if b.Mode == "direct" {
		return node{}, false, nil
	}
	if b.Mode == "region" {
		if strings.TrimSpace(b.Region) == "" {
			return node{}, false, &Error{ProxyID: b.ProxyID, Reason: "region is required"}
		}
		var current *node
		for _, n := range m.data.Nodes {
			if n.ID == b.ProxyID {
				copy := n
				current = &copy
				break
			}
		}
		if current != nil && current.Enabled && m.health[current.ID].status != "unhealthy" {
			return *current, true, nil
		}
		d := m.copyLocked()
		counts := bindingCounts(d)
		if current != nil && counts[current.ID] > 0 {
			counts[current.ID]--
		}
		repl, err := m.pickRegionNodeLocked(b.Region, counts, d.Nodes)
		if err != nil {
			return node{}, false, &Error{ProxyID: b.ProxyID, Reason: err.Error()}
		}
		if repl.ID != b.ProxyID {
			if _, ok := d.Bindings[uid]; ok {
				b.ProxyID = repl.ID
				d.Bindings[uid] = b
				if err := m.commitLocked(d); err != nil {
					return node{}, false, &Error{ProxyID: repl.ID, Reason: "save region binding: " + err.Error()}
				}
			}
		}
		return repl, true, nil
	}
	if b.Mode != "fixed" {
		anyEnabled := false
		for _, n := range m.data.Nodes {
			if n.Enabled {
				anyEnabled = true
				break
			}
		}
		if !anyEnabled {
			return node{}, false, nil
		}
	}
	// fixed：只认绑定节点（不可用就报错，绝不静默直连——那会把本机 IP 暴露给上游）。
	if b.Mode == "fixed" {
		for _, n := range m.data.Nodes {
			if n.ID == b.ProxyID && n.Enabled && m.health[n.ID].status == "healthy" {
				return n, true, nil
			}
		}
		// 按需探测：请求路径发现绑定节点不可用时，只标记并唤醒 Run 循环尽快探测
		// （不在这里做网络 I/O——本函数持着全局锁）。不改变错误语义。
		m.requestCheckLocked(b.ProxyID)
		// 今天已经换过一次、新节点又不可用：额度用完，停在原地而不是再换。
		// 与「池里没有可用线路」是两件不同的事，运维要能分清（踩坑 19：文案即判据）。
		// 真正的迁移在后台 RepairSwitches 里做——本函数持着全局锁，不能写盘。
		if rec, ok := m.data.Switches[uid]; ok && m.subCfg.MaxSwitchPerDay > 0 &&
			rec.Day == switchDay(time.Now()) && rec.Count >= m.subCfg.MaxSwitchPerDay {
			return node{}, false, &Error{ProxyID: b.ProxyID, Reason: fmt.Sprintf(
				"daily switch cap reached (already switched to node %s today); account stays stopped until next UTC+8 midnight",
				shortID(rec.To))}
		}
		return node{}, false, &Error{ProxyID: b.ProxyID, Reason: "no healthy proxy available"}
	}
	// random：走出口租约（lease.go）——同一账号在租约期内固定走同一条节点，
	// 到期才换一条。原来是每个请求重抽，同一号的出口一直在漂。
	// lease_minutes=0 是显式回滚：退回每请求重抽。
	if m.leaseDisabled() {
		var selected node
		count := 0
		for _, n := range m.data.Nodes {
			if n.Enabled && m.health[n.ID].status == "healthy" {
				count++
				if rand.IntN(count) == 0 {
					selected = n
				}
			}
		}
		if count == 0 {
			return node{}, false, m.noHealthyLocked(b)
		}
		return selected, true, nil
	}
	now := time.Now()
	if l, ok := m.leaseLocked(uid, realm, now); ok {
		for _, n := range m.data.Nodes {
			if n.ID == l.proxyID {
				return n, true, nil
			}
		}
	}
	// 没有有效租约：租约到期轮换时尽量避开原节点，所以先取一次旧的再清掉。
	prev := ""
	if l, ok := m.leases[uid]; ok {
		prev = l.proxyID
	}
	delete(m.leases, uid)
	n, ok := m.acquireLeaseLocked(uid, realm, now, prev)
	if !ok {
		return node{}, false, m.noHealthyLocked(b)
	}
	return n, true, nil
}

// noHealthyLocked 构造「一条可用代理都没有」的错误，并说清是哪种没有：
// 全禁用 / 全部被判不健康 / 还没探过。此前只有一句 no healthy proxy available，
// 运维只能去猜线路是不是坏了（issue #317）。
func (m *Manager) noHealthyLocked(b Binding) *Error {
	var disabled, unhealthy, unknown int
	for _, n := range m.data.Nodes {
		switch {
		case !n.Enabled:
			disabled++
		case m.health[n.ID].status == "healthy":
		case m.health[n.ID].status == "unhealthy":
			unhealthy++
		default:
			unknown++
		}
	}
	return &Error{ProxyID: b.ProxyID, Reason: fmt.Sprintf(
		"no healthy proxy available (%d node(s): %d unhealthy, %d disabled, %d not probed yet)",
		len(m.data.Nodes), unhealthy, disabled, unknown)}
}

// requestCheckLocked 请求 Run 循环尽快探测该节点。调用方必须已持 m.mu。
//
// 只设标记并唤醒，不做网络 I/O（selectLocked 在请求路径持全局锁，不能在这里
// Probe）。去抖：正在探测中、或距上次请求不到 10 秒不重复请求；节点不存在也忽略。
func (m *Manager) requestCheckLocked(id string) {
	if m.checking[id] {
		return
	}
	exists := false
	for _, n := range m.data.Nodes {
		if n.ID == id {
			exists = true
			break
		}
	}
	if !exists {
		return
	}
	now := time.Now()
	if last, ok := m.lastCheckReq[id]; ok && now.Sub(last) < 10*time.Second {
		return
	}
	m.lastCheckReq[id] = now
	m.requested[id] = true
	m.signal()
}

func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	for _, tr := range m.transports {
		tr.CloseIdleConnections()
	}
	for id, t := range m.warps {
		t.close()
		delete(m.warps, id)
	}
}
