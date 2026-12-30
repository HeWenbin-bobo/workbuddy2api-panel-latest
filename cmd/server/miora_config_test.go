package main

import (
	"encoding/json"
	"testing"
)

// TestMioraConfigDefaultsBoundsAndHotReload 钉住 miora 配置的默认值、边界校验与「不进重启清单」契约。
func TestMioraConfigDefaultsBoundsAndHotReload(t *testing.T) {
	// 缺键默认开启
	c := Default()
	if err := json.Unmarshal([]byte(`{}`), c); err != nil {
		t.Fatal(err)
	}
	if err := c.normalize(); err != nil {
		t.Fatalf("空配置 normalize 不应报错：%v", err)
	}
	if c.Upstream.MioraMediaEnabled == nil || !*c.Upstream.MioraMediaEnabled {
		t.Fatal("miora_media_enabled 缺键应默认 true")
	}
	if c.Upstream.MioraImageTimeoutSeconds != 0 {
		// normalize 对 0 保留（消费侧 SetMioraMedia 把 <=0 映射为默认 180s），不进重启清单即可
		t.Logf("normalize 后 timeout 字段=%d（0 表示默认）", c.Upstream.MioraImageTimeoutSeconds)
	}

	// 显式 false 保持关闭
	c2 := Default()
	_ = json.Unmarshal([]byte(`{"upstream":{"miora_media_enabled":false,"miora_default_image_model":"gpt-image-2.6-sunburst-f","miora_default_video_model":"pixverse-video-v7-f","miora_image_timeout_seconds":240}}`), c2)
	if err := c2.normalize(); err != nil {
		t.Fatalf("合法配置 normalize 失败：%v", err)
	}
	if c2.Upstream.MioraMediaEnabled == nil || *c2.Upstream.MioraMediaEnabled {
		t.Fatal("显式 false 不应被覆盖成 true")
	}
	if c2.Upstream.MioraImageTimeoutSeconds != 240 {
		t.Fatalf("timeout 应保留 240，实得 %d", c2.Upstream.MioraImageTimeoutSeconds)
	}

	// 非法 timeout（负数、1..29 过短、超 600s）报错；0（默认 180）与 30..600 合法
	for _, bad := range []string{`-5`, `1`, `29`, `601`} {
		cb := Default()
		_ = json.Unmarshal([]byte(`{"upstream":{"miora_image_timeout_seconds":`+bad+`}}`), cb)
		if err := cb.normalize(); err == nil {
			t.Fatalf("miora_image_timeout_seconds=%s 应被拒绝", bad)
		}
	}

	for _, good := range []string{`0`, `30`, `180`, `600`} {
		cg := Default()
		_ = json.Unmarshal([]byte(`{"upstream":{"miora_image_timeout_seconds":`+good+`}}`), cg)
		if err := cg.normalize(); err != nil {
			t.Fatalf("miora_image_timeout_seconds=%s 应合法：%v", good, err)
		}
	}

	// 全部热生效：restartRequiredFields 不得包含任何 miora 键
	fields := restartRequiredFields(c, c2)
	for _, f := range fields {
		if f == "upstream.miora_media_enabled" || f == "upstream.miora_image_timeout_seconds" {
			t.Fatalf("miora 配置被错误列入重启清单：%v", fields)
		}
		if f == "upstream.miora_default_image_model" || f == "upstream.miora_default_video_model" {
			t.Fatalf("miora 默认模型覆盖应热生效，不应进重启清单：%v", fields)
		}
	}
}
