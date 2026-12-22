package overlay

import (
	"errors"
	"image"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")

	pCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	pSelectObject       = gdi32.NewProc("SelectObject")
	pDeleteObject       = gdi32.NewProc("DeleteObject")
	pDeleteDC           = gdi32.NewProc("DeleteDC")
	pCreateFont         = gdi32.NewProc("CreateFontW")
	pSetBkMode          = gdi32.NewProc("SetBkMode")
	pSetTextColor       = gdi32.NewProc("SetTextColor")
	pGdiFlush           = gdi32.NewProc("GdiFlush")
	pDrawText           = user32.NewProc("DrawTextW")
)

type rect32 struct{ Left, Top, Right, Bottom int32 }

type bitmapInfoHeader struct {
	Size                         uint32
	Width, Height                int32
	Planes, BitCount             uint16
	Compression, SizeImage       uint32
	XPelsPerMeter, YPelsPerMeter int32
	ClrUsed, ClrImportant        uint32
}

// bitmap is a top-down 32-bit DIB selected into its own memory DC.
type bitmap struct {
	dc, handle, old uintptr
	bits            unsafe.Pointer
	size            image.Point
}

func newBitmap(size image.Point) (*bitmap, error) {
	if size.X <= 0 || size.Y <= 0 || size.X > 16384 || size.Y > 16384 {
		return nil, errors.New("overlay bitmap size out of range")
	}
	b := &bitmap{size: size}
	b.dc, _, _ = pCreateCompatibleDC.Call(0)
	if b.dc == 0 {
		return nil, errors.New("could not create a drawing context")
	}
	info := bitmapInfoHeader{Size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), Width: int32(size.X), Height: -int32(size.Y), Planes: 1, BitCount: 32}
	b.handle, _, _ = pCreateDIBSection.Call(b.dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&b.bits)), 0, 0)
	if b.handle == 0 || b.bits == nil {
		b.release()
		return nil, errors.New("could not allocate overlay pixels")
	}
	b.old, _, _ = pSelectObject.Call(b.dc, b.handle)
	return b, nil
}

func (b *bitmap) pixels() []byte { return unsafe.Slice((*byte)(b.bits), b.size.X*b.size.Y*4) }

func (b *bitmap) release() {
	if b.old != 0 {
		pSelectObject.Call(b.dc, b.old)
	}
	if b.handle != 0 {
		pDeleteObject.Call(b.handle)
	}
	if b.dc != 0 {
		pDeleteDC.Call(b.dc)
	}
}

type fontKey struct {
	px   int
	bold bool
}

// gdiText draws text with Windows' font engine into coverage masks. One thread only.
type gdiText struct {
	dc    uintptr
	fonts map[fontKey]uintptr
}

func newText() *gdiText {
	dc, _, _ := pCreateCompatibleDC.Call(0)
	return &gdiText{dc: dc, fonts: map[fontKey]uintptr{}}
}

func (t *gdiText) close() {
	for _, f := range t.fonts {
		pDeleteObject.Call(f)
	}
	pDeleteDC.Call(t.dc)
}

func (t *gdiText) font(px int, bold bool) uintptr {
	key := fontKey{px, bold}
	if f, ok := t.fonts[key]; ok {
		return f
	}
	weight := 400
	if bold {
		weight = 600
	}
	face, _ := windows.UTF16PtrFromString("Segoe UI")
	// Negative height asks for that many pixels of character; 4 is grayscale antialiasing.
	f, _, _ := pCreateFont.Call(uintptr(-px), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 4, 0, uintptr(unsafe.Pointer(face)))
	t.fonts[key] = f
	return f
}

const (
	dtWordBreak   = 0x10
	dtSingleLine  = 0x20
	dtCalcRect    = 0x400
	dtNoPrefix    = 0x800
	dtEndEllipsis = 0x8000
)

func utf16Of(s string) []uint16 {
	u, err := windows.UTF16FromString(s)
	if err != nil {
		u = []uint16{0}
	}
	return u
}

// Measure is the space the text needs when wrapped at maxWidth.
func (t *gdiText) Measure(text string, px, maxWidth int, bold bool) image.Point {
	old, _, _ := pSelectObject.Call(t.dc, t.font(px, bold))
	defer pSelectObject.Call(t.dc, old)
	u := utf16Of(text)
	r := rect32{Right: int32(max(maxWidth, px))}
	pDrawText.Call(t.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&r)), dtCalcRect|dtWordBreak|dtNoPrefix)
	return image.Pt(min(int(r.Right), max(maxWidth, px))+1, int(r.Bottom))
}

// Draw paints the text into box.
func (t *gdiText) Draw(c *Canvas, box image.Rectangle, text string, px int, bold bool, col Color) {
	b, err := newBitmap(box.Size())
	if err != nil {
		return
	}
	defer b.release()
	old, _, _ := pSelectObject.Call(b.dc, t.font(px, bold))
	defer pSelectObject.Call(b.dc, old)
	pSetBkMode.Call(b.dc, 1) // transparent
	pSetTextColor.Call(b.dc, 0x00FFFFFF)
	flags := uintptr(dtWordBreak | dtNoPrefix)
	if box.Dy() < 2*px { // room for one line: cut it off rather than wrap out of sight
		flags = dtSingleLine | dtNoPrefix | dtEndEllipsis
	}
	u := utf16Of(text)
	r := rect32{Right: int32(box.Dx()), Bottom: int32(box.Dy())}
	pDrawText.Call(b.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&r)), flags)
	pGdiFlush.Call()
	pixels := b.pixels()
	mask := make([]byte, box.Dx()*box.Dy())
	for i := range mask {
		mask[i] = pixels[i*4+1] // white on black: any channel is the coverage
	}
	c.Mask(box.Min, mask, box.Dx(), box.Dy(), col)
}
