package live

import (
	"context"
	"testing"
	"time"

	"phoenix/internal/action"
	"phoenix/internal/perception"
)

func TestFinishedSessionEndsAfterAWhile(t *testing.T) {
	d := newDesk().wrap()
	m := &fakeModel{turns: []step{
		says(`{"type":"complete","text":"first done"}`),
		says(`{"type":"complete","text":"follow-up done"}`),
	}}
	c, err := New(Config{SessionID: "s1", Screen: d, Computer: d, Model: m, UI: &fakeUI{}, Scope: perception.ScopeMonitor,
		Speed: action.Instant, DoneLinger: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(context.Background(), "do it"); err != nil {
		t.Fatal(err)
	}
	defer c.Stop()
	until(t, "completion", func() bool { return c.Snapshot().State == Completed })
	c.Steer("one more thing")
	until(t, "the follow-up", func() bool { return len(m.prompts()) == 2 && c.Snapshot().State == Completed })
	select {
	case <-c.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("a finished session kept running")
	}
	if c.Snapshot().State != Stopped {
		t.Errorf("state %s", c.Snapshot().State)
	}
}
