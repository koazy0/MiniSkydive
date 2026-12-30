package float

import (
	"errors"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
)

type Window interface {
	Bounds() rect
	SetBounds(rect)
	GetScreen() (*application.Screen, error)
	Focus()
	SetResizable(bool) application.Window
	SetMinSize(int, int) application.Window
}

type Controller struct {
	window         func() Window
	mu             sync.Mutex
	mode           string
	anchor, opened rect
	style          compactStyle
	initialized    bool
}

func New(window func() Window) *Controller {
	return &Controller{window: window, mode: ball}
}

func (c *Controller) Change(request string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	w := c.window()
	if w == nil {
		return c.mode, errors.New("window not ready")
	}
	// A minimised HWND has synthetic off-screen coordinates. Leave its restore
	// bounds untouched when an idle timer fires in the background.
	if mw, ok := w.(interface{ IsMinimised() bool }); ok && mw.IsMinimised() {
		return c.mode, nil
	}
	screen, err := w.GetScreen()
	if err != nil {
		return c.mode, err
	}
	from, work := w.Bounds(), screen.WorkArea
	center := false
	switch request {
	case "dock", "center":
		if c.mode == panel {
			return c.mode, nil
		}
		center = request == "center"
		if center {
			request = ball
		} else {
			request = edge
		}
	case "settle":
		if c.mode != ball {
			return c.mode, nil
		}
		request = ball
		if nearRight(from, work) {
			request = edge
		}
	case panel, ball:
	default:
		return c.mode, errors.New("invalid window mode")
	}
	if request == panel && c.mode == panel {
		return panel, nil
	}
	if request == panel {
		c.anchor = from
	}
	if c.mode == panel && request == ball && from == c.opened {
		from = c.anchor
	}
	target := place(request, from, work)
	if center {
		target.X = work.X + (work.Width-target.Width)/2
		target.Y = work.Y + (work.Height-target.Height)/2
	}
	if c.initialized && request == c.mode && target == from {
		return c.mode, nil
	}
	if err := c.style.apply(w, request != panel); err != nil {
		return c.mode, err
	}
	c.initialized = true
	if request == panel {
		w.SetResizable(true)
		w.SetMinSize(min(360, work.Width), min(510, work.Height))
	} else {
		w.SetMinSize(1, 1)
		w.SetResizable(false)
	}
	w.SetBounds(target)
	if request == panel {
		c.opened = w.Bounds()
		w.Focus()
	}
	c.mode = request
	return request, nil
}
