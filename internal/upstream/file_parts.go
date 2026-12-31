// file_parts.go 归一客户端内容段中上游 /v2/chat/completions 不支持的附件类型。
//
// 上游 WorkBuddy content part 白名单只认 text 与 image_url（官方多模态结构 v2.ImageContent），
// OpenAI SDK / Responses / Gemini 桥常发：
//   - 图片套 file 外壳：{"type":"file","file":{"filename":"a.png","file_data":"data:image/png;base64,..."}}
//     或 Responses {"type":"input_file","file_data":"..."}（原样透传会撞 400 11101，或 Responses 侧被静默丢掉）；
//   - 文档/音频段：file / input_file / document / input_audio（上游回 11101 unsupported content type: file）；
//   - Responses 形态别名：input_text / output_text / input_image。
//
// 处理原则：真图转标准 image_url 对象；文本附件解码转可读文本（≤64KiB 截断并标注）；
// 二进制/PDF/file_id 显式转 [attachment: ...] 文本占位（绝不静默丢参，也绝不把大段 base64 塞进正文）；
// 其余未知 type（如 textarea 实测被上游忽略放行）原样不动。
package upstream

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"
)

const (
	maxImageFileBytes = 20 << 20 // 图片解码后上限 20 MiB
	maxTextFileBytes  = 64 << 10 // 文本附件正文截断上限 64 KiB
)

// ImageFileDataURL 从 type:"file" / "input_file" 的 part map 提取图片 file_data 并转成规范 data URI。
// 只放行魔数嗅探确认是 PNG/JPEG/GIF/WebP 的真实图片字节（拒绝伪造 image/* MIME 的文本/非图字节）；
// 提取不到、非图、解码失败或超 20 MiB 均返回 ""。
func ImageFileDataURL(m map[string]any) string {
	if m == nil {
		return ""
	}
	fd, _ := m["file_data"].(string)
	if fd == "" {
		if fm, ok := m["file"].(map[string]any); ok {
			fd, _ = fm["file_data"].(string)
		}
	}
	fd = strings.TrimSpace(fd)
	if fd == "" {
		return ""
	}
	var b64str string
	if strings.HasPrefix(fd, "data:") {
		comma := strings.IndexByte(fd, ',')
		if comma < 0 {
			return ""
		}
		meta := strings.ToLower(fd[:comma])
		if !strings.Contains(meta, ";base64") {
			return ""
		}
		b64str = fd[comma+1:]
	} else if !strings.Contains(fd, "://") {
		b64str = fd
	} else {
		return ""
	}
	b := decodeBase64Flexible(b64str)
	if len(b) == 0 || len(b) > maxImageFileBytes {
		return ""
	}
	n := len(b)
	if n > 512 {
		n = 512
	}
	mime := http.DetectContentType(b[:n])
	switch mime {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
	default:
		return ""
	}
}

func decodeBase64Flexible(s string) []byte {
	s = strings.Join(strings.Fields(s), "")
	if s == "" {
		return nil
	}
	// URL-safe 归一为标准字符表（同时兼容带/不带 padding）
	s = strings.NewReplacer("-", "+", "_", "/").Replace(s)
	if b, err := base64.StdEncoding.DecodeString(s); err == nil {
		return b
	}
	trim := strings.TrimRight(s, "=")
	if b, err := base64.RawStdEncoding.DecodeString(trim); err == nil {
		return b
	}
	return nil
}

// normalizeContentPartTypes 在 normalizeImageURL 之前运行，把非白名单 part 归一为 text / image_url。
func normalizeContentPartTypes(obj map[string]any) {
	msgs, ok := obj["messages"].([]any)
	if !ok {
		return
	}
	for _, rawMsg := range msgs {
		msg, ok := rawMsg.(map[string]any)
		if !ok {
			continue
		}
		parts, ok := msg["content"].([]any)
		if !ok || len(parts) == 0 {
			continue
		}
		changed := false
		out := make([]any, len(parts))
		for i, rawPart := range parts {
			part, ok := rawPart.(map[string]any)
			if !ok {
				out[i] = rawPart
				continue
			}
			typ, _ := part["type"].(string)
			switch typ {
			case "file", "input_file", "document":
				if u := ImageFileDataURL(part); u != "" {
					out[i] = map[string]any{"type": "image_url", "image_url": map[string]any{"url": u}}
				} else {
					out[i] = map[string]any{"type": "text", "text": fileAttachmentText(part)}
				}
				changed = true
			case "input_image":
				u := inputPartImageURL(part)
				if u != "" {
					im := map[string]any{"url": u}
					if d, ok := part["detail"].(string); ok && d != "" {
						im["detail"] = d
					}
					out[i] = map[string]any{"type": "image_url", "image_url": im}
				} else {
					out[i] = map[string]any{"type": "text", "text": "[attachment: image]"}
				}
				changed = true
			case "input_text", "output_text":
				t, _ := part["text"].(string)
				out[i] = map[string]any{"type": "text", "text": t}
				changed = true
			case "input_audio", "audio":
				label := "[attachment: audio]"
				fm, _ := part["input_audio"].(map[string]any)
				if fmtStr, ok := fm["format"].(string); ok && fmtStr != "" {
					label = fmt.Sprintf("[attachment: audio, %s]", cleanOneLine(fmtStr, 20))
				}
				out[i] = map[string]any{"type": "text", "text": label}
				changed = true
			default:
				// text / image_url / 其它未知类型（如 textarea）原样保留
				out[i] = rawPart
			}
		}
		if changed {
			msg["content"] = out
		}
	}
}

func inputPartImageURL(m map[string]any) string {
	switch v := m["image_url"].(type) {
	case string:
		return strings.TrimSpace(v)
	case map[string]any:
		if u, ok := v["url"].(string); ok && strings.TrimSpace(u) != "" {
			return strings.TrimSpace(u)
		}
	}
	if u, ok := m["url"].(string); ok && strings.TrimSpace(u) != "" {
		return strings.TrimSpace(u)
	}
	return ""
}

func cleanOneLine(s string, maxLen int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > maxLen {
		s = s[:maxLen]
	}
	return s
}

func fileAttachmentText(part map[string]any) string {
	name, _ := part["filename"].(string)
	fd, _ := part["file_data"].(string)
	mimeHint := ""
	if fm, ok := part["file"].(map[string]any); ok {
		if name == "" {
			name, _ = fm["filename"].(string)
		}
		if fd == "" {
			fd, _ = fm["file_data"].(string)
		}
		if m, ok := fm["mime_type"].(string); ok {
			mimeHint = strings.ToLower(m)
		}
	}
	if name == "" {
		name = "attachment"
	}
	name = cleanOneLine(name, 120)

	b, mime, ok := decodeFileBytes(fd)
	if mime == "" {
		mime = mimeHint
	}
	if ok && len(b) > 0 && isTextFileMIME(mime) && bytes.IndexByte(b, 0) < 0 && utf8.Valid(b) {
		truncated := false
		if len(b) > maxTextFileBytes {
			b = b[:maxTextFileBytes]
			// 截断点落在多字节 UTF-8 rune 中间时退到完整 rune 边界（最多回退 4 字节）
			for len(b) > 0 && !utf8.Valid(b) {
				b = b[:len(b)-1]
			}
			truncated = true
		}
		txt := strings.TrimSpace(string(b))
		if txt == "" {
			return fmt.Sprintf("[file: %s] (empty)", name)
		}
		if truncated {
			txt += "\n…[truncated]"
		}
		return fmt.Sprintf("[file: %s]\n%s", name, txt)
	}
	// 明确无法转成可读文本（PDF/Office/二进制/NUL/无内容 file_id/URL）：给可读附件说明，绝不塞 base64
	desc := name
	if mime != "" && mime != "application/octet-stream" {
		desc += ", " + mime
	} else if len(b) > 0 {
		desc += fmt.Sprintf(", %d bytes", len(b))
	}
	return "[attachment: " + desc + "]"
}

func decodeFileBytes(fd string) ([]byte, string, bool) {
	fd = strings.TrimSpace(fd)
	if fd == "" {
		return nil, "", false
	}
	if strings.HasPrefix(fd, "data:") {
		comma := strings.IndexByte(fd, ',')
		if comma < 0 {
			return nil, "", false
		}
		header := strings.ToLower(fd[:comma])
		mime := strings.TrimPrefix(strings.SplitN(header, ";", 2)[0], "data:")
		payload := fd[comma+1:]
		if strings.Contains(header, ";base64") {
			b := decodeBase64Flexible(payload)
			if len(b) == 0 {
				return nil, mime, false
			}
			return b, mime, true
		}
		if u, err := url.PathUnescape(payload); err == nil {
			return []byte(u), mime, true
		}
		return nil, mime, false
	}
	if strings.Contains(fd, "://") {
		return nil, "", false
	}
	// 能按 base64 解出非空字节：一律返回解码字节（由上层统一判文本/NUL，二进制走附件占位）；
	// 绝不因含 NUL 而回退把原始 base64 串本身当正文塞出去。
	if b := decodeBase64Flexible(fd); len(b) > 0 {
		return b, "", true
	}
	// 不是合法 base64 的纯文本原文
	if bytes.IndexByte([]byte(fd), 0) < 0 && utf8.ValidString(fd) {
		return []byte(fd), "text/plain", true
	}
	return nil, "", false
}

func isTextFileMIME(mime string) bool {
	if mime == "" {
		return true
	}
	mime = strings.ToLower(strings.TrimSpace(strings.SplitN(mime, ";", 2)[0]))
	if strings.HasPrefix(mime, "text/") || strings.HasSuffix(mime, "+json") || strings.HasSuffix(mime, "+xml") {
		return true
	}
	switch mime {
	case "application/json", "application/xml", "application/javascript", "application/x-javascript", "application/yaml", "application/x-yaml":
		return true
	}
	return false
}
