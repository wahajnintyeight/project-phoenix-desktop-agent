package perception

import (
	"context"
	"errors"
	"image"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")

	pGetDC              = user32.NewProc("GetDC")
	pReleaseDC          = user32.NewProc("ReleaseDC")
	pPrintWindow        = user32.NewProc("PrintWindow")
	pGetWindowRect      = user32.NewProc("GetWindowRect")
	pIsWindow           = user32.NewProc("IsWindow")
	pIsIconic           = user32.NewProc("IsIconic")
	pCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	pSelectObject       = gdi32.NewProc("SelectObject")
	pDeleteObject       = gdi32.NewProc("DeleteObject")
	pDeleteDC           = gdi32.NewProc("DeleteDC")
	pBitBlt             = gdi32.NewProc("BitBlt")
	pGdiFlush           = gdi32.NewProc("GdiFlush")
)

type rect32 struct{ Left, Top, Right, Bottom int32 }

func (r rect32) rect() image.Rectangle {
	return image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
}

type bitmapInfoHeader struct {
	Size                         uint32
	Width, Height                int32
	Planes, BitCount             uint16
	Compression, SizeImage       uint32
	XPelsPerMeter, YPelsPerMeter int32
	ClrUsed, ClrImportant        uint32
}

// dib is a reusable top-down 32-bit bitmap selected into its own memory DC.
type dib struct {
	screen, dc, bitmap, old uintptr
	bits                    unsafe.Pointer
	size                    image.Point
}

func (d *dib) resize(size image.Point) error {
	if d.size == size && d.dc != 0 {
		return nil
	}
	d.release()
	if size.X <= 0 || size.Y <= 0 || size.X > 16384 || size.Y > 16384 {
		return errors.New("nothing visible to capture")
	}
	d.screen, _, _ = pGetDC.Call(0)
	if d.screen == 0 {
		return errors.New("could not get a display context")
	}
	d.dc, _, _ = pCreateCompatibleDC.Call(d.screen)
	if d.dc == 0 {
		d.release()
		return errors.New("could not create a capture context")
	}
	info := bitmapInfoHeader{Size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), Width: int32(size.X), Height: -int32(size.Y), Planes: 1, BitCount: 32}
	d.bitmap, _, _ = pCreateDIBSection.Call(d.dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&d.bits)), 0, 0)
	if d.bitmap == 0 || d.bits == nil {
		d.release()
		return errors.New("could not allocate capture pixels")
	}
	d.old, _, _ = pSelectObject.Call(d.dc, d.bitmap)
	d.size = size
	return nil
}

func (d *dib) copyTo(dst []byte) []byte {
	pGdiFlush.Call()
	n := d.size.X * d.size.Y * 4
	if cap(dst) < n {
		dst = make([]byte, n)
	}
	dst = dst[:n]
	copy(dst, unsafe.Slice((*byte)(d.bits), n))
	return dst
}

func (d *dib) release() {
	if d.dc != 0 && d.old != 0 {
		pSelectObject.Call(d.dc, d.old)
	}
	if d.bitmap != 0 {
		pDeleteObject.Call(d.bitmap)
	}
	if d.dc != 0 {
		pDeleteDC.Call(d.dc)
	}
	if d.screen != 0 {
		pReleaseDC.Call(0, d.screen)
	}
	*d = dib{}
}

// gdiScreen copies a rectangle of the desktop with BitBlt. It works everywhere, including
// across monitors, but cannot tell whether anything changed.
type gdiScreen struct {
	area func() image.Rectangle
	d    dib
}

// NewScreenCapturer captures a rectangle of the desktop with GDI. area is re-read on every
// capture so resolution changes are followed.
func NewScreenCapturer(area func() image.Rectangle) Capturer { return &gdiScreen{area: area} }

func (g *gdiScreen) Name() string { return "gdi" }
func (g *gdiScreen) Close()       { g.d.release() }

func (g *gdiScreen) Capture(_ context.Context, dst *Raw) (bool, error) {
	r := g.area()
	if err := g.d.resize(r.Size()); err != nil {
		return false, err
	}
	const srcCopy = 0x00CC0020
	ok, _, _ := pBitBlt.Call(g.d.dc, 0, 0, uintptr(r.Dx()), uintptr(r.Dy()), g.d.screen, uintptr(r.Min.X), uintptr(r.Min.Y), srcCopy)
	if ok == 0 {
		g.d.release() // a locked or switched desktop invalidates the screen DC
		return false, errors.New("Windows refused the screen copy")
	}
	dst.Pix, dst.Bounds, dst.Protected = g.d.copyTo(dst.Pix), r, false
	return true, nil
}

// windowCapture renders one window with PrintWindow, so nothing that overlaps it is ever read.
type windowCapture struct {
	hwnd uintptr
	d    dib
}

// NewWindowCapturer captures a single application window.
func NewWindowCapturer(hwnd uintptr) Capturer { return &windowCapture{hwnd: hwnd} }

func (w *windowCapture) Name() string { return "printwindow" }
func (w *windowCapture) Close()       { w.d.release() }

// ErrWindowGone ends a session whose shared window was closed.
var ErrWindowGone = errors.New("the shared window was closed")

func (w *windowCapture) Capture(_ context.Context, dst *Raw) (bool, error) {
	if ok, _, _ := pIsWindow.Call(w.hwnd); ok == 0 {
		return false, ErrWindowGone
	}
	if iconic, _, _ := pIsIconic.Call(w.hwnd); iconic != 0 {
		return false, errors.New("the shared window is minimized")
	}
	var r rect32
	if ok, _, _ := pGetWindowRect.Call(w.hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return false, ErrWindowGone
	}
	area := r.rect()
	if err := w.d.resize(area.Size()); err != nil {
		return false, err
	}
	const renderFullContent = 2
	if ok, _, _ := pPrintWindow.Call(w.hwnd, w.d.dc, renderFullContent); ok == 0 {
		return false, errors.New("this application does not support window capture")
	}
	dst.Pix, dst.Bounds, dst.Protected = w.d.copyTo(dst.Pix), area, false
	return true, nil
}
