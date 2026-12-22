package perception

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"testing"
	"time"
)

// Monitors left of or above the primary one have negative coordinates.
func TestCoordinatesRoundTripOnAnyMonitor(t *testing.T) {
	for _, source := range []image.Rectangle{
		image.Rect(0, 0, 1920, 1080), image.Rect(-2560, -200, 0, 1240), image.Rect(1920, 0, 3000, 1920),
		image.Rect(0, 0, 800, 600),
	} {
		tr := NewTransform(source, 1280)
		if max(tr.Image.X, tr.Image.Y) > 1280 {
			t.Errorf("%v: image %v", source, tr.Image)
		}
		scale := float64(source.Dx()) / float64(tr.Image.X)
		for _, p := range []image.Point{{}, {tr.Image.X / 2, tr.Image.Y / 3}, {tr.Image.X - 1, tr.Image.Y - 1}} {
			d := tr.ToDesktop(p)
			if !d.In(source) {
				t.Errorf("%v: %v mapped outside to %v", source, p, d)
			}
			back := tr.ToImage(d)
			if abs(back.X-p.X) > 1 || abs(back.Y-p.Y) > 1 {
				t.Errorf("%v (x%.2f): %v -> %v -> %v", source, scale, p, d, back)
			}
		}
	}
	small := NewTransform(image.Rect(10, 10, 110, 60), 1280)
	if small.Image != image.Pt(100, 50) || small.ToDesktop(image.Pt(0, 0)) != image.Pt(10, 10) {
		t.Errorf("images are never enlarged: %+v", small)
	}
}

func abs(v int) int { return max(v, -v) }

func TestDiffFindsWhatChanged(t *testing.T) {
	const w, h = 200, 100
	prev, cur := make([]byte, w*h*4), make([]byte, w*h*4)
	if rects, activity := Diff(prev, cur, w, h); len(rects) != 0 || activity != 0 {
		t.Fatalf("identical frames: %v %v", rects, activity)
	}
	cur[(70*w+130)*4] = 1
	rects, activity := Diff(prev, cur, w, h)
	if len(rects) != 1 || !image.Pt(130, 70).In(rects[0]) || activity <= 0 || activity > 0.1 {
		t.Errorf("one pixel: %v %v", rects, activity)
	}
	if _, activity := Diff(nil, cur, w, h); activity != 1 {
		t.Error("with nothing to compare, everything is new")
	}
}

func TestRenderHidesOnlyTheVisiblePartOfForbiddenWindows(t *testing.T) {
	bounds := image.Rect(-100, 0, 100, 100)
	f := &Frame{Bounds: bounds, Pix: bytes.Repeat([]byte{255, 255, 255, 255}, 200*100), Windows: []Window{
		{Rect: image.Rect(-100, 0, 0, 100), App: "editor"},               // on top, left half
		{Rect: image.Rect(-50, 0, 50, 100), App: "vault", Blocked: true}, // half covered by the editor
	}}
	p, err := Render(f, RenderOptions{Quality: 95})
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(p.JPEG))
	if err != nil {
		t.Fatal(err)
	}
	dark := func(x, y int) bool { r, _, _, _ := img.At(x, y).RGBA(); return r < 0x4000 }
	// Image x = desktop x + 100.
	if dark(75, 50) {
		t.Error("the window in front of the forbidden one was blacked out")
	}
	if !dark(125, 50) {
		t.Error("the forbidden window is visible to the model")
	}
	if dark(175, 50) {
		t.Error("the desktop beside it was blacked out")
	}
}

type fakeSource struct{ frames chan byte }

func (s *fakeSource) Name() string { return "fake" }
func (s *fakeSource) Close()       {}
func (s *fakeSource) Capture(_ context.Context, dst *Raw) (bool, error) {
	select {
	case v := <-s.frames:
		dst.Bounds = image.Rect(0, 0, 64, 64)
		dst.Pix = append(dst.Pix[:0], bytes.Repeat([]byte{v}, 64*64*4)...)
		return true, nil
	default:
		return false, nil
	}
}

type fakeDesktop struct{}

func (fakeDesktop) Foreground() uintptr { return 7 }
func (fakeDesktop) Cursor() image.Point { return image.Pt(1, 2) }
func (fakeDesktop) Windows() []Window   { return nil }

func TestEngineKeepsTheNewestFrameAndSettles(t *testing.T) {
	source := &fakeSource{frames: make(chan byte, 8)}
	source.frames <- 1
	e := NewEngine(source, fakeDesktop{}, nil, Options{})
	ctx, cancel := context.WithCancel(context.Background())
	go e.Run(ctx)
	defer func() { cancel(); e.Wait() }()

	f, err := e.Snapshot(ctx)
	if err != nil || f.Pix[0] != 1 || f.Foreground != 7 {
		t.Fatalf("frame %v", err)
	}
	version := e.Version()
	if changed, _ := e.Settle(ctx, version, 100*time.Millisecond, 50*time.Millisecond, time.Second); changed {
		t.Error("nothing changed, yet settle said it did")
	}
	source.frames <- 2
	source.frames <- 3
	changed, err := e.Settle(ctx, version, time.Second, 100*time.Millisecond, 2*time.Second)
	if err != nil || !changed {
		t.Fatalf("changed=%v %v", changed, err)
	}
	latest, err := e.Snapshot(ctx)
	if err != nil || latest.Pix[0] != 3 {
		t.Fatalf("want the newest frame: %v", err)
	}
	if f.Pix[0] != 1 {
		t.Error("an earlier snapshot was overwritten; snapshots must be private copies")
	}
}
