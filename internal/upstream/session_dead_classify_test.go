package upstream

import "testing"

// 借鉴 justin0406/workbuddy2api-hub bbdc326：收紧裸数字 12153 分类，防止请求 ID /
// 参数值 / 普通报错文案里恰好出现 5 位数字 12153 时被误判为会话死亡而禁用账号。
func TestClassifySessionDeadBodyStrict(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   ErrKind
	}{
		{401, `{"code":12153,"msg":"Offline user session not found, rate limit"}`, ErrSessionDead},
		{401, `{"code":12153,"msg":"12153:refresh token is invalid"}`, ErrSessionDead},
		{400, `{"code":12153,"msg":"session expired"}`, ErrSessionDead},
		{200, `{"error":{"code":"12153","message":"offline session"}}`, ErrSessionDead},
		{500, `Internal error code=12153 while serving`, ErrSessionDead},
		{200, `{"code":0,"msg":"Offline user session not found"}`, ErrSessionDead},
		// 反例：非 401 状态下正文/requestId 裸含 12153 不得误判 session dead
		{500, `{"code":500,"msg":"request failed","requestId":"req-12153-abcdef-123456"}`, ErrServer},
		{400, `{"code":4001,"msg":"param value 12153 is invalid"}`, ErrBadParams},
		{429, `{"code":11102,"msg":"queue 12153 busy"}`, ErrSoftRate},
	}
	for _, tc := range cases {
		if got := Classify(tc.status, tc.body); got != tc.want {
			t.Errorf("Classify(%d, %s) = %v, want %v", tc.status, tc.body, got, tc.want)
		}
	}
}
