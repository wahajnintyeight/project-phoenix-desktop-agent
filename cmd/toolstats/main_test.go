package main

import "testing"

func TestSummarize(t *testing.T) {
	rows := summarize([]entry{
		{Kind: "tool", Summary: "Browser · click", Status: "completed", Ms: 100},
		{Kind: "tool", Summary: "Browser · click", Status: "failed", Ms: 50},
		{Kind: "tool", Summary: "Browser · click"},
		{Kind: "turn", Summary: "Agent completed", Status: "completed"},
	})
	if len(rows) != 1 {
		t.Fatalf("rows = %+v, want one tool row", rows)
	}
	r := rows[0]
	if r.Calls != 3 || r.Failed != 1 || r.Unknown != 1 || median(r.Durations) != 100 {
		t.Fatalf("row = %+v", r)
	}
}
