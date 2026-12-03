// pool_race_test.go Realms/Bindings 快照必须与内部状态隔离。
//
// 2026-12-03 持久化审查 H1：copyLocked 只复制了 Nodes/Bindings，漏了 Realms。
// Snapshot() 把这些 map 交给调用方在**锁外** JSON 序列化，而 BindRealm 在持锁时
// 原地 delete/insert 同一个 map —— 面板 5 秒轮询与「改分区默认出口」并发时触发
// "concurrent map iteration and map write"，Go 运行时**直接 fatal，recover 不住**。
//
// 这条测试在 -race 下会当场报 DATA RACE；去掉修复后会复现 fatal。
package proxypool

import (
	"fmt"
	"sync"
	"testing"
)

// 并发 Snapshot（读 map）+ BindRealm（写 map）不得触发并发 map 读写。
func TestSnapshotRealmsIsolatedFromBindRealm(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import("http://127.0.0.1:8080"); err != nil {
		t.Fatalf("import: %v", err)
	}
	nodes := m.Snapshot().Proxies
	if len(nodes) == 0 {
		t.Fatal("前置：应导入至少一个节点")
	}
	b := Binding{Mode: "fixed", ProxyID: nodes[0].ID}

	var wg sync.WaitGroup
	stop := make(chan struct{})

	// 读者：反复取快照并遍历其中的 map（模拟面板序列化）。
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			s := m.Snapshot()
			for k := range s.Realms { // 遍历：这正是 fatal 的触发点
				_ = k
			}
			for k := range s.Bindings {
				_ = k
			}
		}
	}()

	// 写者：反复改分区默认出口（持锁原地改 Realms）。
	const rounds = 200
	for i := 0; i < rounds; i++ {
		realm := []string{"cn", "global"}[i%2]
		if err := m.BindRealm(realm, b); err != nil {
			t.Fatalf("BindRealm: %v", err)
		}
	}
	close(stop)
	wg.Wait()
}

// 快照返回的 Realms 必须是副本：调用方改它不能影响内部状态。
func TestSnapshotRealmsIsCopy(t *testing.T) {
	m := newTestManager(t)
	if _, err := m.Import("http://127.0.0.1:8080"); err != nil {
		t.Fatalf("import: %v", err)
	}
	nodes := m.Snapshot().Proxies
	b := Binding{Mode: "fixed", ProxyID: nodes[0].ID}
	if err := m.BindRealm("cn", b); err != nil {
		t.Fatalf("BindRealm: %v", err)
	}

	s := m.Snapshot()
	if got := s.Realms["cn"]; got != b {
		t.Fatalf("快照里 cn 应绑定 %+v，得到 %+v", b, got)
	}
	// 篡改快照副本。
	s.Realms["cn"] = Binding{Mode: "fixed", ProxyID: "tampered"}
	delete(s.Realms, "global")

	// 内部状态不受影响。
	again := m.Snapshot()
	if got := again.Realms["cn"]; got != b {
		t.Fatalf("篡改快照污染了内部状态：cn=%+v want %+v", got, b)
	}
}

// 同一轮反复取快照与改绑定，用来在 -race 下放大竞态窗口。
func TestSnapshotConcurrentStress(t *testing.T) {
	m := newTestManager(t)
	for i := 0; i < 5; i++ {
		if _, err := m.Import(fmt.Sprintf("http://127.0.0.1:%d", 9000+i)); err != nil {
			t.Fatalf("import: %v", err)
		}
	}
	nodes := m.Snapshot().Proxies

	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				s := m.Snapshot()
				for range s.Realms {
				}
				_ = s.Proxies
			}
		}(g)
	}
	for i := 0; i < 100; i++ {
		_ = m.BindRealm([]string{"cn", "global"}[i%2], Binding{Mode: "fixed", ProxyID: nodes[i%len(nodes)].ID})
	}
	wg.Wait()
}

// newTestManager 建一个不落盘的最小 Manager（New 的 base/dialer 传 nil 走默认）。
func newTestManager(t *testing.T) *Manager {
	t.Helper()
	m, err := New("", nil, nil)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return m
}
