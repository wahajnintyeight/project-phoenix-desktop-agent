package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"strconv"
	"strings"
	"time"

	"phoenix/internal/action"
	"phoenix/internal/liveprovider"
	"phoenix/internal/perception"
	"phoenix/internal/telemetry"
)

// batch is the actions of one turn and the observation they were chosen from.
type batch struct {
	generation uint64
	frame      *perception.Frame
	view       perception.Transform
	focus      uintptr // the window expected to have the keyboard
	mode       Mode
	stream     liveprovider.Streamer

	aborted   string
	parsed    int
	inputs    int
	marks     int
	wait      time.Duration
	idle      bool
	completed string
}

func (b *batch) abort(reason string) {
	if b.aborted == "" {
		b.aborted = reason
	}
}

const (
	maxFrameAge   = 60 * time.Second
	viewChanged   = 0.35 // tiles changed by one step that make later coordinates doubtful
	settleQuiet   = 120 * time.Millisecond
	settleLimit   = 1500 * time.Millisecond
	settleReact   = 300 * time.Millisecond
	launchReact   = 5 * time.Second
	launchLimit   = 7 * time.Second
	defaultWaitMs = 4000
)

func rect(x, y, w, h int) image.Rectangle { return image.Rect(x, y, x+w, y+h) }

// perform checks one action from the model and carries it out. The returned text is what
// happened, for the model.
func (c *Controller) perform(ctx context.Context, b *batch, raw json.RawMessage, out *outcome) string {
	if ctx.Err() != nil {
		return "discarded: the user intervened"
	}
	if b.aborted != "" {
		return "skipped: " + b.aborted
	}
	if b.completed != "" {
		return "skipped: the task was already reported complete"
	}
	checked := time.Now()
	a, err := action.Parse(raw)
	if err == nil {
		err = action.Check(a, b.view.Image)
	}
	if err != nil {
		c.mu.Lock()
		c.mem.add(b.generation, "an invalid action", err.Error())
		c.mu.Unlock()
		c.cfg.Metrics.Add("invalid_actions", 1)
		b.abort("an earlier action was invalid")
		return "invalid: " + err.Error()
	}
	b.parsed++
	c.mu.Lock()
	c.nextAction++
	a.SessionID, a.Generation, a.ActionID, a.FrameID = c.cfg.SessionID, b.generation, c.nextAction, b.frame.ID
	a.Expires = b.frame.At.Add(maxFrameAge)
	err = c.guard.Admit(a, time.Now())
	mode := c.status.Mode
	c.mu.Unlock()
	if err != nil {
		b.abort(err.Error())
		return "rejected: " + err.Error()
	}
	if a.Type.Input() {
		if mode == Guide {
			return c.refuse(b, a, "guide mode: show the user with annotate instead of acting")
		}
		return c.input(ctx, b, a, out, checked)
	}
	return c.other(ctx, b, a, out)
}

func (c *Controller) refuse(b *batch, a action.Action, why string) string {
	c.mu.Lock()
	c.mem.add(b.generation, a.Describe(), "refused: "+why)
	c.mu.Unlock()
	c.cfg.Metrics.Add("refused_actions", 1)
	c.note("problem", a.Describe()+": "+why)
	b.abort(why)
	return "refused: " + why
}

// stale ends a batch because what the model saw is no longer true. It is not a failure.
func (c *Controller) stale(b *batch, a action.Action, why string) string {
	c.mu.Lock()
	c.mem.add(b.generation, a.Describe(), "not done: "+why)
	c.mu.Unlock()
	c.cfg.Metrics.Add("stale_actions", 1)
	b.abort(why)
	return "not done: " + why
}

// allowedWindow applies the sharing scope and the never-touch list to a window.
func (c *Controller) allowedWindow(w perception.Window) error {
	switch {
	case w.Own:
		return errors.New("that is Phoenix's own window")
	case w.Blocked:
		return errors.New("that window is on the never-touch list")
	case c.cfg.Scope == perception.ScopeWindow && w.PID != c.cfg.ScopePID:
		return errors.New("another application is there, outside the shared window; if it covers the shared window, ask the user to move it")
	}
	return nil
}

func (c *Controller) input(ctx context.Context, b *batch, a action.Action, out *outcome, checked time.Time) string {
	pc := c.cfg.Computer
	var at, to image.Point
	var target action.Target
	var targetRect image.Rectangle
	focus := b.focus

	if a.X != nil && a.Y != nil {
		at = b.view.ToDesktop(image.Pt(*a.X, *a.Y))
	}
	if a.ToX != nil && a.ToY != nil {
		to = b.view.ToDesktop(image.Pt(*a.ToX, *a.ToY))
	}
	if a.Type.Pointed() {
		points := []image.Point{at}
		if a.Type == action.Drag {
			points = append(points, to)
		}
		for _, p := range points {
			now, ok := pc.WindowAt(p)
			if ok && now.Own {
				if c.cfg.UI.Avoid(p) {
					return c.stale(b, a, "Phoenix's own window covered that point and has been moved; look again")
				}
				return c.refuse(b, a, "that point is covered by Phoenix's own window")
			}
			if ok {
				if err := c.allowedWindow(now); err != nil {
					return c.refuse(b, a, err.Error())
				}
			}
			seen, had := b.frame.TopAt(p)
			if ok != had || ok && seen.Handle != now.Handle {
				return c.stale(b, a, "a different window is at that point than in the screenshot")
			}
		}
		if now, ok := pc.WindowAt(at); ok {
			target.App, target.WindowTitle = now.App, now.Title
		}
		if a.Type == action.Click || a.Type == action.DoubleClick || a.Type == action.MouseDown {
			if ctl, err := pc.ControlAt(at); err == nil {
				target.ControlName, target.ControlRole = ctl.Name, ctl.Role
				targetRect = image.Rect(at.X-30, at.Y-18, at.X+30, at.Y+18)
			}
		}
	}
	if a.Type.Keyboard() {
		if pc.Foreground() != focus {
			return c.stale(b, a, "a different window has the keyboard than in the screenshot")
		}
		w, ok := pc.Window(focus)
		if !ok {
			return c.stale(b, a, "there is no window to type into")
		}
		if err := c.allowedWindow(w); err != nil {
			return c.refuse(b, a, err.Error())
		}
		target.App, target.WindowTitle = w.App, w.Title
		ctl, err := pc.FocusedControl()
		if err == nil {
			target.ControlName, target.ControlRole = ctl.Name, ctl.Role
		}
		if typesInto(a) && (ctl.Password || err != nil && a.Type == action.Type) {
			why := "it is a password field; ask the user to fill it in (request_takeover)"
			if err != nil {
				why = "Phoenix could not check what has the keyboard, so it will not type"
			}
			return c.refuse(b, a, why)
		}
	}
	if a.Type == action.FocusWindow {
		h, _ := strconv.ParseUint(strings.TrimPrefix(a.Window, "w-"), 10, 64)
		w, ok := pc.Window(uintptr(h))
		if !ok {
			return c.stale(b, a, "that window is gone")
		}
		if err := c.allowedWindow(w); err != nil {
			return c.refuse(b, a, err.Error())
		}
	}
	if (a.Type == action.LaunchApp || a.Type == action.ActivateApp) && c.cfg.Scope == perception.ScopeWindow {
		return c.refuse(b, a, "only one window is shared, so other applications cannot be opened")
	}
	c.cfg.Metrics.Observe(telemetry.Validate, time.Since(checked))

	if need, why := action.Review(a, target); need {
		if !c.askUser(ctx, b, a, why, target.App, targetRect) {
			return c.refuse(b, a, "the user did not approve this step")
		}
		// Approving moved the keyboard to Phoenix; give it back and re-check.
		if a.Type.Keyboard() {
			if err := pc.Focus(focus); err != nil || pc.Foreground() != focus {
				return c.stale(b, a, "the window lost the keyboard during review")
			}
		}
		if a.Type.Pointed() {
			now, ok := pc.WindowAt(at)
			if seen, had := b.frame.TopAt(at); ok != had || ok && seen.Handle != now.Handle {
				return c.stale(b, a, "the screen changed during review")
			}
		}
	}

	c.mu.Lock()
	if b.generation != c.generation || c.status.State.Holding() {
		c.mu.Unlock()
		return "discarded: the user intervened"
	}
	c.status.Action = a.Describe()
	c.status.Actions++
	total := c.status.Actions
	c.moveLocked(Acting)
	c.mu.Unlock()
	if total > c.cfg.MaxActions {
		return c.refuse(b, a, "the session's action limit is reached")
	}

	b.inputs++
	c.cfg.Metrics.Observe(telemetry.FrameAge, time.Since(b.frame.At))
	since := c.cfg.Screen.Version()
	started := time.Now()
	var detail string
	var err error
	switch a.Type {
	case action.FocusWindow:
		h, _ := strconv.ParseUint(strings.TrimPrefix(a.Window, "w-"), 10, 64)
		err = pc.Focus(uintptr(h))
	case action.LaunchApp, action.ActivateApp:
		var name string
		if name, err = pc.Launch(ctx, a.App); err == nil {
			detail = "opened " + name + "; "
		}
	default:
		err = c.exec.Run(ctx, a, at, to)
	}
	c.cfg.Metrics.Observe(telemetry.Input, time.Since(started))
	c.cfg.Metrics.Add("actions", 1)
	if err != nil {
		if ctx.Err() != nil {
			c.mu.Lock()
			c.mem.add(b.generation, a.Describe(), "interrupted part way; check what happened")
			c.mu.Unlock()
			b.abort("interrupted")
			return "interrupted"
		}
		return c.refuse(b, a, err.Error())
	}

	c.move(b.generation, Verifying)
	react, limit := settleReact, settleLimit
	if a.Type == action.LaunchApp || a.Type == action.ActivateApp {
		react, limit = launchReact, launchLimit
	}
	settled := time.Now()
	changed, _ := c.cfg.Screen.Settle(ctx, since, react, settleQuiet, limit)
	c.cfg.Metrics.Observe(telemetry.Settle, time.Since(settled))
	_, activity, _ := c.cfg.Screen.Stats()
	result := detail + "done, but nothing on screen changed"
	if changed {
		result = detail + "done, the screen changed"
	}
	front := pc.Foreground()
	moved := front != focus
	c.mu.Lock()
	if front != 0 {
		if w, ok := pc.Window(front); ok && !w.Own {
			c.lastTarget, c.status.App = front, w.App
		}
	}
	verdict := c.stall.Record(a.Signature(), changed || moved || a.Type == action.Move || a.Type == action.MouseDown || a.Type == action.KeyDown)
	switch verdict {
	case action.Reassess:
		result += "; this is not working, look again and try another way"
		b.abort("no progress")
	case action.GiveUp:
		out.waitForUser = "The same step keeps having no effect. Check the screen, then resume or say what to do."
		b.abort("no progress")
	}
	if moved {
		w, ok := pc.Window(front)
		switch {
		case !ok || w.Own:
		case shared(c.cfg.Scope, c.cfg.ScopePID, w):
			result += fmt.Sprintf("; %s %q is now in front", w.App, clip(w.Title, 60))
		default:
			result += "; an application that is not shared is now in front"
		}
	}
	c.mem.add(b.generation, a.Describe(), result)
	c.mu.Unlock()
	c.note("action", a.Describe())

	if b.stream != nil {
		c.refresh(ctx, b) // a streaming model sees the new screen and carries on
		return result
	}
	b.focus = front
	switch {
	case moved:
		b.abort("a different window is in front now")
	case changed && activity > viewChanged:
		b.abort("most of the screen changed")
	case a.Type == action.LaunchApp || a.Type == action.ActivateApp:
		b.abort("look at the opened application first")
	}
	return result
}

// typesInto reports whether an action would put characters into the focused field.
func typesInto(a action.Action) bool {
	if a.Type == action.Type {
		return true
	}
	chord, err := action.ParseChord(a.Keys)
	if err != nil {
		return false
	}
	k := chord.Name
	return k == "ctrl+v" || k == "shift+insert" || len([]rune(k)) == 1 || k == "space" || k == "enter" || k == "backspace" || k == "delete" ||
		strings.HasPrefix(k, "shift+") && len([]rune(k)) == len("shift+a")
}

// refresh gives a Level A batch a new observation to act on.
func (c *Controller) refresh(ctx context.Context, b *batch) {
	frame, err := c.cfg.Screen.Snapshot(ctx)
	if err != nil {
		b.abort("the screen could not be captured")
		return
	}
	picture, err := perception.Render(frame, perception.RenderOptions{MaxEdge: c.cfg.MaxEdge, Quality: c.cfg.Quality, Cursor: true})
	if err != nil {
		b.abort("the screen could not be encoded")
		return
	}
	_ = b.stream.Stream(ctx, picture.JPEG)
	b.frame, b.view, b.focus = frame, picture.Transform, frame.Foreground
}

// review stops and asks the user about a consequential step.
func (c *Controller) askUser(ctx context.Context, b *batch, a action.Action, why, app string, target image.Rectangle) bool {
	answer := make(chan bool, 1)
	c.mu.Lock()
	if b.generation != c.generation || c.status.State.Holding() {
		c.mu.Unlock()
		return false
	}
	c.reviewSeq++
	r := Review{ID: c.reviewSeq, Action: a.Describe(), Reason: why, App: app, Target: target}
	c.review = answer
	c.status.Review, c.status.Message = &r, "Waiting for your approval."
	c.moveLocked(WaitingForUser)
	c.mu.Unlock()
	if !target.Empty() {
		c.cfg.UI.Annotate(Mark{Shape: "rect", Rect: target, Text: "Approve?"})
	}
	c.note("problem", "Approval needed: "+r.Action+" — "+why)
	var yes bool
	select {
	case yes = <-answer:
	case <-ctx.Done():
	case <-time.After(5 * time.Minute):
	}
	c.cfg.UI.ClearMarks()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.review = nil
	if ctx.Err() != nil || b.generation != c.generation {
		return false
	}
	c.status.Review, c.status.Message = nil, ""
	c.moveLocked(Acting)
	c.cfg.Computer.Open()
	b.frame.At = time.Now() // the wait was the user's, not the model's delay
	return yes
}

// other handles actions that do not touch the mouse or keyboard.
func (c *Controller) other(ctx context.Context, b *batch, a action.Action, out *outcome) string {
	point := func() image.Point { return b.view.ToDesktop(image.Pt(*a.X, *a.Y)) }
	switch a.Type {
	case action.Annotate:
		r := b.view.RectToDesktop(rect(*a.X, *a.Y, max(a.W, 1), max(a.H, 1)))
		if r.Empty() {
			p := point()
			r = image.Rect(p.X, p.Y, p.X+1, p.Y+1)
		}
		c.cfg.UI.Annotate(Mark{Shape: a.Shape, Rect: r, Text: a.Text})
		b.marks++
		if a.Text != "" {
			c.note("agent", a.Text)
		}
		return "shown to the user"
	case action.ClearMarks:
		c.cfg.UI.ClearMarks()
		return "cleared"
	case action.DisplayText:
		c.mu.Lock()
		c.status.Message = clip(a.Text, 600)
		c.publishLocked()
		c.mu.Unlock()
		c.note("agent", a.Text)
		b.marks++
		return "shown to the user"
	case action.WaitForChange:
		ms := a.Ms
		if ms <= 0 {
			ms = defaultWaitMs
		}
		b.wait = time.Duration(min(ms, 15000)) * time.Millisecond
		b.abort("waiting for the screen to change")
		return "waiting"
	case action.InspectRegion:
		out.region = &regionRequest{*a.X, *a.Y, a.W, a.H}
		b.abort("the next observation includes the region")
		return "the next screenshot includes that area"
	case action.InspectControl:
		ctl, err := c.cfg.Computer.ControlAt(point())
		w, ok := c.cfg.Computer.WindowAt(point())
		result := "no accessible control there"
		if err == nil && ok && c.allowedWindow(w) == nil {
			result = fmt.Sprintf("%s %q", ctl.Role, clip(ctl.Name, 80))
			if ctl.Password {
				result += " (password field)"
			}
		}
		c.mu.Lock()
		c.mem.add(b.generation, a.Describe(), result)
		c.mu.Unlock()
		return result
	case action.Takeover:
		why := a.Reason
		if why == "" {
			why = a.Text
		}
		out.waitForUser = "Your turn: " + clip(why, 300)
		c.note("agent", out.waitForUser)
		b.abort("handed to the user")
		return "the user has been asked"
	case action.Pause:
		out.waitForUser = "Paused by the agent. " + clip(a.Reason, 300)
		b.abort("paused")
		return "paused"
	case action.Complete:
		if b.inputs > 0 {
			c.mu.Lock()
			c.mem.add(b.generation, "complete", "not accepted yet: look at the screen after your actions first")
			c.mu.Unlock()
			return "not accepted: verify the result in the next screenshot, then send complete alone"
		}
		b.completed = a.Text
		return "completed"
	}
	return "unsupported"
}
