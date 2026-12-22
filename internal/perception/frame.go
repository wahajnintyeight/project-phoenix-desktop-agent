// Package perception watches an authorized part of the Windows desktop: it captures frames,
// notices what changed, keeps the coordinate mapping between physical pixels and the image a
// model sees, and hides what the model must not see.
package perception

import (
	"context"
	"image"
	"time"
)

// Scope is what the user chose to share.
type Scope struct {
	Kind    ScopeKind `json:"kind"`
	Monitor int       `json:"monitor"` // index into Displays, for ScopeMonitor
	Window  uintptr   `json:"window"`  // HWND, for ScopeWindow
}

type ScopeKind string

const (
	ScopeMonitor ScopeKind = "monitor" // one monitor
	ScopeDesktop ScopeKind = "desktop" // every monitor
	ScopeWindow  ScopeKind = "window"  // one application window, nothing else
)

// Display is one monitor. Bounds are physical pixels in virtual-desktop coordinates, so they
// can be negative.
type Display struct {
	Index    int             `json:"index"`
	Name     string          `json:"name"`
	Bounds   image.Rectangle `json:"bounds"`
	DPI      int             `json:"dpi"`
	Primary  bool            `json:"primary"`
	Rotation int             `json:"rotation"` // degrees
}

// ScaleFactor is the Windows display scaling (1.5 for 150%).
func (d Display) ScaleFactor() float64 {
	if d.DPI <= 0 {
		return 1
	}
	return float64(d.DPI) / 96
}

// Logical is the size Windows reports to applications that are not DPI aware.
func (d Display) Logical() image.Point {
	s := d.ScaleFactor()
	return image.Pt(int(float64(d.Bounds.Dx())/s+0.5), int(float64(d.Bounds.Dy())/s+0.5))
}

// Window is one top-level window, as needed to mask it and to check what an action would hit.
type Window struct {
	Handle  uintptr         `json:"handle"`
	PID     uint32          `json:"pid"`
	App     string          `json:"app"`
	Title   string          `json:"title"`
	Rect    image.Rectangle `json:"rect"`
	Blocked bool            `json:"blocked"` // never-touch list: hidden from the model
	Own     bool            `json:"own"`     // a Phoenix window
}

// Frame is one observation. Frames handed out by the Engine are private copies.
type Frame struct {
	ID     uint64
	At     time.Time
	Bounds image.Rectangle // physical desktop rectangle the pixels cover
	Pix    []byte          // BGRA, Bounds.Dx()*4 bytes a row

	Display    Display // the monitor the frame is (mostly) on
	Foreground uintptr
	Cursor     image.Point // physical desktop coordinates
	Windows    []Window    // top first
	Changed    []image.Rectangle
	Activity   float64 // fraction of tiles that changed against the previous frame
	Protected  bool    // Windows blanked content it does not allow to be captured
}

// Size is the frame size in physical pixels.
func (f *Frame) Size() image.Point { return f.Bounds.Size() }

// TopAt is the topmost window containing a desktop point, as observed with this frame.
func (f *Frame) TopAt(p image.Point) (Window, bool) { return TopWindow(f.Windows, p) }

// TopWindow returns the first (topmost) window containing p.
func TopWindow(windows []Window, p image.Point) (Window, bool) {
	for _, w := range windows {
		if p.In(w.Rect) {
			return w, true
		}
	}
	return Window{}, false
}

// ForegroundWindow finds the window that had the keyboard when the frame was taken.
func (f *Frame) ForegroundWindow() (Window, bool) {
	for _, w := range f.Windows {
		if w.Handle == f.Foreground {
			return w, true
		}
	}
	return Window{}, false
}

// Raw is one capture, before the engine has looked at it.
type Raw struct {
	Bounds    image.Rectangle
	Pix       []byte // reused between calls when large enough
	Protected bool
}

// Capturer grabs pixels. Implementations are used from one goroutine only.
type Capturer interface {
	// Capture fills dst. changed is false, and dst untouched, when the source knows nothing
	// moved on screen since the previous call.
	Capture(ctx context.Context, dst *Raw) (changed bool, err error)
	Name() string
	Close()
}

// Desktop answers questions about the live desktop that are cheaper than a capture.
type Desktop interface {
	Foreground() uintptr
	Cursor() image.Point
	Windows() []Window // top first, visible, not minimized
}
