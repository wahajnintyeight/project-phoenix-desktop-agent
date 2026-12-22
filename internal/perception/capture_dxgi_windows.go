package perception

// Desktop Duplication: the GPU tells us when the screen changed, so an idle desktop costs
// almost nothing. The few COM calls needed are made through their vtable slots. A duplication
// belongs to the thread that made it, so the capturer lives on its own locked thread.

import (
	"context"
	"errors"
	"fmt"
	"image"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	dxgiDLL            = windows.NewLazySystemDLL("dxgi.dll")
	d3d11DLL           = windows.NewLazySystemDLL("d3d11.dll")
	pCreateDXGIFactory = dxgiDLL.NewProc("CreateDXGIFactory1")
	pD3D11CreateDevice = d3d11DLL.NewProc("D3D11CreateDevice")

	iidFactory1  = windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
	iidOutput1   = windows.GUID{Data1: 0x00cddea8, Data2: 0x939b, Data3: 0x4b83, Data4: [8]byte{0xa3, 0x40, 0xa6, 0x85, 0x22, 0x66, 0x66, 0xcc}}
	iidTexture2D = windows.GUID{Data1: 0x6f15aaf2, Data2: 0xd208, Data3: 0x4e89, Data4: [8]byte{0x9a, 0xb4, 0x48, 0x95, 0x35, 0xd3, 0x4f, 0x9c}}
)

const (
	dxgiWaitTimeout = 0x887A0027
	dxgiAccessLost  = 0x887A0026

	slotQueryInterface = 0
	slotRelease        = 2
	slotEnumAdapters1  = 12 // IDXGIFactory1
	slotEnumOutputs    = 7  // IDXGIAdapter
	slotOutputDesc     = 7  // IDXGIOutput
	slotDuplicate      = 22 // IDXGIOutput1
	slotAcquireFrame   = 8  // IDXGIOutputDuplication
	slotDirtyRects     = 9
	slotReleaseFrame   = 14
	slotCreateTex2D    = 5  // ID3D11Device
	slotMap            = 14 // ID3D11DeviceContext
	slotUnmap          = 15
	slotCopyResource   = 47
	slotTextureDesc    = 10 // ID3D11Texture2D
)

// comObject is any COM interface pointer: a pointer to a pointer to a vtable.
type comObject struct{ vtbl *[64]uintptr }

func (o *comObject) call(slot int, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(o.vtbl[slot], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return r
}

func (o *comObject) release() {
	if o != nil {
		o.call(slotRelease)
	}
}

func (o *comObject) query(iid *windows.GUID) (*comObject, error) {
	var out *comObject
	if hr := o.call(slotQueryInterface, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out))); int32(hr) < 0 || out == nil {
		return nil, hresult("QueryInterface", hr)
	}
	return out, nil
}

func hresult(what string, hr uintptr) error {
	return fmt.Errorf("desktop duplication: %s failed (0x%08X)", what, uint32(hr))
}

type outputDesc struct {
	DeviceName [32]uint16
	Desktop    rect32
	Attached   int32
	Rotation   uint32
	Monitor    uintptr
}

type textureDesc struct {
	Width, Height, MipLevels, ArraySize, Format uint32
	SampleCount, SampleQuality                  uint32
	Usage, BindFlags, CPUAccess, Misc           uint32
}

type frameInfo struct {
	LastPresent, LastMouse     int64
	Accumulated                uint32
	Coalesced, ProtectedMasked int32
	PointerX, PointerY         int32
	PointerVisible             int32
	MetadataSize, PointerSize  uint32
}

type mapped struct {
	Data       unsafe.Pointer
	RowPitch   uint32
	DepthPitch uint32
}

type duplication struct {
	device, context, dup, staging *comObject
	bounds                        image.Rectangle
	size                          image.Point
	have                          bool // one full frame has been delivered
}

func (d *duplication) close() {
	d.staging.release()
	d.dup.release()
	d.context.release()
	d.device.release()
	*d = duplication{}
}

// openDuplication duplicates the output showing exactly bounds.
func openDuplication(bounds image.Rectangle) (*duplication, error) {
	var factory *comObject
	if hr, _, _ := pCreateDXGIFactory.Call(uintptr(unsafe.Pointer(&iidFactory1)), uintptr(unsafe.Pointer(&factory))); int32(hr) < 0 {
		return nil, hresult("CreateDXGIFactory1", hr)
	}
	defer factory.release()
	for a := 0; a < 8; a++ {
		var adapter *comObject
		if hr := factory.call(slotEnumAdapters1, uintptr(a), uintptr(unsafe.Pointer(&adapter))); int32(hr) < 0 {
			break
		}
		d, err := openOnAdapter(adapter, bounds)
		adapter.release()
		if err != nil {
			return nil, err
		}
		if d != nil {
			return d, nil
		}
	}
	return nil, errors.New("desktop duplication: no display output matches the shared monitor")
}

func openOnAdapter(adapter *comObject, bounds image.Rectangle) (*duplication, error) {
	for o := 0; o < 8; o++ {
		var output *comObject
		if hr := adapter.call(slotEnumOutputs, uintptr(o), uintptr(unsafe.Pointer(&output))); int32(hr) < 0 {
			return nil, nil
		}
		var desc outputDesc
		output.call(slotOutputDesc, uintptr(unsafe.Pointer(&desc)))
		if desc.Desktop.rect() != bounds {
			output.release()
			continue
		}
		defer output.release()
		if desc.Rotation > 1 {
			return nil, errors.New("desktop duplication: rotated displays are captured another way")
		}
		d := &duplication{bounds: bounds, size: bounds.Size()}
		const unknownDriver, sdkVersion = 0, 7
		hr, _, _ := pD3D11CreateDevice.Call(uintptr(unsafe.Pointer(adapter)), unknownDriver, 0, 0, 0, 0, sdkVersion,
			uintptr(unsafe.Pointer(&d.device)), 0, uintptr(unsafe.Pointer(&d.context)))
		if int32(hr) < 0 {
			return nil, hresult("D3D11CreateDevice", hr)
		}
		output1, err := output.query(&iidOutput1)
		if err != nil {
			d.close()
			return nil, err
		}
		defer output1.release()
		if hr := output1.call(slotDuplicate, uintptr(unsafe.Pointer(d.device)), uintptr(unsafe.Pointer(&d.dup))); int32(hr) < 0 {
			d.close()
			return nil, hresult("DuplicateOutput", hr)
		}
		return d, nil
	}
	return nil, nil
}

// next copies the current screen into dst. changed is false when nothing was presented.
func (d *duplication) next(dst *Raw, timeoutMS int) (bool, error) {
	var info frameInfo
	var resource *comObject
	hr := d.dup.call(slotAcquireFrame, uintptr(timeoutMS), uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&resource)))
	switch uint32(hr) {
	case 0:
	case dxgiWaitTimeout:
		return false, nil
	case dxgiAccessLost:
		return false, errAccessLost
	default:
		return false, hresult("AcquireNextFrame", hr)
	}
	defer d.dup.call(slotReleaseFrame)
	defer resource.release()
	if info.LastPresent == 0 && d.have {
		return false, nil // only the pointer moved
	}
	texture, err := resource.query(&iidTexture2D)
	if err != nil {
		return false, err
	}
	defer texture.release()
	if d.staging == nil {
		var desc textureDesc
		texture.call(slotTextureDesc, uintptr(unsafe.Pointer(&desc)))
		const usageStaging, cpuRead = 3, 0x20000
		desc.MipLevels, desc.ArraySize, desc.SampleCount, desc.SampleQuality = 1, 1, 1, 0
		desc.Usage, desc.BindFlags, desc.CPUAccess, desc.Misc = usageStaging, 0, cpuRead, 0
		if hr := d.device.call(slotCreateTex2D, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&d.staging))); int32(hr) < 0 {
			return false, hresult("CreateTexture2D", hr)
		}
		d.size = image.Pt(int(desc.Width), int(desc.Height))
	}
	d.context.call(slotCopyResource, uintptr(unsafe.Pointer(d.staging)), uintptr(unsafe.Pointer(texture)))
	var m mapped
	const mapRead = 1
	if hr := d.context.call(slotMap, uintptr(unsafe.Pointer(d.staging)), 0, mapRead, 0, uintptr(unsafe.Pointer(&m))); int32(hr) < 0 {
		return false, hresult("Map", hr)
	}
	defer d.context.call(slotUnmap, uintptr(unsafe.Pointer(d.staging)), 0)
	row, n := d.size.X*4, d.size.X*d.size.Y*4
	if cap(dst.Pix) < n {
		dst.Pix = make([]byte, n)
	}
	dst.Pix = dst.Pix[:n]
	for y := 0; y < d.size.Y; y++ {
		copy(dst.Pix[y*row:(y+1)*row], unsafe.Slice((*byte)(unsafe.Add(m.Data, y*int(m.RowPitch))), row))
	}
	dst.Bounds = image.Rectangle{Min: d.bounds.Min, Max: d.bounds.Min.Add(d.size)}
	dst.Protected = info.ProtectedMasked != 0
	d.have = true
	return true, nil
}

var errAccessLost = errors.New("desktop duplication: access lost")

type dxgiRequest struct {
	dst   *Raw
	reply chan dxgiReply
}

type dxgiReply struct {
	changed bool
	err     error
}

type dxgiCapturer struct {
	requests chan dxgiRequest
	stopped  chan struct{}
}

// NewDXGICapturer duplicates one monitor. area is re-read so a resolution change reopens the
// duplication. It fails, so the caller can fall back to GDI, when duplication is unavailable
// (remote desktop, rotated display, another duplication client).
func NewDXGICapturer(area func() image.Rectangle) (Capturer, error) {
	c := &dxgiCapturer{requests: make(chan dxgiRequest), stopped: make(chan struct{})}
	ready := make(chan error, 1)
	go c.thread(area, ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	return c, nil
}

func (c *dxgiCapturer) thread(area func() image.Rectangle, ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(c.stopped)
	d, err := openDuplication(area())
	ready <- err
	if err != nil {
		return
	}
	defer func() {
		if d != nil {
			d.close()
		}
	}()
	for req := range c.requests {
		if bounds := area(); d == nil || d.bounds != bounds {
			if d != nil {
				d.close()
				d = nil
			}
			if d, err = openDuplication(bounds); err != nil {
				req.reply <- dxgiReply{err: err}
				continue
			}
		}
		timeout := 0
		if !d.have {
			timeout = 500 // the first frame may take a presentation
		}
		changed, err := d.next(req.dst, timeout)
		if errors.Is(err, errAccessLost) { // mode change, lock screen, full-screen switch
			d.close()
			d = nil
		}
		req.reply <- dxgiReply{changed, err}
	}
}

func (c *dxgiCapturer) Name() string { return "dxgi" }

func (c *dxgiCapturer) Capture(ctx context.Context, dst *Raw) (bool, error) {
	req := dxgiRequest{dst: dst, reply: make(chan dxgiReply, 1)}
	select {
	case c.requests <- req:
	case <-ctx.Done():
		return false, ctx.Err()
	case <-c.stopped:
		return false, errors.New("desktop duplication has stopped")
	}
	// The thread writes into dst, so wait for it even if ctx ends: it never blocks long.
	r := <-req.reply
	return r.changed, r.err
}

func (c *dxgiCapturer) Close() {
	close(c.requests)
	<-c.stopped
}
