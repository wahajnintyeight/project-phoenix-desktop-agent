package perception

import (
	"bytes"
	"image"
)

// tileSize is the granularity of change detection.
const tileSize = 32

// Diff compares two BGRA buffers of the same size and returns the changed areas (tiles merged
// into runs, then into rectangles) and the fraction of tiles that changed. Coordinates are
// relative to the buffer.
func Diff(prev, cur []byte, w, h int) ([]image.Rectangle, float64) {
	if w <= 0 || h <= 0 || len(cur) < w*h*4 {
		return nil, 0
	}
	if len(prev) < w*h*4 {
		return []image.Rectangle{image.Rect(0, 0, w, h)}, 1
	}
	stride := w * 4
	cols, rows := (w+tileSize-1)/tileSize, (h+tileSize-1)/tileSize
	var out []image.Rectangle
	open := map[[2]int]int{} // [x0,x1] of a run still growing downwards -> index in out
	changed := 0
	dirty := make([]bool, cols)
	for ty := 0; ty < rows; ty++ {
		clear(dirty)
		y0, y1 := ty*tileSize, min((ty+1)*tileSize, h)
		for y := y0; y < y1; y++ {
			a, b := prev[y*stride:(y+1)*stride], cur[y*stride:(y+1)*stride]
			if bytes.Equal(a, b) {
				continue
			}
			for tx := 0; tx < cols; tx++ {
				if dirty[tx] {
					continue
				}
				x0, x1 := tx*tileSize*4, min((tx+1)*tileSize, w)*4
				dirty[tx] = !bytes.Equal(a[x0:x1], b[x0:x1])
			}
		}
		next := map[[2]int]int{}
		for tx := 0; tx < cols; {
			if !dirty[tx] {
				tx++
				continue
			}
			start := tx
			for tx < cols && dirty[tx] {
				tx++
				changed++
			}
			key := [2]int{start * tileSize, min(tx*tileSize, w)}
			if i, ok := open[key]; ok {
				out[i].Max.Y = y1
				next[key] = i
				continue
			}
			next[key] = len(out)
			out = append(out, image.Rect(key[0], y0, key[1], y1))
		}
		open = next
	}
	return out, float64(changed) / float64(cols*rows)
}
