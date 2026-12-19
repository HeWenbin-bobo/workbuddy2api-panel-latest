// A-1：prompt.token_budget 配置键接线（默认 0 = 关闭；负数/超上限拒绝；保存即热注入）。
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/misakano7545/workbuddy2api-panel/internal/livecfg"
	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
	"github.com/misakano7545/workbuddy2api-panel/internal/scheduler"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

func TestPromptTokenBudgetDefaultOff(t *testing.T) {
	c, err := ParseConfig([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.Prompt.TokenBudget != 0 {
		t.Fatalf("prompt.token_budget 默认应为 0（关闭），得到 %d", c.Prompt.TokenBudget)
	}
}

func TestPromptTokenBudgetRejectsInvalid(t *testing.T) {
	for _, raw := range []string{
		`{"prompt":{"token_budget":-1}}`,
		`{"prompt":{"token_budget":2000001}}`,
	} {
		if _, err := ParseConfig([]byte(raw)); err == nil {
			t.Errorf("应拒绝非法 prompt.token_budget: %s", raw)
		}
	}
	c, err := ParseConfig([]byte(`{"prompt":{"token_budget":2000000}}`))
	if err != nil || c.Prompt.TokenBudget != 2000000 {
		t.Fatalf("上限值应接受: %v %+v", err, c.Prompt)
	}
}

// TestPromptTokenBudgetSaveIsHot 保存 prompt.token_budget 必须热注入到 upstream.Client
// （PromptTokenBudget atomic），且不进 restart_required（保存即生效）。
func TestPromptTokenBudgetSaveIsHot(t *testing.T) {
	cfg := Default()
	if err := cfg.normalize(); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	live := livecfg.New(livecfg.Snapshot{})
	p := pool.New("")
	defer p.Close()
	up := upstream.New()
	sch := scheduler.New(scheduler.Config{Pool: p, Upstream: up})

	fields, err := saveConfig([]byte(`{"prompt":{"token_budget":50000}}`), path, live, p, up, sch, nil, nil, cfg)
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	for _, f := range fields {
		if f == "prompt.token_budget" {
			t.Fatalf("prompt.token_budget 应热生效，不应进 restart_required: %v", fields)
		}
	}
	if got := up.PromptTokenBudget.Load(); got != 50000 {
		t.Fatalf("up.PromptTokenBudget=%d want 50000（保存未热注入）", got)
	}
	// 改回 0：热关。
	if _, err := saveConfig([]byte(`{"prompt":{"token_budget":0}}`), path, live, p, up, sch, nil, nil, cfg); err != nil {
		t.Fatalf("save 0: %v", err)
	}
	if got := up.PromptTokenBudget.Load(); got != 0 {
		t.Fatalf("up.PromptTokenBudget=%d want 0（改回关闭未热注入）", got)
	}
}
