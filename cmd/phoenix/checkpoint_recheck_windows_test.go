//go:build windows

package main

import "testing"

func TestApprovalStillCovers(t *testing.T) {
	card := "Click \"Save draft\" on example.com"
	cases := []struct {
		name   string
		now    string
		needed bool
		want   bool
	}{
		{"same step", card, true, true},
		{"page swapped the button for a submit", "Click \"Submit application\" on example.com", true, false},
		{"form values changed", card + "\nEmail: other@example.com", true, false},
		{"no longer a risky step", "", false, true},
	}
	for _, c := range cases {
		got := approvalStillCovers(card, func() (string, bool) { return c.now, c.needed })
		if got != c.want {
			t.Errorf("%s: covers = %v, want %v", c.name, got, c.want)
		}
	}
}
