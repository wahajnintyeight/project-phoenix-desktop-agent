//go:build windows

package main

import (
	"testing"
	"time"
)

func TestFinishToolActivityRecordsOutcome(t *testing.T) {
	saved := agentActivities
	defer func() { agentActivities = saved }()
	agentActivities = []agentActivity{
		{At: time.Now(), Kind: "tool", Summary: "Browser · click"},
		{At: time.Now(), Kind: "tool", Summary: "Browser · click", Status: "completed", Millis: 5},
		{At: time.Now(), Kind: "tool", Summary: "Browser · read"},
	}
	finishToolActivity("Browser · click", true, 1200)
	if got := agentActivities[0]; got.Status != "failed" || got.Millis != 1200 {
		t.Fatalf("newest unfinished click = %+v, want failed in 1200 ms", got)
	}
	if got := agentActivities[1]; got.Status != "completed" || got.Millis != 5 {
		t.Fatalf("an already finished entry changed: %+v", got)
	}
	if got := agentActivities[2]; got.Status != "" {
		t.Fatalf("a different tool changed: %+v", got)
	}
	finishToolActivity("Browser · read", false, 40)
	if got := agentActivities[2]; got.Status != "completed" {
		t.Fatalf("read = %+v, want completed", got)
	}
}
