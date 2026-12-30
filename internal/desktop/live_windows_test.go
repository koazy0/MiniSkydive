//go:build windows && amd64 && wininput

package desktop

import (
	"context"
	"errors"
	"image"
	"os"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"miniskydive-go/agent"
)

// This explicit integration test creates a real EDIT control belonging only
// to the test process. No external handles, screen capture, model, remote
// commands or input strings can be supplied. Run on an idle desktop.
type fixtureMessage struct {
	window         uintptr
	message        uint32
	wParam, lParam uintptr
	stamp          uint32
	x, y           int32
	extra          uint32
}

type fixturePoint struct{ X, Y int32 }

func TestWin32InputLoop(t *testing.T) {
	if os.Getenv("MINISKYDIVE_TEST_INPUT") != "fixture-only" {
		t.Skip("requires an idle local desktop and explicit opt-in")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ctx, cancel := context.WithTimeout(t.Context(), 18*time.Second)
	defer cancel()
	dpi := user.NewProc("SetThreadDpiAwarenessContext")
	if dpi.Find() == nil {
		old, _, _ := dpi.Call(^uintptr(3))
		if old != 0 {
			defer dpi.Call(old)
		}
	}
	readCursor := func() fixturePoint {
		var p fixturePoint
		if ok, _, _ := cursorPosition.Call(uintptr(unsafe.Pointer(&p))); ok == 0 {
			t.Fatal("cannot read pointer position")
		}
		return p
	}
	// Require a quiet desktop before creating even the disposable receiver.
	var activity = struct{ Size, Tick uint32 }{Size: 8}
	ok, _, _ := user.NewProc("GetLastInputInfo").Call(uintptr(unsafe.Pointer(&activity)))
	now, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetTickCount").Call()
	if ok == 0 || uint32(now)-activity.Tick < 2500 {
		t.Fatal("desktop is not idle; no test input sent")
	}
	for _, vk := range []uintptr{1, 2, 4, 16, 17, 18, 27, 91, 92} {
		if held(vk) {
			if vk < 5 {
				t.Fatal("mouse button held; no test input sent")
			}
			if vk == 27 {
				t.Fatal("escape held; test cancelled")
			}
			t.Fatal("modifier held; no test input sent")
		}
	}
	original := readCursor()
	width, _, _ := metrics.Call(0)
	height, _, _ := metrics.Call(1)
	if width < 640 || height < 400 {
		t.Fatal("no usable desktop")
	}
	x, y := (int(width)-420)/2, (int(height)-96)/2
	text := windows.StringToUTF16Ptr("")
	class := windows.StringToUTF16Ptr("EDIT")
	create := user.NewProc("CreateWindowExW")
	outer := windows.StringToUTF16Ptr("STATIC")
	title := windows.StringToUTF16Ptr("MiniSkydive-Go Input Check")
	hwnd, _, createErr := create.Call(8, uintptr(unsafe.Pointer(outer)), uintptr(unsafe.Pointer(title)), 0x90c00000, uintptr(x-12), uintptr(y-50), 444, 164, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal("create test field", createErr)
	}
	defer user.NewProc("DestroyWindow").Call(hwnd)
	edit, _, editErr := create.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(text)), 0x50800080, 10, 6, 420, 96, hwnd, 0, 0, 0)
	if edit == 0 {
		t.Fatal("create EDIT", editErr)
	}
	pid := uint32(os.Getpid())
	if owner(hwnd) != pid {
		t.Fatal("unexpected owner")
	}
	focusWindow.Call(hwnd)
	user.NewProc("SetFocus").Call(edit)
	user.NewProc("UpdateWindow").Call(hwnd)
	peek := user.NewProc("PeekMessageW")
	translate := user.NewProc("TranslateMessage")
	dispatch := user.NewProc("DispatchMessageW")
	counts := map[uint32]int{}
	var dragged bool
	pump := func(duration time.Duration) {
		until := time.Now().Add(duration)
		for time.Now().Before(until) && ctx.Err() == nil {
			var msg fixtureMessage
			ok, _, _ := peek.Call(uintptr(unsafe.Pointer(&msg)), hwnd, 0, 0, 1)
			if ok == 0 {
				time.Sleep(time.Millisecond)
				continue
			}
			counts[msg.message]++
			if msg.message == 0x200 && msg.wParam&1 != 0 {
				dragged = true
			}
			// Consume context-menu requests in this test so no popup ever opens.
			if msg.message == 0x205 || msg.message == 0x7b {
				continue
			}
			translate.Call(uintptr(unsafe.Pointer(&msg)))
			dispatch.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}
	pump(160 * time.Millisecond)
	for i := 0; i < 130; i++ {
		if held(27) || readCursor() != original || owner(hwnd) != pid {
			t.Fatal("test cancelled during activation")
		}
		active, _, _ := foreground.Call()
		if active == hwnd {
			break
		}
		if i == 0 {
			t.Log("waiting for fixture to become active")
		}
		pump(100 * time.Millisecond)
	}
	user.NewProc("SetFocus").Call(edit)
	pump(80 * time.Millisecond)
	var origin fixturePoint
	if ok, _, _ := user.NewProc("ClientToScreen").Call(edit, uintptr(unsafe.Pointer(&origin))); ok == 0 {
		t.Fatal("missing client area")
	}
	x, y = int(origin.X), int(origin.Y)
	b := screenBounds()
	n := &native{}
	left := agent.Point{X: x + 45, Y: y + 34}
	middle := agent.Point{X: x + 190, Y: y + 40}
	right := agent.Point{X: x + 340, Y: y + 42}
	verify := func() {
		t.Helper()
		active, _, _ := foreground.Call()
		focused, _, _ := user.NewProc("GetFocus").Call()
		if ctx.Err() != nil || active != hwnd || focused != edit || owner(hwnd) != pid || screenBounds() != b || n.escape() {
			t.Fatalf("fixture state foreground=%t focus=%t owner=%t display=%t escape=%t deadline=%v", active == hwnd, focused == edit, owner(hwnd) == pid, screenBounds() == b, n.escape(), ctx.Err())
		}
		for _, point := range []agent.Point{left, middle, right} {
			if rootAt(point) != hwnd {
				t.Fatal("test field obscured")
			}
		}
	}
	verify()
	if err := n.dispatch(ctx, b, agent.Action{Op: "click", Point: &left}); !errors.Is(err, agent.ErrDenied) {
		t.Fatal("production must refuse own windows")
	}
	// Only the test-only receiver invokes the low-level path with its own HWND.
	// Production always rejects clicks into the assistant process.
	var last *agent.Point
	defer func() {
		if last == nil {
			return
		}
		pos := readCursor()
		if !nearPoint(agent.Point{X: int(pos.X), Y: int(pos.Y)}, *last) {
			t.Log("pointer taken over, not moving it")
			return
		}
		if ok, _, _ := user.NewProc("SetCursorPos").Call(uintptr(original.X), uintptr(original.Y)); ok == 0 || readCursor() != original {
			t.Error("cursor restore failed")
		} else {
			t.Log("cursor restored")
		}
	}()
	do := func(a agent.Action) {
		t.Helper()
		verify()
		if last != nil {
			current := readCursor()
			if !nearPoint(agent.Point{X: int(current.X), Y: int(current.Y)}, *last) {
				t.Fatal("pointer taken over")
			}
		} else if readCursor() != original {
			t.Fatal("user moved pointer")
		}
		var err error
		if a.Point != nil {
			if rootAt(*a.Point) != hwnd {
				t.Fatal("outside test field")
			}
			last = a.Point
			err = n.pointer(ctx, b, a, hwnd, pid)
			if a.End != nil {
				last = a.End
			}
		} else {
			err = n.dispatch(ctx, b, a)
		}
		if err != nil {
			t.Fatalf("%s: %v", a.Op, err)
		}
		pump(65 * time.Millisecond)
	}
	pixels := func() *image.RGBA {
		verify()
		img, e := copyPixels(ctx, edit, image.Rect(0, 0, 380, 62))
		if e != nil {
			t.Fatal(e)
		}
		return img
	}
	do(agent.Action{Op: "move", Point: &middle})
	do(agent.Action{Op: "click", Point: &left})
	if counts[0x201] < 1 || counts[0x202] < 1 {
		t.Fatal("missing click")
	}
	before := pixels()
	const sample = "MiniSkydive 输入验证"
	value := func() string {
		var buf [64]uint16
		user.NewProc("GetWindowTextW").Call(edit, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		return windows.UTF16ToString(buf[:])
	}
	do(agent.Action{Op: "type", Value: sample})
	if value() != sample {
		t.Fatal("Unicode round trip failed")
	}
	after := pixels()
	different := 0
	for i := range before.Pix {
		if before.Pix[i] != after.Pix[i] {
			different++
		}
	}
	if different < 120 {
		t.Fatal("no visible text detected")
	}
	t.Log("GDI text change, cursor, click and Unicode passed")
	do(agent.Action{Op: "press", Value: "backspace"})
	if value() != "MiniSkydive 输入验" {
		t.Fatal("backspace failed")
	}
	do(agent.Action{Op: "double_click", Point: &middle})
	if counts[0x203] == 0 {
		t.Fatal("missing double click")
	}
	do(agent.Action{Op: "right_click", Point: &right})
	if counts[0x204] < 1 || counts[0x205] < 1 {
		t.Fatal("missing right click")
	}
	do(agent.Action{Op: "scroll", Point: &middle, Delta: &agent.Point{Y: 120}})
	if counts[0x20a] == 0 {
		t.Fatal("missing wheel")
	}
	dragged = false
	do(agent.Action{Op: "drag", Point: &left, End: &right})
	if !dragged || held(1) {
		t.Fatal("drag or release failed")
	}
	t.Log("key, double click, right click, wheel and drag passed")
	// Change focus without changing the top-level window or the process.
	other, _, _ := create.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(text)), 0x50800080, 10, 103, 420, 23, hwnd, 0, 0, 0)
	if other == 0 {
		t.Fatal("could not create second test field")
	}
	user.NewProc("SetFocus").Call(other)
	pump(30 * time.Millisecond)
	if focusedChild(hwnd) != other || n.focus != edit {
		t.Fatal("fixture focus did not change")
	}
	if err := n.dispatch(ctx, b, agent.Action{Op: "type", Value: "!"}); err == nil {
		t.Fatal("input followed unexpected focus")
	}
	user.NewProc("SetFocus").Call(edit)
	pump(30 * time.Millisecond)
	verify()
	t.Log("same-window focus drift rejected")
	// Refuse an invalidated selection before a second input can be sent.
	n.pid = 0
	if n.dispatch(ctx, b, agent.Action{Op: "type", Value: "!"}) == nil {
		t.Fatal("stale PID allowed")
	}
	verify()
}
