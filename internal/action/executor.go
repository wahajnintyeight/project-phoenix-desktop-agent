package action

import (
	"context"
	"errors"
	"image"
	"math"
	"time"
)

// Input is the mouse and keyboard. The control gate implements it; it refuses everything once
// the user has taken over.
type Input interface {
	Move(image.Point) error
	Button(button string, down bool) error
	Wheel(notches int, horizontal bool) error
	Key(vk uint16, down bool) error
	Rune(rune) error
	Position() image.Point
}

// Speed is how fast the pointer is animated. It is presentation only.
type Speed string

const (
	Instant Speed = "instant"
	Fast    Speed = "fast"
	Natural Speed = "natural"
)

func (s Speed) travel(distance float64) time.Duration {
	var limit, perPixel time.Duration
	switch s {
	case Instant:
		return 0
	case Natural:
		limit, perPixel = 350*time.Millisecond, 400*time.Microsecond
	default:
		limit, perPixel = 120*time.Millisecond, 120*time.Microsecond
	}
	return min(limit, time.Duration(distance)*perPixel)
}

// Executor turns an approved action into input. Positions are physical desktop pixels.
type Executor struct {
	Input Input
	Speed Speed
	Moved func(image.Point) // the agent cursor indicator follows this
	Press func(image.Point) // click pulse
	// Check is called before every button press and between typed chunks; a non-nil result
	// stops the action.
	Check func() error
}

func (e *Executor) check(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if e.Check != nil {
		return e.Check()
	}
	return nil
}

func pause(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// glide animates the pointer to p, checking for cancellation on every step.
func (e *Executor) glide(ctx context.Context, p image.Point, minimum time.Duration) error {
	from := e.Input.Position()
	d := p.Sub(from)
	total := max(e.Speed.travel(math.Hypot(float64(d.X), float64(d.Y))), minimum)
	const frame = 8 * time.Millisecond
	steps := int(total / frame)
	for i := 1; i < steps; i++ {
		t := float64(i) / float64(steps)
		t = t * t * (3 - 2*t) // ease in and out
		q := from.Add(image.Pt(int(float64(d.X)*t), int(float64(d.Y)*t)))
		if err := e.Input.Move(q); err != nil {
			return err
		}
		if e.Moved != nil {
			e.Moved(q)
		}
		if err := pause(ctx, frame); err != nil {
			return err
		}
	}
	if err := e.Input.Move(p); err != nil {
		return err
	}
	if e.Moved != nil {
		e.Moved(p)
	}
	return ctx.Err()
}

func (e *Executor) click(ctx context.Context, button string, times int, p image.Point) error {
	for i := 0; i < times; i++ {
		if err := e.check(ctx); err != nil {
			return err
		}
		if err := e.Input.Button(button, true); err != nil {
			return err
		}
		err := e.Input.Button(button, false)
		if err != nil {
			return err
		}
		if e.Press != nil {
			e.Press(p)
		}
		if i+1 < times {
			if err := pause(ctx, 60*time.Millisecond); err != nil {
				return err
			}
		}
	}
	return nil
}

// Run performs one input action. at and to are the resolved points of pointed actions.
func (e *Executor) Run(ctx context.Context, a Action, at, to image.Point) error {
	if err := e.check(ctx); err != nil {
		return err
	}
	button := a.Button
	if button == "" {
		button = "left"
	}
	if a.Type.Pointed() && a.Type != InspectControl {
		if err := e.glide(ctx, at, 0); err != nil {
			return err
		}
	}
	switch a.Type {
	case Move:
		return nil
	case Click:
		return e.click(ctx, button, 1, at)
	case DoubleClick:
		return e.click(ctx, button, 2, at)
	case RightClick:
		return e.click(ctx, "right", 1, at)
	case MouseDown:
		if err := e.check(ctx); err != nil {
			return err
		}
		return e.Input.Button(button, true)
	case MouseUp:
		if a.X != nil && a.Y != nil {
			if err := e.glide(ctx, at, 0); err != nil {
				return err
			}
		}
		return e.Input.Button(button, false)
	case Drag:
		if err := e.check(ctx); err != nil {
			return err
		}
		if err := e.Input.Button(button, true); err != nil {
			return err
		}
		// Released on every path: an interrupted drag must not leave the button held.
		defer func() { _ = e.Input.Button(button, false) }()
		// Applications need a few intermediate moves to see a drag at all.
		if err := pause(ctx, 30*time.Millisecond); err != nil {
			return err
		}
		if err := e.glide(ctx, to, 120*time.Millisecond); err != nil {
			return err
		}
		return pause(ctx, 30*time.Millisecond)
	case Scroll, HScroll:
		n := a.Amount
		if n == 0 {
			n = 3
		}
		if a.Direction == "down" || a.Direction == "left" {
			n = -n
		}
		return e.Input.Wheel(n, a.Type == HScroll)
	case Type:
		return e.typeText(ctx, a.Text)
	case KeyPress, Shortcut:
		c, err := ParseChord(a.Keys)
		if err != nil {
			return err
		}
		return e.chord(ctx, c)
	case KeyDown, KeyUp:
		c, err := ParseChord(a.Keys)
		if err != nil {
			return err
		}
		return e.Input.Key(c.Keys[0], a.Type == KeyDown)
	}
	return errors.New("this action is not input")
}

func (e *Executor) chord(ctx context.Context, c Chord) error {
	if err := e.check(ctx); err != nil {
		return err
	}
	var down []uint16
	defer func() {
		for i := len(down) - 1; i >= 0; i-- {
			_ = e.Input.Key(down[i], false)
		}
	}()
	for _, k := range c.Keys {
		if err := e.Input.Key(k, true); err != nil {
			return err
		}
		down = append(down, k)
	}
	return nil
}

func (e *Executor) typeText(ctx context.Context, text string) error {
	for i, ch := range []rune(text) {
		if i%24 == 0 {
			if err := e.check(ctx); err != nil {
				return err
			}
			// A short breath lets slow applications keep up.
			if err := pause(ctx, 2*time.Millisecond); err != nil {
				return err
			}
		} else if err := ctx.Err(); err != nil {
			return err
		}
		var err error
		switch ch {
		case '\r':
			continue
		case '\n':
			err = e.chord(ctx, Chord{Keys: []uint16{0x0d}})
		case '\t':
			err = e.chord(ctx, Chord{Keys: []uint16{0x09}})
		default:
			err = e.Input.Rune(ch)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
