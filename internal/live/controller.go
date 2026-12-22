package live

import (
	"context"
	"errors"
	"sync"
	"time"

	"phoenix/internal/action"
	"phoenix/internal/control"
	"phoenix/internal/liveprovider"
	"phoenix/internal/perception"
	"phoenix/internal/telemetry"
)

// Config is everything a session needs.
type Config struct {
	SessionID  string
	Screen     Screen
	Computer   Computer
	Model      liveprovider.Session
	Capability liveprovider.Capability
	UI         UI
	Metrics    *telemetry.Recorder
	Scope      perception.ScopeKind
	ScopePID   uint32 // the shared window's process, for ScopeWindow
	Mode       Mode
	Speed      action.Speed
	MaxEdge    int // longer edge of the picture sent to the model
	Quality    int // JPEG quality

	MaxTurns   int           // per instruction
	MaxActions int           // per session
	RetryWait  time.Duration // first wait after a provider error
	ViewImages int           // restart a persistent conversation after this many turns
	DoneLinger time.Duration // how long a finished session waits for a follow-up before it ends
}

func (c *Config) defaults() {
	def := func(v *int, d int) {
		if *v <= 0 {
			*v = d
		}
	}
	def(&c.MaxEdge, 1280)
	def(&c.Quality, 70)
	def(&c.MaxTurns, 60)
	def(&c.MaxActions, 400)
	def(&c.ViewImages, 24)
	if c.RetryWait <= 0 {
		c.RetryWait = time.Second
	}
	if c.DoneLinger <= 0 {
		c.DoneLinger = 5 * time.Minute
	}
	if c.Mode == "" {
		c.Mode = Act
	}
	if c.Speed == "" {
		c.Speed = action.Fast
	}
	if c.Metrics == nil {
		c.Metrics = telemetry.New()
	}
}

// Controller owns one live session. One goroutine runs the loop; the user's commands arrive
// from others and interrupt it by cancelling the work in hand.
type Controller struct {
	cfg  Config
	exec action.Executor

	mu         sync.Mutex
	status     Status
	mem        memory
	guard      action.Guard
	generation uint64
	steered    bool // an instruction the model has not seen
	work       context.CancelFunc
	wake       chan struct{}
	review     chan bool // non-nil while a step waits for approval
	stall      action.Stall
	turns      int // for the current instruction
	images     int // turns in the current model conversation
	nextAction uint64
	reviewSeq  uint64
	lastTarget uintptr // the window input last went to, restored on resume

	life   context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

// New prepares a session; Start runs it.
func New(cfg Config) (*Controller, error) {
	cfg.defaults()
	if cfg.Screen == nil || cfg.Computer == nil || cfg.Model == nil || cfg.UI == nil || cfg.SessionID == "" {
		return nil, errors.New("live session is missing a part")
	}
	c := &Controller{cfg: cfg, wake: make(chan struct{}, 1), done: make(chan struct{})}
	c.status = Status{Session: cfg.SessionID, State: Idle, Mode: cfg.Mode, Engine: cfg.Capability.Name,
		Level: cfg.Capability.Level, LevelNote: cfg.Capability.Summary}
	c.guard.SessionID = cfg.SessionID
	c.exec = action.Executor{Input: cfg.Computer, Speed: cfg.Speed, Moved: cfg.UI.Cursor, Press: cfg.UI.Pulse}
	return c, nil
}

// Start begins working on the first instruction.
func (c *Controller) Start(parent context.Context, instruction string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.status.State != Idle {
		return errors.New("this session has already started")
	}
	if instruction = clip(instruction, 4000); instruction == "" {
		return errors.New("type what Phoenix should do")
	}
	c.life, c.cancel = context.WithCancel(parent)
	c.mem.instruct(instruction)
	c.generation, c.guard.Generation = 1, 1
	c.status.Generation, c.status.Objective, c.status.Instruction = 1, instruction, instruction
	c.moveLocked(Starting)
	c.note("you", instruction)
	go c.run()
	return nil
}

// Steer replaces direction while working: obsolete output and actions are discarded.
func (c *Controller) Steer(text string) {
	text = clip(text, 4000)
	c.mu.Lock()
	defer c.mu.Unlock()
	if text == "" || c.over() {
		return
	}
	c.mem.instruct(text)
	c.generation++
	c.guard.Generation = c.generation
	c.steered, c.turns = true, 0
	c.stall.Reset()
	c.status.Generation, c.status.Instruction, c.status.Message, c.status.Review = c.generation, text, "", nil
	c.note("you", text)
	c.answerReviewLocked(false)
	c.interruptLocked()
	if c.status.State.Holding() || c.status.State == Recovering {
		c.moveLocked(Observing)
	} else {
		c.publishLocked()
	}
	c.signalLocked()
}

// Pause suspends input until Resume or a new instruction.
func (c *Controller) Pause() { c.hold(Paused, "Paused.") }

func (c *Controller) hold(state State, message string) {
	c.cfg.Computer.Halt()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.over() || c.status.State == Paused && state == Paused {
		return
	}
	c.status.Message, c.status.Review = message, nil
	c.answerReviewLocked(false)
	c.interruptLocked()
	c.moveLocked(state)
}

// Resume continues after a pause, a takeover or a question.
func (c *Controller) Resume() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.over() || !c.status.State.Holding() || c.status.State == Completed || c.review != nil {
		return
	}
	c.status.Message = ""
	c.turns = 0
	c.stall.Reset()
	c.mem.add(c.generation, "the user paused you and now resumed", "look again before acting; the screen may differ")
	c.moveLocked(Observing)
	c.signalLocked()
}

// SetMode switches between guiding and acting.
func (c *Controller) SetMode(m Mode) {
	if m != Act && m != Guide {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.over() || c.status.Mode == m {
		return
	}
	c.status.Mode = m
	c.cfg.Computer.Release()
	c.cfg.UI.ClearMarks()
	c.generation++
	c.guard.Generation, c.status.Generation = c.generation, c.generation
	c.steered = true
	c.mem.add(c.generation, "the user switched to "+string(m)+" mode", "follow the mode's rules")
	c.answerReviewLocked(false)
	c.status.Review = nil
	c.interruptLocked()
	c.publishLocked()
	c.signalLocked()
}

// UserInput handles the user's own mouse and keyboard. It is called from the input hook, so
// it must not block: the latch trips here and the rest happens elsewhere.
func (c *Controller) UserInput(s control.Signal) {
	switch s {
	case control.StopRequested:
		c.cfg.Computer.Trip()
		go c.Stop()
	case control.TookMouse, control.TookKeyboard:
		started := time.Now()
		if !c.mu.TryLock() {
			// Busy for a moment: stop input first, then sort out the state.
			c.cfg.Computer.Trip()
			go c.takeover(s, started)
			return
		}
		ignore := c.ignoresUserLocked()
		c.mu.Unlock()
		if !ignore {
			c.cfg.Computer.Trip()
			go c.takeover(s, started)
		}
	}
}

// ignoresUserLocked: while holding, approving or being guided the user is meant to use the
// computer.
func (c *Controller) ignoresUserLocked() bool {
	return c.review != nil || c.status.State.Holding() || c.over() || c.status.Mode == Guide
}

func (c *Controller) takeover(s control.Signal, at time.Time) {
	c.mu.Lock()
	ignore := c.ignoresUserLocked()
	holding := c.status.State.Holding()
	c.mu.Unlock()
	if ignore {
		if !holding {
			c.cfg.Computer.Open() // tripped by the fast path, but the user was expected
		}
		return
	}
	what := "mouse"
	if s == control.TookKeyboard {
		what = "keyboard"
	}
	c.hold(Interrupted, "You took over with the "+what+". Resume, or type a new instruction.")
	c.cfg.Metrics.Observe(telemetry.TakeoverDelay, time.Since(at))
}

// Approve answers a pending review.
func (c *Controller) Approve(id uint64, yes bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.status.Review != nil && c.status.Review.ID == id {
		c.answerReviewLocked(yes)
	}
}

func (c *Controller) answerReviewLocked(yes bool) {
	if c.review != nil {
		c.review <- yes // buffered, and cleared at once: never blocks
		c.review = nil
	}
}

// Stop ends the session. It never waits for the model or the network to release input.
func (c *Controller) Stop() {
	started := time.Now()
	c.cfg.Computer.Halt()
	c.mu.Lock()
	switch {
	case c.status.State == Idle:
		c.moveForceLocked(Stopped)
		close(c.done)
		c.mu.Unlock()
		return
	case c.over():
		c.mu.Unlock()
		return
	}
	c.answerReviewLocked(false)
	c.status.Review = nil
	c.moveLocked(Stopping)
	c.cancel()
	c.signalLocked()
	c.mu.Unlock()
	c.cfg.Metrics.Observe(telemetry.StopLatency, time.Since(started))
}

// Done closes when the loop has exited and input is released.
func (c *Controller) Done() <-chan struct{} { return c.done }

// Snapshot is the current status.
func (c *Controller) Snapshot() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.status
}

// Report is the session's measurements.
func (c *Controller) Report() telemetry.Report {
	r := c.cfg.Metrics.Snapshot()
	captures, activity, _ := c.cfg.Screen.Stats()
	r.Counters["captures"], r.Counters["activity"] = float64(captures), activity
	r.Process = telemetry.ReadProcess()
	return r
}

func (c *Controller) over() bool {
	return c.status.State == Stopping || c.status.State == Stopped
}

func (c *Controller) moveLocked(to State) bool {
	if !CanMove(c.status.State, to) {
		return false
	}
	c.status.State = to
	c.publishLocked()
	return true
}

func (c *Controller) moveForceLocked(to State) {
	c.status.State = to
	c.publishLocked()
}

// move changes state unless the user has since taken control.
func (c *Controller) move(generation uint64, to State) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if generation != c.generation || c.status.State.Holding() || c.over() {
		return false
	}
	return c.moveLocked(to)
}

func (c *Controller) publishLocked() {
	s := c.status
	if s.Review != nil {
		r := *s.Review
		s.Review = &r
	}
	c.cfg.UI.Status(s)
}

func (c *Controller) note(kind, text string) { c.cfg.UI.Note(Note{Kind: kind, Text: clip(text, 600)}) }

func (c *Controller) interruptLocked() {
	if c.work != nil {
		c.work()
		c.work = nil
	}
}

func (c *Controller) signalLocked() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}
