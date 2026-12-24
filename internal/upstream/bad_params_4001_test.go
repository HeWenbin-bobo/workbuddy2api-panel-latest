package upstream

import "testing"

// TestClassify4001ParamInvalid 上游 400 + code 4001「param is invalid」是请求级参数拒绝
// （生态同型缺陷 TraeWorkAssistant#299 / #38-2 T5）：同一 body 换任何账号都会被同一处
// 拒绝，必须归 ErrBadParams（不罚号、不轮转、末端 400 透传），不能落 ErrClient 轮转全池。
func TestClassify4001ParamInvalid(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want ErrKind
	}{
		{"紧凑 code", `{"code":4001,"msg":"param is invalid"}`, ErrBadParams},
		{"code 带空格", `{"code": 4001, "msg":"param is invalid"}`, ErrBadParams},
		{"code 字符串", `{"code":"4001","msg":"param is invalid"}`, ErrBadParams},
		{"嵌套 error", `{"error":{"code":4001,"message":"param is invalid"}}`, ErrBadParams},
		{"相邻 code 不误伤", `{"code":40012,"msg":"other"}`, ErrClient},
		{"非 400 状态不归此分支", `{"code":4001,"msg":"param is invalid"}`, ErrServer},
	} {
		status := 400
		if tc.name == "非 400 状态不归此分支" {
			status = 500
		}
		if got := Classify(status, tc.body); got != tc.want {
			t.Errorf("%s: Classify(%d, %s) = %v, want %v", tc.name, status, tc.body, got, tc.want)
		}
	}
	if got := FrameKind(`{"error":{"message":"param is invalid","code":4001}}`); got != ErrBadParams {
		t.Errorf("FrameKind(4001 frame) = %v, want ErrBadParams", got)
	}
}
