// device_token.go X-Device-Token 外部来源读取与内存推送（不内置、不伪造官方 Turing SDK）。
//
// 令牌由外部供给器（官方桌面端自带的 native/turing-sdk + Node / Wine）或用面板 API
// 推送。解析优先级（高 → 低，同社区口径）：
//  1. 按号内存推送（PUT /panel/api/accounts/{uid}/device_token）
//  2. upstream.device_token_file：目录模式按 <dir>/<uid>.txt → <dir>/<uid>（缺号严格
//     不回退）；单文件模式非空即用；登录发起（uid 空）目录模式查 default.txt
//  3. 全局内存推送（PUT /panel/api/device_token）
//  4. 账号凭证 device_token
//  5. upstream.device_token 静态全局兜底（按号推送生效且无全局推送时，已知 uid 不回退）
//
// 国际版（realm=global）默认不发该头（避免多号共用同一设备令牌被关联），
// upstream.device_token_intl=true 才发。product=cli 身份本仓未建模，不在此处理。
package upstream

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/auth"
)

var (
	errDeviceTokenTooLarge = errors.New("device token too large (exceeds device_token_max_len)")
	errDeviceTokenInvalid  = errors.New("device token must be single-line visible ASCII")
	// deviceTokenSecretRe 匹配 v3:/v4: 开头的完整令牌串（供票子进程报错文本可能把令牌原文夹带在 stderr 里）。
	deviceTokenSecretRe = regexp.MustCompile(`v\d+:[A-Za-z0-9+/=._-]{16,}`)
)

// redactDeviceTokenSecret 把错误文本里夹带的完整令牌替换为 <redacted>，防泄漏进日志与面板 lastErr。
func redactDeviceTokenSecret(s string) string {
	return deviceTokenSecretRe.ReplaceAllString(s, "<redacted>")
}

// deviceTokenFileTTL 外部文件热读缓存：社区口径 5 秒（供给器 3–4 分钟刷新一次）。
const deviceTokenFileTTL = 5 * time.Second

// DefaultDeviceTokenMaxLen 默认令牌最大字节数：128 KiB（131072）。
// 对齐 hub v2.9.2（PR #268，实测官方 5.13.2 Windows 完整 v3 令牌 28–38 KB，留足膨胀余量）；
// 可由 upstream.device_token_max_len / WB2A_DEVICE_TOKEN_MAX_LEN 覆盖，保存即热生效。
// DeviceTokenMaxLen 保留为默认上限常量别名（命令行登录工具等独立进程只按默认上限校验）。
const (
	DefaultDeviceTokenMaxLen = 128 * 1024
	DeviceTokenMaxLen        = DefaultDeviceTokenMaxLen
)

const (
	// minDeviceTokenMaxLen 下限 1 KiB，防误配成极小值把正常令牌全拒掉。
	minDeviceTokenMaxLen = 1024
	// maxDeviceTokenMaxLen 上限 1 MiB（仅校验门槛、不预分配内存，封顶只防手滑配成 GB 级）。
	maxDeviceTokenMaxLen = 1024 * 1024
)

// DeviceTokenMaxLenValue 返回当前客户端生效的令牌字节上限（0 或越界值 → DefaultDeviceTokenMaxLen）。
func (c *Client) DeviceTokenMaxLenValue() int {
	if c == nil {
		return DefaultDeviceTokenMaxLen
	}
	c.dtCfgMu.RLock()
	n := c.deviceTokenMaxLen
	c.dtCfgMu.RUnlock()
	return normalizeDeviceTokenMaxLen(n)
}

// SetDeviceTokenMaxLen 运行时覆盖令牌长度上限（启动装配 + saveConfig 热生效）。
// n <= 0 恢复默认 DefaultDeviceTokenMaxLen；越界值夹紧到 [1KiB, 1MiB]。不碰包级全局变量，无 -race 风险。
func (c *Client) SetDeviceTokenMaxLen(n int) {
	if c == nil {
		return
	}
	c.dtCfgMu.Lock()
	c.deviceTokenMaxLen = normalizeDeviceTokenMaxLen(n)
	c.dtCfgMu.Unlock()
}

// DeviceTokenMaxAgeValue 当前生效的令牌超龄上限（<=0 表示关闭超龄硬作废，默认关闭）。
func (c *Client) DeviceTokenMaxAgeValue() time.Duration {
	if c == nil {
		return 0
	}
	c.dtCfgMu.RLock()
	d := c.deviceTokenMaxAge
	c.dtCfgMu.RUnlock()
	if d < 0 {
		return 0
	}
	return d
}

// SetDeviceTokenMaxAge 运行时热设令牌超龄上限（启动装配 + saveConfig 调用；0 = 关闭）。
func (c *Client) SetDeviceTokenMaxAge(d time.Duration) {
	if c == nil {
		return
	}
	if d < 0 {
		d = 0
	}
	c.dtCfgMu.Lock()
	c.deviceTokenMaxAge = d
	c.dtCfgMu.Unlock()
}

// v3 令牌外层明文结构（社区拆解 + 官方令牌签发样本核对，格式规范非代码复制）：
//
//	形如 "v3:<base64 首段>[#...]"，取首个 '#' 之前的部分按标准 base64 解码：
//	- 首字节 0x00（在线签发）：第 1..8 字节为大端 uint64 Unix 毫秒签发时刻（issuedAt）；
//	- 首字节 0x01（离线降级载荷）：解码总长 >= 273（1 模式字节 + 256 RSA 密文块 + 16 载荷）视为离线降级票。
//
// 时间戳区间限定在 [2020-01-01, 2100-01-01)：防测试串/脏数据解出小正整数（如 1970 年）被误判超龄永停。
const (
	v3MinValidTimestampMs int64 = 1577836800000 // 2020-01-01 00:00:00 UTC
	v3MaxValidTimestampMs int64 = 4102444800000 // 2100-01-01 00:00:00 UTC
	v3DowngradedMinRawLen       = 273
)

// ParseDeviceTokenHeader 解析 v3 令牌首段的签发时刻与离线降级标志；解析不出时返回零值/false。
func ParseDeviceTokenHeader(tok string) (issuedAt time.Time, downgraded bool) {
	if !strings.HasPrefix(tok, "v3:") {
		return time.Time{}, false
	}
	seg, _, _ := strings.Cut(tok[3:], "#")
	if len(seg) < 12 {
		return time.Time{}, false
	}
	raw, err := base64.StdEncoding.DecodeString(seg)
	if err != nil || len(raw) < 9 {
		return time.Time{}, false
	}
	switch raw[0] {
	case 0x00:
		ms := int64(binary.BigEndian.Uint64(raw[1:9]))
		if ms < v3MinValidTimestampMs || ms >= v3MaxValidTimestampMs {
			return time.Time{}, false
		}
		return time.UnixMilli(ms), false
	case 0x01:
		return time.Time{}, len(raw) >= v3DowngradedMinRawLen
	}
	return time.Time{}, false
}

// deviceTokenExpired 判断令牌在给定 maxAge 下是否已超龄（maxAge<=0 恒 false）。
// 优先用 v3 内嵌签发时刻 issuedAt（防外部供给器刚刷新文件却写入几分钟前的缓存旧票导致「续命」）；
// 离线降级票在开启超龄检查时一律判不合格（宁缺毋滥）；无内嵌时刻的退回来源更新时间 updated。
func deviceTokenExpired(tok string, updated time.Time, maxAge time.Duration, now time.Time) bool {
	if maxAge <= 0 || tok == "" {
		return false
	}
	issued, downgraded := ParseDeviceTokenHeader(tok)
	if downgraded {
		return true
	}
	if !issued.IsZero() {
		return now.Sub(issued) > maxAge
	}
	if !updated.IsZero() {
		return now.Sub(updated) > maxAge
	}
	return false
}

// ParseDeviceTokenContent 解析文件/文本里的令牌内容：支持纯文本或 {"token":"v3:..."} JSON 包装
// （外部供给器常落盘 JSON；纯文本文件只是碰巧以 '{' 开头但 JSON 非法或 token 为空时必须报错，
// 绝不能把 JSON 原文当 X-Device-Token 发出去——紧凑 {"foo":"bar"} 全是可见 ASCII 能过 ValidDeviceToken）。
func ParseDeviceTokenContent(raw string, maxLen int) (string, error) {
	tok := strings.TrimSpace(raw)
	if strings.HasPrefix(tok, "{") {
		var obj struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal([]byte(tok), &obj); err != nil || strings.TrimSpace(obj.Token) == "" {
			return "", errDeviceTokenInvalid
		}
		tok = strings.TrimSpace(obj.Token)
	}
	maxLen = normalizeDeviceTokenMaxLen(maxLen)
	if len(tok) > maxLen {
		return "", errDeviceTokenTooLarge
	}
	if !ValidDeviceToken(tok) {
		return "", errDeviceTokenInvalid
	}
	return tok, nil
}

func normalizeDeviceTokenMaxLen(n int) int {
	if n <= 0 {
		return DefaultDeviceTokenMaxLen
	}
	if n < minDeviceTokenMaxLen {
		return minDeviceTokenMaxLen
	}
	if n > maxDeviceTokenMaxLen {
		return maxDeviceTokenMaxLen
	}
	return n
}

const (
	deviceTokenStaleAfter    = 5 * time.Minute
	deviceTokenMaxPushTTL    = 24 * time.Hour
	deviceTokenMaxPushedUIDs = 2048
)

// dtFileEntry 单个文件路径的读取缓存。
type dtFileEntry struct {
	token  string
	mtime  time.Time
	readAt time.Time
}

var dtFileCache = struct {
	mu      sync.Mutex
	entries map[string]dtFileEntry
}{entries: map[string]dtFileEntry{}}

// readDeviceTokenFile 读取并缓存 device token 文件；5 秒内复用上次结果。
// 缓存键带 maxLen：上限热改后立即换槽重读，不复用旧上限下的结果。
// 返回空串表示无可用 token（读失败 / 过长 / 非可见 ASCII / 空白）。
func readDeviceTokenFileMeta(path string, maxLen int) (string, time.Time) {
	if path == "" {
		return "", time.Time{}
	}
	now := time.Now()
	key := path + "\x00" + strconv.Itoa(maxLen)
	dtFileCache.mu.Lock()
	defer dtFileCache.mu.Unlock()
	if e, ok := dtFileCache.entries[key]; ok && now.Sub(e.readAt) < deviceTokenFileTTL {
		return e.token, e.mtime
	}
	tok, err := readTrimmedFile(path, maxLen)
	mtime := time.Time{}
	if err != nil {
		tok = ""
	} else if fi, serr := os.Stat(path); serr == nil {
		mtime = fi.ModTime()
	}
	dtFileCache.entries[key] = dtFileEntry{token: tok, mtime: mtime, readAt: now}
	return tok, mtime
}

func readDeviceTokenFile(path string, maxLen int) string {
	tok, _ := readDeviceTokenFileMeta(path, maxLen)
	return tok
}

// invalidateDeviceTokenFileCache 立即失效全部文件读取缓存（手动刷新 / 配置变更）。
func invalidateDeviceTokenFileCache() {
	dtFileCache.mu.Lock()
	dtFileCache.entries = map[string]dtFileEntry{}
	dtFileCache.mu.Unlock()
}

// sanitizeDeviceTokenUID 校验账号 UID 可安全拼进按号目录文件名：1..128 位 [A-Za-z0-9_-]。
func sanitizeDeviceTokenUID(uid string) string {
	if uid == "" || len(uid) > 128 {
		return ""
	}
	for i := 0; i < len(uid); i++ {
		c := uid[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return ""
	}
	return uid
}

// ValidDeviceToken 校验设备令牌可作为 HTTP 头值：仅可见 ASCII、无控制字符/空白/换行。
func ValidDeviceToken(tok string) bool {
	if tok == "" {
		return false
	}
	for i := 0; i < len(tok); i++ {
		if tok[i] < 0x21 || tok[i] > 0x7e {
			return false
		}
	}
	return true
}

// cleanDeviceTokenMax 按指定字节上限归一化并校验令牌（trim 首尾空白后判长度与可见 ASCII）。
func cleanDeviceTokenMax(raw string, maxLen int) (string, error) {
	tok := strings.TrimSpace(raw)
	if len(tok) > normalizeDeviceTokenMaxLen(maxLen) {
		return "", errDeviceTokenTooLarge
	}
	if !ValidDeviceToken(tok) {
		return "", errDeviceTokenInvalid
	}
	return tok, nil
}

// readTrimmedFile 读文件并 trim 首尾空白，超过 maxLen 或含非法字符返回错误。
func readTrimmedFile(path string, maxLen int) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", errors.New("device token path is a directory")
	}
	// 留 512B 余量给 JSON {"token":"..."} 包装、缩进换行与尾部空白；解析出纯 token 后再严格按 maxLen 判上限。
	if info.Size() > int64(maxLen)+512 {
		return "", errDeviceTokenTooLarge
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return ParseDeviceTokenContent(string(raw), maxLen)
}

// readDeviceTokenSource 解析 upstream.device_token_file：
//   - 目录：uid 非空只查 <dir>/<uid>.txt → <dir>/<uid>，缺文件返回空（严格不回退）；
//     uid 为空（登录发起）查 default.txt；
//   - 普通文件：直接热读。
//
// isDir 让调用方区分「目录模式缺号」与「未配置文件」。
func readDeviceTokenSourceMeta(path, uid string, maxLen int) (tok string, mtime time.Time, isDir bool) {
	info, err := os.Stat(path)
	if err != nil {
		return "", time.Time{}, false
	}
	if !info.IsDir() {
		t, mt := readDeviceTokenFileMeta(path, maxLen)
		return t, mt, false
	}
	name := "default"
	if uid != "" {
		name = sanitizeDeviceTokenUID(uid)
		if name == "" {
			return "", time.Time{}, true
		}
	}
	for _, cand := range []string{filepath.Join(path, name+".txt"), filepath.Join(path, name)} {
		if fi, err := os.Stat(cand); err == nil && !fi.IsDir() {
			t, mt := readDeviceTokenFileMeta(cand, maxLen)
			if mt.IsZero() {
				mt = fi.ModTime()
			}
			return t, mt, true
		}
	}
	return "", time.Time{}, true
}

func readDeviceTokenSource(path, uid string, maxLen int) (tok string, isDir bool) {
	t, _, d := readDeviceTokenSourceMeta(path, uid, maxLen)
	return t, d
}

// pushedDeviceToken 一条内存推送令牌（仅驻留进程内存，绝不落盘）。
type pushedDeviceToken struct {
	token     string
	updatedAt time.Time
	expiresAt time.Time // 零值 = 不设硬过期
	auto      bool      // 由内置 SDK 供给器生成（仅状态展示用，解析优先级同全局推送）
}

func (p *pushedDeviceToken) expired(now time.Time) bool {
	return p != nil && !p.expiresAt.IsZero() && !now.Before(p.expiresAt)
}

// pushedSnapshot 解析所需的推送态快照（持锁一次取齐）。
type pushedSnapshot struct {
	perUID     string
	perUIDAt   time.Time
	global     string
	globalAt   time.Time
	globalExp  time.Time
	globalSet  bool
	globalAuto bool
	count      int
	perUIDOnly bool // 启用了按号推送且无全局推送
}

// snapshotPushed 加锁读取推送态并顺带清理过期条目。
func (c *Client) snapshotPushed(uid string, now time.Time) pushedSnapshot {
	var s pushedSnapshot
	if c == nil {
		return s
	}
	c.dtPushMu.Lock()
	defer c.dtPushMu.Unlock()
	for k, v := range c.dtPushByUID {
		if v == nil || v.expired(now) {
			delete(c.dtPushByUID, k)
		}
	}
	if c.dtPushGlobal.expired(now) {
		c.dtPushGlobal = nil
	}
	if uid != "" {
		if v := c.dtPushByUID[uid]; v != nil {
			s.perUID = v.token
			s.perUIDAt = v.updatedAt
		}
	}
	if g := c.dtPushGlobal; g != nil {
		s.global = g.token
		s.globalAt = g.updatedAt
		s.globalExp = g.expiresAt
		s.globalSet = true
		s.globalAuto = g.auto
	}
	s.count = len(c.dtPushByUID)
	s.perUIDOnly = s.count > 0 && !s.globalSet
	return s
}

// SetDeviceTokenConfig 原子替换设备令牌配置（启动装配 + 面板配置热生效）。
func (c *Client) SetDeviceTokenConfig(token, file string, intl bool) {
	if c == nil {
		return
	}
	c.dtCfgMu.Lock()
	c.DeviceToken = token
	c.DeviceTokenFile = file
	c.DeviceTokenIntl = intl
	c.dtCfgMu.Unlock()
}

// deviceTokenConfig 读取当前生效的设备令牌配置。
func (c *Client) deviceTokenConfig() (token, file string, intl bool) {
	if c == nil {
		return "", "", false
	}
	c.dtCfgMu.RLock()
	defer c.dtCfgMu.RUnlock()
	return c.DeviceToken, c.DeviceTokenFile, c.DeviceTokenIntl
}

// DeviceTokenIntlEnabled 报告国际版账号是否允许发送 X-Device-Token。
func (c *Client) DeviceTokenIntlEnabled() bool {
	_, _, intl := c.deviceTokenConfig()
	return intl
}

// resolveDeviceToken 解析本次请求的 X-Device-Token 取值；空串 = 不注入该头。
func (c *Client) resolveDeviceToken(a *auth.Auth) string {
	tok, _, _ := c.resolveDeviceTokenDetail(a)
	return tok
}

// resolveDeviceTokenDetail 是 X-Device-Token 优先级判定的唯一实现：同时返回令牌、来源标识与中文原因。
// resolveDeviceToken（出站请求注入）与 ExplainDeviceToken（面板按号诊断）都调它，保证「面板显示与实际发送」严格同源。
// 返回的 token 仅限包内请求路径使用，绝不放进面板响应。
func (c *Client) resolveDeviceTokenDetail(a *auth.Auth) (tok, source, reason string) {
	if c == nil {
		return "", "none", "上游客户端未装配"
	}
	if c.linuxClientFor(a) {
		return "", "linux_platform", "出站客户端平台为 Linux 实验身份（upstream.client_platform=linux）：官方 Linux 客户端无 turing-sdk，不发 X-Device-Token、改发 X-Device-Token-Error"
	}
	// 静态 API Key 账号（ck_/pt_）按密钥自身鉴权，不是桌面 OAuth 设备会话：挂全局/目录设备令牌
	// 只会制造「API Key 身份 + 别人桌面指纹」的关联信号（DingTom e9fd35a 同口径，MIT）。
	if a != nil && a.IsAPIKey() {
		return "", "api_key", "静态 API Key 账号按密钥自身鉴权（非桌面 OAuth 会话），不发送 X-Device-Token"
	}
	cfgTok, cfgFile, intl := c.deviceTokenConfig()
	if a != nil && a.IsGlobal() && !intl {
		return "", "intl_disabled", "国际版（global）默认不发送 X-Device-Token（upstream.device_token_intl=false，防多号共用设备令牌被关联）"
	}
	uid := ""
	if a != nil {
		uid = a.UID
	}
	snap := c.snapshotPushed(uid, time.Now())
	maxAge := c.DeviceTokenMaxAgeValue()
	now := time.Now()
	// finish 统一收敛非空来源的超龄判定（判据同源，供出站与面板诊断共用）：
	// 一旦某优先级来源取到了令牌但超龄，立即返回空且不再往下回落低优先级来源——
	// 否则按号令牌过期后切回全池共用的账号/静态旧令牌，反而制造串用与过期票重放。
	finish := func(t, src, why string, updated time.Time) (string, string, string) {
		if t != "" && maxAge > 0 && deviceTokenExpired(t, updated, maxAge, now) {
			issued, downgraded := ParseDeviceTokenHeader(t)
			detail := "已超过 device_token_max_age 阈值"
			if downgraded {
				detail = "属于离线降级载荷（0x01），device_token_max_age 开启时按宁缺毋滥停发"
			} else if !issued.IsZero() {
				detail = fmt.Sprintf("签发时间 %s 距现在已超过 device_token_max_age", issued.Local().Format("15:04:05"))
			}
			return "", "expired", src + "（" + why + "）：" + detail + "，已停发且不回退更低优先级来源"
		}
		return t, src, why
	}
	// 1) 按号推送
	if snap.perUID != "" {
		return finish(snap.perUID, "push_uid", "命中按号 HTTP 推送的设备令牌（仅内存，不落盘）", snap.perUIDAt)
	}
	// 2) 外部文件 / 按号目录
	if cfgFile != "" {
		if t, mt, isDir := readDeviceTokenSourceMeta(cfgFile, uid, c.DeviceTokenMaxLenValue()); t != "" {
			if isDir {
				return finish(t, "dir_uid", "命中按号目录文件（<dir>/<uid>.txt）", mt)
			}
			return finish(t, "file", "命中全局 device_token_file 单文件", mt)
		} else if isDir && uid != "" {
			return "", "dir_missing_uid", "按号目录模式未找到该账号的有效文件（<dir>/<uid>.txt），严格不回退全局以防串号"
		}
	}
	// 3) 全局推送（含内置供给器）
	if snap.global != "" {
		if snap.globalAuto {
			return finish(snap.global, "push_global", "命中内置 SDK 供给器生成的全局令牌（内存）", snap.globalAt)
		}
		return finish(snap.global, "push_global", "命中全局 HTTP 推送的内存令牌", snap.globalAt)
	}
	// 按号推送生效且无全局推送：已知 uid 不回退静态兜底（防串用）。
	if uid != "" && snap.perUIDOnly {
		return "", "per_uid_only_skip", "存在其它账号的按号推送且无全局推送，本号不回退账号/静态兜底（防串用）"
	}
	// 4) 账号凭证
	if a != nil {
		if at := a.DeviceTokenValue(); at != "" {
			// 凭证里的 device_token 无独立更新时间：静态票没有 v3 签发时刻时不判超龄；
			// 登录落盘的 v3 票带签发时刻，maxAge 开启后能精准识别超龄停发。
			return finish(at, "account", "命中账号凭证文件里保存的 device_token", time.Time{})
		}
	}
	// 5) 配置静态全局
	if cfgTok != "" {
		return finish(cfgTok, "config", "命中全局静态 upstream.device_token 兜底", time.Time{})
	}
	return "", "none", "未配置任何可用设备令牌来源（出站不发送 X-Device-Token）"
}

// LoginDeviceToken 登录链路（auth/state、auth/token）使用的设备令牌。
// 不受 realm 闸门约束（由面板按登录站点决定是否发送）；uid 视为空（目录模式查 default.txt）。
func (c *Client) LoginDeviceToken() string {
	if c == nil {
		return ""
	}
	cfgTok, cfgFile, _ := c.deviceTokenConfig()
	snap := c.snapshotPushed("", time.Now())
	maxAge := c.DeviceTokenMaxAgeValue()
	now := time.Now()
	// 与 resolveDeviceTokenDetail 同一超龄口径：超龄即停发、不回落更低优先级来源。
	ok := func(t string, updated time.Time) bool {
		return t != "" && !deviceTokenExpired(t, updated, maxAge, now)
	}
	if cfgFile != "" {
		if t, mt, isDir := readDeviceTokenSourceMeta(cfgFile, "", c.DeviceTokenMaxLenValue()); isDir {
			if ok(t, mt) {
				return t
			}
			// 目录模式存在或按号规则：超龄停发；缺文件时与 resolveDeviceTokenDetail 一致回落全局推送/静态。
			if t != "" {
				return ""
			}
		} else if ok(t, mt) {
			return t
		}
	}
	if ok(snap.global, snap.globalAt) {
		return snap.global
	}
	if snap.global != "" && maxAge > 0 {
		return "" // 全局推送超龄：不回落账号/静态兜底
	}
	if ok(cfgTok, time.Time{}) {
		return cfgTok
	}
	return ""
}

// SetPushedDeviceToken 写入一条内存推送令牌（uid 空 = 全局）。ttl=0 不设硬过期。
func (c *Client) SetPushedDeviceToken(uid, token string, ttl time.Duration) (DeviceTokenStatus, error) {
	if err := c.putPushedDeviceToken(uid, token, ttl, false); err != nil {
		var zero DeviceTokenStatus
		return zero, err
	}
	return c.DeviceTokenStatus(), nil
}

// putPushedDeviceToken 校验并写入内存推送令牌；auto 只标记来源（内置 SDK 供给器）。
func (c *Client) putPushedDeviceToken(uid, token string, ttl time.Duration, auto bool) error {
	if c == nil {
		return errors.New("upstream client unavailable")
	}
	tok, err := cleanDeviceTokenMax(token, c.DeviceTokenMaxLenValue())
	if err != nil {
		return err
	}
	if uid != "" && sanitizeDeviceTokenUID(uid) == "" {
		return errors.New("invalid uid")
	}
	if ttl < 0 || ttl > deviceTokenMaxPushTTL {
		return errors.New("ttl_seconds out of range (0..86400)")
	}
	now := time.Now()
	var exp time.Time
	if ttl > 0 {
		exp = now.Add(ttl)
	}
	entry := &pushedDeviceToken{token: tok, updatedAt: now, expiresAt: exp, auto: auto}
	c.dtPushMu.Lock()
	defer c.dtPushMu.Unlock()
	if uid == "" {
		c.dtPushGlobal = entry
		return nil
	}
	if c.dtPushByUID == nil {
		c.dtPushByUID = map[string]*pushedDeviceToken{}
	}
	if _, exists := c.dtPushByUID[uid]; !exists && len(c.dtPushByUID) >= deviceTokenMaxPushedUIDs {
		return errors.New("too many pushed accounts (max 2048)")
	}
	c.dtPushByUID[uid] = entry
	return nil
}

// ClearPushedDeviceToken 清除一条推送令牌（uid 空 = 全局）。
func (c *Client) ClearPushedDeviceToken(uid string) {
	if c == nil {
		return
	}
	c.dtPushMu.Lock()
	if uid == "" {
		c.dtPushGlobal = nil
	} else {
		delete(c.dtPushByUID, uid)
	}
	c.dtPushMu.Unlock()
}

// ClearAllPushedDeviceTokens 清除全部内存推送令牌（全局 + 按号）。
func (c *Client) ClearAllPushedDeviceTokens() {
	if c == nil {
		return
	}
	c.dtPushMu.Lock()
	c.dtPushGlobal = nil
	c.dtPushByUID = nil
	c.dtPushMu.Unlock()
}

// InvalidateDeviceTokenCaches 立即清空文件读取缓存并淘汰过期推送条目。
func (c *Client) InvalidateDeviceTokenCaches() {
	invalidateDeviceTokenFileCache()
	if c == nil {
		return
	}
	c.snapshotPushed("", time.Now())
}

// DeviceTokenStatus 设备令牌脱敏状态（绝不返回完整令牌正文）。
type DeviceTokenStatus struct {
	Mode           string `json:"mode"`   // push_global / push_per_account / dir / file / config / none
	Source         string `json:"source"` // push / file / config / none
	Ready          bool   `json:"ready"`
	Stale          bool   `json:"stale"`
	TokenPrefix    string `json:"token_prefix,omitempty"`
	TokenLen       int    `json:"token_len"`
	UpdatedAt      string `json:"updated_at,omitempty"`
	ExpiresAt      string `json:"expires_at,omitempty"`
	PushedAccounts int    `json:"pushed_accounts"`
	// Auto 内置 SDK 供给器状态（仅配置了 upstream.device_token_sdk_dir 时出现）。
	Auto *DeviceTokenAutoStatus `json:"auto,omitempty"`
}

// maskDeviceToken 只保留前 4 个字符（短令牌直接省略）。
func maskDeviceToken(tok string) string {
	if tok == "" {
		return ""
	}
	if len(tok) <= 4 {
		return "…"
	}
	return tok[:4] + "…"
}

// DeviceTokenStatus 返回当前显式配置来源（全局视角，不含按号推送的令牌正文）的脱敏状态。
func (c *Client) DeviceTokenStatus() DeviceTokenStatus {
	var st DeviceTokenStatus
	if c == nil {
		return st
	}
	now := time.Now()
	cfgTok, cfgFile, _ := c.deviceTokenConfig()
	snap := c.snapshotPushed("", now)
	st.PushedAccounts = snap.count
	var tok string
	var at time.Time
	var exp time.Time
	switch {
	case snap.globalSet:
		st.Mode, st.Source, st.Ready = "push_global", "push", true
		if snap.globalAuto {
			st.Mode, st.Source = "auto", "auto"
		}
		tok, at, exp = snap.global, snap.globalAt, snap.globalExp
	case snap.count > 0:
		st.Mode, st.Source, st.Ready = "push_per_account", "push", true
	case cfgFile != "":
		info, err := os.Stat(cfgFile)
		maxLen := c.DeviceTokenMaxLenValue()
		switch {
		case err == nil && info.IsDir():
			st.Mode, st.Source = "dir", "file"
			at = info.ModTime()
			if t, _ := readDeviceTokenSource(cfgFile, "", maxLen); t != "" {
				st.Ready, tok = true, t
			} else if entries, derr := os.ReadDir(cfgFile); derr == nil {
				for _, e := range entries {
					if !e.IsDir() && isDeviceTokenFilename(e.Name()) {
						st.Ready = true
						if fi, ferr := e.Info(); ferr == nil && fi.ModTime().After(at) {
							at = fi.ModTime()
						}
					}
				}
			}
		case err == nil:
			st.Mode, st.Source = "file", "file"
			at = info.ModTime()
			if t := readDeviceTokenFile(cfgFile, maxLen); t != "" {
				st.Ready, tok = true, t
			}
		default:
			st.Mode, st.Source = "file", "none"
		}
	case cfgTok != "":
		st.Mode, st.Source, st.Ready, tok = "config", "config", true, cfgTok
	default:
		st.Mode, st.Source = "none", "none"
	}
	if tok != "" {
		st.TokenPrefix = maskDeviceToken(tok)
		st.TokenLen = len(tok)
	}
	if (st.Source == "push" || st.Source == "auto" || st.Source == "file") && !at.IsZero() && now.Sub(at) > deviceTokenStaleAfter {
		st.Stale = true
	}
	if !at.IsZero() {
		st.UpdatedAt = at.UTC().Format(time.RFC3339)
	}
	if !exp.IsZero() {
		st.ExpiresAt = exp.UTC().Format(time.RFC3339)
	}
	st.Auto = c.deviceTokenAutoStatus()
	return st
}

// isDeviceTokenFilename 按号目录里的有效令牌文件名（过滤临时文件 / README / default.txt）。
func isDeviceTokenFilename(name string) bool {
	if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".tmp") || name == "README" || name == "README.md" {
		return false
	}
	base := strings.TrimSuffix(name, ".txt")
	if base == "default" {
		return false
	}
	return sanitizeDeviceTokenUID(base) != ""
}

// DeviceTokenAccountInfo 面板按号诊断用的脱敏设备令牌信息（只含前 4 字符前缀与长度，绝不包含完整令牌）。
type DeviceTokenAccountInfo struct {
	UID         string `json:"uid"`
	Realm       string `json:"realm"`
	Ready       bool   `json:"ready"`   // 本次若立即发请求是否会带 X-Device-Token（严格按当前解析结果）
	Allowed     bool   `json:"allowed"` // 当前平台与域配置是否允许发送（GL 未开 device_token_intl、或 CN 处于 linux_platform 实验身份时为 false）
	Source      string `json:"source"`
	TokenPrefix string `json:"token_prefix,omitempty"`
	TokenLen    int    `json:"token_len"`
	Reason      string `json:"reason"`
	// IssuedAt / Downgraded / Expired 帮助面板定位「令牌超龄或离线降级」而非来源缺失。
	IssuedAt   string `json:"issued_at,omitempty"`
	Downgraded bool   `json:"downgraded,omitempty"`
	Expired    bool   `json:"expired,omitempty"`
}

// ExplainDeviceToken 用与出站请求完全相同的 resolveDeviceTokenDetail 解释某账号的令牌来源与原因。
func (c *Client) ExplainDeviceToken(a *auth.Auth) DeviceTokenAccountInfo {
	tok, source, reason := c.resolveDeviceTokenDetail(a)
	info := DeviceTokenAccountInfo{
		Source:  source,
		Reason:  reason,
		Ready:   tok != "",
		Allowed: source != "intl_disabled" && source != "linux_platform" && source != "api_key",
	}
	if a != nil {
		info.UID = a.UID
		info.Realm = a.Realm()
	}
	if tok != "" {
		info.TokenLen = len(tok)
		info.TokenPrefix = maskDeviceToken(tok)
		issued, downgraded := ParseDeviceTokenHeader(tok)
		if !issued.IsZero() {
			info.IssuedAt = issued.UTC().Format(time.RFC3339)
		}
		info.Downgraded = downgraded
	}
	info.Expired = source == "expired"
	return info
}
