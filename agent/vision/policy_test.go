package vision

import (
	"image"
	"testing"
	"time"
)

func TestCadences(t *testing.T) {
	for _, tc := range []struct {
		p     Profile
		state Phase
		ms    int
	}{{Desktop, Active, 120}, {Desktop, Idle, 600}, {Desktop, Thinking, 220}, {WindowsLive, Active, 240}, {Arena, Active, 85}, {Omni, Active, 1000}, {Desktop, Paused, 0}} {
		if got := Schedule(tc.p, tc.state); got.Interval != time.Duration(tc.ms)*time.Millisecond {
			t.Fatal(tc, got)
		}
	}
}

func TestMaskAccumulationHeartbeatAndMonitor(t *testing.T) {
	var e Emission
	var g Grid
	base := time.Unix(1000, 0)
	check := func(ms int, key string, force, want bool) {
		t.Helper()
		emit, r := e.Check(base.Add(time.Duration(ms)*time.Millisecond), key, g, Windows, force)
		if emit != want {
			t.Fatal(ms, r)
		}
	}
	check(0, "a", false, true)
	g[35*64] = 255
	g[30*64+30] = 255
	check(240, "a", false, false)
	check(1999, "a", false, false)
	check(2000, "a", false, true)
	for i := range 8 {
		g[i] = 14
	}
	check(2240, "a", false, false)
	for i := 8; i < 12; i++ {
		g[i] = 14
	}
	check(2480, "a", false, true)
	check(2500, "b", false, true)
	check(2510, "b", true, true)
}

func TestChangedTileRatio(t *testing.T) {
	var a, b Grid
	b[0] = 255
	b[Cols+3] = 15
	b[Cols+4] = 14
	b[30*Cols+30] = 255
	got := Compare(&a, &b, Companion, 640, 360)
	if got.Ratio != 1.0/(35*64) || got.Rect != image.Rect(30, 10, 40, 20) {
		t.Fatal(got)
	}
	if Compare(&a, &b, Whole, 640, 360).Ratio != 3.0/(36*64) {
		t.Fatal("web view must not mask desktop")
	}
	if Compare(&a, &b, Windows, 640, 360).Ratio != 3.0/(33*64-6*39) {
		t.Fatal("Windows mask")
	}
}

func TestWakeBackoffReset(t *testing.T) {
	g := Gate{}
	now := time.Unix(10, 0)
	tick := func(ms int, ratio float64, busy bool, want Decision) {
		t.Helper()
		if got := g.Next(now.Add(time.Duration(ms)*time.Millisecond), ratio, busy); got != want {
			t.Fatal(ms, got, want)
		}
	}
	g.LastAction = now
	tick(799, .5, false, Skip)
	tick(800, .03, true, Skip)
	tick(800, .029, false, Skip)
	tick(800, .03, false, Probe)
	g.Result(true)
	tick(1399, .8, false, Skip)
	tick(1400, .1, false, Probe)
	g.Result(true)
	tick(2000, .1, false, Probe)
	g.Result(true)
	tick(7999, .9, false, Skip)
	tick(8000, .149, false, Skip)
	for _, ms := range []int{8000, 14000, 20000} {
		tick(ms, .15, false, Probe)
		g.Result(true)
	}
	tick(20001, .17, false, Skip)
	tick(20002, .18, false, Archive)
	tick(25001, .9, false, Skip)
	tick(25002, .9, false, Archive)
	g.Wake()
	tick(25003, .03, false, Probe)
}

func TestBurstEndpoints(t *testing.T) {
	for n := 1; n <= 24; n++ {
		indices := Picks(n, 5)
		if len(indices) != min(5, n) || indices[0] != 0 || indices[len(indices)-1] != n-1 {
			t.Fatal(indices)
		}
		for i := 1; i < len(indices); i++ {
			if indices[i] <= indices[i-1] {
				t.Fatal(indices)
			}
		}
	}
}

func BenchmarkFrameGrid1280x720(b *testing.B) {
	src := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	b.ReportAllocs()
	for b.Loop() {
		Sample(src)
	}
}

func BenchmarkGate(b *testing.B) {
	g := Gate{}
	now := time.Now()
	for b.Loop() {
		g.Next(now, .02, false)
	}
}
