package overlay

import (
	"image"
	"math"
)

// textDrawer measures and draws text; the platform supplies it.
type textDrawer interface {
	Measure(text string, px, maxWidth int, bold bool) image.Point
	Draw(c *Canvas, box image.Rectangle, text string, px int, bold bool, col Color)
}

// sprite is a canvas and where its top left goes on the virtual desktop.
type sprite struct {
	at     image.Point
	canvas *Canvas
}

func (s sprite) bounds() image.Rectangle {
	return image.Rectangle{Min: s.at, Max: s.at.Add(image.Pt(s.canvas.W, s.canvas.H))}
}

var (
	accent = Color{255, 106, 26, 255}
	halo   = Color{255, 255, 255, 220}
	ink    = Color{24, 24, 27, 238}
	paper  = Color{250, 250, 250, 255}
	muted  = Color{180, 180, 188, 255}
	amber  = Color{250, 190, 40, 255}
	danger = Color{200, 40, 40, 255}
)

const maxLabel = 200

func clipLabel(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// bubble lays a label near anchor, preferring above, and keeps it on the screen.
func bubble(t textDrawer, text string, anchor image.Rectangle, scale float64, screen image.Rectangle) (box image.Rectangle, px, pad int) {
	px, pad = int(15*scale), int(9*scale)
	size := t.Measure(text, px, int(300*scale), false)
	size = size.Add(image.Pt(2*pad, 2*pad))
	gap := int(10 * scale)
	at := image.Pt(anchor.Min.X, anchor.Min.Y-gap-size.Y)
	if at.Y < screen.Min.Y {
		at.Y = anchor.Max.Y + gap
	}
	if !screen.Empty() {
		at.X = max(screen.Min.X, min(at.X, screen.Max.X-size.X))
		at.Y = max(screen.Min.Y, min(at.Y, screen.Max.Y-size.Y))
	}
	return image.Rectangle{Min: at, Max: at.Add(size)}, px, pad
}

// markSprite draws one annotation. r and screen are physical desktop rectangles.
func markSprite(t textDrawer, shape string, r image.Rectangle, text string, scale float64, screen image.Rectangle) sprite {
	text = clipLabel(text, maxLabel)
	if !screen.Empty() { // a runaway rectangle must not allocate a huge bitmap
		if clipped := r.Intersect(screen); !clipped.Empty() {
			r = clipped
		}
	}
	stroke := 3.5 * scale
	margin := int(9 * scale)
	center := image.Pt((r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2)

	area := r.Inset(-margin)
	var tail image.Point // where an arrow starts
	rx, ry := 0.0, 0.0
	switch shape {
	case "circle":
		// The ellipse goes around the rectangle rather than through its corners.
		rx = max(float64(r.Dx())/math.Sqrt2, 18*scale)
		ry = max(float64(r.Dy())/math.Sqrt2, 18*scale)
		area = image.Rect(center.X-int(rx), center.Y-int(ry), center.X+int(rx)+1, center.Y+int(ry)+1).Inset(-margin)
	case "arrow":
		reach := int(90 * scale)
		tail = center.Add(image.Pt(reach, reach))
		if tail.X > screen.Max.X-margin {
			tail.X = center.X - reach
		}
		if tail.Y > screen.Max.Y-margin {
			tail.Y = center.Y - reach
		}
		area = image.Rectangle{Min: center, Max: tail}.Canon().Inset(-margin * 2)
	case "text", "bubble":
		area = image.Rectangle{}
	}

	var label image.Rectangle
	var px, pad int
	if text != "" {
		anchor := area
		switch shape {
		case "text", "bubble":
			anchor = r
		case "arrow":
			anchor = image.Rectangle{Min: tail, Max: tail}.Inset(-margin)
		}
		label, px, pad = bubble(t, text, anchor, scale, screen)
	}
	bounds := area.Union(label)
	if bounds.Empty() {
		bounds = r.Inset(-margin)
	}
	c := NewCanvas(bounds.Dx(), bounds.Dy())
	local := func(p image.Point) (float64, float64) {
		return float64(p.X - bounds.Min.X), float64(p.Y - bounds.Min.Y)
	}
	lr := r.Sub(bounds.Min)

	switch shape {
	case "rect":
		c.Stroke(lr.Inset(-int(3*scale)), 6*scale, stroke+3*scale, halo)
		c.Stroke(lr.Inset(-int(3*scale)), 6*scale, stroke, accent)
	case "circle":
		x, y := local(center)
		c.Ellipse(x, y, rx, ry, stroke+3*scale, halo)
		c.Ellipse(x, y, rx, ry, stroke, accent)
	case "underline":
		x0, y0 := local(image.Pt(r.Min.X, r.Max.Y))
		x1, _ := local(image.Pt(r.Max.X, r.Max.Y))
		c.Line(x0, y0+2*scale, x1, y0+2*scale, stroke+3*scale, halo)
		c.Line(x0, y0+2*scale, x1, y0+2*scale, stroke, accent)
	case "arrow":
		hx, hy := local(center)
		tx, ty := local(tail)
		angle := math.Atan2(hy-ty, hx-tx)
		head := 20 * scale
		wing := func(side float64) [2]float64 {
			return [2]float64{hx - head*math.Cos(angle+side), hy - head*math.Sin(angle+side)}
		}
		points := [][2]float64{{hx, hy}, wing(0.5), wing(-0.5)}
		baseX, baseY := hx-head*0.7*math.Cos(angle), hy-head*0.7*math.Sin(angle)
		c.Line(tx, ty, baseX, baseY, stroke+4*scale, halo)
		for i := range points {
			a, b := points[i], points[(i+1)%3]
			c.Line(a[0], a[1], b[0], b[1], 4*scale, halo)
		}
		c.Line(tx, ty, baseX, baseY, stroke, accent)
		c.Polygon(points, accent)
	}
	if text != "" {
		box := label.Sub(bounds.Min)
		c.Fill(box, 8*scale, ink)
		c.Stroke(box, 8*scale, 1.5*scale, accent)
		t.Draw(c, box.Inset(pad), text, px, false, paper)
	}
	return sprite{at: bounds.Min, canvas: c}
}

// cursorSprite is the badge that rides beside the pointer while Phoenix moves it. It sits below
// and to the right, so it never covers what is being clicked.
func cursorSprite(t textDrawer, scale float64) (sprite, image.Point) {
	px := int(12 * scale)
	name := t.Measure("Phoenix", px, int(200*scale), true)
	offset := image.Pt(int(10*scale), int(14*scale))
	box := image.Rect(0, 0, name.X+int(14*scale), name.Y+int(6*scale))
	c := NewCanvas(box.Dx()+2, box.Dy()+2)
	box = box.Add(image.Pt(1, 1))
	c.Fill(box, float64(box.Dy())/2, accent)
	c.Stroke(box, float64(box.Dy())/2, 1.5, halo)
	t.Draw(c, box.Inset(int(3*scale)).Add(image.Pt(int(4*scale), 0)), "Phoenix", px, true, Color{20, 10, 0, 255})
	return sprite{canvas: c}, offset
}

// pulseSprite is one frame of the ring that spreads from a click; progress runs from 0 to 1.
func pulseSprite(center image.Point, scale, progress float64) sprite {
	outer := 28 * scale
	size := int(outer*2) + 4
	c := NewCanvas(size, size)
	mid := float64(size) / 2
	r := (6 + 22*progress) * scale
	fade := accent
	fade.A = uint8(255 * (1 - progress))
	c.Ellipse(mid, mid, r, r, 3*scale, fade)
	c.Disc(mid, mid, 4*scale*(1-progress), fade)
	return sprite{at: center.Sub(image.Pt(size/2, size/2)), canvas: c}
}

// State is what the status pill shows.
type State struct {
	Visible bool
	Label   string // "Acting"
	Detail  string // the current step, or why Phoenix is waiting
	Paused  bool   // offer Resume instead of Pause
	Alert   bool   // Phoenix needs the user
}

type button struct {
	name string // "pause", "resume", "stop"
	rect image.Rectangle
}

const pillWidth = 520

// pillSprite draws the status pill; button rectangles are relative to the sprite.
func pillSprite(t textDrawer, s State, scale float64) (sprite, []button) {
	n := func(v float64) int { return int(v * scale) }
	w, h := n(pillWidth), n(52)
	c := NewCanvas(w, h)
	body := image.Rect(1, 1, w-1, h-1)
	c.Fill(body, float64(h)/2, ink)
	edge, dot := Color{80, 80, 88, 255}, accent
	if s.Alert {
		edge, dot = amber, amber
	}
	c.Stroke(body, float64(h)/2, 1.5*scale, edge)
	c.Disc(float64(n(24)), float64(h)/2, 6*scale, dot)

	stopW, pauseW, gap, bh := n(72), n(86), n(8), n(34)
	stop := image.Rect(w-n(10)-stopW, (h-bh)/2, w-n(10), (h-bh)/2+bh)
	pause := image.Rect(stop.Min.X-gap-pauseW, stop.Min.Y, stop.Min.X-gap, stop.Max.Y)
	draw := func(r image.Rectangle, label string, fill, text Color) {
		c.Fill(r, float64(r.Dy())/2, fill)
		size := t.Measure(label, n(14), r.Dx(), true)
		at := image.Pt(r.Min.X+(r.Dx()-size.X)/2, r.Min.Y+(r.Dy()-size.Y)/2)
		t.Draw(c, image.Rectangle{Min: at, Max: at.Add(size)}, label, n(14), true, text)
	}
	name, label := "pause", "Pause"
	if s.Paused {
		name, label = "resume", "Resume"
	}
	draw(pause, label, Color{63, 63, 70, 255}, paper)
	draw(stop, "Stop", danger, paper)

	left := n(40)
	width := pause.Min.X - n(10) - left
	title := t.Measure(clipLabel(s.Label, 40), n(14), width, true)
	t.Draw(c, image.Rect(left, n(8), left+width, n(8)+title.Y), clipLabel(s.Label, 40), n(14), true, paper)
	if s.Detail != "" {
		detail := clipLabel(s.Detail, 58)
		t.Draw(c, image.Rect(left, n(28), left+width, n(46)), detail, n(12), false, muted)
	}
	return sprite{canvas: c}, []button{{name, pause}, {"stop", stop}}
}
