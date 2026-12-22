package overlay

import (
	"errors"
	"image"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"phoenix/internal/perception"
)

var (
	pGetMessage        = user32.NewProc("GetMessageW")
	pPeekMessage       = user32.NewProc("PeekMessageW")
	pDispatchMessage   = user32.NewProc("DispatchMessageW")
	pPostThreadMessage = user32.NewProc("PostThreadMessageW")
	pSetTimer          = user32.NewProc("SetTimer")
	pKillTimer         = user32.NewProc("KillTimer")
)

const (
	maxMarks   = 12
	maxPulses  = 4
	fadeIn     = 150 * time.Millisecond
	pulseTime  = 350 * time.Millisecond
	wmApp      = 0x8000
	wmTimer    = 0x0113
	frameDelay = 16
)

// Events are the pill's buttons. Each runs on its own goroutine.
type Events struct {
	Pause, Resume, Stop, Open func()
}

type markRequest struct {
	shape, text string
	rect        image.Rectangle
}

// pending is what callers have asked for since the overlay thread last looked. It only keeps
// the latest of everything, so a busy session cannot build up a backlog.
type pending struct {
	quit, clear, hideCursor, relocate bool
	cursor                            *image.Point
	state                             *State
	marks                             []markRequest
	pulses                            []image.Point
}

// Overlay owns a thread with the overlay windows. Its methods never block.
type Overlay struct {
	events Events

	mu      sync.Mutex
	next    pending
	pill    image.Rectangle // where the pill is, empty while hidden
	lowered bool            // the pill has moved to the bottom of the screen
	closed  bool

	thread   uint32
	done     chan struct{}
	exposed  atomic.Bool // some window could not be hidden from capture
	failures atomic.Uint64
}

// New starts the overlay thread.
func New(events Events) (*Overlay, error) {
	if err := registerClass(); err != nil {
		return nil, err
	}
	o := &Overlay{events: events, done: make(chan struct{})}
	ready := make(chan uint32, 1)
	go o.run(ready)
	select {
	case o.thread = <-ready:
		return o, nil
	case <-time.After(5 * time.Second):
		return nil, errors.New("the overlay did not start")
	}
}

func (o *Overlay) post(change func(p *pending)) {
	o.mu.Lock()
	if o.closed {
		o.mu.Unlock()
		return
	}
	change(&o.next)
	o.mu.Unlock()
	pPostThreadMessage.Call(uintptr(o.thread), wmApp, 0, 0)
}

// Show updates the status pill.
func (o *Overlay) Show(s State) { o.post(func(p *pending) { p.state = &s }) }

// Cursor moves the Phoenix badge to follow the pointer.
func (o *Overlay) Cursor(at image.Point) {
	o.post(func(p *pending) { p.cursor, p.hideCursor = &at, false })
}

// HideCursor removes the badge.
func (o *Overlay) HideCursor() {
	o.post(func(p *pending) { p.cursor, p.hideCursor = nil, true })
}

// Pulse shows a click.
func (o *Overlay) Pulse(at image.Point) {
	o.post(func(p *pending) {
		if len(p.pulses) < maxPulses {
			p.pulses = append(p.pulses, at)
		}
	})
}

// Mark draws an annotation around a physical desktop rectangle.
func (o *Overlay) Mark(shape string, r image.Rectangle, text string) {
	o.post(func(p *pending) {
		if len(p.marks) >= maxMarks {
			p.marks = p.marks[1:]
		}
		p.marks = append(p.marks, markRequest{shape, text, r})
	})
}

// Clear removes every annotation.
func (o *Overlay) Clear() {
	o.post(func(p *pending) { p.clear, p.marks, p.pulses = true, nil, nil })
}

// Avoid moves the pill out of the way of a point and reports whether it was in the way.
func (o *Overlay) Avoid(at image.Point) bool {
	o.mu.Lock()
	covered := !o.pill.Empty() && at.In(o.pill.Inset(-4))
	if covered {
		o.lowered, o.pill = !o.lowered, image.Rectangle{}
	}
	o.mu.Unlock()
	if covered {
		o.post(func(p *pending) { p.relocate = true })
	}
	return covered
}

// Excluded reports whether every overlay window is hidden from screen capture.
func (o *Overlay) Excluded() bool { return !o.exposed.Load() }

// Failures counts drawing calls Windows refused.
func (o *Overlay) Failures() uint64 { return o.failures.Load() }

// Close removes every window and ends the thread.
func (o *Overlay) Close() {
	o.post(func(p *pending) { p.quit = true })
	o.mu.Lock()
	o.closed = true
	o.mu.Unlock()
	select {
	case <-o.done:
	case <-time.After(2 * time.Second):
	}
}

type msg struct {
	hwnd           uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

type fading struct {
	w     *window
	since time.Time
}

type pulse struct {
	w      *window
	center image.Point
	scale  float64
	since  time.Time
}

// scene is the overlay thread's own state.
type scene struct {
	o       *Overlay
	text    *gdiText
	marks   []*fading
	pulses  []*pulse
	cursor  *window
	offset  image.Point
	scale   float64 // the scale the cursor badge was drawn for
	pill    *window
	buttons []button
	state   State
	timer   uintptr
}

func (o *Overlay) run(ready chan<- uint32) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(o.done)
	var m msg
	pPeekMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 0) // creates the message queue
	s := &scene{o: o, text: newText()}
	defer s.close()
	ready <- windows.GetCurrentThreadId()
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		switch {
		case m.hwnd == 0 && m.message == wmApp:
			o.mu.Lock()
			p := o.next
			o.next = pending{}
			o.mu.Unlock()
			if p.quit {
				return
			}
			s.apply(p)
		case m.hwnd == 0 && m.message == wmTimer:
			s.animate()
		default:
			pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}
}

// displayAt is the monitor a point or rectangle is on.
func displayAt(r image.Rectangle) perception.Display {
	displays := perception.Displays()
	best, area := perception.Display{DPI: 96, Bounds: image.Rect(0, 0, 1920, 1080)}, -1
	for _, d := range displays {
		overlap := d.Bounds.Intersect(r).Size()
		if a := overlap.X * overlap.Y; a > area {
			best, area = d, a
		}
	}
	return best
}

func at(p image.Point) image.Rectangle { return image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))} }

func (s *scene) create(clickThrough bool) *window {
	w, err := newWindow(clickThrough)
	if err != nil {
		s.o.failures.Add(1)
		return nil
	}
	if !w.excluded {
		s.o.exposed.Store(true)
	}
	return w
}

func (s *scene) draw(w *window, sp sprite, alpha byte) {
	if err := w.show(sp, alpha); err != nil {
		s.o.failures.Add(1)
	}
}

func (s *scene) clear() {
	for _, m := range s.marks {
		m.w.destroy()
	}
	for _, p := range s.pulses {
		p.w.destroy()
	}
	s.marks, s.pulses = nil, nil
}

func (s *scene) apply(p pending) {
	if p.clear {
		s.clear()
	}
	for _, m := range p.marks {
		d := displayAt(m.rect)
		w := s.create(true)
		if w == nil {
			continue
		}
		if len(s.marks) >= maxMarks {
			s.marks[0].w.destroy()
			s.marks = s.marks[1:]
		}
		s.draw(w, markSprite(s.text, m.shape, m.rect, m.text, d.ScaleFactor(), d.Bounds), 0)
		s.marks = append(s.marks, &fading{w: w, since: time.Now()})
	}
	for _, c := range p.pulses {
		if len(s.pulses) >= maxPulses {
			s.pulses[0].w.destroy()
			s.pulses = s.pulses[1:]
		}
		if w := s.create(true); w != nil {
			scale := displayAt(at(c)).ScaleFactor()
			s.draw(w, pulseSprite(c, scale, 0), 255)
			s.pulses = append(s.pulses, &pulse{w: w, center: c, scale: scale, since: time.Now()})
		}
	}
	if p.hideCursor && s.cursor != nil {
		s.cursor.hide()
	}
	if p.cursor != nil {
		s.moveCursor(*p.cursor)
	}
	if p.state != nil {
		s.state = *p.state
		s.drawPill()
	} else if p.relocate {
		s.drawPill()
	}
	s.schedule()
}

func (s *scene) moveCursor(p image.Point) {
	scale := displayAt(at(p)).ScaleFactor()
	if s.cursor == nil {
		if s.cursor = s.create(true); s.cursor == nil {
			return
		}
		s.scale = 0
	}
	if s.scale != scale || !s.cursor.visible {
		sp, offset := cursorSprite(s.text, scale)
		sp.at = p.Add(offset)
		s.offset, s.scale = offset, scale
		s.draw(s.cursor, sp, 255)
		s.cursor.raise()
		return
	}
	s.cursor.move(p.Add(s.offset))
}

func (s *scene) drawPill() {
	if !s.state.Visible {
		if s.pill != nil {
			s.pill.hide()
		}
		s.setPill(image.Rectangle{})
		return
	}
	if s.pill == nil {
		if s.pill = s.create(false); s.pill == nil {
			return
		}
		events := s.o.events
		clicks.Store(s.pill.hwnd, func(p image.Point) { s.click(p, events) })
	}
	var primary perception.Display
	for _, d := range perception.Displays() {
		if d.Primary {
			primary = d
		}
	}
	scale := primary.ScaleFactor()
	sp, buttons := pillSprite(s.text, s.state, scale)
	s.o.mu.Lock()
	lowered := s.o.lowered
	s.o.mu.Unlock()
	sp.at = image.Pt(primary.Bounds.Min.X+(primary.Bounds.Dx()-sp.canvas.W)/2, primary.Bounds.Min.Y+int(10*scale))
	if lowered {
		sp.at.Y = primary.Bounds.Max.Y - sp.canvas.H - int(64*scale)
	}
	s.buttons = buttons
	s.draw(s.pill, sp, 255)
	s.pill.move(sp.at)
	s.pill.announce("Phoenix Live: " + s.state.Label + ". " + s.state.Detail)
	s.setPill(s.pill.bounds)
}

func (s *scene) setPill(r image.Rectangle) {
	s.o.mu.Lock()
	s.o.pill = r
	s.o.mu.Unlock()
}

func (s *scene) click(p image.Point, events Events) {
	run := func(f func()) {
		if f != nil {
			go f()
		}
	}
	for _, b := range s.buttons {
		if p.In(b.rect) {
			switch b.name {
			case "pause":
				run(events.Pause)
			case "resume":
				run(events.Resume)
			case "stop":
				run(events.Stop)
			}
			return
		}
	}
	run(events.Open)
}

// schedule keeps a timer running only while something is animating.
func (s *scene) schedule() {
	busy := len(s.pulses) > 0
	for _, m := range s.marks {
		busy = busy || !m.since.IsZero()
	}
	switch {
	case busy && s.timer == 0:
		s.timer, _, _ = pSetTimer.Call(0, 0, frameDelay, 0)
	case !busy && s.timer != 0:
		pKillTimer.Call(0, s.timer)
		s.timer = 0
	}
}

func (s *scene) animate() {
	now := time.Now()
	for _, m := range s.marks {
		if m.since.IsZero() {
			continue
		}
		progress := float64(now.Sub(m.since)) / float64(fadeIn)
		if progress >= 1 {
			progress, m.since = 1, time.Time{}
		}
		m.w.fade(byte(255 * progress))
	}
	live := s.pulses[:0]
	for _, p := range s.pulses {
		progress := float64(now.Sub(p.since)) / float64(pulseTime)
		if progress >= 1 {
			p.w.destroy()
			continue
		}
		s.draw(p.w, pulseSprite(p.center, p.scale, progress), 255)
		live = append(live, p)
	}
	s.pulses = live
	s.schedule()
}

func (s *scene) close() {
	if s.timer != 0 {
		pKillTimer.Call(0, s.timer)
	}
	s.clear()
	for _, w := range []*window{s.cursor, s.pill} {
		if w != nil {
			w.destroy()
		}
	}
	s.setPill(image.Rectangle{})
	s.text.close()
}
