package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestStickyLocalPersistAndRestore 未配 Redis 时绑定落本地 JSON，新进程恢复 MRU 列表与模型，过期/无效条目丢弃。
func TestStickyLocalPersistAndRestore(t *testing.T) {
	dir := t.TempDir()
	fp := filepath.Join(dir, "sub", "session-sticky.json")
	avail := func() []string { return []string{"u1", "u2", "u3"} }
	r := New(Config{PersistPath: fp, PersistDebounce: 20 * time.Millisecond, Available: avail})
	r.BindForModel("k1", "u2", "cn:m")
	r.BindForModel("k1", "u1", "cn:m") // MRU: [u1, u2]
	r.BindForModel("k2", "u3", "global:m")
	// 过期条目：注入后手动改老时间戳并触发 flushPersist。
	r.mu.Lock()
	e := r.entries["k2"]
	e.lastActive = time.Now().Add(-time.Hour)
	r.entries["k2"] = e
	r.mu.Unlock()

	// 去抖窗口内直接 StopGC（同步冲盘），文件必须立刻落盘。
	r.StopGC()
	raw, err := os.ReadFile(fp)
	if err != nil {
		t.Fatalf("StopGC 后文件未生成: %v", err)
	}
	if string(raw) == "" || filepath.Base(fp) != "session-sticky.json" {
		t.Fatalf("unexpected file %s: %s", fp, raw)
	}

	// 新进程：k2 的 lastActive 也写进文件了（文件内新鲜度取决于 flush 时刻，k2 已超 TTL 所以 flush 时已过滤）。
	r2 := New(Config{PersistPath: fp, Available: avail})
	defer r2.StopGC()
	n := r2.LoadFromFile()
	if n != 1 {
		t.Fatalf("LoadFromFile = %d want 1（过期的 k2 应被丢弃）", n)
	}
	gotUID, ok := r2.ResolveForModel("k1", "cn:m")
	if !ok || gotUID != "u1" {
		t.Fatalf("恢复后 ResolveForModel(k1) = %q/%v want u1/true", gotUID, ok)
	}
	cands := r2.CandidatesForModel("k1", "cn:m", nil)
	if len(cands) < 2 || cands[0] != "u1" || cands[1] != "u2" {
		t.Fatalf("MRU 列表未恢复: %v", cands)
	}

	// 幂等与并发安全：首次 StopGC 落盘当前 1 条（k1）；之后即使再 Bind、再调 StopGC 也不再覆盖文件。
	r2.StopGC()
	r2.Bind("k3", "u1")
	r2.StopGC()
	time.Sleep(40 * time.Millisecond)
	r3 := New(Config{PersistPath: fp, Available: avail})
	defer r3.StopGC()
	if got := r3.LoadFromFile(); got != 1 {
		t.Fatalf("StopGC 后仍写入了新绑定: loaded=%d", got)
	}
}

// TestStickyPersistCorruptFileDoesNotBlockStartup 坏 JSON 不 panic、不阻断启动、载入 0 条。
func TestStickyPersistCorruptFileDoesNotBlockStartup(t *testing.T) {
	fp := filepath.Join(t.TempDir(), "s.json")
	if err := os.WriteFile(fp, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := New(Config{PersistPath: fp})
	defer r.StopGC()
	if n := r.LoadFromFile(); n != 0 {
		t.Fatalf("坏文件载入条数=%d want 0", n)
	}
	// 空 PersistPath 完全不落盘。
	r0 := New(Config{})
	r0.Bind("k", "u1")
	r0.StopGC()
}

// TestStickyPersistMaxWaitNoStarvation 评审 MEDIUM：持续流量下（请求间隔小于 debounce）纯尾随去抖
// 会永远顺延不落盘；加入 PersistMaxWait 后必须在 maxWait 内至少落一次盘（不等 StopGC）。
func TestStickyPersistMaxWaitNoStarvation(t *testing.T) {
	fp := filepath.Join(t.TempDir(), "s.json")
	r := New(Config{PersistPath: fp, PersistDebounce: 50 * time.Millisecond, PersistMaxWait: 120 * time.Millisecond})
	defer r.StopGC()

	// 连续 350ms 每 15ms touch/bind 一次（间隔远小于 debounce=50ms）。
	deadline := time.Now().Add(350 * time.Millisecond)
	for time.Now().Before(deadline) {
		r.Bind("k-starve", "u1")
		if _, err := os.Stat(fp); err == nil {
			return // 已在未停止的情况下成功落盘，未饥饿
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("持续高频 Bind 下 session-sticky.json 一直未落盘（去抖饥饿）")
}

// TestLoadFromFileMergesMRUWithRedisStore 配了 Upstash 时，LoadFromStore 恢复单值后 LoadFromFile 仍并入本地 MRU 尾候选。
func TestLoadFromFileMergesMRUWithRedisStore(t *testing.T) {
	dir := t.TempDir()
	fp := filepath.Join(dir, "s.json")
	r := New(Config{PersistPath: fp, Available: func() []string { return []string{"u1", "u2", "u3"} }})
	r.BindForModel("k1", "u2", "cn:m")
	r.BindForModel("k1", "u1", "cn:m")
	r.StopGC()

	r2 := New(Config{PersistPath: fp, Available: func() []string { return []string{"u1", "u2", "u3"} }})
	defer r2.StopGC()
	// 模拟 Redis 已先恢复单值 u1。
	r2.mu.Lock()
	r2.entries["k1"] = entry{uids: []string{"u1"}, lastActive: time.Now()}
	r2.mu.Unlock()
	if n := r2.LoadFromFile(); n != 1 {
		t.Fatalf("LoadFromFile merged count = %d want 1", n)
	}
	r2.mu.RLock()
	uids := append([]string(nil), r2.entries["k1"].uids...)
	r2.mu.RUnlock()
	if len(uids) != 2 || uids[0] != "u1" || uids[1] != "u2" {
		t.Fatalf("合并后 MRU = %v want [u1 u2]", uids)
	}
}
