// Package float controls the conversation window, floating orb and right-edge tab.
package float

import "github.com/wailsapp/wails/v3/pkg/application"

type rect = application.Rect

const (
	panel        = "panel"
	ball         = "ball"
	edge         = "edge"
	orbSize      = 64
	edgeWidth    = 14
	snapDistance = 24
)

func fit(r, work rect) rect {
	r.Width = min(r.Width, work.Width)
	r.Height = min(r.Height, work.Height)
	r.X = max(work.X, min(r.X, work.X+work.Width-r.Width))
	r.Y = max(work.Y, min(r.Y, work.Y+work.Height-r.Height))
	return r
}

// All coordinates are in Wails logical pixels, including negative monitor origins.
func place(mode string, from, work rect) rect {
	right := work.X + work.Width
	cy := from.Y + from.Height/2
	switch mode {
	case edge:
		return fit(rect{X: right - edgeWidth, Y: cy - 36, Width: edgeWidth, Height: 72}, work)
	case ball:
		return fit(rect{X: from.X + (from.Width-orbSize)/2, Y: cy - orbSize/2, Width: orbSize, Height: orbSize}, work)
	default:
		return fit(rect{X: from.X + from.Width/2 - 212, Y: cy - 330, Width: 424, Height: 660}, work)
	}
}

func nearRight(r, work rect) bool { return work.X+work.Width-(r.X+r.Width) <= snapDistance }
