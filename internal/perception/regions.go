package perception

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"slices"
)

// Picture is an encoded image for a model, with the mapping back to the desktop.
type Picture struct {
	JPEG      []byte
	Transform Transform
}

// RenderOptions controls how a frame becomes a picture.
type RenderOptions struct {
	Region  image.Rectangle // desktop rectangle; empty means the whole frame
	MaxEdge int             // longer image edge; 0 keeps the source size
	Quality int             // JPEG quality; 0 means 70
	Cursor  bool            // mark where the pointer is
}

// Render crops, hides, downscales and encodes a frame. Windows on the never-touch list and
// Phoenix's own visible windows are blacked out before anything leaves this function.
func Render(f *Frame, o RenderOptions) (Picture, error) {
	region := o.Region
	if region.Empty() {
		region = f.Bounds
	}
	region = region.Intersect(f.Bounds)
	if region.Empty() {
		region = f.Bounds
	}
	t := NewTransform(region, o.MaxEdge)
	img := downscale(f, t)
	for _, r := range Hidden(f.Windows, region) {
		fill(img, t.RectToImage(r), color.RGBA{A: 255})
	}
	if o.Cursor && f.Cursor.In(region) {
		drawCursor(img, t.ToImage(f.Cursor))
	}
	quality := o.Quality
	if quality <= 0 {
		quality = 70
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: quality}); err != nil {
		return Picture{}, err
	}
	return Picture{JPEG: out.Bytes(), Transform: t}, nil
}

// downscale averages source pixels into each target pixel, so small text survives.
func downscale(f *Frame, t Transform) *image.RGBA {
	img := image.NewRGBA(image.Rectangle{Max: t.Image})
	srcW := f.Bounds.Dx()
	off := t.Source.Min.Sub(f.Bounds.Min)
	sw, sh := t.Source.Dx(), t.Source.Dy()
	dw, dh := t.Image.X, t.Image.Y
	if sw == dw && sh == dh { // no scaling: just swap channels
		for y := 0; y < dh; y++ {
			src := f.Pix[((off.Y+y)*srcW+off.X)*4:]
			dst := img.Pix[y*img.Stride:]
			for x := 0; x < dw*4; x += 4 {
				dst[x], dst[x+1], dst[x+2], dst[x+3] = src[x+2], src[x+1], src[x], 255
			}
		}
		return img
	}
	xs := make([]int, dw+1)
	for x := 0; x <= dw; x++ {
		xs[x] = off.X + x*sw/dw
	}
	for y := 0; y < dh; y++ {
		y0 := off.Y + y*sh/dh
		y1 := max(y0+1, off.Y+(y+1)*sh/dh)
		dst := img.Pix[y*img.Stride:]
		for x := 0; x < dw; x++ {
			x0, x1 := xs[x], max(xs[x]+1, xs[x+1])
			var b, g, r, n uint32
			for sy := y0; sy < y1; sy++ {
				row := f.Pix[(sy*srcW+x0)*4 : (sy*srcW+x1)*4]
				for i := 0; i+3 < len(row); i += 4 {
					b += uint32(row[i])
					g += uint32(row[i+1])
					r += uint32(row[i+2])
					n++
				}
			}
			dst[x*4], dst[x*4+1], dst[x*4+2], dst[x*4+3] = uint8(r/n), uint8(g/n), uint8(b/n), 255
		}
	}
	return img
}

// Hidden returns the visible parts, within region, of windows the model must not see. Only
// what is not covered by a window above is hidden, so a blocked window behind the user's work
// does not black that work out.
func Hidden(windows []Window, region image.Rectangle) []image.Rectangle {
	var out []image.Rectangle
	for i, w := range windows {
		if !w.Blocked && !w.Own {
			continue
		}
		parts := []image.Rectangle{w.Rect.Intersect(region)}
		for _, above := range windows[:i] {
			parts = subtract(parts, above.Rect)
		}
		out = append(out, parts...)
	}
	return slices.DeleteFunc(out, image.Rectangle.Empty)
}

// subtract removes cut from each rectangle.
func subtract(rects []image.Rectangle, cut image.Rectangle) []image.Rectangle {
	var out []image.Rectangle
	for _, r := range rects {
		c := r.Intersect(cut)
		if c.Empty() {
			out = append(out, r)
			continue
		}
		for _, p := range []image.Rectangle{
			image.Rect(r.Min.X, r.Min.Y, r.Max.X, c.Min.Y), // above
			image.Rect(r.Min.X, c.Max.Y, r.Max.X, r.Max.Y), // below
			image.Rect(r.Min.X, c.Min.Y, c.Min.X, c.Max.Y), // left
			image.Rect(c.Max.X, c.Min.Y, r.Max.X, c.Max.Y), // right
		} {
			if !p.Empty() {
				out = append(out, p)
			}
		}
	}
	return out
}

func fill(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	r = r.Intersect(img.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}

// drawCursor puts a small ring where the pointer is; the captured desktop has no pointer.
func drawCursor(img *image.RGBA, p image.Point) {
	for dy := -7; dy <= 7; dy++ {
		for dx := -7; dx <= 7; dx++ {
			d := dx*dx + dy*dy
			q := p.Add(image.Pt(dx, dy))
			if !q.In(img.Rect) {
				continue
			}
			switch {
			case d >= 25 && d <= 42:
				img.SetRGBA(q.X, q.Y, color.RGBA{255, 40, 140, 255})
			case d > 42 && d <= 56:
				img.SetRGBA(q.X, q.Y, color.RGBA{255, 255, 255, 255})
			}
		}
	}
}
