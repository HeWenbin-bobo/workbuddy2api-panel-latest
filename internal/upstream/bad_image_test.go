package upstream

import (
	"encoding/json"
	"strings"
	"testing"
)

const badImageRequest = `{"model":"glm-5.2","messages":[{"role":"system","content":"keep 12345678901234567890"},{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}},{"type":"image_url","image_url":{"url":"data:image/png;base64,BBBB"}}]}]}`

func TestStripBadImagePartOnlyExactIndexedImage(t *testing.T) {
	for _, tc := range []struct {
		name, errBody, removed, kept string
	}{
		{"zero based", `{"code":11101,"msg":"Unmarshal chat params failed: unsupported_image_format at messages[1].content[1]"}`, "AAAA", "BBBB"},
		{"nested error message", `{"error":{"message":"{\"code\":11101,\"msg\":\"unsupported_image_format at messages[1].content[2]\"}"}}`, "BBBB", "AAAA"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, ok := StripBadImagePart([]byte(badImageRequest), tc.errBody)
			if !ok || !json.Valid(out) {
				t.Fatalf("strip failed: ok=%v body=%s", ok, out)
			}
			s := string(out)
			if strings.Contains(s, tc.removed) || !strings.Contains(s, tc.kept) || !strings.Contains(s, `"text":"look"`) {
				t.Fatalf("wrong content after strip: %s", s)
			}
			if !strings.Contains(s, `"content":"keep 12345678901234567890"`) {
				t.Fatalf("unrelated message must stay byte-identical: %s", s)
			}
		})
	}
}

func TestStripBadImagePartNeverGuesses(t *testing.T) {
	for _, errBody := range []string{
		`{"code":11101,"msg":"unsupported_image_format"}`,
		`{"code":11101,"msg":"unsupported_image_format at messages[1].content[99]"}`,
		`{"code":11101,"msg":"unsupported_image_format at messages[1].content[0]"}`,
		`{"code":11101,"msg":"Unmarshal chat params failed: unexpected EOF"}`,
	} {
		if out, ok := StripBadImagePart([]byte(badImageRequest), errBody); ok || out != nil {
			t.Fatalf("ambiguous/non-image error must not delete a valid part: %s -> %s", errBody, out)
		}
	}
}

func TestStripBadImagePartStringEncodedParts(t *testing.T) {
	req := []byte(`{"messages":[{"role":"user","content":"[{\"type\":\"text\",\"text\":\"look\"},{\"type\":\"image_url\",\"image_url\":{\"url\":\"data:image/png;base64,AAAA\"}}]"}]}`)
	out, ok := StripBadImagePart(req, `unsupported_image_format at messages[0].content[1]`)
	if !ok || !json.Valid(out) || strings.Contains(string(out), "AAAA") || !strings.Contains(string(out), `\"type\":\"text\"`) {
		t.Fatalf("string-encoded parts should be repaired without touching text: %s", out)
	}
}

func TestStripBadImagePartRejectsDuplicateSignificantKeys(t *testing.T) {
	req := []byte(`{"messages":[{"role":"user","content":[{"type":"image_url","type":"text","text":"keep"}]}]}`)
	if out, ok := StripBadImagePart(req, `unsupported_image_format at messages[0].content[0]`); ok || out != nil {
		t.Fatalf("duplicate significant keys must not guess: %s", out)
	}
}

func TestStripBadImagePartEmptyContentBecomesNeutralText(t *testing.T) {
	req := []byte(`{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]}]}`)
	out, ok := StripBadImagePart(req, `unsupported_image_format at messages[0].content[0]`)
	if !ok || !strings.Contains(string(out), `"type":"text"`) || !strings.Contains(string(out), "image removed") {
		t.Fatalf("image-only content needs a non-empty text part: %s", out)
	}
}
