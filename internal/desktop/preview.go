package desktop

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"

	"miniskydive-go/agent"
)

// Preview is local to the confirmation dialog. The model and the archive never
// receive an image with a fabricated pointer or future click location.
func Preview(f agent.Frame, a agent.Action) string {
	raw := f.JPEG
	point := a.Point
	if point == nil && a.Op == "scroll" {
		point = &agent.Point{X: f.Width / 2, Y: f.Height / 2}
	}
	if point != nil {
		src, e := jpeg.Decode(bytes.NewReader(raw))
		if e != nil {
			return ""
		}
		dst := image.NewRGBA(src.Bounds())
		draw.Draw(dst, dst.Bounds(), src, image.Point{}, draw.Src)
		for _, p := range []*agent.Point{point, a.End} {
			if p == nil {
				continue
			}
			for j := -28; j <= 28; j++ {
				for i := -28; i <= 28; i++ {
					r := i*i + j*j
					if (r >= 225 && r <= 440) || (i*i <= 9 || j*j <= 9) && r >= 25 {
						c := color.RGBA{R: 248, G: 49, B: 30, A: 255}
						if r < 256 || r > 395 {
							c = color.RGBA{255, 255, 255, 255}
						}
						dst.SetRGBA(p.X+i, p.Y+j, c)
					}
				}
			}
		}
		var buf bytes.Buffer
		if jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 82}) != nil {
			return ""
		}
		raw = buf.Bytes()
	}
	if len(raw) == 0 {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(raw)
}
