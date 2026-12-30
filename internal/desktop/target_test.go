package desktop

import (
	"context"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"miniskydive-go/agent"
)

type fakeDriver struct {
	actions []agent.Action
	escaped atomic.Bool
}

func (f *fakeDriver) grab(ctx context.Context) (monitor, error) {
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	return monitor{image.Rect(-1920, -1080, 1920, 1080), image.Rect(-60, -60, 60, 60), img}, nil
}

func (f *fakeDriver) dispatch(_ context.Context, _ image.Rectangle, a agent.Action) error {
	f.actions = append(f.actions, a)
	return nil
}

func (f *fakeDriver) escape() bool { return f.escaped.Load() }

func TestNativePolicyUsesOnlyFakeDriver(t *testing.T) {
	mock := &fakeDriver{}
	target := Target{backend: mock}
	ctx := t.Context()
	frame, err := target.Observe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := target.last.pixels.RGBAAt(320, 180); got != (color.RGBA{41, 48, 68, 255}) {
		t.Fatal("helper not masked", got)
	}
	if _, ok, e := target.Sample(ctx); e != nil || ok {
		t.Fatal("static frame encoded", e)
	}
	if f, e := target.Observe(ctx); e != nil || len(f.JPEG) == 0 {
		t.Fatal("forced capture missing", e)
	}
	click := agent.Action{Op: "click", Point: &agent.Point{X: 80, Y: 100}}
	if !errors.Is(target.Execute(ctx, frame, click), agent.ErrDenied) {
		t.Fatal("read-only execution")
	}
	target.drive = true
	if err := target.Execute(ctx, frame, agent.Action{Op: "click", Point: &agent.Point{X: 320, Y: 180}}); err == nil {
		t.Fatal("assistant could click itself")
	}
	if err := target.Execute(ctx, frame, click); err != nil {
		t.Fatal(err)
	}
	if len(mock.actions) != 1 || *mock.actions[0].Point != (agent.Point{X: -1437, Y: -477}) || click.Point.X != 80 {
		t.Fatal(mock.actions)
	}
	if !strings.HasPrefix(Preview(frame, click), "data:image/jpeg;base64,") {
		t.Fatal("preview")
	}
	frame.Revision = "old monitor"
	if !errors.Is(target.Execute(ctx, frame, click), agent.ErrStale) {
		t.Fatal("stale display")
	}
}

func TestEscapeStopsTaskViaFakeDriver(t *testing.T) {
	mock := &fakeDriver{}
	target := Target{backend: mock}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	stop := target.WatchEscape(ctx, cancel)
	defer stop()
	mock.escaped.Store(true)
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("escape missed")
	}
}
func TestLaunchRequiresDriveAndSupportedTarget(t *testing.T) {
	drv := &fakeDriver{}
	dst := Target{backend: drv}
	f, err := dst.Observe(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	app := agent.Action{Op: "open_app", Value: "Notepad"}
	if !errors.Is(dst.Execute(t.Context(), f, app), agent.ErrDenied) {
		t.Fatal("read only")
	}
	dst.drive = true
	f, err = dst.Observe(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []agent.Action{{Op: "open_app", Value: "Terminal"}, {Op: "open_url", Value: "file:///C:/test"}, {Op: "open_app", Value: "notepad.exe /a"}} {
		if dst.Execute(t.Context(), f, a) == nil {
			t.Fatal("unexpected command")
		}
	}
	for _, a := range []agent.Action{app, {Op: "open_url", Value: "https://example.invalid/a"}} {
		if e := dst.Execute(t.Context(), f, a); e != nil {
			t.Fatal(e)
		}
	}
	if len(drv.actions) != 2 {
		t.Fatal(drv.actions)
	}
}
func TestWindowsAliasPolicy(t *testing.T) {
	for _, name := range []string{"edge", "文件管理器", "Chrome", "Firefox", "VS Code", "画板", "微信", "飞书", "设置", "计算器", "记事本"} {
		a, e := agent.Parse("open_app \"" + name + "\"")
		if e != nil || a.Validate(agent.Frame{Origin: Origin, AllowLaunch: true}) != nil || a.Validate(agent.Frame{Origin: Origin}) == nil {
			t.Fatal(name, e)
		}
	}
}
