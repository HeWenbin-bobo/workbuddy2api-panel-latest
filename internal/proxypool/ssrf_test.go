package proxypool

// ssrf_test.go 订阅拉取的出站守卫：IP 分类、strict 白名单、拨号层 rebinding 防线、
// 不跟随重定向、字节上限、错误文本不含 token。

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestIPForbidden(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "::1", "10.0.0.1", "172.16.0.1", "192.168.1.1",
		"169.254.169.254", // 云元数据
		"fd00::1", "fe80::1",
		"100.100.100.200", // 阿里云元数据（在 CGNAT 段）
		"0.0.0.0",
		"::ffff:10.0.0.1", // IPv4-mapped 绕过
		"198.18.0.1", "240.0.0.1", "255.255.255.255",
		"100.64.0.1", // CGNAT
	}
	for _, s := range blocked {
		ip, err := netip.ParseAddr(s)
		if err != nil {
			t.Fatalf("parse %s: %v", s, err)
		}
		if !ipForbidden(ip) {
			t.Errorf("ipForbidden(%s) = false, want true（应拒绝）", s)
		}
	}
	allowed := []string{"1.1.1.1", "2001:4860::8888", "8.8.8.8"}
	for _, s := range allowed {
		ip, _ := netip.ParseAddr(s)
		if ipForbidden(ip) {
			t.Errorf("ipForbidden(%s) = true, want false（公网应放行）", s)
		}
	}
}

func TestSSRFStrictAllowlist(t *testing.T) {
	p := SSRFPolicy{Mode: SSRFModeStrict, AllowHosts: []string{"air.example.com", ".cdn.example.net"}}
	if _, err := p.validateURL("https://air.example.com/sub?token=x"); err != nil {
		t.Errorf("白名单主机应通过: %v", err)
	}
	if _, err := p.validateURL("https://x.cdn.example.net/sub"); err != nil {
		t.Errorf(".suffix 应匹配子域: %v", err)
	}
	if _, err := p.validateURL("https://evil.example.org/sub"); err == nil {
		t.Error("白名单外主机应被拒")
	}
	// strict 不拦私网 IP（允许的主机是运维显式担保的，局域网 subconverter 要能用），
	// 但元数据地址仍拦。
	if err := p.checkAddr(netip.MustParseAddr("192.168.1.10")); err != nil {
		t.Errorf("strict 模式应放行私网 IP: %v", err)
	}
	if err := p.checkAddr(netip.MustParseAddr("169.254.169.254")); err == nil {
		t.Error("strict 模式仍应拒绝元数据地址")
	}
}

func TestSSRFRejectsBadURLs(t *testing.T) {
	p := SSRFPolicy{Mode: SSRFModeLenient}
	for _, raw := range []string{
		"ftp://example.com/x",
		"https://user:pass@example.com/x",
		"https://example.com/x#frag",
		"not a url",
	} {
		if _, err := p.validateURL(raw); err == nil {
			t.Errorf("validateURL(%q) 应报错", raw)
		}
	}
}

// TestSSRFDialGuard 拨号层守卫：即便 URL 预检被绕过（这里直接构造 client 拨
// 127.0.0.1），DialContext 也必须拒绝——这是 DNS rebinding 的唯一可靠防线。
func TestSSRFDialGuard(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("should not reach"))
	}))
	defer srv.Close()

	p := SSRFPolicy{Mode: SSRFModeLenient} // 注意：没有 allowLoopback
	client := p.guardedClient(3 * time.Second)
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	if _, err := client.Do(req); err == nil {
		t.Fatal("拨号层应拒绝 127.0.0.1（lenient 模式）")
	}
}

// TestSubscriptionFetchNoRedirect 302 一律判失败，且目标服务器**零请求**。
func TestSubscriptionFetchNoRedirect(t *testing.T) {
	var hits int
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write([]byte("leaked"))
	}))
	defer target.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirector.Close()

	p := SSRFPolicy{Mode: SSRFModeLenient, allowLoopback: true}
	if _, err := fetchSubscription(context.Background(), p, redirector.URL); err == nil {
		t.Fatal("302 应判失败")
	}
	if hits != 0 {
		t.Fatalf("重定向目标被请求了 %d 次，应为 0", hits)
	}
}

func TestSubscriptionFetchSizeCap(t *testing.T) {
	big := strings.Repeat("a", int(subscriptionMaxBytes)+10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(big))
	}))
	defer srv.Close()

	p := SSRFPolicy{Mode: SSRFModeLenient, allowLoopback: true}
	_, err := fetchSubscription(context.Background(), p, srv.URL)
	if err == nil || !strings.Contains(err.Error(), "上限") {
		t.Fatalf("超限应报错，得到 %v", err)
	}
}

// TestSubscriptionFetchErrorOmitsToken 拉取失败的错误文本里不许出现订阅 URL。
func TestSubscriptionFetchErrorOmitsToken(t *testing.T) {
	// 关掉的端口：连接必然失败。
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()

	p := SSRFPolicy{Mode: SSRFModeLenient, allowLoopback: true}
	_, ferr := fetchSubscription(context.Background(), p, "http://"+addr+"/sub?token=SUPERSECRET")
	if ferr == nil {
		t.Fatal("连不上应报错")
	}
	// token 是真正的秘密；dial 错误里的 host:port 是排障信息，不敏感。
	if strings.Contains(ferr.Error(), "SUPERSECRET") {
		t.Fatalf("错误文本泄露了订阅 token: %v", ferr)
	}
}

func TestMaskSubURL(t *testing.T) {
	cases := map[string]string{
		"https://air.example.com/api/v1/client/subscribe?token=abc": "https://air.example.com/api/***",
		"https://air.example.com/sub?token=abc":                     "https://air.example.com/sub/***",
		"https://air.example.com":                                   "https://air.example.com/***",
	}
	for in, want := range cases {
		if got := maskSubURL(in); got != want {
			t.Errorf("maskSubURL(%q) = %q, want %q", in, got, want)
		}
	}
	if got := maskSubURL(""); got != "" {
		t.Errorf("空串应返回空，得到 %q", got)
	}
	if strings.Contains(maskSubURL("https://a.com/x?token=SECRET"), "SECRET") {
		t.Error("脱敏后仍含 token")
	}
}
