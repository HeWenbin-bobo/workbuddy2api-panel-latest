// inboundlimiter.go 可选的入站 chat 令牌桶与并发闸；默认全零关闭。
package server

import (
	"context"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type InboundChatLimitConfig struct {
	PerMin        int `json:"per_min"`
	Burst         int `json:"burst"`
	MaxConcurrent int `json:"max_concurrent"`
}

type inboundChatLimiter struct {
	mu       sync.Mutex
	cfg      InboundChatLimitConfig
	perMin   int
	burst    float64
	maxConc  int
	tokens   float64
	last     time.Time
	inflight int
	disabled bool
}

func newInboundChatLimiter(c InboundChatLimitConfig) *inboundChatLimiter {
	l := &inboundChatLimiter{disabled: true, last: time.Now()}
	l.tokens = float64(c.Burst)
	if l.tokens <= 0 {
		l.tokens = float64(max(c.PerMin, 1))
	}
	l.configureLocked(c)
	return l
}

// configureLocked 与 acquire/release 共用同一把锁：热更不跨代复制计数，
// 已占用槽位的 release 永远归还到同一个运行态对象。
func (l *inboundChatLimiter) configureLocked(c InboundChatLimitConfig) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cfg == c {
		return
	}
	l.cfg = c
	l.perMin = max(c.PerMin, 0)
	l.maxConc = max(c.MaxConcurrent, 0)
	l.burst = float64(c.Burst)
	if l.burst <= 0 {
		l.burst = float64(max(l.perMin, 1))
	}
	l.tokens = min(l.tokens, l.burst)
	l.disabled = c.PerMin <= 0 && c.Burst <= 0 && c.MaxConcurrent <= 0
	if l.last.IsZero() {
		l.last = time.Now()
	}
}

func (l *inboundChatLimiter) acquire() (func(), int, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.disabled {
		return func() {}, 0, true
	}
	now := time.Now()
	if l.perMin > 0 {
		l.tokens = math.Min(l.burst, l.tokens+now.Sub(l.last).Seconds()*float64(l.perMin)/60)
	}
	l.last = now
	if l.maxConc > 0 && l.inflight >= l.maxConc {
		return nil, 2, false
	}
	if l.perMin > 0 {
		if l.tokens < 1 {
			return nil, max(1, int(math.Ceil((1-l.tokens)*60/float64(l.perMin)))), false
		}
		l.tokens--
	}
	l.inflight++
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			l.inflight = max(0, l.inflight-1)
			l.mu.Unlock()
		})
	}, 0, true
}

type inboundChatAdmittedKey struct{}

func (h *Handler) inboundRejection() (func(), int, bool) {
	lim := h.inboundLimiter.Load()
	if lim == nil {
		return func() {}, 0, true
	}
	return lim.acquire()
}

func (h *Handler) admitInboundChat(w http.ResponseWriter) (func(), bool) {
	release, retry, ok := h.inboundRejection()
	if !ok {
		w.Header().Set("Retry-After", strconv.Itoa(retry))
		writeOpenAIError(w, http.StatusTooManyRequests, "rate_limit_exceeded",
			"chat request rate limited; retry after "+strconv.Itoa(retry)+"s")
		return nil, false
	}
	return release, true
}

func (h *Handler) admitInboundChatRequest(w http.ResponseWriter, r *http.Request) {
	if release, ok := h.admitInboundChat(w); !ok {
		return
	} else {
		defer release()
	}
	if admitted, _ := r.Context().Value(inboundChatAdmittedKey{}).(bool); admitted {
		h.chatCompletions(w, r)
		return
	}
	ctx := context.WithValue(r.Context(), inboundChatAdmittedKey{}, true)
	h.chatCompletions(w, r.WithContext(ctx))
}

func (h *Handler) SetInboundChatLimit(c InboundChatLimitConfig) {
	if h == nil {
		return
	}
	lim := h.inboundLimiter.Load()
	if lim == nil {
		lim = newInboundChatLimiter(c)
		if !h.inboundLimiter.CompareAndSwap(nil, lim) {
			lim = h.inboundLimiter.Load()
		} else {
			return
		}
	}
	lim.configureLocked(c)
}
