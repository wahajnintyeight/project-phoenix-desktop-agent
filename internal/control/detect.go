package control

import "time"

// Signal is what the user's own input asks for.
type Signal int

const (
	None          Signal = iota
	TookMouse            // the user moved or clicked the mouse
	TookKeyboard         // the user pressed a key
	StopRequested        // double Escape or the stop shortcut
)

const (
	moveThreshold = 14 // pixels of real movement within moveWindow; ignores sensor jitter
	moveWindow    = 300 * time.Millisecond
	escapeWindow  = time.Second
)

// Detector decides, from low-level input events, whether the user has taken over. Events
// carrying Phoenix's own marker are ignored.
type Detector struct {
	Marker uintptr
	// StopKey is a second virtual key that stops together with Ctrl+Alt; Escape always does.
	StopKey uint32

	travelX, travelY int
	travelAt         time.Time
	lastX, lastY     int
	haveLast         bool
	escapeAt         time.Time
	ctrl, alt        bool
}

// Mouse handles a mouse event. move is true for movement, false for buttons and wheel.
func (d *Detector) Mouse(x, y int, move bool, extra uintptr, now time.Time) Signal {
	if extra == d.Marker {
		d.lastX, d.lastY, d.haveLast = x, y, true
		d.travelX, d.travelY = 0, 0
		return None
	}
	if !move {
		return TookMouse
	}
	if !d.haveLast {
		d.lastX, d.lastY, d.haveLast = x, y, true
		return None
	}
	if now.Sub(d.travelAt) > moveWindow {
		d.travelX, d.travelY, d.travelAt = 0, 0, now
	}
	d.travelX += x - d.lastX
	d.travelY += y - d.lastY
	d.lastX, d.lastY = x, y
	if d.travelX*d.travelX+d.travelY*d.travelY >= moveThreshold*moveThreshold {
		d.travelX, d.travelY = 0, 0
		return TookMouse
	}
	return None
}

// Key handles a keyboard event.
func (d *Detector) Key(vk uint32, down bool, extra uintptr, now time.Time) Signal {
	if extra == d.Marker {
		return None
	}
	switch vk {
	case 0x11, 0xa2, 0xa3:
		d.ctrl = down
	case 0x12, 0xa4, 0xa5:
		d.alt = down
	}
	if !down {
		return None
	}
	if d.ctrl && d.alt && (vk == 0x1b || d.StopKey != 0 && vk == d.StopKey) {
		return StopRequested
	}
	if vk == 0x1b {
		if !d.escapeAt.IsZero() && now.Sub(d.escapeAt) <= escapeWindow {
			d.escapeAt = time.Time{}
			return StopRequested
		}
		d.escapeAt = now
	}
	return TookKeyboard
}
