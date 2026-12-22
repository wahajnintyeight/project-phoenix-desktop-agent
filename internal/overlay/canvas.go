// Package overlay draws what Phoenix shows on the desktop during a live session: its pointer,
// click pulses, annotations and the status pill with Pause and Stop. The windows are excluded
// from screen capture, so the model never sees its own marks.
package overlay

import (
	"image"
	"math"
)

// Color is straight (not premultiplied) RGBA.
type Color struct{ R, G, B, A uint8 }

// Canvas is a top-down, premultiplied BGRA bitmap, as layered windows want it.
type Canvas struct {
	W, H int
	Pix  []byte
}

// NewCanvas makes a transparent canvas.
func NewCanvas(w, h int) *Canvas {
	w, h = max(w, 1), max(h, 1)
	return &Canvas{W: w, H: h, Pix: make([]byte, w*h*4)}
}

// blend draws one pixel over what is there, at a coverage from 0 to 1.
func (c *Canvas) blend(x, y int, col Color, coverage float64) {
	if x < 0 || y < 0 || x >= c.W || y >= c.H || coverage <= 0 {
		return
	}
	a := uint32(float64(col.A)*min(coverage, 1) + 0.5)
	if a == 0 {
		return
	}
	p := c.Pix[(y*c.W+x)*4:]
	inv := 255 - a
	p[0] = uint8((uint32(col.B)*a + uint32(p[0])*inv + 127) / 255)
	p[1] = uint8((uint32(col.G)*a + uint32(p[1])*inv + 127) / 255)
	p[2] = uint8((uint32(col.R)*a + uint32(p[2])*inv + 127) / 255)
	p[3] = uint8((255*a + uint32(p[3])*inv + 127) / 255)
}

// paint fills wherever the signed distance to a shape is negative, with a one pixel soft edge.
func (c *Canvas) paint(x0, y0, x1, y1 float64, col Color, distance func(x, y float64) float64) {
	for y := max(int(y0)-1, 0); y <= min(int(y1)+1, c.H-1); y++ {
		for x := max(int(x0)-1, 0); x <= min(int(x1)+1, c.W-1); x++ {
			c.blend(x, y, col, 0.5-distance(float64(x)+0.5, float64(y)+0.5))
		}
	}
}

// Disc draws a filled circle.
func (c *Canvas) Disc(cx, cy, r float64, col Color) {
	c.paint(cx-r, cy-r, cx+r, cy+r, col, func(x, y float64) float64 { return math.Hypot(x-cx, y-cy) - r })
}

// Ellipse draws the outline of an ellipse of the given stroke width.
func (c *Canvas) Ellipse(cx, cy, rx, ry, width float64, col Color) {
	rx, ry = max(rx, 1), max(ry, 1)
	h := width / 2
	c.paint(cx-rx-h, cy-ry-h, cx+rx+h, cy+ry+h, col, func(x, y float64) float64 {
		// First-order distance to the ellipse: f/|grad f|, exact enough for a stroke.
		dx, dy := x-cx, y-cy
		f := math.Hypot(dx/rx, dy/ry)
		if f == 0 {
			return min(rx, ry) - h
		}
		grad := math.Hypot(dx/(rx*rx), dy/(ry*ry)) / f
		return math.Abs((f-1)/grad) - h
	})
}

// roundRect is the signed distance to a rounded rectangle.
func roundRect(r image.Rectangle, radius float64) func(x, y float64) float64 {
	cx, cy := float64(r.Min.X+r.Max.X)/2, float64(r.Min.Y+r.Max.Y)/2
	hw, hh := float64(r.Dx())/2, float64(r.Dy())/2
	radius = min(radius, hw, hh)
	return func(x, y float64) float64 {
		qx, qy := math.Abs(x-cx)-hw+radius, math.Abs(y-cy)-hh+radius
		return math.Hypot(max(qx, 0), max(qy, 0)) + min(max(qx, qy), 0) - radius
	}
}

// Fill draws a filled rounded rectangle.
func (c *Canvas) Fill(r image.Rectangle, radius float64, col Color) {
	c.paint(float64(r.Min.X), float64(r.Min.Y), float64(r.Max.X), float64(r.Max.Y), col, roundRect(r, radius))
}

// Stroke outlines a rounded rectangle. Only the border is visited, so large frames are cheap.
func (c *Canvas) Stroke(r image.Rectangle, radius, width float64, col Color) {
	d := roundRect(r, radius)
	h := width / 2
	ring := func(x, y float64) float64 { return math.Abs(d(x, y)) - h }
	edge := int(max(radius, h)) + 2
	for _, band := range []image.Rectangle{
		image.Rect(r.Min.X-edge, r.Min.Y-edge, r.Max.X+edge, r.Min.Y+edge),
		image.Rect(r.Min.X-edge, max(r.Max.Y-edge, r.Min.Y+edge), r.Max.X+edge, r.Max.Y+edge),
		image.Rect(r.Min.X-edge, r.Min.Y+edge, r.Min.X+edge, r.Max.Y-edge),
		image.Rect(max(r.Max.X-edge, r.Min.X+edge), r.Min.Y+edge, r.Max.X+edge, r.Max.Y-edge),
	} {
		band = band.Intersect(image.Rect(0, 0, c.W, c.H))
		for y := band.Min.Y; y < band.Max.Y; y++ {
			for x := band.Min.X; x < band.Max.X; x++ {
				c.blend(x, y, col, 0.5-ring(float64(x)+0.5, float64(y)+0.5))
			}
		}
	}
}

// Line draws a segment with round ends.
func (c *Canvas) Line(ax, ay, bx, by, width float64, col Color) {
	h := width / 2
	dx, dy := bx-ax, by-ay
	length := dx*dx + dy*dy
	c.paint(min(ax, bx)-h, min(ay, by)-h, max(ax, bx)+h, max(ay, by)+h, col, func(x, y float64) float64 {
		t := 0.0
		if length > 0 {
			t = max(0, min(1, ((x-ax)*dx+(y-ay)*dy)/length))
		}
		return math.Hypot(x-ax-t*dx, y-ay-t*dy) - h
	})
}

// Polygon fills a convex or concave polygon.
func (c *Canvas) Polygon(points [][2]float64, col Color) {
	if len(points) < 3 {
		return
	}
	x0, y0, x1, y1 := points[0][0], points[0][1], points[0][0], points[0][1]
	for _, p := range points {
		x0, y0, x1, y1 = min(x0, p[0]), min(y0, p[1]), max(x1, p[0]), max(y1, p[1])
	}
	c.paint(x0, y0, x1, y1, col, func(x, y float64) float64 {
		inside := false
		nearest := math.MaxFloat64
		for i, j := 0, len(points)-1; i < len(points); j, i = i, i+1 {
			a, b := points[i], points[j]
			if (a[1] > y) != (b[1] > y) && x < (b[0]-a[0])*(y-a[1])/(b[1]-a[1])+a[0] {
				inside = !inside
			}
			dx, dy := b[0]-a[0], b[1]-a[1]
			t := 0.0
			if l := dx*dx + dy*dy; l > 0 {
				t = max(0, min(1, ((x-a[0])*dx+(y-a[1])*dy)/l))
			}
			nearest = min(nearest, math.Hypot(x-a[0]-t*dx, y-a[1]-t*dy))
		}
		if inside {
			return -nearest
		}
		return nearest
	})
}

// Mask paints a color through an 8-bit coverage mask, which is how text is drawn.
func (c *Canvas) Mask(at image.Point, mask []byte, w, h int, col Color) {
	for y := range h {
		for x := range w {
			if v := mask[y*w+x]; v != 0 {
				c.blend(at.X+x, at.Y+y, col, float64(v)/255)
			}
		}
	}
}
