package browser

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"

	"github.com/chromedp/chromedp"

	"miniskydive-go/agent"
)

//go:embed overlay.js
var overlay string

func (p *Page) draw(ctx context.Context, params map[string]any) error {
	params["origin"] = p.origin
	b, err := json.Marshal(params)
	if err != nil {
		return err
	}
	ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool]("("+overlay+")("+string(b)+")"))
	if err != nil {
		return errors.New("无法在页面显示标注")
	}
	if !ok {
		return ErrChanged
	}
	return nil
}

func (p *Page) annotate(ctx context.Context, f agent.Frame, a agent.Action) error {
	return p.draw(ctx, map[string]any{"kind": a.Op, "ink": a.Ink, "width": f.Width, "height": f.Height})
}

func (p *Page) cursor(ctx context.Context, x, y float64) {
	// Failure to draw a transient marker must not repeat the underlying action.
	_ = p.draw(ctx, map[string]any{"kind": "cursor", "x": x, "y": y})
}
