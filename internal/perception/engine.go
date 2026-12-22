package perception

import (
	"context"
	"errors"
	"image"
	"sync"
	"time"
)

// Options tunes the capture loop.
type Options struct {
	FPS     int           // capture rate while the screen is changing; default 30
	IdleFPS int           // rate after a quiet period; default 8
	IdleFor time.Duration // how long without change counts as quiet; default 1s
	OnFrame func(cost time.Duration, changed bool)
}

// Engine keeps the latest view of the shared surface. Only two pixel buffers exist, so a slow
// consumer can never build up a backlog: it always gets the newest frame.
type Engine struct {
	capturer Capturer
	desktop  Desktop
	displays func() []Display
	opts     Options

	mu       sync.Mutex
	cur      Raw
	spare    Raw
	id       uint64 // bumped when the content changes
	captured time.Time
	changed  time.Time // when the content last changed
	rects    []image.Rectangle
	activity float64
	err      error
	signal   chan struct{} // closed and replaced after every capture attempt
	wake     chan struct{} // asks for a capture now
	captures uint64
	done     chan struct{}
}

// NewEngine builds an engine. Run starts it.
func NewEngine(c Capturer, d Desktop, displays func() []Display, o Options) *Engine {
	if o.FPS <= 0 || o.FPS > 60 {
		o.FPS = 30
	}
	if o.IdleFPS <= 0 || o.IdleFPS > o.FPS {
		o.IdleFPS = min(8, o.FPS)
	}
	if o.IdleFor <= 0 {
		o.IdleFor = time.Second
	}
	return &Engine{capturer: c, desktop: d, displays: displays, opts: o, signal: make(chan struct{}), wake: make(chan struct{}, 1), done: make(chan struct{})}
}

// Run captures until ctx ends. It owns the capturer and closes it.
func (e *Engine) Run(ctx context.Context) {
	defer close(e.done)
	defer e.capturer.Close()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-e.wake:
		}
		started := time.Now()
		changed, err := e.step(ctx)
		cost := time.Since(started)
		if e.opts.OnFrame != nil && err == nil {
			e.opts.OnFrame(cost, changed)
		}
		e.mu.Lock()
		quiet := time.Since(e.changed)
		e.mu.Unlock()
		rate := e.opts.FPS
		if quiet > e.opts.IdleFor {
			rate = e.opts.IdleFPS
		}
		wait := time.Second/time.Duration(rate) - cost
		if err != nil {
			wait = 250 * time.Millisecond // capture unavailable: locked screen, display change
		}
		// Never spin: leave the processor at least as long as a capture took.
		timer.Reset(max(wait, cost/2, time.Millisecond))
	}
}

func (e *Engine) step(ctx context.Context) (bool, error) {
	// e.spare belongs to this goroutine until it is swapped in below.
	changed, err := e.capturer.Capture(ctx, &e.spare)
	now := time.Now()
	var rects []image.Rectangle
	var activity float64
	if err == nil && changed {
		e.mu.Lock()
		prev := e.cur
		e.mu.Unlock()
		if prev.Bounds != e.spare.Bounds {
			rects, activity = []image.Rectangle{{Max: e.spare.Bounds.Size()}}, 1
		} else {
			rects, activity = Diff(prev.Pix, e.spare.Pix, e.spare.Bounds.Dx(), e.spare.Bounds.Dy())
		}
		changed = activity > 0
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	defer func() { close(e.signal); e.signal = make(chan struct{}) }()
	e.err = err
	if err != nil {
		return false, err
	}
	e.captures++
	e.captured = now
	if changed {
		e.cur, e.spare = e.spare, e.cur
		e.id++
		e.changed = now
		e.activity = activity
		for i := range rects {
			rects[i] = rects[i].Add(e.cur.Bounds.Min)
		}
		e.rects = rects
	}
	return changed, nil
}

var errNoFrame = errors.New("the screen could not be captured; it may be locked or showing protected content")

// Snapshot returns a private copy of the newest frame captured after the call was made.
func (e *Engine) Snapshot(ctx context.Context) (*Frame, error) {
	want := time.Now()
	e.poke()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		e.mu.Lock()
		if e.err == nil && e.id > 0 && !e.captured.Before(want) {
			f := e.frameLocked()
			e.mu.Unlock()
			e.describe(f)
			return f, nil
		}
		signal, err := e.signal, e.err
		e.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			if err != nil {
				return nil, errors.Join(errNoFrame, err)
			}
			return nil, errNoFrame
		case <-signal:
		case <-e.done:
			return nil, errors.New("screen capture has stopped")
		}
	}
}

func (e *Engine) poke() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (e *Engine) frameLocked() *Frame {
	return &Frame{
		ID: e.id, At: e.captured, Bounds: e.cur.Bounds,
		Pix:     append([]byte(nil), e.cur.Pix...),
		Changed: append([]image.Rectangle(nil), e.rects...), Activity: e.activity, Protected: e.cur.Protected,
	}
}

func (e *Engine) describe(f *Frame) {
	f.Foreground = e.desktop.Foreground()
	f.Cursor = e.desktop.Cursor()
	f.Windows = e.desktop.Windows()
	if e.displays == nil {
		return
	}
	best := 0
	for _, d := range e.displays() {
		overlap := d.Bounds.Intersect(f.Bounds).Size()
		if area := overlap.X * overlap.Y; area > best {
			best, f.Display = area, d
		}
	}
}

// Version is the content counter: it moves only when pixels change.
func (e *Engine) Version() uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.id
}

// Settle waits for the screen to react and calm down. It first waits up to reaction for any
// change after version since, then until nothing has changed for quiet, never longer than
// limit. changed reports whether anything moved at all. Screens that animate forever end at
// the limit.
func (e *Engine) Settle(ctx context.Context, since uint64, reaction, quiet, limit time.Duration) (changed bool, err error) {
	start := time.Now()
	for {
		e.poke()
		e.mu.Lock()
		changed = e.id > since
		lastChange, signal := e.changed, e.signal
		e.mu.Unlock()
		elapsed := time.Since(start)
		switch {
		case elapsed >= limit:
			return changed, nil
		case !changed && elapsed >= reaction:
			return false, nil
		case changed && time.Since(lastChange) >= quiet:
			return true, nil
		}
		select {
		case <-ctx.Done():
			return changed, ctx.Err()
		case <-signal:
		case <-time.After(quiet):
		case <-e.done:
			return changed, errors.New("screen capture has stopped")
		}
		// Pace the pokes: a settle must not turn the capture loop into a busy loop.
		select {
		case <-ctx.Done():
			return changed, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// Stats reports how many captures ran and the fraction of tiles that last changed.
func (e *Engine) Stats() (captures uint64, activity float64, backend string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.captures, e.activity, e.capturer.Name()
}

// Wait blocks until Run has returned and released the capturer.
func (e *Engine) Wait() { <-e.done }
