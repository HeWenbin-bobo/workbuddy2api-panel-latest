package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestLegacyConfigKeepsHostedWebSearchEnabled 旧配置没有 hosted_web_search_enabled 时，
// Load 必须先铺 Default() 再解析 JSON，让缺键保留 true；只有显式 false 才关闭。
// 这是 2026-12-18 融合批次的默认开启项，不能因老配置升级而静默变 off。
func TestLegacyConfigKeepsHostedWebSearchEnabled(t *testing.T) {
	dir := t.TempDir()
	fp := filepath.Join(dir, "config.json")
	if err := os.WriteFile(fp, []byte(`{"features":{"narration_enabled":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(fp)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Features.HostedWebSearchEnabled {
		t.Fatal("旧配置缺 hosted_web_search_enabled 时必须保留默认 true")
	}

	if err := os.WriteFile(fp, []byte(`{"features":{"hosted_web_search_enabled":false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c2, err := Load(fp)
	if err != nil {
		t.Fatal(err)
	}
	if c2.Features.HostedWebSearchEnabled {
		t.Fatal("显式 hosted_web_search_enabled=false 必须关闭")
	}
}
