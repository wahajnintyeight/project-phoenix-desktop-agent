package main

import (
	"context"
	"image"

	"phoenix/internal/control"
	"phoenix/internal/desktop"
	"phoenix/internal/live"
	"phoenix/internal/perception"
)

// The adapters between a live session and this computer.

func liveWindow(s desktop.Surface) perception.Window {
	return perception.Window{Handle: s.Handle, PID: s.PID, App: s.App, Title: s.Title, Rect: s.Rect, Blocked: s.Blocked, Own: s.Own}
}

// liveView tells perception what is on the desktop.
type liveView struct{}

func (liveView) Foreground() uintptr { return desktop.Foreground() }
func (liveView) Cursor() image.Point { return desktop.CursorPos() }

func (liveView) Windows() []perception.Window {
	surfaces := desktop.Surfaces()
	out := make([]perception.Window, 0, len(surfaces))
	for _, s := range surfaces {
		// Phoenix's pill and panel never appear in captures, so there is nothing to mask.
		// Clicks on them are still refused: that check asks which window is really there.
		if s.Own && desktop.HiddenFromCapture(s.Handle) {
			continue
		}
		out = append(out, liveWindow(s))
	}
	return out
}

// liveComputer is live.Computer: input goes through the emergency latch.
type liveComputer struct {
	*control.Gate
	inspector *desktop.Inspector
}

func newLiveComputer() *liveComputer {
	return &liveComputer{Gate: control.NewGate(desktop.Injector{}, desktop.CursorPos), inspector: desktop.NewInspector()}
}

func (c *liveComputer) close() {
	c.Halt()
	c.inspector.Close()
}

func (c *liveComputer) Foreground() uintptr { return desktop.Foreground() }

func (c *liveComputer) Window(handle uintptr) (perception.Window, bool) {
	s, ok := desktop.Describe(handle)
	return liveWindow(s), ok
}

func (c *liveComputer) WindowAt(p image.Point) (perception.Window, bool) {
	s, ok := desktop.RootAt(p)
	return liveWindow(s), ok
}

func (c *liveComputer) Focus(handle uintptr) error { return desktop.Focus(handle) }

func (c *liveComputer) Launch(ctx context.Context, name string) (string, error) {
	return desktop.LaunchByName(ctx, name)
}

func liveControl(c desktop.Control, err error) (live.Control, error) {
	return live.Control{Name: c.Name, Role: c.Role, Password: c.Password}, err
}

func (c *liveComputer) ControlAt(p image.Point) (live.Control, error) {
	return liveControl(c.inspector.At(p))
}

func (c *liveComputer) FocusedControl() (live.Control, error) {
	return liveControl(c.inspector.Focused())
}
