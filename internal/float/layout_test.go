package float

import "testing"

func TestSnapAndRestore(t *testing.T) {
	for _, w := range []rect{{X: 0, Y: 0, Width: 1920, Height: 1040}, {X: -1600, Y: -240, Width: 1600, Height: 860}, {X: 70, Y: 25, Width: 370, Height: 530}} {
		mid := rect{X: w.X + w.Width/2 - 32, Y: w.Y + w.Height/2 - 32, Width: 64, Height: 64}
		if nearRight(mid, w) || place(ball, mid, w) != mid {
			t.Fatal("center orb should stay put", mid)
		}
		r := mid
		r.X = w.X + w.Width - 64 - 25
		if nearRight(r, w) {
			t.Fatal("too early")
		}
		r.X++
		if !nearRight(r, w) {
			t.Fatal("did not snap")
		}
		tab := place(edge, r, w)
		if tab.X+tab.Width != w.X+w.Width || tab.Width != 14 || tab.Height != 72 {
			t.Fatal(tab)
		}
		expanded := place(ball, tab, w)
		if expanded.Width != 64 || expanded.X+64 != w.X+w.Width {
			t.Fatal(expanded)
		}
		dialog := place(panel, tab, w)
		if fit(dialog, w) != dialog {
			t.Fatal("off screen", dialog)
		}
		mid.Y = w.Y - 100
		if place(ball, mid, w).Y != w.Y {
			t.Fatal("top not clamped")
		}
	}
}
