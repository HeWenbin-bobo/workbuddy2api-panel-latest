package server

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/reqlog"
)

// issue #440 残余盲区（上游 52d33aba5 只修了归档/事件表，漏了 Prometheus）：
// HTTP 200 流内失败（SawErrorFrame/工具参数不完整）或客户端断连时，st.status 保持 200 不可改、
// st.outcome 记为 stream_error/interrupted——Prometheus /metrics 的 success 计数必须与归档 e.OK、
// 面板 eventOK 同源按 outcome 判，不能把「传输层 200 但业务失败」计成 success。
func TestPromSuccessMatchesArchiveOKAndOutcome(t *testing.T) {
	cases := []struct {
		name        string
		status      int
		outcome     string
		wantSuccess bool
	}{
		{"200 空 outcome（媒体等非 chat 端点）计成功", 200, "", true},
		{"200 outcome=success 计成功", 200, reqlog.OutcomeSuccess, true},
		{"201 outcome=success 计成功（与归档 2xx 判据同源）", 201, reqlog.OutcomeSuccess, true},
		{"200 流内 error 帧 stream_error 必须计失败", 200, reqlog.OutcomeStreamError, false},
		{"200 客户端中断/异常 finish  interrupted 必须计失败", 200, reqlog.OutcomeInterrupted, false},
		{"200 非正常 outcome 不得算成功", 200, "partial", false},
		{"502 stream_error 计失败", 502, reqlog.OutcomeStreamError, false},
		{"429 空 outcome 计失败", 429, "", false},
		{"400 outcome=success 也不计成功", 400, reqlog.OutcomeSuccess, false},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			model := fmt.Sprintf("m-prom-outcome-case-%d-%d", time.Now().UnixNano(), i)
			noteProm(&chatStat{model: model, mode: "stream", status: tc.status, outcome: tc.outcome, toks: 10}, time.Second)
			var row *ModelStatPayload
			snap := MetricsSnapshotOf()
			for idx := range snap.Models {
				if snap.Models[idx].Model == model {
					row = &snap.Models[idx]
					break
				}
			}
			if row == nil {
				t.Fatalf("快照中找不到模型 %s 的指标行", model)
			}
			if tc.wantSuccess && (row.Success != 1 || row.Failed != 0) {
				t.Fatalf("期望 success=1 failed=0，实际 Success=%d Failed=%d（status=%d outcome=%q）", row.Success, row.Failed, tc.status, tc.outcome)
			}
			if !tc.wantSuccess && (row.Failed != 1 || row.Success != 0) {
				t.Fatalf("期望 success=0 failed=1（不能假绿），实际 Success=%d Failed=%d（status=%d outcome=%q）", row.Success, row.Failed, tc.status, tc.outcome)
			}

			// 同时验证导出的 Prometheus 文本 wb2api_model_requests_total{model=...,status=...} 同值
			wantLabel := fmt.Sprintf(`status="%s"`, map[bool]string{true: "success", false: "failed"}[tc.wantSuccess])
			found := false
			out := writePromMetrics(MetricsSnapshotOf(), nil, 0, 0, false)
			for _, l := range strings.Split(out, "\n") {
				if strings.HasPrefix(l, "wb2api_model_requests_total{") && strings.Contains(l, `model="`+model+`"`) {
					if strings.Contains(l, wantLabel) {
						if !strings.HasSuffix(strings.TrimSpace(l), "1") {
							t.Fatalf("导出指标行值应为 1：%s", l)
						}
						found = true
					}
				}
			}
			if !found {
				t.Fatalf("导出指标文本未找到 %s %s 对应行", model, wantLabel)
			}
		})
	}
}
