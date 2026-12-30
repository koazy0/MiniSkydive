// Package vision implements the screen comparison and scheduling policies. It
// does not capture a device. All decisions take a frame or an explicit clock.
package vision

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"time"
)

const Cols, Rows = 64, 36

type Grid [Cols * Rows]uint8
type Mask uint8

const (
	Whole Mask = iota
	Windows
	Companion
)

type Change struct {
	Ratio float64
	Rect  image.Rectangle
}

func intensity(src image.Image, x, y int) int {
	switch m := src.(type) {
	case *image.YCbCr:
		return int(m.Y[m.YOffset(x, y)])
	case *image.RGBA:
		i := m.PixOffset(x, y)
		return (299*int(m.Pix[i]) + 587*int(m.Pix[i+1]) + 114*int(m.Pix[i+2]) + 500) / 1000
	case *image.Gray:
		return int(m.GrayAt(x, y).Y)
	}
	return int(color.GrayModel.Convert(src.At(x, y)).(color.Gray).Y)
}

// Box averages preserve changes spread across a tile. Grids work on the actual
// source data, before JPEG encoding when the target supplies raw RGB pixels.
func Sample(src image.Image) Grid {
	var g Grid
	b := src.Bounds()
	if b.Empty() {
		return g
	}
	for y := 0; y < Rows; y++ {
		y0 := b.Min.Y + y*b.Dy()/Rows
		y1 := max(y0+1, b.Min.Y+(y+1)*b.Dy()/Rows)
		for x := 0; x < Cols; x++ {
			x0 := b.Min.X + x*b.Dx()/Cols
			x1 := max(x0+1, b.Min.X+(x+1)*b.Dx()/Cols)
			sum, n := 0, (x1-x0)*(y1-y0)
			for j := y0; j < y1; j++ {
				for i := x0; i < x1; i++ {
					sum += intensity(src, i, j)
				}
			}
			g[y*Cols+x] = uint8((sum + n/2) / n)
		}
	}
	return g
}

func JPEG(data []byte) (Grid, error) {
	cfg, e := jpeg.DecodeConfig(bytes.NewReader(data))
	if e != nil || cfg.Width*cfg.Height > 25000000 {
		return Grid{}, errors.New("invalid or oversized JPEG")
	}
	img, e := jpeg.Decode(bytes.NewReader(data))
	if e != nil {
		return Grid{}, e
	}
	return Sample(img), nil
}

func Compare(a, b *Grid, mask Mask, w, h int) Change {
	if a == nil || b == nil {
		return Change{1, image.Rect(0, 0, w, h)}
	}
	threshold := 15
	if mask == Windows {
		threshold = 14
	}
	valid, changed := 0, 0
	left, top, right, bottom := Cols, Rows, 0, 0
	for y := 0; y < Rows; y++ {
		for x := 0; x < Cols; x++ {
			if mask == Windows && (y >= 33 || y >= 27 && x >= 12 && x < 51) {
				continue
			}
			if mask == Companion && y == 0 {
				continue
			}
			valid++
			if mask == Companion && y >= 27 && x >= 14 && x < 49 {
				continue
			}
			d := int(a[y*Cols+x]) - int(b[y*Cols+x])
			if d > -threshold && d < threshold {
				continue
			}
			changed++
			left = min(left, x)
			right = max(right, x+1)
			top = min(top, y)
			bottom = max(bottom, y+1)
		}
	}
	if changed == 0 {
		return Change{}
	}
	x, y := left*w/Cols, top*h/Rows
	dx, dy := ((right-left)*w+Cols-1)/Cols, ((bottom-top)*h+Rows-1)/Rows
	return Change{float64(changed) / float64(valid), image.Rect(x, y, min(w, x+dx), min(h, y+dy))}
}

// Emission compares against the last emitted grid, not the last sample. Many
// individually small changes may therefore cross the threshold together.
type Emission struct {
	last   *Grid
	source string
	at     time.Time
}

func (e *Emission) Check(now time.Time, key string, g Grid, mask Mask, force bool) (bool, float64) {
	prev := e.last
	if key != e.source {
		prev = nil
	}
	ratio := Compare(prev, &g, mask, Cols, Rows).Ratio
	if !force && prev != nil && ratio < 0.005 && now.Sub(e.at) < 2*time.Second {
		return false, ratio
	}
	e.last = &g
	e.at = now
	e.source = key
	return true, ratio
}

// ScaleJPEG keeps the newest frame at full resolution. Only earlier motion
// frames are compressed. No external image tools or screen access are used.
func ScaleJPEG(data []byte, edge, quality int) ([]byte, int, int, error) {
	cfg, e := jpeg.DecodeConfig(bytes.NewReader(data))
	if e != nil || cfg.Width*cfg.Height > 25000000 || edge < 1 {
		return nil, 0, 0, errors.New("invalid frame")
	}
	longest := max(cfg.Width, cfg.Height)
	if longest <= edge {
		return data, cfg.Width, cfg.Height, nil
	}
	src, e := jpeg.Decode(bytes.NewReader(data))
	if e != nil {
		return nil, 0, 0, e
	}
	w, h := max(1, cfg.Width*edge/longest), max(1, cfg.Height*edge/longest)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.Set(x, y, src.At(x*cfg.Width/w, y*cfg.Height/h))
		}
	}
	var buf bytes.Buffer
	e = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: quality})
	return buf.Bytes(), w, h, e
}

func Picks(n, limit int) []int {
	if n <= 0 || limit <= 0 {
		return nil
	}
	if limit == 1 {
		return []int{n - 1}
	}
	count := min(n, limit)
	out := make([]int, count)
	if count == 1 {
		return out
	}
	for i := range out {
		out[i] = int(math.RoundToEven(float64(i*(n-1)) / float64(count-1)))
	}
	return out
}
