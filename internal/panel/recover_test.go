package panel

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/scheduler"
)

// syncBuffer 并发安全的日志缓冲：后台 goroutine 写、测试主线程读，必须加锁（-race）。
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// 面板手动触发的全量任务 goroutine 带 recover：任务内部 panic 不能让整个进程退出
// （Go 未捕获 panic 会终止进程），也不能让 batchRunning 闸门卡死（finishBatch 仍要归还）。
func TestPanelManualBatchRecoversPanic(t *testing.T) {
	var buf syncBuffer
	old := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(old) })

	// 未装配 Pool 的调度器：runCheckin 一进门就会因 nil Pool 解引用 panic，
	// 正好模拟任务内部的运行时 panic。
	s := scheduler.New(scheduler.Config{})
	p := New(Config{Version: "test", APIKey: "test-key", Scheduler: s})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/panel/api/checkin_all", nil)
	req.Header.Set("Authorization", "Bearer test-key")
	p.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("checkin_all status=%d body=%s", rec.Code, rec.Body.String())
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !p.batchRunning.Load() && strings.Contains(buf.String(), "panel checkinAll panic") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("panic 未被 recover 或闸门未归还：log=%q batchRunning=%v", buf.String(), p.batchRunning.Load())
}
