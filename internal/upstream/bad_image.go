// bad_image.go 仅按上游明确给出的索引剥离无法解码的图片块。
// 没有可靠索引时宁可保留原始 400，也不猜测删除第一张好图。
package upstream

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

var badImageParamRe = regexp.MustCompile(`messages\[(\d+)\]\.content\[(\d+)\]`)

// StripBadImagePart 返回仅删除指定图片块的请求体，非目标消息保持原始字节。
func StripBadImagePart(req []byte, errBody string) ([]byte, bool) {
	if !strings.Contains(errBody, "unsupported_image_format") || !json.Valid(req) {
		return nil, false
	}
	match := badImageParamRe.FindStringSubmatch(errBody)
	if len(match) != 3 {
		return nil, false
	}
	mi, err1 := strconv.Atoi(match[1])
	pi, err2 := strconv.Atoi(match[2])
	if err1 != nil || err2 != nil {
		return nil, false
	}
	ms, me, ok := rawFieldSpan(string(req), "messages")
	if !ok {
		return nil, false
	}
	messages := string(req)[ms:me]
	msgElems, ok := rawElements(messages, '[')
	if !ok || mi < 0 || mi >= len(msgElems) {
		return nil, false
	}
	msg := messages[msgElems[mi].start:msgElems[mi].end]
	cs, ce, ok := rawFieldSpan(msg, "content")
	if !ok {
		return nil, false
	}
	content := msg[cs:ce]
	encodedString := false
	if len(content) > 0 && content[0] == '"' {
		var text string
		if json.Unmarshal([]byte(content), &text) != nil || !json.Valid([]byte(strings.TrimSpace(text))) {
			return nil, false
		}
		content = text
		encodedString = true
	}
	parts, ok := rawElements(content, '[')
	if !ok || pi < 0 || pi >= len(parts) {
		return nil, false
	}
	part := content[parts[pi].start:parts[pi].end]
	ts, te, ok := rawFieldSpan(part, "type")
	if !ok || part[ts:te] != `"image_url"` {
		return nil, false
	}
	replacement := "[" + strings.Join(rawArrayItemsExcept(content, parts, pi), ",") + "]"
	if len(parts) == 1 {
		replacement = `[{"type":"text","text":"(image removed)"}]`
	}
	if encodedString {
		b, err := json.Marshal(replacement)
		if err != nil {
			return nil, false
		}
		replacement = string(b)
	}
	newMsg := msg[:cs] + replacement + msg[ce:]
	newMessages := messages[:msgElems[mi].start] + newMsg + messages[msgElems[mi].end:]
	out := string(req)[:ms] + newMessages + string(req)[me:]
	if !json.Valid([]byte(out)) {
		return nil, false
	}
	return []byte(out), true
}

func rawArrayItemsExcept(raw string, elems []rawElem, skip int) []string {
	out := make([]string, 0, len(elems)-1)
	for i, e := range elems {
		if i != skip {
			out = append(out, raw[e.start:e.end])
		}
	}
	return out
}

func rawFieldSpan(src, key string) (int, int, bool) {
	elems, ok := rawElements(src, '{')
	if !ok {
		return 0, 0, false
	}
	start, end := 0, 0
	found := false
	for _, elem := range elems {
		if elem.key == key {
			if found {
				// 结构关键字段重复键时无法与上游 JSON 实现达成一致，拒绝猜测修复。
				return 0, 0, false
			}
			start, end, found = elem.start, elem.end, true
		}
	}
	return start, end, found
}
