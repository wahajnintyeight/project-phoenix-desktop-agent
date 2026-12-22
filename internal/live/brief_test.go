package live

import (
	"image"
	"strings"
	"testing"

	"phoenix/internal/perception"
)

func TestSharingOneWindowNamesNoOtherWindow(t *testing.T) {
	bounds := image.Rect(0, 0, 800, 600)
	frame := &perception.Frame{Bounds: bounds, Foreground: 2, Windows: []perception.Window{
		{Handle: 2, PID: 20, App: "mail.exe", Title: "Salary review", Rect: bounds},
		{Handle: 1, PID: 10, App: "notepad.exe", Title: "shared.txt", Rect: bounds},
	}}
	view := perception.NewTransform(bounds, 1280)
	var m memory
	m.instruct("tidy the notes")

	one := m.brief(briefing{mode: Act, scope: perception.ScopeWindow, pid: 10, frame: frame, view: view, fresh: true})
	if strings.Contains(one, "Salary") || strings.Contains(one, "mail.exe") {
		t.Errorf("a window that is not shared was named:\n%s", one)
	}
	if !strings.Contains(one, "not shared") {
		t.Errorf("the model should still learn that something else is in front:\n%s", one)
	}
	whole := m.brief(briefing{mode: Act, scope: perception.ScopeMonitor, frame: frame, view: view, fresh: true})
	if !strings.Contains(whole, "Salary review") || !strings.Contains(whole, "shared.txt") {
		t.Errorf("sharing a monitor should list its windows:\n%s", whole)
	}
}
