package browser

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"miniskydive-go/agent"
)

// EnableVision is only called after consent, before starting the observation loop.
func (p *Page) EnableVision() { p.vision = true }

func capture(tab context.Context) ([]byte, int, int, error) {
	var data []byte
	err := chromedp.Do(tab, chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
		q := int64(60)
		result, e := cdp.Call(ctx, t, page.CaptureScreenshot, page.CaptureScreenshotParams{Format: page.CaptureScreenshotFormatJpeg, Quality: &q})
		if e == nil {
			data = result.Data
		}
		return e
	}))
	if err != nil {
		return nil, 0, 0, err
	}
	return thumbnail(data)
}

func thumbnail(data []byte) ([]byte, int, int, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width*cfg.Height > 25_000_000 || len(data) > 12<<20 {
		return nil, 0, 0, errors.New("无效或过大的视口截图")
	}
	longest := max(cfg.Width, cfg.Height)
	if longest <= 1280 {
		return data, cfg.Width, cfg.Height, nil
	}
	src, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, err
	}
	width, height := max(1, cfg.Width*1280/longest), max(1, cfg.Height*1280/longest)
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			dst.Set(x, y, src.At(x*cfg.Width/width, y*cfg.Height/height))
		}
	}
	var buf bytes.Buffer
	err = jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 60})
	return buf.Bytes(), width, height, err
}

func key(ctx context.Context, name string) error {
	keys := map[string]string{"tab": kb.Tab, "escape": kb.Escape, "enter": kb.Enter, "space": " ", "backspace": kb.Backspace, "up": kb.ArrowUp, "down": kb.ArrowDown, "left": kb.ArrowLeft, "right": kb.ArrowRight, "home": kb.Home, "end": kb.End, "pageup": kb.PageUp, "pagedown": kb.PageDown}
	switch name {
	case "ctrl+a":
		return chromedp.Do(ctx, chromedp.KeyEvent("a", chromedp.KeyModifiers(chromedp.ModifierCtrl)))
	case "shift+tab":
		return chromedp.Do(ctx, chromedp.KeyEvent(kb.Tab, chromedp.KeyModifiers(chromedp.ModifierShift)))
	}
	k, ok := keys[name]
	if !ok {
		return agent.ErrSyntax
	}
	return chromedp.Do(ctx, chromedp.KeyEvent(k))
}

func click(ctx context.Context, op string, x, y float64) error {
	switch op {
	case "middle_click":
		return chromedp.Do(ctx, chromedp.MouseClickXY(x, y, func(m *input.DispatchMouseEventParams) { m.Button = input.MouseButtonMiddle }))
	case "right_click":
		return chromedp.Do(ctx, chromedp.MouseClickXY(x, y, chromedp.ButtonRight))
	case "double_click":
		if err := chromedp.Do(ctx, chromedp.MouseClickXY(x, y)); err != nil {
			return err
		}
		return chromedp.Do(ctx, chromedp.MouseClickXY(x, y, chromedp.ClickCount(2)))
	case "click", "type":
		return chromedp.Do(ctx, chromedp.MouseClickXY(x, y))
	default:
		return agent.ErrSyntax
	}
}

func cssPoint(p agent.Point, view, shot agent.Frame) (float64, float64) {
	return float64(p.X) * float64(view.Width) / float64(shot.Width), float64(p.Y) * float64(view.Height) / float64(shot.Height)
}

func (p *Page) spatial(ctx context.Context, view, shot agent.Frame, a agent.Action) error {
	x, y := cssPoint(*a.Point, view, shot)
	if a.Op == "scroll" {
		return chromedp.Do(ctx, chromedp.MouseEvent(chromedp.MouseWheel, x, y, func(m *input.DispatchMouseEventParams) { m.DeltaX = float64(a.Delta.X); m.DeltaY = float64(a.Delta.Y) }))
	}
	err := chromedp.Do(ctx, chromedp.MouseEvent(chromedp.MouseMoved, x, y))
	if err == nil {
		p.cursor(ctx, x, y)
	}
	if err != nil || a.Op == "move" {
		return err
	}
	fresh, _, err := p.read(ctx)
	if err != nil {
		return err
	}
	if fresh.Revision != shot.Revision {
		return agent.ErrStale
	}
	if a.Op == "stroke" {
		points := make([][2]float64, len(a.Path)-1)
		for i, p := range a.Path[1:] {
			points[i][0], points[i][1] = cssPoint(p, view, shot)
		}
		return drawPath(ctx, x, y, points)
	}
	if a.Op != "drag" {
		return click(ctx, a.Op, x, y)
	}
	endX, endY := cssPoint(*a.End, view, shot)
	points := make([][2]float64, 12)
	for i := range points {
		f := float64(i+1) / 12
		points[i] = [2]float64{x + (endX-x)*f, y + (endY-y)*f}
	}
	return drawPath(ctx, x, y, points)
}

func drawPath(ctx context.Context, x, y float64, points [][2]float64) (err error) {
	held := func(m *input.DispatchMouseEventParams) { m.Button = input.MouseButtonLeft; m.Buttons = 1 }
	if err = chromedp.Do(ctx, chromedp.MouseEvent(chromedp.MousePressed, x, y, held)); err != nil {
		return err
	}
	lastX, lastY := x, y
	defer func() {
		// Always release the tab's synthetic mouse, including on cancelled drags.
		clean, done := context.WithTimeout(context.WithoutCancel(ctx), 250*time.Millisecond)
		defer done()
		end := chromedp.Do(clean, chromedp.MouseEvent(chromedp.MouseReleased, lastX, lastY, chromedp.ButtonLeft))
		if err == nil {
			err = end
		}
	}()
	for _, next := range points {
		if err = ctx.Err(); err != nil {
			return err
		}
		lastX, lastY = next[0], next[1]
		if err = chromedp.Do(ctx, chromedp.MouseEvent(chromedp.MouseMoved, lastX, lastY, held)); err != nil {
			return err
		}
	}
	return nil
}
