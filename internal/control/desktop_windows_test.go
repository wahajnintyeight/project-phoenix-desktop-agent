package control_test

import (
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"phoenix/internal/control"
	"phoenix/internal/desktop"
	"phoenix/internal/perception"
)

var (
	user32            = windows.NewLazySystemDLL("user32.dll")
	pGetAsyncKeyState = user32.NewProc("GetAsyncKeyState")
	pSetWindowPos     = user32.NewProc("SetWindowPos")
	pMouseEvent       = user32.NewProc("mouse_event")
)

func isDown(vk uintptr) bool {
	state, _, _ := pGetAsyncKeyState.Call(vk)
	return state&0x8000 != 0
}

// testNotepad opens a Notepad of the test's own and puts it in front.
func testNotepad(t *testing.T) desktop.Surface {
	t.Helper()
	file := filepath.Join(t.TempDir(), "phoenix-input-test.txt")
	if err := os.WriteFile(file, []byte("a line of text to drag across, and another word\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("notepad.exe", file)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	for range 100 {
		time.Sleep(50 * time.Millisecond)
		for _, s := range desktop.Surfaces() {
			if s.PID == uint32(cmd.Process.Pid) && s.Class == "Notepad" {
				pSetWindowPos.Call(s.Handle, ^uintptr(0), 300, 200, 800, 500, 0x0040) // topmost, shown
				_ = desktop.Focus(s.Handle)
				time.Sleep(300 * time.Millisecond)
				s, _ = desktop.Describe(s.Handle)
				return s
			}
		}
	}
	t.Skip("Notepad did not open a window")
	return desktop.Surface{}
}

// TestRealInputHooksAndStop moves the real pointer for a few seconds, only inside its own
// Notepad window. It skips rather than press anything if that window is not in front.
func TestRealInputHooksAndStop(t *testing.T) {
	if os.Getenv("PHOENIX_DESKTOP_TEST") != "1" {
		t.Skip("set PHOENIX_DESKTOP_TEST=1 to drive the real mouse in a test window")
	}
	perception.EnsureDPIAware()
	note := testNotepad(t)
	inside := func(p image.Point) bool {
		s, ok := desktop.RootAt(p)
		return ok && s.Handle == note.Handle && desktop.Foreground() == note.Handle
	}
	from := image.Pt(note.Rect.Min.X+40, note.Rect.Min.Y+62)
	to := from.Add(image.Pt(300, 0))
	if !inside(from) || !inside(to) {
		t.Skip("the test window is not in front; not pressing anything")
	}

	signals := make(chan control.Signal, 64)
	stop, err := control.Watch(control.Detector{Marker: desktop.InputMarker}, func(s control.Signal) {
		select {
		case signals <- s:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	gate := control.NewGate(desktop.Injector{}, desktop.CursorPos)
	gate.Open()
	defer gate.Halt()

	// Phoenix's own input carries the marker and must not read as the user taking over.
	for i := range 30 {
		p := from.Add(image.Pt(i*10, 0))
		if err := gate.Move(p); err != nil {
			t.Fatal(err)
		}
		if got := desktop.CursorPos(); got != p && i > 0 {
			t.Logf("pointer at %v, asked for %v (the user may be moving it)", got, p)
		}
	}
	time.Sleep(150 * time.Millisecond)
	select {
	case s := <-signals:
		t.Skipf("saw user input (%d) while moving; the user is using the computer", s)
	default:
	}

	// Stop in the middle of a drag with Shift held: nothing may stay down.
	if err := gate.Move(from); err != nil || !inside(from) {
		t.Skip("the test window lost the front")
	}
	if err := gate.Key(0x10, true); err != nil {
		t.Fatal(err)
	}
	if err := gate.Button("left", true); err != nil {
		t.Fatal(err)
	}
	if err := gate.Move(from.Add(image.Pt(120, 0))); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if !isDown(0x01) || !isDown(0x10) {
		t.Fatalf("expected the button and Shift to be down: button=%v shift=%v", isDown(0x01), isDown(0x10))
	}
	started := time.Now()
	gate.Halt()
	took := time.Since(started)
	time.Sleep(30 * time.Millisecond)
	if isDown(0x01) || isDown(0x10) || gate.Held() != 0 {
		t.Errorf("after stop: button=%v shift=%v held=%d", isDown(0x01), isDown(0x10), gate.Held())
	}
	if err := gate.Move(to); err != control.ErrHalted {
		t.Errorf("input after stop: %v", err)
	}
	t.Logf("released button and key in %v", took)

	// Movement without the marker is what the user's mouse looks like.
	for range 6 {
		pMouseEvent.Call(0x0001, 10, 0, 0, 0)
		time.Sleep(15 * time.Millisecond)
	}
	moved := time.Now()
	select {
	case s := <-signals:
		if s != control.TookMouse {
			t.Errorf("signal %d, want the mouse takeover", s)
		}
		t.Logf("takeover signal within %v of the last movement", time.Since(moved))
	case <-time.After(time.Second):
		t.Error("unmarked movement was not noticed")
	}
}
