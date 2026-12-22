package action

import (
	"errors"
	"fmt"
	"image"
	"strings"
	"time"
)

const (
	maxTextRunes = 4000
	maxWaitMs    = 15000
)

// Check validates the shape of an action against the size of the image it refers to.
func Check(a Action, size image.Point) error {
	point := func(x, y *int, what string) error {
		if x == nil || y == nil {
			return fmt.Errorf("%s needs %s", a.Type, what)
		}
		if *x < 0 || *y < 0 || *x >= size.X || *y >= size.Y {
			return fmt.Errorf("%d,%d is outside the %dx%d image", *x, *y, size.X, size.Y)
		}
		return nil
	}
	if a.Type.Pointed() {
		if err := point(a.X, a.Y, "x and y"); err != nil {
			return err
		}
	} else if a.X != nil || a.Y != nil {
		if a.Type == MouseUp || a.Type == Annotate || a.Type == InspectRegion {
			if err := point(a.X, a.Y, "x and y"); err != nil {
				return err
			}
		}
	}
	switch a.Type {
	case Drag:
		return point(a.ToX, a.ToY, "to_x and to_y")
	case MouseDown, MouseUp:
		if b := a.Button; b != "" && b != "left" && b != "right" && b != "middle" {
			return errors.New("button must be left, right or middle")
		}
	case Scroll:
		if a.Direction != "up" && a.Direction != "down" {
			return errors.New("scroll needs direction up or down")
		}
		if a.Amount < 0 || a.Amount > 40 {
			return errors.New("scroll amount must be 1 to 40")
		}
	case HScroll:
		if a.Direction != "left" && a.Direction != "right" {
			return errors.New("horizontal_scroll needs direction left or right")
		}
		if a.Amount < 0 || a.Amount > 40 {
			return errors.New("scroll amount must be 1 to 40")
		}
	case Type:
		if a.Text == "" || len([]rune(a.Text)) > maxTextRunes {
			return fmt.Errorf("type needs text of at most %d characters", maxTextRunes)
		}
		if strings.ContainsRune(a.Text, 0) {
			return errors.New("text contains a null character")
		}
	case KeyPress, Shortcut, KeyDown, KeyUp:
		c, err := ParseChord(a.Keys)
		if err != nil {
			return err
		}
		if Forbidden(c) {
			return fmt.Errorf("%s is reserved for the user", c.Name)
		}
		if (a.Type == KeyDown || a.Type == KeyUp) && len(c.Keys) != 1 {
			return errors.New("key_down and key_up take exactly one key")
		}
	case FocusWindow:
		if !strings.HasPrefix(a.Window, "w-") {
			return errors.New("focus_window needs a window id from the window list, such as w-1234")
		}
	case ActivateApp, LaunchApp:
		if strings.TrimSpace(a.App) == "" || len(a.App) > 100 {
			return errors.New("give the application name in app")
		}
	case Annotate:
		switch a.Shape {
		case "rect", "circle", "arrow", "underline", "text", "bubble":
		default:
			return errors.New("shape must be rect, circle, arrow, underline, text or bubble")
		}
		if a.X == nil || a.Y == nil {
			return errors.New("annotate needs x and y")
		}
		if a.W < 0 || a.H < 0 || a.W > size.X || a.H > size.Y || len([]rune(a.Text)) > 200 {
			return errors.New("annotation is too large")
		}
		if (a.Shape == "text" || a.Shape == "bubble") && a.Text == "" {
			return errors.New("a text annotation needs text")
		}
	case InspectRegion:
		if a.X == nil || a.Y == nil || a.W < 8 || a.H < 8 {
			return errors.New("inspect_region needs x, y, w and h (at least 8 pixels)")
		}
	case DisplayText:
		if strings.TrimSpace(a.Text) == "" || len([]rune(a.Text)) > 600 {
			return errors.New("display_text needs short text")
		}
	case Complete:
		if strings.TrimSpace(a.Text) == "" {
			return errors.New("complete needs text saying what on screen proves the task is done")
		}
	}
	return nil
}

// Forbidden chords are never injected: they stop Phoenix, lock the machine or reach the
// secure desktop, and those decisions belong to the user.
func Forbidden(c Chord) bool {
	switch c.Name {
	case "ctrl+alt+delete", "win+l", "ctrl+alt+escape", "ctrl+alt+backspace":
		return true
	}
	return false
}

// Guard refuses actions that are stale: from another session, from instructions that have
// been replaced, replayed, or too old.
type Guard struct {
	SessionID  string
	Generation uint64
	last       uint64
}

// Admit checks the stamps and records the action id.
func (g *Guard) Admit(a Action, now time.Time) error {
	switch {
	case a.SessionID != g.SessionID:
		return errors.New("action belongs to another session")
	case a.Generation != g.Generation:
		return errors.New("the instruction changed; this action is obsolete")
	case a.ActionID <= g.last:
		return errors.New("duplicate action")
	case !a.Expires.IsZero() && now.After(a.Expires):
		return errors.New("the observation behind this action is too old")
	}
	g.last = a.ActionID
	return nil
}
