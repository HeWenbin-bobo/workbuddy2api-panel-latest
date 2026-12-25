package session

import (
	"reflect"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/redisstore"
)

// CandidatesForModel 返回会话的 MRU 暖号列表（最近使用的在前），跳过 exclude 中的 uid。
// 它是纯读操作：不滚动 lastActive、不重排 MRU、不写 Store 镜像。

type mruCountStore struct {
	redisstore.Noop
	sets int
	dels int
}

func (s *mruCountStore) SetBind(key, uid string, ttl time.Duration) {
	s.sets++
}

func (s *mruCountStore) DelBind(key string) {
	s.dels++
}

func TestCandidatesForModelReturnsMRUOrderWithoutSideEffects(t *testing.T) {
	st := &mruCountStore{}
	r := New(Config{
		TTL:       time.Minute,
		Store:     st,
		Available: func() []string { return []string{"a", "b", "c"} },
	})
	r.Bind("k", "c")
	r.Bind("k", "b")
	r.Bind("k", "a") // MRU = [a, b, c]，a 是 lead
	st.sets = 0

	got := r.CandidatesForModel("k", "cn:glm-5.2", nil)
	if !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("MRU 顺序应为 [a b c], got %v", got)
	}
	if st.sets != 0 || st.dels != 0 {
		t.Fatalf("CandidatesForModel 不应写 Store（Set=%d Del=%d）", st.sets, st.dels)
	}
	// 返回的是拷贝：调用方修改返回值不得改动内部 MRU。
	got[0] = "mutated"
	if again := r.CandidatesForModel("k", "cn:glm-5.2", nil); !reflect.DeepEqual(again, []string{"a", "b", "c"}) {
		t.Fatalf("返回值被调用方修改后内部状态被污染: %v", again)
	}
	// lastActive 不应被滚动（此处用 TTL 很小的路由器验证不滚动）。
	r2 := New(Config{TTL: 20 * time.Millisecond, Store: redisstore.Noop{}, Available: func() []string { return []string{"a", "b"} }})
	r2.Bind("k", "b")
	time.Sleep(15 * time.Millisecond)
	_ = r2.CandidatesForModel("k", "m", nil)
	time.Sleep(15 * time.Millisecond) // 若滚动 lastActive，此处仍未过期
	if got2 := r2.CandidatesForModel("k", "m", nil); got2 != nil {
		t.Fatalf("读取不应滚动 TTL（30ms 后仍返回 %v）", got2)
	}
}

func TestCandidatesForModelSkipsExcludedAndUnknown(t *testing.T) {
	r := New(Config{TTL: time.Minute, Store: redisstore.Noop{}, Available: func() []string { return []string{"a", "b", "c"} }})
	r.Bind("k", "c")
	r.Bind("k", "b")
	r.Bind("k", "a")

	ex := map[string]bool{"a": true, "b": true}
	if got := r.CandidatesForModel("k", "m", ex); !reflect.DeepEqual(got, []string{"c"}) {
		t.Fatalf("排除 a/b 后应只剩 [c], got %v", got)
	}
	ex["c"] = true
	if got := r.CandidatesForModel("k", "m", ex); len(got) != 0 {
		t.Fatalf("全部排除后应为空, got %v", got)
	}
	if got := r.CandidatesForModel("", "m", nil); got != nil {
		t.Fatalf("空 key 应返回 nil, got %v", got)
	}
	if got := r.CandidatesForModel("missing", "m", nil); got != nil {
		t.Fatalf("未绑定会话应返回 nil, got %v", got)
	}
}
