package proxypool

import (
	"strings"
	"testing"
	"time"
)

// TestSwitchBlockedAlertSamplesBlockedAccounts 告警样本必须来自本轮真正被阻塞的
// 账号，而不是从今天已经换线成功的 Switches 记录里随便挑。否则出现「每日换线额度
// 已用完 N 个」却无样本，或样本指向已经成功迁走的其他账号，排障会被带偏。
func TestSwitchBlockedAlertSamplesBlockedAccounts(t *testing.T) {
	m, a, b, _ := setupSwitchPool(t)
	// u1 今天已成功换线一次，额度用完后 b 又不健康：本轮 u1 被 blocked_cap。
	setSwitchCfg(t, m, 1, nil)
	markUnhealthy(m, a, time.Now().Add(-DefaultSwitchUnhealthyGrace-time.Minute))
	if n, _, err := m.RepairSwitches(); err != nil || n != 1 {
		t.Fatalf("首次换线：n=%d err=%v", n, err)
	}
	// 再造一个已换线但本轮不阻塞的账号，制造「旧实现会把它误当样本」的条件。
	m.mu.Lock()
	d := m.copyLocked()
	d.Bindings["u2"] = Binding{Mode: "fixed", ProxyID: "cccc"}
	d.Switches["u2"] = switchRec{Day: switchDay(time.Now()), Count: 1, At: time.Now(), From: "aaaa", To: "cccc", Reason: "unhealthy"}
	if err := m.commitLocked(d); err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	m.health[b] = health{status: "unhealthy", unhealthySince: time.Now().Add(-DefaultSwitchUnhealthyGrace - time.Minute)}
	m.health["cccc"] = health{status: "healthy"}
	m.mu.Unlock()

	if n, skipped, err := m.RepairSwitches(); err != nil || n != 0 || skipped != 1 {
		t.Fatalf("阻塞轮：n=%d skipped=%d err=%v", n, skipped, err)
	}
	msg := m.SwitchBlockedAlert()
	if !strings.Contains(msg, "每日换线额度已用完 1 个") {
		t.Fatalf("告警应报 blocked_cap=1: %q", msg)
	}
	if !strings.Contains(msg, "u1") || strings.Contains(msg, "u2") {
		t.Fatalf("样本 UID 应只含本轮阻塞者 u1，不含已换线的 u2: %q", msg)
	}
}
