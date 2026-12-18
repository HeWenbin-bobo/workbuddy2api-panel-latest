// 对照 hub / wb-desktop 04042c9：refresh 返回 12153 + 频控文案时是瞬时拒绝，
// 不是 session 死亡——IsRefreshThrottled 必须为真；真失效文案（revoked / invalid_grant）为假。
package upstream

import (
	"errors"
	"testing"
)

func TestIsRefreshThrottled(t *testing.T) {
	for _, msg := range []string{
		`code=12153 msg=刷新太频繁，请稍后再试`,
		`code=12153 msg=操作过于频繁`,
		`code=12153 msg=rate limit exceeded`,
		`code=12153 msg=Too Many Requests`,
		`code=12153 msg=rate-limited, try later`,
	} {
		if !IsRefreshThrottled(&Error{Kind: ErrSessionDead, Status: 401, Msg: msg}) {
			t.Errorf("IsRefreshThrottled(%q)=false, want true", msg)
		}
	}
	for _, msg := range []string{
		`code=12153 msg=Offline user session not found`,
		`code=12153 msg=invalid_grant: refresh token revoked`,
		`code=12153 msg=refresh token expired`,
		`too many sessions on this account`, // "too many" 太宽，不在词表
	} {
		if IsRefreshThrottled(&Error{Kind: ErrSessionDead, Status: 401, Msg: msg}) {
			t.Errorf("IsRefreshThrottled(%q)=true, want false", msg)
		}
	}
	if IsRefreshThrottled(errors.New("dial tcp: i/o timeout")) {
		t.Error("非 *Error 传输层错误不应判频控")
	}
	if IsRefreshThrottled(nil) {
		t.Error("nil 不应判频控")
	}
}
