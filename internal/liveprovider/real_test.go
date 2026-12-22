package liveprovider

// Opt-in checks against the real CLIs. They send only a synthetic picture and cost a few
// thousand tokens. Run with PHOENIX_LIVE_MODEL_TEST=claude or codex.

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"testing"
	"time"

	"phoenix/internal/action"
	"phoenix/internal/provider"
)

func shapes(t *testing.T) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	for y := 0; y < 360; y++ {
		for x := 0; x < 640; x++ {
			c := color.RGBA{245, 245, 245, 255}
			if x >= 80 && x < 180 && y >= 100 && y < 200 { // red square, centre 130,150
				c = color.RGBA{220, 30, 30, 255}
			}
			if dx, dy := x-480, y-230; dx*dx+dy*dy <= 50*50 { // blue circle, centre 480,230
				c = color.RGBA{30, 60, 220, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func turn(t *testing.T, s Session, text string, picture []byte) (action.Action, Usage) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	calls := make(chan Call, 16)
	start := time.Now()
	var first time.Duration
	var got []action.Action
	done := make(chan struct{})
	go func() {
		defer close(done)
		for c := range calls {
			if first == 0 {
				first = time.Since(start)
			}
			a, err := action.Parse(c.Raw)
			if err != nil {
				t.Errorf("bad action %s: %v", c.Raw, err)
				continue
			}
			got = append(got, a)
		}
	}()
	usage, err := s.Turn(ctx, Turn{Text: text, Images: []Image{{JPEG: picture}}}, calls)
	close(calls)
	<-done
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("first action %v, turn %v, usage %+v", first.Round(time.Millisecond), time.Since(start).Round(time.Millisecond), usage)
	if len(got) == 0 || got[0].X == nil || got[0].Y == nil {
		t.Fatalf("no pointed action: %+v", got)
	}
	return got[0], usage
}

func TestRealCLISession(t *testing.T) {
	engine := os.Getenv("PHOENIX_LIVE_MODEL_TEST")
	if engine == "" {
		t.Skip("set PHOENIX_LIVE_MODEL_TEST to claude or codex")
	}
	settings := provider.Settings{Mode: provider.AuthCLI, Effort: "low"}
	switch engine {
	case "claude":
		settings.Model = "haiku"
	case "codex":
		settings.Model = "gpt-6-luna"
	}
	if m := os.Getenv("PHOENIX_LIVE_MODEL"); m != "" {
		settings.Model = m
	}
	s, err := Open(Options{Engine: engine, Settings: settings, System: "You control a computer from screenshots. Answer ONLY with JSON objects, one per line, no prose, " +
		`like {"type":"click","x":10,"y":20}. Coordinates are pixels of the image you were given.`})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	picture := shapes(t)
	near := func(a action.Action, x, y int) bool { dx, dy := *a.X-x, *a.Y-y; return dx*dx+dy*dy < 45*45 }

	a, _ := turn(t, s, "Click the centre of the red square.", picture)
	if !near(a, 130, 150) {
		t.Errorf("red square: got %d,%d", *a.X, *a.Y)
	}
	if s.Fresh() {
		t.Error("the session forgot the first turn")
	}
	// Only answerable if the conversation persisted.
	a, _ = turn(t, s, "Now click the centre of the shape you did not click in your previous answer.", picture)
	if !near(a, 480, 230) {
		t.Errorf("blue circle: got %d,%d", *a.X, *a.Y)
	}
}
