package main

import (
	"encoding/json"
	"image"
	"strconv"
	"strings"
	"sync/atomic"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"phoenix/internal/live"
	"phoenix/internal/liveprovider"
	"phoenix/internal/perception"
)

// The Live control panel: a small always-on-top window, left out of screen captures, where the
// user starts a session and steers it without returning to the main window.

var (
	livePanel      *application.WebviewWindow // UI thread only
	livePanelReady bool                       // UI thread only
	livePanelTask  string                     // UI thread only: a task to offer once the panel is ready
	livePanelHWND  atomic.Uintptr
)

// routeLiveMessage takes the panel's messages before the main window's. Stop goes straight to
// the session, so it works even while the UI thread is busy.
func routeLiveMessage(message string) bool {
	op, ok := strings.CutPrefix(message, "x"+fs)
	if !ok {
		return false
	}
	if op == "stop" {
		go stopLive()
		return true
	}
	runLater(func() { handleLiveOp(strings.SplitN(op, fs, 3)) })
	return true
}

// openLivePanelWith opens the panel with a task already typed in. The user still picks what to
// share and presses Start.
func openLivePanelWith(task string) {
	const maxTask = 4000 // what the panel's own box accepts
	if r := []rune(strings.TrimSpace(task)); len(r) > maxTask {
		task = string(r[:maxTask])
	} else {
		task = string(r)
	}
	openLivePanel()
	if task == "" {
		return
	}
	if livePanelReady {
		liveSend("task", task)
	} else {
		livePanelTask = task
	}
}

func openLivePanel() {
	if livePanel != nil {
		livePanel.Show()
		if livePanel.IsMinimised() {
			livePanel.UnMinimise()
		}
		livePanel.Focus()
		return
	}
	livePanel = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "live",
		Title:            "Phoenix Live",
		Width:            400,
		Height:           640,
		MinWidth:         340,
		MinHeight:        420,
		URL:              "/live.html",
		AlwaysOnTop:      true,
		BackgroundColour: application.NewRGB(0x15, 0x0e, 0x12),
		// Windows leaves the panel out of screenshots, so the model never sees it.
		ContentProtectionEnabled:   true,
		DevToolsEnabled:            debugBuild,
		DefaultContextMenuDisabled: !debugBuild,
		ZoomControlEnabled:         false,
		Windows:                    application.WindowsWindow{Theme: application.Dark},
	})
	// Closing hides it: a running session keeps its pill, and the pill reopens the panel.
	livePanel.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !quitting {
			e.Cancel()
			livePanel.Hide()
		}
	})
	h := uintptr(livePanel.NativeWindow())
	livePanelHWND.Store(h)
	placeLivePanel(h, false)
}

var (
	pLiveGetWindowRect = stopUser32.NewProc("GetWindowRect")
	pLiveIsVisible     = stopUser32.NewProc("IsWindowVisible")
)

type liveRect struct{ Left, Top, Right, Bottom int32 }

func livePanelRect(h uintptr) (image.Rectangle, bool) {
	var r liveRect
	if visible, _, _ := pLiveIsVisible.Call(h); visible == 0 {
		return image.Rectangle{}, false
	}
	if ok, _, _ := pLiveGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return image.Rectangle{}, false
	}
	return image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)), true
}

// placeLivePanel puts the panel in a bottom corner of the main monitor.
func placeLivePanel(h uintptr, left bool) {
	var r liveRect
	if ok, _, _ := pLiveGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return
	}
	for _, d := range perception.Displays() {
		if !d.Primary {
			continue
		}
		scale := d.ScaleFactor()
		x := d.Bounds.Max.X - int(r.Right-r.Left) - int(16*scale)
		if left {
			x = d.Bounds.Min.X + int(16*scale)
		}
		y := max(d.Bounds.Min.Y, d.Bounds.Max.Y-int(r.Bottom-r.Top)-int(64*scale))
		const asyncWindowPos = 0x4000 // never wait for the window's thread
		pSetWindowPos.Call(h, 0, uintptr(x), uintptr(y), 0, 0, swpNoSize|swpNoActivate|0x0004|asyncWindowPos)
		return
	}
}

// avoidLivePanel moves the panel to the other corner when it covers a point being worked on.
// Any goroutine may call it.
func avoidLivePanel(p image.Point) bool {
	h := livePanelHWND.Load()
	if h == 0 {
		return false
	}
	r, ok := livePanelRect(h)
	if !ok || !p.In(r) {
		return false
	}
	mid := 0
	for _, d := range perception.Displays() {
		if d.Primary {
			mid = (d.Bounds.Min.X + d.Bounds.Max.X) / 2
		}
	}
	placeLivePanel(h, (r.Min.X+r.Max.X)/2 > mid)
	return true
}

// liveSend sends one event to the panel. It never blocks, so any goroutine may call it.
func liveSend(kind string, data any) {
	encoded, err := json.Marshal(map[string]any{"t": kind, "d": data})
	if err != nil {
		return
	}
	// A JSON string literal: nothing in the payload can break out of the call.
	literal, err := json.Marshal(string(encoded))
	if err != nil {
		return
	}
	script := "window.__live&&window.__live(" + string(literal) + ")"
	runLater(func() {
		if livePanel != nil && livePanelReady {
			livePanel.ExecJS(script)
		}
	})
}

type liveEngine struct {
	liveprovider.Capability
	Model string `json:"model"` // the saved choice, shown as the default
}

type liveSetup struct {
	Engines []liveEngine `json:"engines"`
	Default string       `json:"default"`
	Scopes  []liveScope  `json:"scopes"`
	StopKey string       `json:"stopKey"`
}

func pushLiveSetup() {
	setup := liveSetup{Scopes: liveScopes(), StopKey: stopKeyNote}
	for _, c := range liveprovider.Capabilities() {
		e := liveEngine{Capability: c}
		if hub != nil {
			e.Model = hub.Selected(c.Provider).Model
		}
		setup.Engines = append(setup.Engines, e)
	}
	if hub != nil {
		setup.Default = string(hub.Default())
	}
	liveSend("setup", setup)
	if run := currentLive(); run != nil {
		liveSend("status", run.ctl.Snapshot())
	}
}

// handleLiveOp runs on the UI thread. f is the operation and its arguments.
func handleLiveOp(f []string) {
	arg := func(i int) string {
		if len(f) > i {
			return f[i]
		}
		return ""
	}
	run := currentLive()
	switch arg(0) {
	case "ready":
		livePanelReady = true
		pushLiveSetup()
		if livePanelTask != "" {
			liveSend("task", livePanelTask)
			livePanelTask = ""
		}
	case "refresh":
		pushLiveSetup()
	case "start":
		var o liveOptions
		if err := json.Unmarshal([]byte(arg(1)), &o); err != nil {
			liveSend("error", "Could not read the start options.")
			return
		}
		go func() {
			if err := startLive(o); err != nil {
				logf("live start: %v", err)
				liveSend("error", err.Error())
			}
		}()
	}
	if run == nil {
		return
	}
	switch arg(0) {
	case "steer":
		run.quiet()
		run.ctl.Steer(arg(1))
	case "pause":
		run.ctl.Pause()
	case "resume":
		run.quiet()
		run.ctl.Resume()
	case "mode":
		run.ctl.SetMode(live.Mode(arg(1)))
	case "approve":
		if id, err := strconv.ParseUint(arg(1), 10, 64); err == nil {
			run.quiet()
			run.ctl.Approve(id, arg(2) == "1")
		}
	case "clear":
		run.screen.Clear()
	case "report":
		liveSend("report", run.ctl.Report())
	}
}
