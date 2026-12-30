package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 钉住 thinking.no_think_models 配置链：示例文件存在、默认值进策略、热保存不进重启清单。
func TestNoThinkModelsConfigChain(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "config.example.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ex map[string]any
	if err := json.Unmarshal(raw, &ex); err != nil {
		t.Fatal(err)
	}
	th := ex["thinking"].(map[string]any)
	nt, ok := th["no_think_models"].([]any)
	if !ok || len(nt) == 0 {
		t.Fatalf("config.example.json thinking.no_think_models 必须显式为非空数组示例，实际 %v", th["no_think_models"])
	}

	c := Default()
	if err := json.Unmarshal([]byte(`{}`), c); err != nil {
		t.Fatal(err)
	}
	if err := c.normalize(); err != nil {
		t.Fatal(err)
	}
	p1 := effortPolicyOf(c)
	if p1 == nil {
		t.Fatal("effortPolicyOf 不应返回 nil")
	}
	n1 := p1.Normalized()
	if len(n1.NoThinkModels) == 0 {
		t.Fatalf("默认 NoThinkModels 应含 hy4flash / hy4flash-free，实际 %v", n1.NoThinkModels)
	}
	foundHy := false
	for _, m := range n1.NoThinkModels {
		if m == "hy4flash" {
			foundHy = true
		}
	}
	if !foundHy {
		t.Fatalf("默认 NoThinkModels 缺 hy4flash：%v", n1.NoThinkModels)
	}

	c2 := Default()
	_ = json.Unmarshal([]byte(`{"thinking":{"no_think_models":["my-custom-model"]}}`), c2)
	_ = c2.normalize()
	n2 := effortPolicyOf(c2).Normalized()
	if len(n2.NoThinkModels) != 1 || n2.NoThinkModels[0] != "my-custom-model" {
		t.Fatalf("自定义 no_think_models 应原样生效，实际 %v", n2.NoThinkModels)
	}
	fields := restartRequiredFields(c, c2)
	for _, f := range fields {
		if strings.Contains(f, "no_think_models") {
			t.Fatalf("no_think_models 应热生效，不应进 restartRequiredFields: %v", fields)
		}
	}
}
