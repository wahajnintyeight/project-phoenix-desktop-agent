package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"phoenix/internal/action"
	"phoenix/internal/control"
	"phoenix/internal/liveprovider"
	"phoenix/internal/perception"
)

// fakeDesk is a 1000x500 desktop left of the primary monitor, with one editor window.
type fakeDesk struct {
	*control.Gate
	mu       sync.Mutex
	events   []string
	cursor   image.Point
	windows  []perception.Window
	front    uintptr
	version  uint64
	focused  Control
	at       Control
	onButton func(down bool) // runs after a mouse press or release
}

const (
	editor = uintptr(11)
	dialog = uintptr(22)
)

var origin = image.Pt(-1000, 0)

func newDesk() *fakeDesk {
	d := &fakeDesk{version: 1, front: editor, focused: Control{Name: "Text editor", Role: "edit"},
		windows: []perception.Window{{Handle: editor, PID: 5, App: "notepad.exe", Title: "note", Rect: image.Rect(-1000, 0, 0, 500)}}}
	d.Gate = control.NewGate(d, func() image.Point { d.mu.Lock(); defer d.mu.Unlock(); return d.cursor })
	return d
}

func (d *fakeDesk) log(format string, args ...any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.events = append(d.events, fmt.Sprintf(format, args...))
}

func (d *fakeDesk) seen() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.events...)
}

func (d *fakeDesk) touch() { d.mu.Lock(); d.version++; d.mu.Unlock() }

// Device
func (d *fakeDesk) Move(p image.Point) error { d.mu.Lock(); d.cursor = p; d.mu.Unlock(); return nil }
func (d *fakeDesk) rawButton(b string, down bool) {
	d.mu.Lock()
	p := d.cursor
	d.mu.Unlock()
	d.log("%s %v %d,%d", b, down, p.X, p.Y)
	d.touch()
	if d.onButton != nil {
		d.onButton(down)
	}
}

type device struct{ *fakeDesk }

func (d device) Button(b string, down bool) error { d.rawButton(b, down); return nil }
func (d *fakeDesk) Wheel(n int, _ bool) error     { d.log("wheel %d", n); d.touch(); return nil }
func (d *fakeDesk) Key(k uint16, down bool) error {
	d.log("key %d %v", k, down)
	d.touch()
	return nil
}
func (d *fakeDesk) Rune(r rune) error { d.log("rune %c", r); d.touch(); return nil }

// Computer
func (d *fakeDesk) Foreground() uintptr { d.mu.Lock(); defer d.mu.Unlock(); return d.front }
func (d *fakeDesk) Window(h uintptr) (perception.Window, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, w := range d.windows {
		if w.Handle == h {
			return w, true
		}
	}
	return perception.Window{}, false
}
func (d *fakeDesk) WindowAt(p image.Point) (perception.Window, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return perception.TopWindow(d.windows, p)
}
func (d *fakeDesk) Focus(h uintptr) error { d.mu.Lock(); d.front = h; d.mu.Unlock(); return nil }
func (d *fakeDesk) Launch(_ context.Context, name string) (string, error) {
	d.log("launch %s", name)
	d.touch()
	return name, nil
}
func (d *fakeDesk) ControlAt(image.Point) (Control, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.at, nil
}
func (d *fakeDesk) FocusedControl() (Control, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.focused, nil
}

// wrap makes the gate drive the fake device (Button is defined on the wrapper to avoid a
// clash with the gate's own method).
func (d *fakeDesk) wrap() *fakeDesk {
	d.Gate = control.NewGate(device{d}, d.Gate.Position)
	return d
}

// Screen
func (d *fakeDesk) Version() uint64 { d.mu.Lock(); defer d.mu.Unlock(); return d.version }
func (d *fakeDesk) Snapshot(context.Context) (*perception.Frame, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return &perception.Frame{ID: d.version, At: time.Now(), Bounds: image.Rect(-1000, 0, 0, 500), Pix: make([]byte, 1000*500*4),
		Foreground: d.front, Windows: append([]perception.Window(nil), d.windows...)}, nil
}
func (d *fakeDesk) Settle(ctx context.Context, since uint64, reaction, _, limit time.Duration) (bool, error) {
	deadline := time.After(min(reaction, limit, 30*time.Millisecond))
	for d.Version() <= since {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-deadline:
			return false, nil
		case <-time.After(time.Millisecond):
		}
	}
	return true, nil
}
func (d *fakeDesk) Stats() (uint64, float64, string) { return d.Version(), 0.01, "fake" }

// fakeModel runs one scripted function per turn.
type fakeModel struct {
	mu    sync.Mutex
	turns []func(ctx context.Context, calls chan<- liveprovider.Call) error
	texts []string
}

type step = func(ctx context.Context, calls chan<- liveprovider.Call) error

func says(actions ...string) step {
	return func(ctx context.Context, calls chan<- liveprovider.Call) error {
		for _, a := range actions {
			select {
			case calls <- liveprovider.Call{Raw: json.RawMessage(a)}:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}
}

func silent(ctx context.Context, _ chan<- liveprovider.Call) error { <-ctx.Done(); return ctx.Err() }

func failing(context.Context, chan<- liveprovider.Call) error {
	return errors.New("connection reset")
}

func (m *fakeModel) Fresh() bool { return true }
func (m *fakeModel) Reset()      {}
func (m *fakeModel) Close() error {
	return nil
}
func (m *fakeModel) Turn(ctx context.Context, t liveprovider.Turn, calls chan<- liveprovider.Call) (liveprovider.Usage, error) {
	m.mu.Lock()
	m.texts = append(m.texts, t.Text)
	next := step(silent)
	if len(m.turns) > 0 {
		next, m.turns = m.turns[0], m.turns[1:]
	}
	m.mu.Unlock()
	return liveprovider.Usage{InputTokens: 10, Reported: true}, next(ctx, calls)
}
func (m *fakeModel) prompts() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.texts...)
}

type fakeUI struct {
	mu     sync.Mutex
	states []State
	marks  []Mark
}

func (u *fakeUI) Status(s Status) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.states = append(u.states, s.State)
}
func (u *fakeUI) Note(Note)          {}
func (u *fakeUI) Cursor(image.Point) {}
func (u *fakeUI) Pulse(image.Point)  {}
func (u *fakeUI) ClearMarks()        {}
func (u *fakeUI) Annotate(m Mark) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.marks = append(u.marks, m)
}
func (u *fakeUI) Avoid(image.Point) bool { return false }

func start(t *testing.T, d *fakeDesk, mode Mode, turns ...step) (*Controller, *fakeModel, *fakeUI) {
	t.Helper()
	m, u := &fakeModel{turns: turns}, &fakeUI{}
	c, err := New(Config{SessionID: "s1", Screen: d, Computer: d, Model: m, UI: u, Scope: perception.ScopeMonitor,
		Mode: mode, Speed: action.Instant, MaxEdge: 500, RetryWait: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(context.Background(), "write a note"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c.Stop()
		select {
		case <-c.Done():
		case <-time.After(3 * time.Second):
			t.Error("the session did not stop")
		}
		if d.Held() != 0 {
			t.Error("input left held after stop")
		}
	})
	return c, m, u
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for " + what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func reaches(t *testing.T, c *Controller, s State) {
	t.Helper()
	until(t, "state "+string(s), func() bool { return c.Snapshot().State == s })
}

func has(events []string, prefix string) bool {
	return slices.ContainsFunc(events, func(e string) bool { return strings.HasPrefix(e, prefix) })
}

const done = `{"type":"complete","text":"the note is visible"}`

func TestActsVerifiesThenCompletes(t *testing.T) {
	d := newDesk().wrap()
	c, _, _ := start(t, d, Act,
		says(`{"type":"click","x":100,"y":50}`, done), // completion in the same turn is not accepted
		says(done))
	reaches(t, c, Completed)
	// The image is 500x250, so 100,50 is the middle of physical pixel block -799,101.
	want := []string{"left true -799,101", "left false -799,101"}
	if got := d.seen(); !slices.Equal(got, want) {
		t.Fatalf("events %v, want %v", got, want)
	}
	s := c.Snapshot()
	if s.Turns != 2 || s.Actions != 1 || s.Usage.InputTokens != 20 {
		t.Fatalf("status %+v", s)
	}
}

func TestSteeringDiscardsObsoleteActions(t *testing.T) {
	d := newDesk().wrap()
	release := make(chan struct{})
	obsolete := func(ctx context.Context, calls chan<- liveprovider.Call) error {
		calls <- liveprovider.Call{Raw: json.RawMessage(`{"type":"type","text":"A"}`)}
		<-release // the user steers here
		calls <- liveprovider.Call{Raw: json.RawMessage(`{"type":"type","text":"B"}`)}
		return nil
	}
	c, m, _ := start(t, d, Act, obsolete, says(`{"type":"type","text":"C"}`), says(done))
	until(t, "first action", func() bool { return has(d.seen(), "rune A") })
	c.Steer("use blue instead")
	close(release)
	reaches(t, c, Completed)
	if has(d.seen(), "rune B") || !has(d.seen(), "rune C") {
		t.Fatalf("events %v", d.seen())
	}
	if g := c.Snapshot().Generation; g != 2 {
		t.Fatalf("generation %d", g)
	}
	if last := m.prompts()[1]; !strings.Contains(last, "use blue instead") || !strings.Contains(last, "write a note") {
		t.Fatalf("the next brief lost the instruction:\n%s", last)
	}
}

func TestTakeoverDuringDragReleasesAndWaits(t *testing.T) {
	d := newDesk().wrap()
	var c *Controller
	ready := make(chan struct{})
	d.onButton = func(down bool) {
		if down {
			<-ready
			// Called while the injection holds the gate, as a real input hook would be.
			c.UserInput(control.TookMouse)
		}
	}
	c, _, _ = start(t, d, Act, says(`{"type":"drag","x":10,"y":10,"to_x":400,"to_y":200}`, `{"type":"type","text":"Z"}`), says(done))
	close(ready)
	reaches(t, c, Interrupted)
	until(t, "release", func() bool { return d.Held() == 0 && has(d.seen(), "left false") })
	time.Sleep(50 * time.Millisecond)
	if has(d.seen(), "rune Z") || c.Snapshot().State != Interrupted {
		t.Fatalf("kept acting after takeover: %v", d.seen())
	}
	d.onButton = nil
	c.Resume()
	reaches(t, c, Completed)
}

func TestStopDuringDragLeavesNothingHeld(t *testing.T) {
	d := newDesk().wrap()
	pressed := make(chan struct{})
	var once sync.Once
	d.onButton = func(down bool) {
		if down {
			once.Do(func() { close(pressed) })
		}
	}
	c, _, _ := start(t, d, Act, says(`{"type":"drag","x":10,"y":10,"to_x":400,"to_y":200}`, `{"type":"type","text":"Z"}`))
	<-pressed
	c.UserInput(control.StopRequested)
	reaches(t, c, Stopped)
	<-c.Done()
	if d.Held() != 0 || has(d.seen(), "rune Z") || !has(d.seen(), "left false") {
		t.Fatalf("held %d, events %v", d.Held(), d.seen())
	}
	if err := d.Gate.Rune('x'); !errors.Is(err, control.ErrHalted) {
		t.Fatal("input still possible after stop")
	}
}

func TestUnexpectedDialogStopsTyping(t *testing.T) {
	d := newDesk().wrap()
	d.onButton = func(down bool) {
		if !down { // a dialog appears and takes the keyboard after the click
			d.mu.Lock()
			d.windows = append([]perception.Window{{Handle: dialog, PID: 9, App: "other.exe", Title: "Alert", Rect: image.Rect(-600, 100, -400, 300)}}, d.windows...)
			d.front = dialog
			d.mu.Unlock()
		}
	}
	c, m, _ := start(t, d, Act, says(`{"type":"click","x":10,"y":10}`, `{"type":"type","text":"secret"}`), says(done))
	reaches(t, c, Completed)
	if has(d.seen(), "rune") {
		t.Fatalf("typed into the wrong window: %v", d.seen())
	}
	if !strings.Contains(m.prompts()[1], "other.exe") {
		t.Fatalf("the model was not told about the dialog:\n%s", m.prompts()[1])
	}
}

func TestDifferentWindowUnderPointerIsRefused(t *testing.T) {
	d := newDesk().wrap()
	appear := func(ctx context.Context, calls chan<- liveprovider.Call) error {
		d.mu.Lock()
		d.windows = append([]perception.Window{{Handle: dialog, PID: 9, App: "popup.exe", Rect: image.Rect(-1000, 0, 0, 500)}}, d.windows...)
		d.mu.Unlock()
		return says(`{"type":"click","x":10,"y":10}`)(ctx, calls)
	}
	c, _, _ := start(t, d, Act, appear, says(done))
	reaches(t, c, Completed)
	if len(d.seen()) != 0 {
		t.Fatalf("clicked anyway: %v", d.seen())
	}
}

func TestProtectedTargets(t *testing.T) {
	cases := map[string]func(*fakeDesk){
		"password field": func(d *fakeDesk) { d.focused = Control{Role: "edit", Password: true} },
		"never touch":    func(d *fakeDesk) { d.windows[0].Blocked = true },
		"own window":     func(d *fakeDesk) { d.windows[0].Own = true },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			d := newDesk().wrap()
			setup(d)
			c, _, _ := start(t, d, Act, says(`{"type":"type","text":"x"}`), says(done))
			reaches(t, c, Completed)
			if len(d.seen()) != 0 {
				t.Fatalf("input reached a protected target: %v", d.seen())
			}
		})
	}
}

func TestReviewBeforeSend(t *testing.T) {
	for _, approve := range []bool{false, true} {
		d := newDesk().wrap()
		d.at = Control{Name: "Send", Role: "button"}
		c, _, _ := start(t, d, Act, says(`{"type":"click","x":10,"y":10}`), says(done))
		until(t, "review", func() bool { return c.Snapshot().Review != nil })
		if len(d.seen()) != 0 {
			t.Fatal("clicked before approval")
		}
		c.UserInput(control.TookMouse) // the user reaching for the button is not a takeover
		c.Approve(c.Snapshot().Review.ID, approve)
		reaches(t, c, Completed)
		if clicked := has(d.seen(), "left true"); clicked != approve {
			t.Fatalf("approve=%v clicked=%v", approve, clicked)
		}
	}
}

func TestProviderFailurePausesSafely(t *testing.T) {
	d := newDesk().wrap()
	c, _, _ := start(t, d, Act, failing, failing, failing, says(done))
	reaches(t, c, Paused)
	if err := d.Gate.Rune('x'); !errors.Is(err, control.ErrHalted) {
		t.Fatal("input still open while the provider is down")
	}
	c.Resume()
	reaches(t, c, Completed)
}

func TestGuideModeAnnotatesWithoutInput(t *testing.T) {
	d := newDesk().wrap()
	c, _, u := start(t, d, Guide, says(`{"type":"click","x":10,"y":10}`),
		says(`{"type":"annotate","shape":"circle","x":100,"y":50,"w":20,"h":20,"text":"Click here"}`))
	until(t, "annotation", func() bool { u.mu.Lock(); defer u.mu.Unlock(); return len(u.marks) == 1 })
	if len(d.seen()) != 0 {
		t.Fatalf("guide mode operated the computer: %v", d.seen())
	}
	u.mu.Lock()
	got := u.marks[0].Rect
	u.mu.Unlock()
	if want := image.Rect(-800, 100, -760, 140); got != want {
		t.Fatalf("annotation at %v, want %v", got, want)
	}
	c.SetMode(Act)
}

func TestRepeatedIneffectiveActionAsksForHelp(t *testing.T) {
	d := newDesk().wrap()
	turns := make([]step, 8)
	for i := range turns {
		turns[i] = says(`{"type":"move","x":10,"y":10}`, `{"type":"inspect_control","x":10,"y":10}`)
	}
	// Moving the pointer changes nothing here, and nothing else happens.
	turns = turns[:0]
	for range 8 {
		turns = append(turns, says(`{"type":"key_press","keys":"f5"}`))
	}
	frozen := &frozenDesk{d}
	m, u := &fakeModel{turns: turns}, &fakeUI{}
	c, err := New(Config{SessionID: "s2", Screen: frozen, Computer: d, Model: m, UI: u, Speed: action.Instant, MaxEdge: 500})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Start(context.Background(), "refresh"); err != nil {
		t.Fatal(err)
	}
	defer func() { c.Stop(); <-c.Done() }()
	reaches(t, c, WaitingForUser)
	if n := c.Snapshot().Actions; n > 6 {
		t.Fatalf("repeated %d times before asking", n)
	}
}

// frozenDesk is a screen that never changes.
type frozenDesk struct{ *fakeDesk }

func (f *frozenDesk) Version() uint64 { return 1 }
func (f *frozenDesk) Settle(context.Context, uint64, time.Duration, time.Duration, time.Duration) (bool, error) {
	return false, nil
}

func TestStateTransitions(t *testing.T) {
	all := []State{Starting, Observing, Thinking, Acting, Verifying, WaitingForApplication, WaitingForUser, Paused, Interrupted, Recovering, Completed, Failed}
	for _, s := range all {
		if !CanMove(s, Stopping) {
			t.Errorf("%s cannot be stopped", s)
		}
	}
	if !CanMove(Stopping, Stopped) || CanMove(Stopped, Acting) || CanMove(Paused, Acting) || CanMove(Interrupted, Acting) {
		t.Error("an unsafe transition is allowed")
	}
}
