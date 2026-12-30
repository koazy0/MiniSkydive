// SPDX-License-Identifier: Apache-2.0
// Go adaptation of the upstream pointer marker and coordinate conversion. See NOTICE.
package agent

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"slices"
)

// Never feed the marker into page comparison, confirmation or input dispatch.
func markPointer(f Frame, p *Point) Frame {
	if p == nil || len(f.JPEG) == 0 {
		return f
	}
	source, e := jpeg.Decode(bytes.NewReader(f.JPEG))
	if e != nil {
		return f
	}
	b := source.Bounds()
	if !image.Pt(p.X, p.Y).In(b) {
		return f
	}
	dst := image.NewRGBA(b)
	draw.Draw(dst, b, source, b.Min, draw.Src)
	red := color.RGBA{255, 32, 32, 255}
	for y := -21; y <= 21; y++ {
		for x := -21; x <= 21; x++ {
			d := x*x + y*y
			if d <= 15*15 && d >= 14*14 {
				dst.Set(p.X+x, p.Y+y, color.White)
			}
			if (d <= 14*14 && d >= 12*12) || d <= 9 || x == 0 || x == 1 || y == 0 || y == 1 {
				dst.SetRGBA(p.X+x, p.Y+y, red)
			}
		}
	}
	var buf bytes.Buffer
	if jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 65}) == nil {
		f.JPEG = buf.Bytes()
	}
	return f
}

// Convert once at the executor boundary. Control IDs, time and scroll deltas are not coordinates.
func pixels(a Action, f Frame) (Action, error) {
	scale := func(n, size int) int { return int(math.RoundToEven(float64(n) * float64(size-1) / 1000)) }
	convert := func(p Point) (Point, error) {
		if p.X < 0 || p.X > 1000 || p.Y < 0 || p.Y > 1000 || f.Width <= 0 || f.Height <= 0 {
			return Point{}, ErrSyntax
		}
		return Point{scale(p.X, f.Width), scale(p.Y, f.Height)}, nil
	}
	for _, dst := range []**Point{&a.Point, &a.End} {
		if *dst != nil {
			p, err := convert(**dst)
			if err != nil {
				return Action{}, err
			}
			*dst = &p
		}
	}
	if len(a.Path) > 0 {
		a.Path = slices.Clone(a.Path)
		for i, v := range a.Path {
			p, err := convert(v)
			if err != nil {
				return Action{}, err
			}
			a.Path[i] = p
		}
	}
	if a.Ink != nil && len(a.Ink.Points) > 0 {
		ink := *a.Ink
		ink.Points = slices.Clone(ink.Points)
		for i, v := range ink.Points {
			p, err := convert(v)
			if err != nil {
				return Action{}, err
			}
			ink.Points[i] = p
		}
		if ink.RadiusX > 0 {
			ink.RadiusX = max(1, scale(ink.RadiusX, f.Width))
			ink.RadiusY = max(1, scale(ink.RadiusY, f.Height))
			if a.Op == "circle" {
				ink.RadiusY = ink.RadiusX
			}
		}
		a.Ink = &ink
	}
	return a, nil
}
