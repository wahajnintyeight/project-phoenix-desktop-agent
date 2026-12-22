package perception

import (
	"context"
	"image"
	"sort"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shcore                  = windows.NewLazySystemDLL("shcore.dll")
	pEnumDisplayMonitors    = user32.NewProc("EnumDisplayMonitors")
	pGetMonitorInfo         = user32.NewProc("GetMonitorInfoW")
	pEnumDisplaySettings    = user32.NewProc("EnumDisplaySettingsW")
	pGetDpiForMonitor       = shcore.NewProc("GetDpiForMonitor")
	pSetThreadDpiAwareness  = user32.NewProc("SetThreadDpiAwarenessContext")
	pSetProcessDpiAwareness = user32.NewProc("SetProcessDpiAwarenessContext")
)

// EnsureDPIAware makes the process report physical pixels. Phoenix's manifest already does
// this; command-line tools and tests need the call. It is harmless when already set.
func EnsureDPIAware() {
	const perMonitorV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	pSetProcessDpiAwareness.Call(perMonitorV2)
	pSetThreadDpiAwareness.Call(perMonitorV2)
}

type monitorInfo struct {
	Size    uint32
	Monitor rect32
	Work    rect32
	Flags   uint32
	Device  [32]uint16
}

var (
	enumMu       sync.Mutex
	enumFound    []Display
	enumCallback = syscall.NewCallback(func(monitor, _, _, _ uintptr) uintptr {
		info := monitorInfo{}
		info.Size = uint32(unsafe.Sizeof(info))
		if ok, _, _ := pGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
			return 1
		}
		d := Display{Name: windows.UTF16ToString(info.Device[:]), Bounds: info.Monitor.rect(), DPI: 96, Primary: info.Flags&1 != 0}
		var x, y uint32
		if pGetDpiForMonitor.Find() == nil {
			if hr, _, _ := pGetDpiForMonitor.Call(monitor, 0, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y))); hr == 0 && x > 0 {
				d.DPI = int(x)
			}
		}
		// DEVMODEW: dmSize at byte 68, dmDisplayOrientation at byte 84, 220 bytes in all.
		var mode [220]byte
		*(*uint16)(unsafe.Pointer(&mode[68])) = uint16(len(mode))
		current := ^uintptr(0) // ENUM_CURRENT_SETTINGS
		if ok, _, _ := pEnumDisplaySettings.Call(uintptr(unsafe.Pointer(&info.Device[0])), current, uintptr(unsafe.Pointer(&mode[0]))); ok != 0 {
			d.Rotation = int(*(*uint32)(unsafe.Pointer(&mode[84]))) * 90
		}
		enumFound = append(enumFound, d)
		return 1
	})
)

// Displays lists the monitors, primary first, then left to right.
func Displays() []Display {
	enumMu.Lock()
	defer enumMu.Unlock()
	enumFound = nil
	pEnumDisplayMonitors.Call(0, 0, enumCallback, 0)
	out := enumFound
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Primary != out[j].Primary {
			return out[i].Primary
		}
		return out[i].Bounds.Min.X < out[j].Bounds.Min.X
	})
	for i := range out {
		out[i].Index = i
	}
	return out
}

// VirtualBounds is the rectangle covering every monitor.
func VirtualBounds() image.Rectangle {
	var r image.Rectangle
	for _, d := range Displays() {
		r = r.Union(d.Bounds)
	}
	return r
}

// cached re-reads a rectangle at most every interval, so a capture loop can follow display
// changes without enumerating monitors for every frame.
func cached(read func() image.Rectangle, interval time.Duration) func() image.Rectangle {
	var mu sync.Mutex
	var value image.Rectangle
	var at time.Time
	return func() image.Rectangle {
		mu.Lock()
		defer mu.Unlock()
		if time.Since(at) > interval {
			value, at = read(), time.Now()
		}
		return value
	}
}

// NewCapturer picks the best capturer for a scope: desktop duplication for one monitor, GDI
// for several or when duplication is unavailable, PrintWindow for a single window.
func NewCapturer(s Scope) Capturer {
	switch s.Kind {
	case ScopeWindow:
		return NewWindowCapturer(s.Window)
	case ScopeDesktop:
		return NewScreenCapturer(cached(VirtualBounds, time.Second))
	}
	area := cached(func() image.Rectangle {
		d := Displays()
		if s.Monitor >= 0 && s.Monitor < len(d) {
			return d[s.Monitor].Bounds
		}
		if len(d) > 0 {
			return d[0].Bounds // the shared monitor was unplugged: the primary remains
		}
		return image.Rectangle{}
	}, time.Second)
	if c, err := NewDXGICapturer(area); err == nil {
		return &fallback{primary: c, area: area}
	}
	return NewScreenCapturer(area)
}

// fallback switches to GDI for good after duplication keeps failing.
type fallback struct {
	primary  Capturer
	backup   Capturer
	area     func() image.Rectangle
	failures int
}

func (f *fallback) Name() string {
	if f.backup != nil {
		return f.backup.Name()
	}
	return f.primary.Name()
}

func (f *fallback) Capture(ctx context.Context, dst *Raw) (bool, error) {
	if f.backup != nil {
		return f.backup.Capture(ctx, dst)
	}
	changed, err := f.primary.Capture(ctx, dst)
	if err == nil {
		f.failures = 0
		return changed, nil
	}
	if f.failures++; f.failures >= 8 && ctx.Err() == nil {
		f.backup = NewScreenCapturer(f.area)
		return f.backup.Capture(ctx, dst)
	}
	return false, err
}

func (f *fallback) Close() {
	f.primary.Close()
	if f.backup != nil {
		f.backup.Close()
	}
}
