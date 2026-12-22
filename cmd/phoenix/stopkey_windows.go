package main

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A system-wide key that stops the agent, so it can be stopped while it is working in another
// application and Phoenix is not in front.

var (
	stopUser32     = windows.NewLazySystemDLL("user32.dll")
	registerHotKey = stopUser32.NewProc("RegisterHotKey")
	getMessage     = stopUser32.NewProc("GetMessageW")
)

const (
	hotAlt      = 0x0001
	hotControl  = 0x0002
	hotNoRepeat = 0x4000
	wmHotKey    = 0x0312
)

// startStopKey registers the first free chord and returns nothing: failures are logged and
// shown in Settings.
func startStopKey() {
	go func() {
		// A hotkey belongs to the thread that registered it.
		runtime.LockOSThread()
		name := ""
		for _, c := range []struct {
			name string
			vk   uintptr
		}{{"Ctrl+Alt+Esc", 0x1b}, {"Ctrl+Alt+Backspace", 0x08}} {
			if ok, _, _ := registerHotKey.Call(0, 1, hotControl|hotAlt|hotNoRepeat, c.vk); ok != 0 {
				name = c.name
				break
			}
		}
		logf("stop key: %q", name)
		note := "No stop key could be registered; another program holds it."
		if name != "" {
			note = name + " stops the agent from any application."
		}
		runLater(func() {
			stopKeyNote = note
			pushStopKey()
		})
		if name == "" {
			return
		}
		var msg struct {
			hwnd           uintptr
			message        uint32
			wParam, lParam uintptr
			time           uint32
			x, y           int32
			private        uint32
		}
		for {
			r, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
			if msg.message == wmHotKey {
				stopLive() // first, and not through the UI thread
				runLater(func() { handleChatOp([]string{"g", "stop"}) })
			}
		}
	}()
}

var stopKeyNote string // accessed on the UI thread

func pushStopKey() {
	if stopKeyNote != "" {
		post("t" + fs + "stop-key" + fs + stopKeyNote)
	}
}
