// Package control keeps the human in charge: an emergency latch in front of the input devices
// and detection of the user's own mouse and keyboard. Nothing here depends on a model, the
// network or the chat.
package control

import (
	"errors"
	"image"
	"sync"
	"sync/atomic"
)

// Device is the raw mouse and keyboard.
type Device interface {
	Move(image.Point) error
	Button(button string, down bool) error
	Wheel(notches int, horizontal bool) error
	Key(vk uint16, down bool) error
	Rune(rune) error
}

// ErrHalted is returned for any input attempted after the latch closed.
var ErrHalted = errors.New("input is halted: the user has control")

// Gate is the only path from a session to the devices. It remembers what is held down, and
// closing it releases everything. The mutex is held while injecting, so no press can slip in
// after Halt returns.
type Gate struct {
	mu       sync.Mutex
	device   Device
	position func() image.Point
	halted   atomic.Bool
	buttons  map[string]bool
	keys     []uint16
}

// NewGate starts closed; Open lets input through.
func NewGate(d Device, position func() image.Point) *Gate {
	g := &Gate{device: d, position: position, buttons: map[string]bool{}}
	g.halted.Store(true)
	return g
}

// Trip closes the latch without waiting for anything. It is what an input hook calls:
// Windows runs those hooks while an injection is waiting on them, so taking the lock there
// could deadlock. Follow it with Halt, from another goroutine, to release what is held.
func (g *Gate) Trip() { g.halted.Store(true) }

// Open allows input again.
func (g *Gate) Open() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.halted.Store(false)
}

// Halt closes the latch and releases every held button and key.
func (g *Gate) Halt() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.halted.Store(true)
	g.releaseLocked()
}

// Release lets go of everything held without closing the latch, for the end of a batch.
func (g *Gate) Release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.releaseLocked()
}

func (g *Gate) releaseLocked() {
	for b := range g.buttons {
		_ = g.device.Button(b, false)
		delete(g.buttons, b)
	}
	for i := len(g.keys) - 1; i >= 0; i-- {
		_ = g.device.Key(g.keys[i], false)
	}
	g.keys = g.keys[:0]
}

// Halted reports the latch state.
func (g *Gate) Halted() bool {
	return g.halted.Load()
}

// Held reports how many buttons and keys are down.
func (g *Gate) Held() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.buttons) + len(g.keys)
}

// Position is the pointer position.
func (g *Gate) Position() image.Point { return g.position() }

func (g *Gate) do(f func() error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.halted.Load() {
		return ErrHalted
	}
	return f()
}

// Move moves the pointer.
func (g *Gate) Move(p image.Point) error { return g.do(func() error { return g.device.Move(p) }) }

// Button presses or releases a mouse button. A release after Halt is already done, so it
// succeeds.
func (g *Gate) Button(button string, down bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	halted := g.halted.Load()
	if !down && !g.buttons[button] && halted {
		return nil
	}
	if down && halted {
		return ErrHalted
	}
	if err := g.device.Button(button, down); err != nil {
		return err
	}
	if down {
		g.buttons[button] = true
	} else {
		delete(g.buttons, button)
	}
	return nil
}

// Wheel scrolls.
func (g *Gate) Wheel(notches int, horizontal bool) error {
	return g.do(func() error { return g.device.Wheel(notches, horizontal) })
}

// Key presses or releases a key.
func (g *Gate) Key(vk uint16, down bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	held := -1
	for i, k := range g.keys {
		if k == vk {
			held = i
		}
	}
	if g.halted.Load() {
		if !down && held < 0 {
			return nil
		}
		return ErrHalted
	}
	if err := g.device.Key(vk, down); err != nil {
		return err
	}
	switch {
	case down && held < 0:
		g.keys = append(g.keys, vk)
	case !down && held >= 0:
		g.keys = append(g.keys[:held], g.keys[held+1:]...)
	}
	return nil
}

// Rune types one character.
func (g *Gate) Rune(ch rune) error { return g.do(func() error { return g.device.Rune(ch) }) }
