package perception

import (
	"image"
	"math"
)

// Transform maps between the image sent to a model and physical desktop pixels.
type Transform struct {
	Source image.Rectangle // physical desktop rectangle the image shows
	Image  image.Point     // size of the image
}

// NewTransform fits source into an image whose longer edge is at most maxEdge. Images are
// never enlarged.
func NewTransform(source image.Rectangle, maxEdge int) Transform {
	w, h := source.Dx(), source.Dy()
	if w <= 0 || h <= 0 {
		return Transform{Source: source}
	}
	if long := max(w, h); maxEdge > 0 && long > maxEdge {
		scale := float64(maxEdge) / float64(long)
		w, h = max(1, int(math.Round(float64(w)*scale))), max(1, int(math.Round(float64(h)*scale)))
	}
	return Transform{Source: source, Image: image.Pt(w, h)}
}

// Valid reports whether an image point is inside the image.
func (t Transform) Valid(p image.Point) bool {
	return p.X >= 0 && p.Y >= 0 && p.X < t.Image.X && p.Y < t.Image.Y
}

// ToDesktop maps the centre of an image pixel to the desktop.
func (t Transform) ToDesktop(p image.Point) image.Point {
	if t.Image.X <= 0 || t.Image.Y <= 0 {
		return t.Source.Min
	}
	x := t.Source.Min.X + int((float64(p.X)+0.5)*float64(t.Source.Dx())/float64(t.Image.X))
	y := t.Source.Min.Y + int((float64(p.Y)+0.5)*float64(t.Source.Dy())/float64(t.Image.Y))
	return image.Pt(min(x, t.Source.Max.X-1), min(y, t.Source.Max.Y-1))
}

// ToImage maps a desktop point into the image. Points outside the source are clamped.
func (t Transform) ToImage(p image.Point) image.Point {
	if t.Source.Dx() <= 0 || t.Source.Dy() <= 0 {
		return image.Point{}
	}
	x := int(float64(p.X-t.Source.Min.X) * float64(t.Image.X) / float64(t.Source.Dx()))
	y := int(float64(p.Y-t.Source.Min.Y) * float64(t.Image.Y) / float64(t.Source.Dy()))
	return image.Pt(max(0, min(x, t.Image.X-1)), max(0, min(y, t.Image.Y-1)))
}

// RectToImage maps a desktop rectangle into the image.
func (t Transform) RectToImage(r image.Rectangle) image.Rectangle {
	a, b := t.ToImage(r.Min), t.ToImage(r.Max.Sub(image.Pt(1, 1)))
	return image.Rect(a.X, a.Y, b.X+1, b.Y+1)
}

// RectToDesktop maps an image rectangle to the desktop.
func (t Transform) RectToDesktop(r image.Rectangle) image.Rectangle {
	if t.Image.X <= 0 || t.Image.Y <= 0 {
		return image.Rectangle{}
	}
	sx := float64(t.Source.Dx()) / float64(t.Image.X)
	sy := float64(t.Source.Dy()) / float64(t.Image.Y)
	return image.Rect(
		t.Source.Min.X+int(float64(r.Min.X)*sx), t.Source.Min.Y+int(float64(r.Min.Y)*sy),
		t.Source.Min.X+int(float64(r.Max.X)*sx), t.Source.Min.Y+int(float64(r.Max.Y)*sy),
	).Intersect(t.Source)
}
