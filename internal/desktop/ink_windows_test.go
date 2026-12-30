//go:build windows

package desktop

import (
	"image"
	"miniskydive-go/agent"
	"runtime"
	"testing"
)

func TestOffscreenInk(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, line := range []string{"pen 10 20 90 120", "marker 10 100 125 10", "ellipse 130 140 70 40 25 color=sky", "caption \"Test\"", "label 50 42 \"OK\" bg=off"} {
		a, e := agent.Parse(line)
		if e != nil {
			t.Fatal(e)
		}
		r := inkBounds(image.Rect(-320, 0, 600, 480), a)
		e = renderInk(r, a, func(_ uintptr, p []byte) error {
			count := 0
			for i := 3; i < len(p); i += 4 {
				if p[i] == 0 {
					continue
				}
				count++
				if a.Op == "marker" && p[i] != 106 {
					t.Error("marker not translucent")
				}
			}
			if count == 0 || count == len(p)/4 {
				t.Fatal(line, count)
			}
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
	}
}
