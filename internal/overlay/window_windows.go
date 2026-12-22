package overlay

import (
	"errors"
	"image"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	pRegisterClassEx          = user32.NewProc("RegisterClassExW")
	pCreateWindowEx           = user32.NewProc("CreateWindowExW")
	pDestroyWindow            = user32.NewProc("DestroyWindow")
	pDefWindowProc            = user32.NewProc("DefWindowProcW")
	pShowWindow               = user32.NewProc("ShowWindow")
	pSetWindowPos             = user32.NewProc("SetWindowPos")
	pSetWindowText            = user32.NewProc("SetWindowTextW")
	pUpdateLayeredWindow      = user32.NewProc("UpdateLayeredWindow")
	pSetWindowDisplayAffinity = user32.NewProc("SetWindowDisplayAffinity")
	pNotifyWinEvent           = user32.NewProc("NotifyWinEvent")
	pSetWindowLong            = user32.NewProc("SetWindowLongW")
	pLoadCursor               = user32.NewProc("LoadCursorW")
)

type wndClassEx struct {
	Size, Style                        uint32
	WndProc                            uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background uintptr
	MenuName, ClassName                *uint16
	IconSm                             uintptr
}

// clicks maps a pill window to its click handler; click-through windows never appear here.
var clicks sync.Map // uintptr -> func(image.Point)

var wndProc = syscall.NewCallback(func(hwnd, message, wParam, lParam uintptr) uintptr {
	const wmMouseActivate, wmLButtonUp, maNoActivate = 0x0021, 0x0202, 3
	switch message {
	case wmMouseActivate:
		return maNoActivate
	case wmLButtonUp:
		if f, ok := clicks.Load(hwnd); ok {
			f.(func(image.Point))(image.Pt(int(int16(lParam)), int(int16(lParam>>16))))
			return 0
		}
	}
	r, _, _ := pDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
})

const className = "PhoenixLiveOverlay"

var registerClass = sync.OnceValue(func() error {
	name, _ := windows.UTF16PtrFromString(className)
	hand, _, _ := pLoadCursor.Call(0, 32649) // IDC_HAND, for the pill's buttons
	class := wndClassEx{WndProc: wndProc, Cursor: hand, ClassName: name}
	class.Size = uint32(unsafe.Sizeof(class))
	if atom, _, err := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
		return errors.Join(errors.New("could not register the overlay window class"), err)
	}
	return nil
})

// window is one layered, always-on-top window showing one sprite.
type window struct {
	hwnd     uintptr
	bounds   image.Rectangle
	visible  bool
	excluded bool // hidden from screen capture
}

func newWindow(clickThrough bool) (*window, error) {
	if err := registerClass(); err != nil {
		return nil, err
	}
	const (
		popup       = 0x80000000
		topmost     = 0x00000008
		transparent = 0x00000020
		toolWindow  = 0x00000080
		layered     = 0x00080000
		noActivate  = 0x08000000
	)
	style := uintptr(topmost | toolWindow | noActivate)
	if clickThrough {
		style |= transparent
	}
	name, _ := windows.UTF16PtrFromString(className)
	hwnd, _, err := pCreateWindowEx.Call(style, uintptr(unsafe.Pointer(name)), 0, popup, 0, 0, 1, 1, 0, 0, 0, 0)
	if hwnd == 0 {
		return nil, errors.Join(errors.New("could not create an overlay window"), err)
	}
	// Order matters: Windows 10 refuses capture exclusion once a window is layered, but keeps
	// it on a window that becomes layered afterwards.
	const excludeFromCapture = 0x11
	ok, _, _ := pSetWindowDisplayAffinity.Call(hwnd, excludeFromCapture)
	gwlExStyle := ^uintptr(19) // -20
	pSetWindowLong.Call(hwnd, gwlExStyle, style|layered)
	return &window{hwnd: hwnd, excluded: ok != 0}, nil
}

type blendFunction struct{ Op, Flags, Alpha, Format byte }

// show uploads the sprite, places the window and makes it visible.
func (w *window) show(s sprite, alpha byte) error {
	size := image.Pt(s.canvas.W, s.canvas.H)
	b, err := newBitmap(size)
	if err != nil {
		return err
	}
	defer b.release()
	copy(b.pixels(), s.canvas.Pix)
	dst := struct{ X, Y int32 }{int32(s.at.X), int32(s.at.Y)}
	extent := struct{ W, H int32 }{int32(size.X), int32(size.Y)}
	var src struct{ X, Y int32 }
	blend := blendFunction{Alpha: alpha, Format: 1} // per-pixel alpha
	const ulwAlpha = 2
	ok, _, err := pUpdateLayeredWindow.Call(w.hwnd, 0, uintptr(unsafe.Pointer(&dst)), uintptr(unsafe.Pointer(&extent)),
		b.dc, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), ulwAlpha)
	if ok == 0 {
		return errors.Join(errors.New("could not draw the overlay"), err)
	}
	w.bounds = s.bounds()
	if !w.visible {
		const showNoActivate = 4
		pShowWindow.Call(w.hwnd, showNoActivate)
		w.visible = true
		w.raise()
	}
	return nil
}

// fade changes only the window's overall opacity.
func (w *window) fade(alpha byte) {
	blend := blendFunction{Alpha: alpha, Format: 1}
	pUpdateLayeredWindow.Call(w.hwnd, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&blend)), 2)
}

const (
	swpNoSize     = 0x0001
	swpNoMove     = 0x0002
	swpNoActivate = 0x0010
)

func (w *window) move(p image.Point) {
	pSetWindowPos.Call(w.hwnd, ^uintptr(0), uintptr(p.X), uintptr(p.Y), 0, 0, swpNoSize|swpNoActivate) // HWND_TOPMOST
	w.bounds = w.bounds.Add(p.Sub(w.bounds.Min))
}

// raise puts the window above other always-on-top windows, such as menus opened since.
func (w *window) raise() {
	pSetWindowPos.Call(w.hwnd, ^uintptr(0), 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoActivate)
}

func (w *window) hide() {
	if w.visible {
		pShowWindow.Call(w.hwnd, 0)
		w.visible = false
	}
}

// announce sets the window's accessible name and tells screen readers it changed.
func (w *window) announce(text string) {
	u := utf16Of(text)
	pSetWindowText.Call(w.hwnd, uintptr(unsafe.Pointer(&u[0])))
	const nameChange = 0x800C
	pNotifyWinEvent.Call(nameChange, w.hwnd, 0, 0)
}

func (w *window) destroy() {
	clicks.Delete(w.hwnd)
	pDestroyWindow.Call(w.hwnd)
}
