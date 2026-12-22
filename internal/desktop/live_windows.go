//go:build windows

package desktop

// Native operations for a live session, called directly in process: window hit-testing,
// marked input injection, focusing and launching.

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// InputMarker tags every event Phoenix injects, so the takeover hooks can tell them from
// the user's own mouse and keyboard.
const InputMarker uintptr = 0x50485831 // "PHX1"

var (
	procGetClassName       = user32.NewProc("GetClassNameW")
	procGetCursorPos       = user32.NewProc("GetCursorPos")
	procWindowFromPoint    = user32.NewProc("WindowFromPoint")
	procGetAncestor        = user32.NewProc("GetAncestor")
	procGetWindow          = user32.NewProc("GetWindow")
	procGetWindowLong      = user32.NewProc("GetWindowLongW")
	procSetCursorPosLive   = user32.NewProc("SetCursorPos")
	procMapVirtualKey      = user32.NewProc("MapVirtualKeyW")
	procAttachThread       = user32.NewProc("AttachThreadInput")
	procBringToTop         = user32.NewProc("BringWindowToTop")
	procGetDisplayAffinity = user32.NewProc("GetWindowDisplayAffinity")
	procDwmGetAttribute    = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")
)

// Surface is a visible top-level window, menus and pop-ups included.
type Surface struct {
	Handle  uintptr
	PID     uint32
	App     string
	Title   string
	Class   string
	Rect    image.Rectangle
	Blocked bool // never-touch list
	Own     bool // belongs to this process
}

var surfaceEnum struct {
	sync.Mutex
	out     []Surface
	visited int
	apps    map[uint32]string
}

var surfaceCallback = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
	e := &surfaceEnum
	if e.visited++; e.visited > 1000 || len(e.out) >= 200 {
		return 0
	}
	if s, ok := describeSurface(hwnd, e.apps); ok {
		e.out = append(e.out, s)
	}
	return 1
})

func describeSurface(hwnd uintptr, apps map[uint32]string) (Surface, bool) {
	if visible, _, _ := procIsWindowVisible.Call(hwnd); visible == 0 {
		return Surface{}, false
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		return Surface{}, false
	}
	var cloaked uint32
	if procDwmGetAttribute.Find() == nil {
		procDwmGetAttribute.Call(hwnd, 14, uintptr(unsafe.Pointer(&cloaked)), 4) // DWMWA_CLOAKED
	}
	if cloaked != 0 {
		return Surface{}, false
	}
	// Click-through windows (overlays) do not receive the pointer, so they are not a surface.
	style, _, _ := procGetWindowLong.Call(hwnd, ^uintptr(19)) // GWL_EXSTYLE (-20)
	const transparent, layered = 0x20, 0x80000
	if style&transparent != 0 && style&layered != 0 {
		return Surface{}, false
	}
	var r windowRect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return Surface{}, false
	}
	var pid uint32
	_, _ = windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid)
	app, known := apps[pid]
	if !known {
		app = processName(pid)
		if apps != nil {
			apps[pid] = app
		}
	}
	var title, class [256]uint16
	n, _, _ := procGetWindowText.Call(hwnd, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	c, _, _ := procGetClassName.Call(hwnd, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	s := Surface{
		Handle: hwnd, PID: pid, App: app, Title: windows.UTF16ToString(title[:n]), Class: windows.UTF16ToString(class[:c]),
		Rect: image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom)),
		Own:  pid == uint32(os.Getpid()),
	}
	// A process whose name cannot be read is treated as off limits.
	s.Blocked = !s.Own && (app == "" || BlockedWindow(app, s.Title))
	return s, true
}

func processName(pid uint32) string {
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(process)
	var exe [1024]uint16
	size := uint32(len(exe))
	if windows.QueryFullProcessImageName(process, 0, &exe[0], &size) != nil {
		return ""
	}
	return filepath.Base(windows.UTF16ToString(exe[:size]))
}

// Surfaces lists visible top-level windows, topmost first.
func Surfaces() []Surface {
	surfaceEnum.Lock()
	defer surfaceEnum.Unlock()
	surfaceEnum.out, surfaceEnum.visited, surfaceEnum.apps = make([]Surface, 0, 40), 0, map[uint32]string{}
	procEnumWindows.Call(surfaceCallback, 0)
	return surfaceEnum.out
}

// Foreground is the window that has the keyboard.
func Foreground() uintptr {
	h, _, _ := procGetForegroundWindow.Call()
	return h
}

// RootAt is the top-level window that would receive a click at p.
func RootAt(p image.Point) (Surface, bool) {
	packed := uintptr(uint32(int32(p.X))) | uintptr(uint32(int32(p.Y)))<<32
	h, _, _ := procWindowFromPoint.Call(packed)
	if h == 0 {
		return Surface{}, false
	}
	if root, _, _ := procGetAncestor.Call(h, 2); root != 0 { // GA_ROOT
		h = root
	}
	return describeSurface(h, nil)
}

// Describe reads one window.
func Describe(hwnd uintptr) (Surface, bool) { return describeSurface(hwnd, nil) }

// HiddenFromCapture reports whether a window of this process is left out of screen captures.
func HiddenFromCapture(hwnd uintptr) bool {
	var affinity uint32
	ok, _, _ := procGetDisplayAffinity.Call(hwnd, uintptr(unsafe.Pointer(&affinity)))
	return ok != 0 && affinity == 0x11 // WDA_EXCLUDEFROMCAPTURE
}

// CursorPos is the pointer position in physical desktop pixels.
func CursorPos() image.Point {
	var p struct{ X, Y int32 }
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	return image.Pt(int(p.X), int(p.Y))
}

// Focus brings a window to the front. Windows lets only some processes do this, so the input
// queue of the current foreground thread is borrowed for the call.
func Focus(hwnd uintptr) error {
	s, ok := describeSurface(hwnd, nil)
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		procShowWindow.Call(hwnd, 9) // SW_RESTORE
		s, ok = describeSurface(hwnd, nil)
	}
	if !ok {
		return errors.New("that window is no longer available")
	}
	if s.Blocked {
		return ErrNeverTouch
	}
	if Foreground() == hwnd {
		return nil
	}
	current := uintptr(windows.GetCurrentThreadId())
	var pid uint32
	fgThread, _ := windows.GetWindowThreadProcessId(windows.HWND(Foreground()), &pid)
	if fgThread != 0 {
		procAttachThread.Call(current, uintptr(fgThread), 1)
		defer procAttachThread.Call(current, uintptr(fgThread), 0)
	}
	procBringToTop.Call(hwnd)
	procSetForeground.Call(hwnd)
	if Foreground() != hwnd {
		return errors.New("Windows did not let Phoenix focus that window; click it in the screenshot instead")
	}
	return nil
}

// LaunchByName opens the installed application whose name matches best. It only opens
// entries from the Windows application list, never a command line.
func LaunchByName(ctx context.Context, name string) (string, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\\/\x00\r\n") {
		return "", errors.New("give a short application name")
	}
	name = strings.TrimSuffix(name, ".exe")
	apps, err := nativeApps(ctx)
	if err != nil {
		return "", err
	}
	var matches []desktopApp
	for _, a := range apps {
		lower := strings.ToLower(a.Name)
		if lower == name {
			matches = []desktopApp{a}
			break
		}
		if strings.Contains(lower, name) {
			matches = append(matches, a)
		}
	}
	if len(matches) == 0 {
		return "", fmt.Errorf("no installed application is named %q", name)
	}
	sort.SliceStable(matches, func(i, j int) bool { return len(matches[i].Name) < len(matches[j].Name) })
	pick := matches[0]
	if BlockedWindow(pick.Name, pick.Name) {
		return "", ErrNeverTouch
	}
	return pick.Name, nativeLaunchApp(ctx, pick.AppID)
}

// ── Injection ──────────────────────────────────────────────────────────────

type mouseInput struct {
	dx, dy             int32
	data, flags, stamp uint32
	extra              uintptr
}

// Injector sends marked input with SendInput. It holds no state; the control gate above it
// remembers what is held down.
type Injector struct{}

func sendOne(r *inputRecord) error {
	sent, _, _ := procSendInput.Call(1, uintptr(unsafe.Pointer(r)), unsafe.Sizeof(inputRecord{}))
	if sent != 1 {
		return errors.New("Windows refused the input; the target may be running as administrator")
	}
	return nil
}

func sendMouse(flags uint32, dx, dy int32, data uint32) error {
	r := inputRecord{}
	*(*mouseInput)(unsafe.Pointer(&r.payload[0])) = mouseInput{dx: dx, dy: dy, data: data, flags: flags, extra: InputMarker}
	return sendOne(&r)
}

// Move puts the pointer at p using absolute virtual-desktop coordinates.
func (Injector) Move(p image.Point) error {
	metric := func(i uintptr) int {
		v, _, _ := procSystemMetrics.Call(i)
		return int(int32(v))
	}
	left, top, w, h := metric(76), metric(77), metric(78), metric(79)
	if w <= 0 || h <= 0 || p.X < left || p.Y < top || p.X >= left+w || p.Y >= top+h {
		return errors.New("the point is outside the visible desktop")
	}
	const move, absolute, virtualDesk = 0x0001, 0x8000, 0x4000
	// The centre of the pixel in the 0..65535 range Windows expects.
	nx := int32((int64(p.X-left)*65536 + int64(w)/2 + 32768/int64(w)) / int64(w))
	ny := int32((int64(p.Y-top)*65536 + int64(h)/2 + 32768/int64(h)) / int64(h))
	if err := sendMouse(move|absolute|virtualDesk, nx, ny, 0); err != nil {
		return err
	}
	if got := CursorPos(); got != p { // rounding, or a mixed-DPI edge
		procSetCursorPosLive.Call(uintptr(uint32(int32(p.X))), uintptr(uint32(int32(p.Y))))
	}
	return nil
}

// Button presses or releases "left", "right" or "middle".
func (Injector) Button(button string, down bool) error {
	flags := map[string][2]uint32{"left": {0x0002, 0x0004}, "right": {0x0008, 0x0010}, "middle": {0x0020, 0x0040}}
	f, ok := flags[button]
	if !ok {
		return errors.New("unknown mouse button")
	}
	if down {
		return sendMouse(f[0], 0, 0, 0)
	}
	return sendMouse(f[1], 0, 0, 0)
}

// Wheel scrolls by notches; positive is up, or right when horizontal.
func (Injector) Wheel(notches int, horizontal bool) error {
	flag := uint32(0x0800)
	if horizontal {
		flag = 0x1000
	}
	return sendMouse(flag, 0, 0, uint32(int32(notches*120)))
}

// Key presses or releases a virtual key.
func (Injector) Key(vk uint16, down bool) error {
	r := inputRecord{kind: inputKeyboard}
	k := (*keyInput)(unsafe.Pointer(&r.payload[0]))
	scan, _, _ := procMapVirtualKey.Call(uintptr(vk), 0)
	k.vk, k.scan, k.extra = vk, uint16(scan), InputMarker
	switch vk {
	case 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x2d, 0x2e, 0x5b, 0x5c, 0x5d, 0x6f, 0x90, 0xa3, 0xa5:
		k.flags |= 1 // KEYEVENTF_EXTENDEDKEY
	}
	if !down {
		k.flags |= keyReleased
	}
	return sendOne(&r)
}

// Rune types one character, as Unicode, independent of the keyboard layout.
func (Injector) Rune(ch rune) error {
	for _, unit := range utf16.Encode([]rune{ch}) {
		for _, up := range []bool{false, true} {
			r := unicodeKey(unit, up)
			(*keyInput)(unsafe.Pointer(&r.payload[0])).extra = InputMarker
			if err := sendOne(&r); err != nil {
				return err
			}
		}
	}
	return nil
}
