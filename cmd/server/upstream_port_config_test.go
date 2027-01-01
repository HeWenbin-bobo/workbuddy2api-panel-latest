package main

import "testing"

func TestBudgetAndJitterRejectBadValues(t *testing.T) {
	c := Default()
	c.Budget.DailyCreditLimit = -1
	if err := c.normalize(); err == nil {
		t.Fatal("negative budget should fail")
	}
	c = Default()
	c.Schedule.JitterMinutes = 1441
	if err := c.normalize(); err == nil {
		t.Fatal("jitter over a day should fail")
	}
	c = Default()
	c.Alerting.Enabled = true
	if err := c.normalize(); err == nil {
		t.Fatal("alerting without webhook should fail")
	}
	c = Default()
	c.InboundChatLimit.PerMin = -1
	if err := c.normalize(); err == nil {
		t.Fatal("negative inbound rate should fail")
	}
	c = Default()
	c.InboundChatLimit.Burst = 1
	if err := c.normalize(); err == nil {
		t.Fatal("burst without a rate must fail instead of pretending to limit")
	}
	c = Default()
	c.InboundChatLimit.MaxConcurrent = 1
	if err := c.normalize(); err != nil {
		t.Fatalf("concurrency-only limit should be valid: %v", err)
	}
}
