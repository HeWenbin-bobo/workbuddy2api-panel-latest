package proxypool

import (
	"encoding/base64"
	"strings"
	"testing"
)

// Windows 记事本 / PowerShell 5.1 Out-File 默认存 UTF-8 带 BOM（U+FEFF）：Go 的 TrimSpace / Fields
// 不剥 BOM，直接粘贴带 BOM 的 Clash YAML 或 base64 订阅会导致 Clash 识别失败、base64 解码失败。
func TestParseSubscriptionUTF8BOM(t *testing.T) {
	// 1) 带 BOM 的 Clash YAML：首行 proxies: 必须能识别，且行号保持原文件行号不漂移
	yamlText := "\uFEFF" + "proxies:\n  - {name: \"n1\", type: http, server: 127.0.0.1, port: 8080}\n"
	entries, err := ParseSubscription(yamlText)
	if err != nil {
		t.Fatalf("带 BOM Clash YAML 解析报错：%v", err)
	}
	var urls []string
	for _, e := range entries {
		if e.URL != "" {
			urls = append(urls, e.URL)
		}
	}
	if len(urls) != 1 || !strings.HasPrefix(urls[0], "http://127.0.0.1:8080") {
		t.Fatalf("带 BOM Clash YAML 未解析出有效节点：%+v", entries)
	}
	for _, e := range entries {
		if e.URL != "" && e.Line != 2 {
			t.Fatalf("代理节点行号应保持原文件第 2 行（行号未漂移），实际 Line=%d", e.Line)
		}
	}

	// 2) 带 BOM 的无 padding base64 订阅（RawStdEncoding）
	plain := "http://127.0.0.1:10801#node1\nsocks5://127.0.0.1:10802#node2"
	enc := base64.RawStdEncoding.EncodeToString([]byte(plain))
	entries2, err := ParseSubscription("\uFEFF" + enc)
	if err != nil {
		t.Fatalf("带 BOM base64 解析报错：%v", err)
	}
	gotURLs := []string{}
	for _, e := range entries2 {
		if e.URL != "" {
			gotURLs = append(gotURLs, e.URL)
		}
	}
	if len(gotURLs) != 2 || !strings.Contains(gotURLs[0], "10801") || !strings.Contains(gotURLs[1], "10802") {
		t.Fatalf("带 BOM base64 订阅未解出全部节点：%+v", entries2)
	}
}
