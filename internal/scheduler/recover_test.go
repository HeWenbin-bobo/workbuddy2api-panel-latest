package scheduler

import (
	"bytes"
	"context"
	"log"
	"strings"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/pool"
	"github.com/misakano7545/workbuddy2api-panel/internal/upstream"
)

// runBatch 里某类任务 panic 不能带走整个进程/其它任务：recover 兜住并打 ERR 日志。
func TestRunBatchRecoversTaskPanic(t *testing.T) {
	var buf bytes.Buffer
	old := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(old) })

	p := pool.New("")
	s := New(Config{
		Pool:     p,
		Upstream: &upstream.Client{},
		// GrowthRunner 直接 panic 模拟任务内部 nil 解引用。
		GrowthRunner: func() (int, string) { panic("boom-growth") },
	})
	done := make(chan struct{})
	go func() {
		s.runBatch(context.Background(), []taskKind{taskGrowth})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("runBatch 未返回（panic 未被 recover？）")
	}
	out := buf.String()
	if !strings.Contains(out, "scheduler growth panic: boom-growth") {
		t.Fatalf("日志应含 panic 记录，实际：%q", out)
	}
	if !strings.Contains(out, "goroutine") {
		t.Fatalf("日志应含堆栈，实际：%q", out)
	}
}
