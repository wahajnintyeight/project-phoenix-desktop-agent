package control

import (
	"errors"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32             = windows.NewLazySystemDLL("user32.dll")
	pSetWindowsHookEx  = user32.NewProc("SetWindowsHookExW")
	pUnhookWindowsHook = user32.NewProc("UnhookWindowsHookEx")
	pCallNextHookEx    = user32.NewProc("CallNextHookEx")
	pGetMessage        = user32.NewProc("GetMessageW")
	pPostThreadMessage = user32.NewProc("PostThreadMessageW")
)

type point struct{ X, Y int32 }

type mouseHook struct {
	Pt          point
	Data, Flags uint32
	Time        uint32
	Extra       uintptr
}

type keyHook struct {
	VK, Scan, Flags, Time uint32
	Extra                 uintptr
}

// The hooks are process-wide; only one watcher runs at a time.
var hookState struct {
	sync.Mutex
	detector Detector
	signal   func(Signal)
	running  bool
}

var mouseCallback = syscall.NewCallback(func(code int32, wParam uintptr, lParam *mouseHook) uintptr {
	if code == 0 && lParam != nil {
		const mouseMove = 0x0200
		if s := hookState.detector.Mouse(int(lParam.Pt.X), int(lParam.Pt.Y), wParam == mouseMove, lParam.Extra, time.Now()); s != None {
			hookState.signal(s)
		}
	}
	r, _, _ := pCallNextHookEx.Call(0, uintptr(code), wParam, uintptr(unsafe.Pointer(lParam)))
	return r
})

var keyCallback = syscall.NewCallback(func(code int32, wParam uintptr, lParam *keyHook) uintptr {
	if code == 0 && lParam != nil {
		const keyDown, sysKeyDown = 0x0100, 0x0104
		down := wParam == keyDown || wParam == sysKeyDown
		if s := hookState.detector.Key(lParam.VK, down, lParam.Extra, time.Now()); s != None {
			hookState.signal(s)
		}
	}
	r, _, _ := pCallNextHookEx.Call(0, uintptr(code), wParam, uintptr(unsafe.Pointer(lParam)))
	return r
})

// Watch reports the user's own input until the returned stop function is called. signal runs
// on the hook thread and must return at once: Windows removes slow hooks. Input is never
// swallowed; the user's keys and clicks reach their applications as usual.
func Watch(detector Detector, signal func(Signal)) (stop func(), err error) {
	hookState.Lock()
	defer hookState.Unlock()
	if hookState.running {
		return nil, errors.New("takeover detection is already running")
	}
	hookState.detector, hookState.signal = detector, signal
	ready := make(chan uint32, 1)
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		mouse, _, _ := pSetWindowsHookEx.Call(14, mouseCallback, 0, 0) // WH_MOUSE_LL
		keys, _, _ := pSetWindowsHookEx.Call(13, keyCallback, 0, 0)    // WH_KEYBOARD_LL
		if mouse == 0 || keys == 0 {
			for _, h := range []uintptr{mouse, keys} {
				if h != 0 {
					pUnhookWindowsHook.Call(h)
				}
			}
			ready <- 0
			return
		}
		defer pUnhookWindowsHook.Call(mouse)
		defer pUnhookWindowsHook.Call(keys)
		var msg struct {
			hwnd           uintptr
			message        uint32
			wParam, lParam uintptr
			time           uint32
			pt             point
			private        uint32
		}
		ready <- windows.GetCurrentThreadId()
		for {
			r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(r) <= 0 {
				return
			}
		}
	}()
	thread := <-ready
	if thread == 0 {
		return nil, errors.New("Windows did not allow takeover detection; Live control will not start without it")
	}
	hookState.running = true
	var once sync.Once
	return func() {
		once.Do(func() {
			const quit = 0x0012
			pPostThreadMessage.Call(uintptr(thread), quit, 0, 0)
			<-done
			hookState.Lock()
			hookState.running = false
			hookState.Unlock()
		})
	}, nil
}
