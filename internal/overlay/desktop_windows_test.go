package overlay

import (
	"context"
	"image"
	"os"
	"testing"
	"time"

	"phoenix/internal/desktop"
	"phoenix/internal/perception"
)

var pPostMessage = user32.NewProc("PostMessageW")

func solid(at image.Point, size image.Point, col Color) sprite {
	c := NewCanvas(size.X, size.Y)
	c.Fill(image.Rect(0, 0, size.X, size.Y), 0, col)
	return sprite{at: at, canvas: c}
}

// testWindow is a window of the test's own that captures can see.
func testWindow(t *testing.T, s sprite) *window {
	t.Helper()
	w, err := newWindow(true)
	if err != nil {
		t.Fatal(err)
	}
	pSetWindowDisplayAffinity.Call(w.hwnd, 0)
	if err := w.show(s, 255); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.destroy)
	return w
}

// count reports how many pixels of area have exactly this colour in a capture.
func count(t *testing.T, c perception.Capturer, area image.Rectangle, col Color) (match, total int) {
	t.Helper()
	var raw perception.Raw
	deadline := time.Now().Add(2 * time.Second)
	for {
		changed, err := c.Capture(context.Background(), &raw)
		if err != nil {
			t.Fatalf("%s capture: %v", c.Name(), err)
		}
		if changed && len(raw.Pix) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Skipf("%s produced no frame", c.Name())
		}
		time.Sleep(20 * time.Millisecond)
	}
	stride := raw.Bounds.Dx() * 4
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			p := raw.Pix[(y-raw.Bounds.Min.Y)*stride+(x-raw.Bounds.Min.X)*4:]
			total++
			if p[0] == col.B && p[1] == col.G && p[2] == col.R {
				match++
			}
		}
	}
	return match, total
}

// TestOverlayOnTheDesktop shows windows on the real desktop for about a second. It injects no
// input and saves no pixels.
func TestOverlayOnTheDesktop(t *testing.T) {
	if os.Getenv("PHOENIX_DESKTOP_TEST") != "1" {
		t.Skip("set PHOENIX_DESKTOP_TEST=1 to show test windows on the desktop")
	}
	perception.EnsureDPIAware()
	primary := perception.Displays()[0]
	middle := image.Pt((primary.Bounds.Min.X+primary.Bounds.Max.X)/2, (primary.Bounds.Min.Y+primary.Bounds.Max.Y)/2)
	back := image.Rectangle{Min: middle.Sub(image.Pt(300, 200)), Max: middle.Add(image.Pt(300, 200))}
	green := Color{0, 200, 0, 255}
	red := Color{220, 0, 0, 255}
	testWindow(t, solid(back.Min, back.Size(), green))
	control := image.Rect(back.Min.X+10, back.Min.Y+10, back.Min.X+60, back.Min.Y+40)
	testWindow(t, solid(control.Min, control.Size(), red))

	stopped := make(chan struct{}, 1)
	o, err := New(Events{Stop: func() { stopped <- struct{}{} }})
	if err != nil {
		t.Fatal(err)
	}
	defer o.Close()
	inner := back.Inset(90)
	o.Mark("rect", inner, "Phoenix test annotation")
	o.Mark("circle", inner.Inset(40), "")
	o.Cursor(middle)
	time.Sleep(600 * time.Millisecond)

	if !o.Excluded() || o.Failures() != 0 {
		t.Errorf("excluded=%v failures=%d", o.Excluded(), o.Failures())
	}
	quiet := back.Inset(2)
	quiet.Min.Y = control.Max.Y + 2
	capturers := []perception.Capturer{
		perception.NewScreenCapturer(func() image.Rectangle { return primary.Bounds }),
	}
	if d, err := perception.NewDXGICapturer(func() image.Rectangle { return primary.Bounds }); err == nil {
		capturers = append(capturers, d)
	} else {
		t.Logf("desktop duplication unavailable: %v", err)
	}
	for _, c := range capturers {
		if m, total := count(t, c, control, red); m != total {
			t.Errorf("%s: a capturable layered window was seen in only %d of %d pixels", c.Name(), m, total)
		}
		if m, total := count(t, c, quiet, green); m != total {
			t.Errorf("%s: the overlay leaked into %d of %d captured pixels", c.Name(), total-m, total)
		} else {
			t.Logf("%s: overlay absent from all %d pixels under it", c.Name(), total)
		}
		c.Close()
	}

	// The pill takes clicks without focus, and counts as Phoenix's own surface.
	before := desktop.Foreground()
	o.Show(State{Visible: true, Label: "Test", Detail: "overlay test"})
	time.Sleep(300 * time.Millisecond)
	o.mu.Lock()
	pill := o.pill
	o.mu.Unlock()
	if pill.Empty() {
		t.Fatal("the pill did not appear")
	}
	stop := image.Pt(pill.Max.X-40, pill.Min.Y+pill.Dy()/2)
	surface, ok := desktop.RootAt(stop)
	if !ok || !surface.Own {
		t.Errorf("the point over Stop is not recognised as Phoenix's own window: ok=%v own=%v", ok, surface.Own)
	}
	if s, found := desktop.RootAt(middle); found && s.Own {
		t.Errorf("a click-through annotation was reported as the surface under the pointer")
	}
	local := stop.Sub(pill.Min)
	const lButtonUp = 0x0202
	pPostMessage.Call(surface.Handle, lButtonUp, 0, uintptr(local.X)|uintptr(local.Y)<<16)
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Error("the Stop button did not report a click")
	}
	if desktop.Foreground() != before {
		t.Logf("foreground changed during the test (the user may be working)")
	}
	if !o.Avoid(stop) || o.Avoid(stop) {
		t.Error("Avoid should move the pill away exactly once")
	}
	o.Clear()
	time.Sleep(200 * time.Millisecond)
}
