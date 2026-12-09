package proxypool

// ssrf.go 订阅拉取的出站守卫。
//
// 为什么需要：订阅 URL 是用户填的一个地址，面板进程去 GET 它，就是一个 SSRF 面。
// 攻击面不止「内网探测」——云服务器的元数据端点（169.254.169.254 / 100.100.100.200）
// 能直接吐出临时凭据，本地服务（127.0.0.1:6379）能被当成协议探针。
//
// 与 internal/server/media_fetch.go / watermark.go 同一套收口思路（主机白名单 +
// 不跟随重定向），但这里多了两件它们不需要的事：
//
//  1. **拨号层校验**。只在 validateURL 阶段校验主机挡不住 DNS rebinding：
//     域名第一次解析到公网 IP 通过校验，第二次解析到 127.0.0.1 —— 必须在校验完
//     之后再按**校验过的那个 IP** 拨号，中间不留第二次解析的机会。
//  2. **两种模式**。strict 要求运维显式列允许的主机（默认）；lenient 只拦内网/
//     元数据地址，开箱即用。
//
// 两种模式共同遵守：只允许 http/https、拒绝 userinfo 与 fragment、不跟随重定向
// （跟一跳就能绕过白名单与 IP 校验）、有字节上限与超时、错误文本不含 URL。

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

// SSRFMode 订阅拉取的出站校验模式。
const (
	// SSRFModeStrict 只允许 SSRFPolicy.AllowHosts 里的主机（默认）。
	// 注意：strict 不拦私网 IP——允许的主机是运维显式担保的，这样局域网里
	// 自建的 subconverter（192.168.1.10:25500）才可用。元数据地址仍然拦。
	SSRFModeStrict = "strict"
	// SSRFModeLenient 不要求主机白名单，但仍拦全部内网 / 元数据地址。
	SSRFModeLenient = "lenient"
)

// SSRFPolicy 一次订阅拉取要遵守的出站规则。
type SSRFPolicy struct {
	Mode       string
	AllowHosts []string
	// allowLoopback 仅供包内测试：httptest 只能听 127.0.0.1。不从配置读取。
	allowLoopback bool
}

// blockedPrefixes 除标准库的 IsPrivate/IsLoopback 等之外还要额外拒绝的网段。
//
// netip.Addr.IsPrivate() 只覆盖 RFC1918 + fc00::/7，**不含 CGNAT**——而阿里云的
// 元数据地址 100.100.100.200 正好落在 100.64.0.0/10 里，只靠 IsPrivate 会漏。
var blockedPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),     // IsUnspecified 只覆盖 0.0.0.0 本身
	netip.MustParsePrefix("100.64.0.0/10"), // CGNAT（含阿里云元数据）
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

// metadataAddrs 云厂商元数据端点。**两种模式都拒**：它不是任何人的订阅源。
var metadataAddrs = []netip.Addr{
	netip.MustParseAddr("169.254.169.254"), // AWS / GCP / Azure / 腾讯云
	netip.MustParseAddr("100.100.100.200"), // 阿里云（在 CGNAT 段）
	netip.MustParseAddr("fd00:ec2::254"),   // AWS IPv6
}

// isMetadataAddr 报告 addr 是否云元数据端点。
func isMetadataAddr(addr netip.Addr) bool {
	for _, m := range metadataAddrs {
		if addr == m {
			return true
		}
	}
	return false
}

// ipForbidden 报告该 IP 是否禁止作为订阅源（lenient 模式的完整判据）。
//
// strict 模式只用 isMetadataAddr，因为允许列表里的主机是运维显式担保的。
func ipForbidden(ip netip.Addr) bool {
	// ::ffff:127.0.0.1 → 127.0.0.1（经典绕过：不 Unmap 会当成「公网 IPv6」）。
	ip = ip.Unmap()
	if !ip.IsValid() {
		return true
	}
	if isMetadataAddr(ip) {
		return true
	}
	switch {
	case ip.IsLoopback(), ip.IsPrivate(), ip.IsLinkLocalUnicast(),
		ip.IsLinkLocalMulticast(), ip.IsInterfaceLocalMulticast(),
		ip.IsMulticast(), ip.IsUnspecified():
		return true
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// hostAllowed strict 模式的主机匹配：精确命中，或命中 ".suffix" 形态的后缀。
// 与 watermarkHostAllowed（internal/server/watermark.go:304）同一套匹配写法。
func hostAllowed(host string, allow []string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	for _, entry := range allow {
		e := strings.ToLower(strings.TrimSpace(entry))
		if e == "" {
			continue
		}
		if host == strings.TrimPrefix(e, ".") || strings.HasSuffix(host, e) {
			return true
		}
	}
	return false
}

// validateURL 校验订阅地址本身（不含 DNS 解析）。
func (p SSRFPolicy) validateURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil {
		return nil, errors.New("订阅地址无法解析")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, errors.New("订阅地址必须是 http(s)")
	}
	if u.User != nil {
		return nil, errors.New("订阅地址不能带用户名/密码（凭据请放在路径或查询里）")
	}
	if u.Fragment != "" {
		return nil, errors.New("订阅地址不能带 #fragment")
	}
	if u.Hostname() == "" {
		return nil, errors.New("订阅地址缺少主机名")
	}
	if p.Mode == SSRFModeStrict && !hostAllowed(u.Hostname(), p.AllowHosts) {
		return nil, fmt.Errorf("主机 %s 不在允许列表里（strict 模式需先在配置页 subscriptions.ssrf_allow_hosts 里加上它）", u.Hostname())
	}
	return u, nil
}

// resolveAndValidate 解析主机并逐个校验返回的地址，返回可拨号的 IP 列表。
//
// 返回的列表就是**唯一**可用的拨号目标：调用方必须按它拨号，不能再解析一次。
func (p SSRFPolicy) resolveAndValidate(ctx context.Context, host string) ([]netip.Addr, error) {
	// 主机本身就是 IP 字面量时不需要解析（也避免被解析器改写）。
	if ip, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		if err := p.checkAddr(ip); err != nil {
			return nil, err
		}
		return []netip.Addr{ip}, nil
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("解析 %s 失败", host)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("%s 没有解析到任何地址", host)
	}
	out := make([]netip.Addr, 0, len(ips))
	for _, ip := range ips {
		if err := p.checkAddr(ip); err != nil {
			return nil, err
		}
		out = append(out, ip.Unmap())
	}
	return out, nil
}

// checkAddr 单地址校验（按模式分流）。
func (p SSRFPolicy) checkAddr(ip netip.Addr) error {
	ip = ip.Unmap()
	if p.allowLoopback && ip.IsLoopback() {
		return nil
	}
	if p.Mode == SSRFModeStrict {
		if isMetadataAddr(ip) {
			return fmt.Errorf("拒绝访问云元数据地址 %s", ip)
		}
		return nil
	}
	if ipForbidden(ip) {
		return fmt.Errorf("拒绝访问内网/保留地址 %s", ip)
	}
	return nil
}

// guardedClient 构造订阅拉取专用客户端。
//
// 关键在 DialContext：**重新解析并校验，然后按校验过的 IP 字面量拨号**。
// 这是 DNS rebinding 的唯一可靠防线——只校验 URL 里的主机名挡不住第二次解析。
// TLS 的 SNI 与证书校验仍按请求 URL 的主机名走（由 http.Transport 负责），
// 所以按 IP 拨号不会破坏证书验证。
func (p SSRFPolicy) guardedClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, errors.New("订阅地址端口无效")
			}
			ips, err := p.resolveAndValidate(ctx, host)
			if err != nil {
				return nil, err
			}
			var lastErr error
			for _, ip := range ips {
				c, derr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if derr == nil {
					return c, nil
				}
				lastErr = derr
			}
			if lastErr == nil {
				lastErr = errors.New("没有可拨号的地址")
			}
			return nil, lastErr
		},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
		DisableKeepAlives:     true,
	}
	return &http.Client{
		Transport: tr,
		Timeout:   timeout,
		// 不跟随重定向：跟一跳就能把请求带去任意地址，白名单与 IP 校验全部作废。
		// 与 media_fetch.go / watermark.go 同款。
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// maskSubURL 面板展示用的脱敏订阅地址：只留 scheme://host/首段，其余遮掉。
//
// 订阅 URL 里通常带 token，面板要能认出「是哪条订阅」，但不能把 token 回显出来。
// 解析失败返回空串（宁可不显示，也不泄露原文）。
func maskSubURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u == nil || u.Host == "" {
		return ""
	}
	first := ""
	if p := strings.Trim(u.Path, "/"); p != "" {
		first = strings.SplitN(p, "/", 2)[0]
		if len(first) > 24 {
			first = first[:24]
		}
	}
	if first == "" {
		return u.Scheme + "://" + u.Host + "/***"
	}
	return u.Scheme + "://" + u.Host + "/" + first + "/***"
}
