package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"sync"
	"sync/atomic"
	"time"

	"phoenix/internal/action"
	"phoenix/internal/control"
	"phoenix/internal/desktop"
	"phoenix/internal/live"
	"phoenix/internal/liveprovider"
	"phoenix/internal/overlay"
	"phoenix/internal/perception"
	"phoenix/internal/provider"
	"phoenix/internal/telemetry"
)

// The life of one Phoenix Live session: claim the mouse and keyboard, start perception, the
// overlay, the model and takeover detection, and take all of it down again however it ends.

type liveOptions struct {
	Instruction string           `json:"instruction"`
	Engine      string           `json:"engine"`
	Model       string           `json:"model"`
	Effort      string           `json:"effort"`
	Scope       perception.Scope `json:"scope"`
	Mode        live.Mode        `json:"mode"`
	Speed       action.Speed     `json:"speed"`
	Quality     string           `json:"quality"`
	StopKey     string           `json:"stopKey"` // a second stop shortcut with Ctrl+Alt
}

// extraStopKeys are the shortcuts the user can add to Esc twice and Ctrl+Alt+Esc.
var extraStopKeys = map[string]uint32{"f10": 0x79, "f12": 0x7b}

// quietAfterCommand ignores mouse movement just after the user gave Phoenix a command: their
// hand is still leaving the button. Keys and the stop gesture are never ignored.
const quietAfterCommand = 800 * time.Millisecond

type liveRun struct {
	ctl        *live.Controller
	screen     *overlay.Overlay
	quietUntil atomic.Int64
	done       chan struct{}
}

func (r *liveRun) quiet() { r.quietUntil.Store(time.Now().Add(quietAfterCommand).UnixNano()) }

var liveState struct {
	sync.Mutex
	run      *liveRun
	starting bool
	abort    bool // Stop arrived while starting
}

func currentLive() *liveRun {
	liveState.Lock()
	defer liveState.Unlock()
	return liveState.run
}

// stopLive is the emergency stop. It needs neither the UI thread, the model nor the network.
func stopLive() {
	liveState.Lock()
	run := liveState.run
	if liveState.starting {
		liveState.abort = true
	}
	liveState.Unlock()
	if run != nil {
		run.ctl.Stop()
	}
}

// shutdownLive stops a session and waits for it to let go of everything.
func shutdownLive() {
	stopLive()
	if run := currentLive(); run != nil {
		select {
		case <-run.done:
		case <-time.After(3 * time.Second):
			logf("live: session did not end in time")
		}
	}
}

// startLive starts a session. It runs off the UI thread.
func startLive(o liveOptions) error {
	liveState.Lock()
	if liveState.run != nil || liveState.starting {
		liveState.Unlock()
		return errors.New("a live session is already running; stop it first")
	}
	liveState.starting, liveState.abort = true, false
	liveState.Unlock()

	run, err := buildLive(o)

	liveState.Lock()
	aborted := liveState.abort
	liveState.starting = false
	liveState.run = run
	liveState.Unlock()
	if err != nil {
		return err
	}
	if aborted {
		run.ctl.Stop()
	}
	return nil
}

func liveSettings(o liveOptions) (liveprovider.Capability, provider.Settings, error) {
	capability, ok := liveprovider.CapabilityFor(o.Engine)
	if !ok {
		return capability, provider.Settings{}, errors.New("choose a live engine")
	}
	if hub == nil {
		return capability, provider.Settings{}, errors.New(settingsUnavailable())
	}
	settings, err := hub.LiveSettings(capability.Provider)
	if err != nil {
		return capability, settings, err
	}
	if o.Model != "" {
		if !provider.ValidModelID(o.Model) {
			return capability, settings, provider.ErrBadModel
		}
		settings.Model = o.Model
	}
	if o.Effort != "" {
		if !provider.ValidEffort(o.Effort) {
			return capability, settings, errors.New("that is not a valid effort level")
		}
		settings.Effort = o.Effort
	}
	return capability, settings, nil
}

// checkScope confirms what the user chose to share still exists, and names a window's owner.
func checkScope(s perception.Scope) (perception.Scope, uint32, error) {
	switch s.Kind {
	case perception.ScopeWindow:
		w, ok := desktop.Describe(s.Window)
		if !ok || w.Own {
			return s, 0, errors.New("that window is no longer available")
		}
		if w.Blocked {
			return s, 0, desktop.ErrNeverTouch
		}
		return s, w.PID, nil
	case perception.ScopeDesktop:
		return s, 0, nil
	case perception.ScopeMonitor:
		if s.Monitor < 0 || s.Monitor >= len(perception.Displays()) {
			return s, 0, errors.New("that monitor is no longer connected")
		}
		return s, 0, nil
	}
	return s, 0, errors.New("choose what to share")
}

func pictureQuality(name string) (maxEdge, quality int) {
	switch name {
	case "fast":
		return 1024, 60
	case "sharp":
		return 1600, 80
	}
	return 1280, 70
}

func sessionID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "live-" + hex.EncodeToString(b[:])
}

func buildLive(o liveOptions) (_ *liveRun, err error) {
	var cleanup []func()
	undo := func() {
		for i := len(cleanup) - 1; i >= 0; i-- {
			cleanup[i]()
		}
	}
	defer func() {
		if err != nil {
			undo()
		}
	}()

	capability, settings, err := liveSettings(o)
	if err != nil {
		return nil, err
	}
	scope, scopePID, err := checkScope(o.Scope)
	if err != nil {
		return nil, err
	}
	if o.Speed != action.Instant && o.Speed != action.Natural {
		o.Speed = action.Fast
	}

	release, err := desktop.ClaimInput("live")
	if err != nil {
		return nil, err
	}
	cleanup = append(cleanup, release)

	model, err := liveprovider.Open(liveprovider.Options{Engine: o.Engine, Settings: settings, System: live.SystemPrompt})
	if err != nil {
		return nil, err
	}
	cleanup = append(cleanup, func() { _ = model.Close() })

	run := &liveRun{done: make(chan struct{})}
	run.screen, err = overlay.New(overlay.Events{
		Pause: func() {
			if r := currentLive(); r != nil {
				r.ctl.Pause()
			}
		},
		Resume: func() {
			if r := currentLive(); r != nil {
				r.quiet()
				r.ctl.Resume()
			}
		},
		Stop: stopLive,
		Open: func() { runLater(openLivePanel) },
	})
	if err != nil {
		return nil, err
	}
	cleanup = append(cleanup, run.screen.Close)

	computer := newLiveComputer()
	cleanup = append(cleanup, computer.close)

	metrics := telemetry.New()
	engine := perception.NewEngine(perception.NewCapturer(scope), liveView{}, perception.Displays, perception.Options{
		OnFrame: func(cost time.Duration, changed bool) {
			metrics.Observe(telemetry.Capture, cost)
			if changed {
				metrics.Add("changed_frames", 1)
			}
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	go engine.Run(ctx)
	cleanup = append(cleanup, func() { cancel(); engine.Wait() })

	maxEdge, quality := pictureQuality(o.Quality)
	run.ctl, err = live.New(live.Config{
		SessionID: sessionID(), Screen: engine, Computer: computer, Model: model, Capability: capability,
		UI: liveUI{run}, Metrics: metrics, Scope: scope.Kind, ScopePID: scopePID,
		Mode: o.Mode, Speed: o.Speed, MaxEdge: maxEdge, Quality: quality,
	})
	if err != nil {
		return nil, err
	}

	detector := control.Detector{Marker: desktop.InputMarker, StopKey: extraStopKeys[o.StopKey]}
	stopWatching, err := control.Watch(detector, func(s control.Signal) {
		if s == control.TookMouse && time.Now().UnixNano() < run.quietUntil.Load() {
			return
		}
		go logf("live: user input signal %d", s) // the kind only; off the hook thread
		run.ctl.UserInput(s)
	})
	if err != nil {
		return nil, err
	}
	cleanup = append(cleanup, stopWatching)

	focusWorkWindow(scope)
	run.quiet()
	if err = run.ctl.Start(ctx, o.Instruction); err != nil {
		return nil, err
	}
	runLater(func() {
		if win != nil && !win.IsMinimised() {
			win.Minimise() // out of the way of the work
		}
		addAgentActivity("tool", "Live control started", "started", 0)
	})

	started := time.Now()
	go func() {
		<-run.ctl.Done()
		report := run.ctl.Report()
		refused := run.screen.Failures()
		hidden := run.screen.Excluded()
		undo()
		liveState.Lock()
		if liveState.run == run {
			liveState.run = nil
		}
		liveState.Unlock()
		close(run.done)
		logf("live report %s overlayHidden=%v overlayFailures=%d", jsonString(report), hidden, refused)
		liveSend("ended", report)
		runLater(func() {
			addAgentActivity("tool", "Live control ended", "completed", time.Since(started).Milliseconds())
		})
	}()
	return run, nil
}

// focusWorkWindow hands the keyboard to the application the user was in, since Start was
// pressed in Phoenix.
func focusWorkWindow(scope perception.Scope) {
	if scope.Kind == perception.ScopeWindow {
		if err := desktop.Focus(scope.Window); err != nil {
			logf("live: focus shared window: %v", err)
		}
		return
	}
	for _, s := range desktop.Surfaces() {
		switch {
		case s.Own, s.Blocked, s.Title == "":
			continue
		case s.Class == "Shell_TrayWnd", s.Class == "Progman", s.Class == "WorkerW":
			continue
		}
		if err := desktop.Focus(s.Handle); err != nil {
			logf("live: focus: %v", err)
		}
		return
	}
}

// liveUI is live.UI: the on-screen overlay and the panel. Its methods are called while the
// controller holds its lock, so none of them may block.
type liveUI struct{ run *liveRun }

var liveLabels = map[live.State]string{
	live.Starting: "Starting", live.Observing: "Looking", live.Thinking: "Thinking", live.Acting: "Acting",
	live.Verifying: "Checking", live.WaitingForApplication: "Waiting for the app", live.WaitingForUser: "Waiting for you",
	live.Paused: "Paused", live.Interrupted: "You have control", live.Recovering: "Recovering",
	live.Completed: "Done", live.Failed: "Stopped with an error", live.Stopping: "Stopping",
}

func pillState(s live.Status) overlay.State {
	label := liveLabels[s.State]
	if s.Mode == live.Guide {
		if s.State == live.WaitingForApplication {
			label = "Your turn"
		}
		label = "Guide · " + label
	}
	detail := s.Message
	if detail == "" {
		detail = s.Action
	}
	if detail == "" {
		detail = s.Instruction
	}
	return overlay.State{
		Visible: s.State != live.Stopped, Label: label, Detail: detail,
		Paused: s.State.Holding() && s.State != live.Completed,
		Alert:  s.State == live.WaitingForUser || s.State == live.Failed,
	}
}

func (u liveUI) Status(s live.Status) {
	u.run.screen.Show(pillState(s))
	if s.State.Holding() || s.State == live.Stopped {
		u.run.screen.HideCursor()
	}
	liveSend("status", s)
}

func (u liveUI) Note(n live.Note)     { liveSend("note", n) }
func (u liveUI) Cursor(p image.Point) { u.run.screen.Cursor(p) }
func (u liveUI) Pulse(p image.Point)  { u.run.screen.Pulse(p) }
func (u liveUI) Annotate(m live.Mark) { u.run.screen.Mark(m.Shape, m.Rect, m.Text) }
func (u liveUI) ClearMarks()          { u.run.screen.Clear() }

func (u liveUI) Avoid(p image.Point) bool {
	pill := u.run.screen.Avoid(p)
	panel := avoidLivePanel(p)
	return pill || panel
}

// liveScopes lists what can be shared, for the panel's picker.
type liveScope struct {
	Label string           `json:"label"`
	Scope perception.Scope `json:"scope"`
}

func liveScopes() []liveScope {
	displays := perception.Displays()
	out := []liveScope{}
	for _, d := range displays {
		primary := ""
		if d.Primary && len(displays) > 1 {
			primary = ", main"
		}
		out = append(out, liveScope{
			Label: fmt.Sprintf("Monitor %d (%d×%d%s)", d.Index+1, d.Bounds.Dx(), d.Bounds.Dy(), primary),
			Scope: perception.Scope{Kind: perception.ScopeMonitor, Monitor: d.Index},
		})
	}
	if len(displays) > 1 {
		out = append(out, liveScope{Label: "All monitors", Scope: perception.Scope{Kind: perception.ScopeDesktop}})
	}
	windows := 0
	for _, s := range desktop.Surfaces() {
		if s.Own || s.Blocked || s.Title == "" || s.Class == "Shell_TrayWnd" || s.Class == "Progman" || windows >= 25 {
			continue
		}
		title := []rune(s.Title)
		if len(title) > 60 {
			title = append(title[:59], '…')
		}
		windows++
		out = append(out, liveScope{Label: "Window: " + string(title), Scope: perception.Scope{Kind: perception.ScopeWindow, Window: s.Handle}})
	}
	return out
}
