package upstream

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
)

const tinyPNGDataURI = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func TestPrepareBodyNormalizesFileAndInputParts(t *testing.T) {
	txtB64 := base64.StdEncoding.EncodeToString([]byte("# Hello 文档内容\n正文行"))
	pdfB64 := base64.StdEncoding.EncodeToString([]byte("%PDF-1.4\nfake pdf binary content"))
	// 前 200 字节前缀填充把"假 txt"特征放到后面并含 NUL 字节
	nulB64 := base64.StdEncoding.EncodeToString([]byte("hello\x00world fake binary"))
	body := map[string]any{
		"model": "glm-5.2",
		"messages": []any{
			map[string]any{
				"role": "user",
				"content": []any{
					map[string]any{"type": "text", "text": "请分析附件"},
					map[string]any{"type": "file", "file": map[string]any{"filename": "notes.md", "file_data": "data:text/markdown;base64," + txtB64}},
					map[string]any{"type": "file", "file": map[string]any{"filename": "a.png", "file_data": tinyPNGDataURI}},
					map[string]any{"type": "input_image", "image_url": "https://example.com/pic.png"},
					map[string]any{"type": "input_audio", "input_audio": map[string]any{"data": "UklGRg==", "format": "wav"}},
					map[string]any{"type": "input_text", "text": "来自 input_text 的文字"},
					map[string]any{"type": "file", "file": map[string]any{"filename": "doc.pdf", "file_data": "data:application/pdf;base64," + pdfB64}},
					map[string]any{"type": "file", "file": map[string]any{"filename": "bad.txt", "file_data": nulB64}},
					map[string]any{"type": "input_file", "filename": "remote.pdf", "file_id": "file-abc123"},
					map[string]any{"type": "textarea", "text": "unknown part keep"},
				},
			},
		},
	}
	raw, _ := json.Marshal(body)
	out := PrepareBodyOpt(raw, false)
	low := strings.ToLower(string(out))
	for _, bad := range []string{`"type":"file"`, `"type":"input_file"`, `"type":"input_audio"`, `"type":"input_text"`, `"type":"input_image"`, `"file_data"`} {
		if strings.Contains(low, bad) {
			t.Fatalf("出站 JSON 仍含上游不支持的内容段形态 %s：%s", bad, string(out))
		}
	}
	if strings.Contains(string(out), pdfB64[:32]) || strings.Contains(string(out), nulB64[:24]) {
		t.Fatalf("二进制 base64 被塞进了正文：%s", string(out))
	}

	var parsed map[string]any
	if err := json.Unmarshal(out, &parsed); err != nil {
		t.Fatalf("出站 JSON 非法：%v", err)
	}
	content := parsed["messages"].([]any)[0].(map[string]any)["content"].([]any)
	joined := ""
	imgCount := 0
	foundTextarea := false
	for _, p := range content {
		pm := p.(map[string]any)
		switch pm["type"] {
		case "text":
			joined += pm["text"].(string) + "\n"
		case "image_url":
			imgCount++
		}
		if pm["type"] == "textarea" {
			foundTextarea = true
		}
	}
	if !strings.Contains(joined, "notes.md") || !strings.Contains(joined, "# Hello 文档内容") {
		t.Fatalf("文本附件未解码为可读正文：\n%s", joined)
	}
	if !strings.Contains(joined, "[attachment: doc.pdf") || !strings.Contains(joined, "remote.pdf") || !strings.Contains(joined, "wav") {
		t.Fatalf("二进制/音频附件缺少显式文本占位：\n%s", joined)
	}
	if !strings.Contains(joined, "来自 input_text 的文字") {
		t.Fatalf("input_text 未转 text：%s", joined)
	}
	if imgCount != 2 {
		t.Fatalf("真图片 file 与 input_image 应各转为 1 个 image_url（共 2 个），实际 %d", imgCount)
	}
	if !foundTextarea {
		t.Fatalf("未知 type textarea 应原样保留不误改：%s", string(out))
	}

	// 伪造 image/png MIME 但实为非图字节：不能当图片放行（应走附件/文本路径，不产出假 image_url）
	fakeImg := map[string]any{"model": "glm-5.2", "messages": []any{
		map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "file", "file": map[string]any{
				"filename": "fake.png", "file_data": "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("not an image at all"))}},
		}},
	}}
	fRaw, _ := json.Marshal(fakeImg)
	fOut := string(PrepareBodyOpt(fRaw, false))
	if strings.Contains(fOut, "data:image/png") {
		t.Fatalf("非图字节伪造 image/png 不应被转成 image_url 图片：%s", fOut)
	}
}
