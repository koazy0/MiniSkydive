package float

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// No native windows, screenshots or pointer input are needed.
type mockWindow struct {
	box       rect
	work      rect
	resizable bool
	focused   bool
}

func (w *mockWindow) Bounds() rect     { return w.box }
func (w *mockWindow) SetBounds(b rect) { w.box = b }
func (w *mockWindow) GetScreen() (*application.Screen, error) {
	return &application.Screen{WorkArea: w.work}, nil
}

func (w *mockWindow) Focus()                                 { w.focused = true }
func (w *mockWindow) SetResizable(b bool) application.Window { w.resizable = b; return nil }
func (w *mockWindow) SetMinSize(x, y int) application.Window { return nil }

func TestWindowSequence(t *testing.T) {
	start := rect{X: 625, Y: 333, Width: 64, Height: 64}
	w := &mockWindow{box: start, work: rect{X: 40, Y: 20, Width: 1600, Height: 980}}
	c := New(func() Window { return w })
	expect := func(action, want string) {
		t.Helper()
		got, err := c.Change(action)
		if err != nil || got != want || w.resizable != (got == panel) || w.box != fit(w.box, w.work) {
			t.Fatalf("%s gives %s: %v, %+v", action, got, err, w)
		}
	}
	expect("settle", ball)
	expect(panel, panel)
	if !w.focused {
		t.Fatal("panel should receive focus")
	}
	expect(ball, ball)
	if w.box != start {
		t.Fatalf("anchor not restored: %+v", w.box)
	}
	w.box.X = 1560
	expect("settle", edge)
	if w.box.Width != 14 || w.box.X != 1626 {
		t.Fatal(w.box)
	}
	expect(ball, ball)
	expect("settle", edge)
	expect(panel, panel)
	expect("settle", panel)
	expect(ball, ball)
	expect("settle", edge)
	expect(ball, ball)
	w.box = start
	expect("settle", ball)
	if w.box != start {
		t.Fatal("should allow undocking")
	}
	if _, err := c.Change("nonsense"); err == nil {
		t.Fatal("unrecognized mode")
	}
}

type minimisableWindow struct {
	*mockWindow
	minimised bool
}

func (w *minimisableWindow) IsMinimised() bool { return w.minimised }

func TestExplicitDockAndMinimise(t *testing.T) {
	w := &minimisableWindow{mockWindow: &mockWindow{box: rect{X: -1152, Y: 420, Width: 64, Height: 64}, work: rect{X: -1600, Y: 40, Width: 1600, Height: 920}}}
	c := New(func() Window { return w })
	if m, e := c.Change("dock"); e != nil || m != edge || w.box.X != -14 || w.box.Width != 14 {
		t.Fatal(m, e, w.box)
	}
	if m, e := c.Change("center"); e != nil || m != ball || w.box.X != -832 || w.box.Y != 468 {
		t.Fatal(m, e, w.box)
	}
	if _, e := c.Change(panel); e != nil {
		t.Fatal(e)
	}
	saved := w.box
	w.minimised = true
	if m, e := c.Change(ball); e != nil || m != panel || w.box != saved {
		t.Fatal("altered hidden bounds")
	}
	w.minimised = false
	if m, e := c.Change(ball); e != nil || m != ball || w.box.X != -832 {
		t.Fatal("lost anchor")
	}
}
