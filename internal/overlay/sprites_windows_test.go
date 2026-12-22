package overlay

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// sprites renders every kind of thing the overlay shows, placed on one imaginary screen.
func sprites(t textDrawer) map[string]sprite {
	screen := image.Rect(0, 0, 1200, 800)
	out := map[string]sprite{
		"rect":      markSprite(t, "rect", image.Rect(60, 90, 260, 150), "Click Save here", 1, screen),
		"circle":    markSprite(t, "circle", image.Rect(420, 90, 470, 120), "This setting", 1, screen),
		"arrow":     markSprite(t, "arrow", image.Rect(700, 80, 701, 81), "Start at this button", 1, screen),
		"underline": markSprite(t, "underline", image.Rect(880, 100, 1080, 124), "", 1, screen),
		"bubble": markSprite(t, "bubble", image.Rect(80, 330, 81, 331),
			"Open the File menu, then choose Export. The dialog remembers the last folder you used.", 1, screen),
		"pulse": pulseSprite(image.Pt(520, 320), 1, 0.4),
	}
	badge, _ := cursorSprite(t, 1)
	badge.at = image.Pt(640, 310)
	out["cursor"] = badge
	pill, _ := pillSprite(t, State{Visible: true, Label: "Acting", Detail: "Click “Save” in the Export dialog of a very long document name that is cut off"}, 1)
	pill.at = image.Pt(60, 500)
	out["pill"] = pill
	waiting, _ := pillSprite(t, State{Visible: true, Label: "Waiting for you", Detail: "Approve sending this message?", Paused: true, Alert: true}, 1.5)
	waiting.at = image.Pt(60, 600)
	out["waiting"] = waiting
	return out
}

func TestSpritesArePremultipliedAndVisible(t *testing.T) {
	text := newText()
	defer text.close()
	all := sprites(text)
	for name, s := range all {
		visible := 0
		for i := 0; i < len(s.canvas.Pix); i += 4 {
			p := s.canvas.Pix[i : i+4]
			if p[0] > p[3] || p[1] > p[3] || p[2] > p[3] {
				t.Fatalf("%s: a channel exceeds alpha at pixel %d: %v", name, i/4, p)
			}
			if p[3] > 0 {
				visible++
			}
		}
		if visible < 50 {
			t.Errorf("%s: only %d visible pixels", name, visible)
		}
	}
	dir := os.Getenv("PHOENIX_OVERLAY_PREVIEW")
	if dir == "" {
		return
	}
	sheet := image.NewRGBA(image.Rect(0, 0, 1200, 800))
	draw.Draw(sheet, sheet.Rect, image.NewUniform(color.RGBA{150, 160, 170, 255}), image.Point{}, draw.Src)
	draw.Draw(sheet, image.Rect(600, 0, 1200, 800), image.NewUniform(color.White), image.Point{}, draw.Src)
	for _, s := range all {
		layer := image.NewRGBA(image.Rect(0, 0, s.canvas.W, s.canvas.H)) // RGBA is premultiplied too
		for i := 0; i < len(s.canvas.Pix); i += 4 {
			layer.Pix[i], layer.Pix[i+1], layer.Pix[i+2], layer.Pix[i+3] = s.canvas.Pix[i+2], s.canvas.Pix[i+1], s.canvas.Pix[i], s.canvas.Pix[i+3]
		}
		draw.Draw(sheet, s.bounds(), layer, image.Point{}, draw.Over)
	}
	f, err := os.Create(filepath.Join(dir, "overlay.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, sheet); err != nil {
		t.Fatal(err)
	}
}
