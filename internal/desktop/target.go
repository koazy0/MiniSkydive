// Package desktop is the opt-in Windows target. It is never started at app
// startup, and no desktop functions are used by the offline tests.
package desktop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"time"

	"miniskydive-go/agent"
	"miniskydive-go/agent/vision"
)

const Origin = "windows-desktop"
const ReadID = "desktop:read"
const DriveID = "desktop:drive"

type monitor struct {
	bounds  image.Rectangle
	blocked image.Rectangle
	pixels  *image.RGBA
}

type driver interface {
	grab(context.Context) (monitor, error)
	dispatch(context.Context, image.Rectangle, agent.Action) error
	escape() bool
}

type Target struct {
	backend  driver
	apps     []string
	browser  string
	drive    bool
	last     monitor
	emission vision.Emission
}

func Open(handle uintptr, drive bool) (*Target, error) {
	if handle == 0 {
		return nil, errors.New("无法定位助手窗口，已停止桌面采集")
	}
	return &Target{backend: &native{handle: handle}, drive: drive}, nil
}

// PrepareLaunch resolves available commands once per task, never per frame.
func (t *Target) PrepareLaunch(goal string) {
	if !t.drive {
		return
	}
	if n, ok := t.backend.(*native); ok {
		t.apps, t.browser = n.configureLaunch(goal)
	}
}

func (t *Target) WatchEscape(ctx context.Context, cancel context.CancelFunc) func() {
	c, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		clock := time.NewTicker(30 * time.Millisecond)
		defer clock.Stop()
		for {
			select {
			case <-c.Done():
				return
			case <-clock.C:
				if t.backend.escape() {
					cancel()
					return
				}
			}
		}
	}()
	return func() { stop(); <-done }
}

func (t *Target) capture(ctx context.Context, force bool) (agent.Frame, bool, error) {
	if ctx.Err() != nil {
		return agent.Frame{}, false, ctx.Err()
	}
	m, err := t.backend.grab(ctx)
	if err != nil {
		return agent.Frame{}, false, err
	}
	if m.pixels == nil || m.bounds.Empty() {
		return agent.Frame{}, false, errors.New("桌面不可用")
	}
	now := time.Now()
	b := m.pixels.Bounds()
	// Always redact the actual assistant rectangle before computing the grid,
	// encoding the JPEG or writing any history.
	if !m.blocked.Empty() {
		mask := scaleRect(m.blocked, m.bounds, b)
		if !mask.Empty() {
			draw.Draw(m.pixels, mask, &image.Uniform{C: color.RGBA{R: 41, G: 48, B: 68, A: 255}}, image.Point{}, draw.Src)
		}
	}
	key := fmt.Sprintf("%v/%v/%v", m.bounds, m.blocked, b)
	grid := vision.Sample(m.pixels)
	ok, _ := t.emission.Check(now, key, grid, vision.Windows, force)
	if !ok {
		return agent.Frame{}, false, nil
	}
	var buf bytes.Buffer
	if err = jpeg.Encode(&buf, m.pixels, &jpeg.Options{Quality: 60}); err != nil {
		return agent.Frame{}, false, err
	}
	t.last = m
	frame := agent.Frame{AllowLaunch: t.drive, LaunchApps: t.apps, BrowserName: t.browser, Origin: Origin, Title: "Windows 虚拟桌面", Revision: key, Width: b.Dx(), Height: b.Dy(), Grid: &grid, Mask: vision.Windows, At: now, JPEG: buf.Bytes()}
	return frame, true, ctx.Err()
}

func (t *Target) Observe(ctx context.Context) (agent.Frame, error) {
	f, _, e := t.capture(ctx, true)
	return f, e
}

func (t *Target) Sample(ctx context.Context) (agent.Frame, bool, error) { return t.capture(ctx, false) }

// mapPoint maps image pixel centers to physical virtual-desktop coordinates.
// Origin may be negative on displays to the left or above the primary monitor.
func mapPoint(p agent.Point, src, dst image.Rectangle) agent.Point {
	return agent.Point{X: dst.Min.X + (2*p.X+1)*dst.Dx()/(2*src.Dx()), Y: dst.Min.Y + (2*p.Y+1)*dst.Dy()/(2*src.Dy())}
}

func scaleRect(r, from, to image.Rectangle) image.Rectangle {
	r = r.Intersect(from)
	if r.Empty() {
		return image.Rectangle{}
	}
	x0 := (r.Min.X - from.Min.X) * to.Dx() / from.Dx()
	y0 := (r.Min.Y - from.Min.Y) * to.Dy() / from.Dy()
	x1 := ((r.Max.X-from.Min.X)*to.Dx() + from.Dx() - 1) / from.Dx()
	y1 := ((r.Max.Y-from.Min.Y)*to.Dy() + from.Dy() - 1) / from.Dy()
	return image.Rect(x0-2, y0-2, x1+2, y1+2).Add(to.Min).Intersect(to)
}

func (t *Target) Execute(ctx context.Context, before agent.Frame, a agent.Action) error {
	if !t.drive || before.Origin != Origin || a.Value == "escape" && a.Op == "press" {
		return agent.ErrDenied
	}
	if err := a.Validate(before); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if t.last.pixels == nil {
		return agent.ErrStale
	}
	bounds, b := t.last.bounds, t.last.pixels.Bounds()
	if before.Revision != fmt.Sprintf("%v/%v/%v", bounds, t.last.blocked, b) {
		return agent.ErrStale
	}
	if a.Ink != nil {
		layer, ok := t.backend.(interface {
			annotate(context.Context, image.Rectangle, agent.Action) error
		})
		if !ok {
			return agent.ErrDenied
		}
		ink := *a.Ink
		ink.Points = make([]agent.Point, len(a.Ink.Points))
		for i, p := range a.Ink.Points {
			ink.Points[i] = mapPoint(p, b, bounds)
		}
		ink.RadiusX = ink.RadiusX * bounds.Dx() / b.Dx()
		ink.RadiusY = ink.RadiusY * bounds.Dy() / b.Dy()
		ink.Width = max(1, ink.Width*bounds.Dx()/b.Dx())
		a.Ink = &ink
		return layer.annotate(ctx, bounds, a)
	}
	if a.Op == "scroll" && a.Point == nil {
		a.Point = &agent.Point{X: b.Dx() / 2, Y: b.Dy() / 2}
		a.Delta = &agent.Point{Y: a.Target}
	}
	for _, field := range []**agent.Point{&a.Point, &a.End} {
		if *field == nil {
			continue
		}
		p := mapPoint(**field, b, bounds)
		if !image.Pt(p.X, p.Y).In(bounds) || image.Pt(p.X, p.Y).In(t.last.blocked) {
			return errors.New("动作落在助手或屏幕外，请移开悬浮窗")
		}
		*field = &p
	}
	if len(a.Path) > 0 {
		path := make([]agent.Point, len(a.Path))
		for i, v := range a.Path {
			p := mapPoint(v, b, bounds)
			pt := image.Pt(p.X, p.Y)
			if !pt.In(bounds) || pt.In(t.last.blocked) {
				return agent.ErrDenied
			}
			path[i] = p
		}
		a.Path = path
	}
	return t.backend.dispatch(ctx, bounds, a)
}
