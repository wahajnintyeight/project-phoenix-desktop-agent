// Package action is the live session's action protocol: what a model may ask for, how it is
// read from a stream, what is refused, and how input is carried out.
package action

import (
	"fmt"
	"strings"
	"time"
)

// Kind names one primitive.
type Kind string

const (
	Move           Kind = "move"
	Click          Kind = "click"
	DoubleClick    Kind = "double_click"
	RightClick     Kind = "right_click"
	MouseDown      Kind = "mouse_down"
	MouseUp        Kind = "mouse_up"
	Drag           Kind = "drag"
	Scroll         Kind = "scroll"
	HScroll        Kind = "horizontal_scroll"
	Type           Kind = "type"
	KeyDown        Kind = "key_down"
	KeyUp          Kind = "key_up"
	KeyPress       Kind = "key_press"
	Shortcut       Kind = "shortcut"
	FocusWindow    Kind = "focus_window"
	ActivateApp    Kind = "activate_application"
	LaunchApp      Kind = "launch_application"
	WaitForChange  Kind = "wait_for_change"
	InspectRegion  Kind = "inspect_region"
	InspectControl Kind = "inspect_control"
	Annotate       Kind = "annotate"
	ClearMarks     Kind = "clear_annotations"
	DisplayText    Kind = "display_text"
	Takeover       Kind = "request_takeover"
	Complete       Kind = "complete"
	Pause          Kind = "pause"
)

type class int

const (
	classInput   class = iota + 1 // moves the mouse, types, or changes windows
	classObserve                  // only looks
	classTalk                     // only draws or speaks on screen
	classControl                  // changes the session
)

var classes = map[Kind]class{
	Move: classInput, Click: classInput, DoubleClick: classInput, RightClick: classInput,
	MouseDown: classInput, MouseUp: classInput, Drag: classInput, Scroll: classInput, HScroll: classInput,
	Type: classInput, KeyDown: classInput, KeyUp: classInput, KeyPress: classInput, Shortcut: classInput,
	FocusWindow: classInput, ActivateApp: classInput, LaunchApp: classInput,
	WaitForChange: classObserve, InspectRegion: classObserve, InspectControl: classObserve,
	Annotate: classTalk, ClearMarks: classTalk, DisplayText: classTalk,
	Takeover: classControl, Complete: classControl, Pause: classControl,
}

// Input reports whether the action operates the computer. Guide mode refuses these.
func (k Kind) Input() bool { return classes[k] == classInput }

// Keyboard reports whether the action sends keystrokes to the focused window.
func (k Kind) Keyboard() bool {
	return k == Type || k == KeyDown || k == KeyUp || k == KeyPress || k == Shortcut
}

// Pointed reports whether the action needs a screen position.
func (k Kind) Pointed() bool {
	switch k {
	case Move, Click, DoubleClick, RightClick, MouseDown, Drag, Scroll, HScroll, InspectControl:
		return true
	}
	return false
}

// Action is one requested operation. Positions are in the pixels of the image the model was
// shown. The fields after Expect are stamped by the controller and are never read from the
// model.
type Action struct {
	Type      Kind   `json:"type"`
	X         *int   `json:"x,omitempty"`
	Y         *int   `json:"y,omitempty"`
	ToX       *int   `json:"to_x,omitempty"`
	ToY       *int   `json:"to_y,omitempty"`
	W         int    `json:"w,omitempty"`
	H         int    `json:"h,omitempty"`
	Text      string `json:"text,omitempty"`
	Keys      string `json:"keys,omitempty"`
	Button    string `json:"button,omitempty"`
	Direction string `json:"direction,omitempty"`
	Amount    int    `json:"amount,omitempty"`
	Window    string `json:"window,omitempty"`
	App       string `json:"app,omitempty"`
	Shape     string `json:"shape,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Ms        int    `json:"ms,omitempty"`
	Risk      string `json:"risk,omitempty"` // the model's own flag for a consequential step
	Expect    string `json:"expect,omitempty"`

	SessionID  string    `json:"-"`
	Generation uint64    `json:"-"`
	ActionID   uint64    `json:"-"`
	FrameID    uint64    `json:"-"`
	Expires    time.Time `json:"-"`
}

// Describe is the short, safe wording used on screen and in memory. Typed text is counted,
// not repeated.
func (a Action) Describe() string {
	at := ""
	if a.X != nil && a.Y != nil {
		at = fmt.Sprintf(" at %d,%d", *a.X, *a.Y)
	}
	switch a.Type {
	case Type:
		return fmt.Sprintf("type %d characters", len([]rune(a.Text)))
	case KeyPress, KeyDown, KeyUp, Shortcut:
		return fmt.Sprintf("%s %s", strings.ReplaceAll(string(a.Type), "_", " "), a.Keys)
	case LaunchApp, ActivateApp:
		return "open " + a.App
	case FocusWindow:
		return "focus window " + a.Window
	case Scroll, HScroll:
		return "scroll " + a.Direction + at
	case Drag:
		if a.ToX != nil && a.ToY != nil {
			return fmt.Sprintf("drag%s to %d,%d", at, *a.ToX, *a.ToY)
		}
	}
	return strings.ReplaceAll(string(a.Type), "_", " ") + at
}

// Signature identifies an action for loop detection; nearby clicks count as the same.
func (a Action) Signature() string {
	bucket := func(p *int) int {
		if p == nil {
			return -1
		}
		return *p / 16
	}
	return fmt.Sprintf("%s|%d|%d|%d|%d|%s|%s|%s|%s|%s", a.Type, bucket(a.X), bucket(a.Y), bucket(a.ToX), bucket(a.ToY), a.Keys, a.Text, a.App, a.Window, a.Direction)
}
