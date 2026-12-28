// persist.go 会话粘性绑定的本地 JSON 落盘（重启不丢前缀缓存粘性）。
//
// 借鉴上游 PR #453（4ecb9e1），按本仓 MRU 与 safefile 纪律实现：
//   - 背景：未配 Upstash 时 redisstore 为 Noop，绑定只在内存，升级/重启后每段会话
//     第一轮重新选号，上游按账号隔离的前缀缓存整段 miss；
//   - 路径：由 main 注入 Config.PersistPath（stateSibling(state_file, "session-sticky.json")）；
//     PersistPath 为空 = 不落盘（裸 New 与测试零影响）；
//   - 写：持久 timer 复用 Reset 做「去抖 + 最大延迟上限」节流（PersistDebounce 默认 2s、
//     PersistMaxWait 默认 15s）——持续流量下也不会被纯尾随去抖无限顺延而整进程不落盘；
//     flushPersist 用独立 persistWrite 串行化写盘（锁序恒为 persistWrite → r.mu，
//     r.mu 内绝不拿 persistWrite），保证旧快照绝不会在 StopGC 最终冲盘之后 rename 覆盖；
//     写盘用 safefile.Write（tmp + fsync + rename 原子替换，不生成 .bak，防旧绑定复活）；
//   - 读：LoadFromFile 在 SetTTLFor 之后调用；与 LoadFromStore（Redis）共存时，已存在的 key
//     保留现有 lead 不变、把本地文件里的额外 MRU 候选尾部合并进来；过期条目按模型 TTL 丢弃，
//     损坏 JSON 忽略不阻断启动；
//   - 只存 key → 候选 uids / lastActive / model，不含任何消息正文或令牌。
package session

import (
	"encoding/json"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/safefile"
)

const persistVersion = 1

type persistEntry struct {
	UIDs       []string  `json:"uids"`
	LastActive time.Time `json:"last_active"`
	Model      string    `json:"model,omitempty"`
}

type persistFile struct {
	Version int                     `json:"version"`
	SavedAt time.Time               `json:"saved_at"`
	Entries map[string]persistEntry `json:"entries"`
}

// LoadFromFile 启动时恢复本地落盘的绑定，返回新载入（或合并了候选）的条数。
// 调用时机：SetTTLFor 之后、接流之前。
func (r *Router) LoadFromFile() int {
	if r == nil {
		return 0
	}
	path := r.cfg.PersistPath
	if path == "" {
		return 0
	}
	raw, err := safefile.Read(path, nil)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("WARN: [session] 读本地粘性绑定文件失败 %s: %v", path, err)
		}
		return 0
	}
	var f persistFile
	if err := json.Unmarshal(raw, &f); err != nil || f.Version != persistVersion {
		log.Printf("WARN: [session] 本地粘性绑定文件格式/版本不符，忽略: %s", path)
		return 0
	}
	now := time.Now()
	r.mu.Lock()
	loaded, dropped := 0, 0
	for key, pe := range f.Entries {
		if key == "" {
			continue
		}
		seen := make(map[string]bool, len(pe.UIDs))
		uids := make([]string, 0, len(pe.UIDs))
		for _, u := range pe.UIDs {
			u = strings.TrimSpace(u)
			if u != "" && !seen[u] {
				seen[u] = true
				uids = append(uids, u)
			}
		}
		if len(uids) == 0 || pe.LastActive.IsZero() || now.Sub(pe.LastActive) > r.ttlForModel(pe.Model) {
			dropped++
			continue
		}
		if cur, exists := r.entries[key]; exists {
			// 已由 LoadFromStore（Redis）恢复：保留现有 lead 不覆盖，把本地多出的 MRU 候选并入尾部。
			merged := append([]string(nil), cur.uids...)
			has := map[string]bool{}
			for _, u := range merged {
				has[u] = true
			}
			for _, u := range uids {
				if !has[u] {
					merged = append(merged, u)
					has[u] = true
				}
			}
			merged = r.clampDepth(merged)
			changed := len(merged) != len(cur.uids)
			la := cur.lastActive
			if pe.LastActive.After(la) {
				la = pe.LastActive
			}
			r.entries[key] = entry{uids: merged, lastActive: la, model: pe.Model}
			if changed {
				loaded++
			}
			continue
		}
		r.entries[key] = entry{uids: r.clampDepth(uids), lastActive: pe.LastActive, model: pe.Model}
		loaded++
	}
	r.mu.Unlock()
	if loaded > 0 || dropped > 0 {
		log.Printf("[session] 从本地文件恢复 %d 条粘性绑定（跳过过期/无效 %d 条）: %s", loaded, dropped, path)
	}
	return loaded
}

// schedulePersistLocked 排/顺延一次落盘（持 r.mu 调用；只碰 timer 字段，绝不在此拿 persistWrite）。
// 去抖上限封顶：距上次落盘已达 PersistMaxWait 时立即（0 延迟）落盘，防持续流量下纯尾随去抖饥饿。
func (r *Router) schedulePersistLocked() {
	if r.cfg.PersistPath == "" || r.closed {
		return
	}
	d := r.cfg.PersistDebounce
	if d <= 0 {
		d = 2 * time.Second
	}
	maxW := r.cfg.PersistMaxWait
	if maxW <= 0 {
		maxW = 15 * time.Second
	}
	wait := d
	if r.persistDirtyAt.IsZero() {
		r.persistDirtyAt = time.Now()
	}
	// 距本轮首次脏已过 maxW 时立即落盘（rem 最小 0），防止首次落盘前或持续流量下无限顺延。
	rem := maxW - time.Since(r.persistDirtyAt)
	if rem < 0 {
		rem = 0
	}
	if rem < wait {
		wait = rem
	}
	if r.persistTimer == nil {
		r.persistTimer = time.AfterFunc(wait, r.flushPersist)
	} else {
		// 复用同一个 Timer，不在热路径反复 Stop+新建分配 runtimeTimer。
		r.persistTimer.Reset(wait)
	}
}

// flushPersist 把当前未过期的绑定原子写盘。
// persistWrite 串行化多个并发调用（定时器回调与 StopGC 最终冲盘），保证按取快照先后顺序落盘。
func (r *Router) flushPersist() {
	if r == nil || r.cfg.PersistPath == "" {
		return
	}
	r.persistWrite.Lock()
	defer r.persistWrite.Unlock()

	r.mu.Lock()
	now := time.Now()
	out := persistFile{Version: persistVersion, SavedAt: now, Entries: map[string]persistEntry{}}
	for key, e := range r.entries {
		if now.Sub(e.lastActive) > r.ttlForModel(e.model) {
			continue
		}
		out.Entries[key] = persistEntry{
			UIDs:       append([]string(nil), e.uids...),
			LastActive: e.lastActive,
			Model:      e.model,
		}
	}
	r.mu.Unlock()

	raw, err := json.Marshal(out)
	if err == nil {
		if dir := filepath.Dir(r.cfg.PersistPath); dir != "" && dir != "." {
			err = os.MkdirAll(dir, 0o700)
		}
	}
	if err == nil {
		err = safefile.Write(r.cfg.PersistPath, raw, fs.FileMode(0o600))
	}
	if err != nil {
		log.Printf("WARN: [session] 粘性绑定写盘失败 %s: %v", r.cfg.PersistPath, err)
		return
	}
	r.mu.Lock()
	r.lastPersistAt = time.Now()
	r.persistDirtyAt = time.Time{}
	r.mu.Unlock()
}
