//go:build windows

package desktop

import (
	"errors"
	"image"
	"runtime"
	"time"
	"unsafe"

	uia "github.com/auuunya/go-element"
)

// Control is what UI Automation says about one control.
type Control struct {
	Name     string
	Role     string
	Password bool
	Enabled  bool
	Rect     image.Rectangle
}

var errInspect = errors.New("the application did not answer UI Automation")

type inspectRequest struct {
	at    *image.Point // nil asks for the focused control
	reply chan inspectReply
}

type inspectReply struct {
	control Control
	err     error
}

// Inspector answers single-control questions without reading whole accessibility trees. COM
// lives on one thread; a hung application makes a query time out rather than block the caller.
type Inspector struct {
	requests chan inspectRequest
	quit     chan struct{}
}

// NewInspector starts the inspector thread.
func NewInspector() *Inspector {
	i := &Inspector{requests: make(chan inspectRequest), quit: make(chan struct{})}
	go i.thread()
	return i
}

// Close stops the thread.
func (i *Inspector) Close() { close(i.quit) }

// At returns the control under a desktop point.
func (i *Inspector) At(p image.Point) (Control, error) { return i.ask(&p) }

// Focused returns the control that would receive keystrokes.
func (i *Inspector) Focused() (Control, error) { return i.ask(nil) }

func (i *Inspector) ask(at *image.Point) (Control, error) {
	req := inspectRequest{at: at, reply: make(chan inspectReply, 1)}
	timeout := time.NewTimer(900 * time.Millisecond)
	defer timeout.Stop()
	select {
	case i.requests <- req:
	case <-timeout.C:
		return Control{}, errInspect
	case <-i.quit:
		return Control{}, errInspect
	}
	select {
	case r := <-req.reply:
		return r.control, r.err
	case <-timeout.C:
		return Control{}, errInspect
	case <-i.quit:
		return Control{}, errInspect
	}
}

func (i *Inspector) thread() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := coInitializeEx.Call(0, 0) // multithreaded apartment
	if int32(hr) >= 0 {
		defer coUninitialize.Call()
	}
	var automation *uia.IUIAutomation
	if p, err := uia.CreateInstance(uia.CLSID_CUIAutomation, uia.IID_IUIAutomation, uia.CLSCTX_INPROC_SERVER); err == nil && p != nil {
		automation = uia.NewIUIAutomation((*uia.IUnKnown)(p))
		defer releaseCOM(unsafe.Pointer(automation))
	}
	for {
		select {
		case <-i.quit:
			return
		case req := <-i.requests:
			req.reply <- inspect(automation, req.at)
		}
	}
}

func inspect(automation *uia.IUIAutomation, at *image.Point) inspectReply {
	if automation == nil {
		return inspectReply{err: errInspect}
	}
	var el *uia.IUIAutomationElement
	var err error
	if at == nil {
		el, err = automation.GetFocusedElement()
	} else {
		el, err = automation.ElementFromPoint(&uia.TagPoint{X: int32(at.X), Y: int32(at.Y)})
	}
	if err != nil || el == nil {
		return inspectReply{err: errInspect}
	}
	defer releaseCOM(unsafe.Pointer(el))
	name, _ := el.Get_CurrentName()
	role, _ := el.Get_CurrentLocalizedControlType()
	c := Control{Name: clipText(name, 160), Role: clipText(role, 40), Password: el.Get_CurrentIsPassword() != 0, Enabled: el.Get_CurrentIsEnabled() != 0}
	if r := el.Get_CurrentBoundingRectangle(); r != nil {
		c.Rect = image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
	}
	return inspectReply{control: c}
}
