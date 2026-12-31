//go:build windows

package desktop

import (
	"context"
	"errors"
	"image"
	"os"
	"time"
	"unicode/utf16"
	"unsafe"

	"miniskydive-go/agent"
)

var (
	sendInput      = user.NewProc("SendInput")
	asyncKey       = user.NewProc("GetAsyncKeyState")
	pointWindow    = user.NewProc("WindowFromPoint")
	cursorPosition = user.NewProc("GetCursorPos")
	ancestor       = user.NewProc("GetAncestor")
	processID      = user.NewProc("GetWindowThreadProcessId")
	foreground     = user.NewProc("GetForegroundWindow")
	focusWindow    = user.NewProc("SetForegroundWindow")
	threadInfo     = user.NewProc("GetGUIThreadInfo")
)

// INPUT has a pointer-aligned union. MOUSEINPUT is its largest member.
type mouseInput struct {
	X, Y              int32
	Data, Flags, Time uint32
	Extra             uintptr
}

type inputRecord struct {
	Kind    uint32
	Payload mouseInput
}

type keyInput struct {
	Key, Scan   uint16
	Flags, Time uint32
	Extra       uintptr
}

func mouse(x, y int32, flags uint32, data int) inputRecord {
	return inputRecord{Payload: mouseInput{X: x, Y: y, Flags: flags, Data: uint32(data)}}
}

func key(vk, unit uint16, flags uint32) inputRecord {
	r := inputRecord{Kind: 1}
	*(*keyInput)(unsafe.Pointer(&r.Payload)) = keyInput{Key: vk, Scan: unit, Flags: flags}
	return r
}

func dispatchInput(records ...inputRecord) error {
	if len(records) == 0 {
		return agent.ErrSyntax
	}
	count, _, _ := sendInput.Call(uintptr(len(records)), uintptr(unsafe.Pointer(&records[0])), unsafe.Sizeof(records[0]))
	if int(count) != len(records) {
		return errors.New("Windows 未接受全部操作，已停止。请检查前台窗口与权限")
	}
	return nil
}

func abs(v, start, length int) int32 {
	return int32(max(0, min(65535, ((v-start)*65535+(length-1)/2)/max(1, length-1))))
}

func position(pt agent.Point, b image.Rectangle) inputRecord {
	return mouse(abs(pt.X, b.Min.X, b.Dx()), abs(pt.Y, b.Min.Y, b.Dy()), 0x8000|0x4000|0x0001, 0)
}

func held(k uintptr) bool      { v, _, _ := asyncKey.Call(k); return v&0x8000 != 0 }
func (n *native) escape() bool { return held(0x1b) }
func owner(hwnd uintptr) uint32 {
	var pid uint32
	processID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid
}

func rootAt(p agent.Point) uintptr {
	// Windows x64 passes POINT by value in a single register.
	packed := uint64(uint32(p.X)) | uint64(uint32(p.Y))<<32
	hwnd, _, _ := pointWindow.Call(uintptr(packed))
	top, _, _ := ancestor.Call(hwnd, 2)
	return top
}

func (n *native) guard(ctx context.Context, b image.Rectangle) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if n.escape() {
		return context.Canceled
	}
	if screenBounds() != b {
		return agent.ErrStale
	}
	for _, vk := range []uintptr{0x10, 0x11, 0x12, 0x5b, 0x5c} {
		if held(vk) {
			return errors.New("检测到用户按住修饰键，已暂停输入")
		}
	}
	return nil
}

func (n *native) dispatch(ctx context.Context, b image.Rectangle, a agent.Action) error {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		return errors.New("需要 64 位 Windows")
	}
	if err := n.idle(ctx, b); err != nil {
		return err
	}
	if n.refocus && (a.Op != "click" || a.Point == nil) {
		return agent.ErrInputFocus
	}
	if a.Op == "open_app" || a.Op == "open_url" {
		n.selected = 0
		n.focus = 0
		n.pid = 0
		return n.launch(ctx, a)
	}
	if a.Point == nil {
		return n.keyboard(ctx, b, a)
	}
	p := *a.Point
	handle := rootAt(p)
	pid := owner(handle)
	if handle == 0 || pid == 0 || pid == uint32(os.Getpid()) || handle == n.handle {
		return agent.ErrDenied
	}
	if n.refocus {
		active, _, _ := foreground.Call()
		if err := n.checkRecovery(handle, pid, active); err != nil {
			return err
		}
	}
	return n.pointer(ctx, b, a, handle, pid)
}

func (n *native) idle(ctx context.Context, b image.Rectangle) error {
	if err := n.guard(ctx, b); err != nil {
		return err
	}
	if held(1) || held(2) || held(4) || held(5) || held(6) {
		return errors.New("检测到鼠标按键被占用，本次输入已停止")
	}
	return nil
}

// GUITHREADINFO reports the native focus HWND without attaching input queues
// or reading the field contents. Retain only the user's selected native control.
type guiThreadInfo struct {
	size, flags                                        uint32
	active, focus, capture, menuOwner, moveSize, caret uintptr
	caretRect                                          [4]int32
}

func focusedChild(top uintptr) uintptr {
	var info guiThreadInfo
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, _ := threadInfo.Call(0, uintptr(unsafe.Pointer(&info)))
	if ok == 0 || info.focus == 0 || info.active != top {
		return 0
	}
	root, _, _ := ancestor.Call(info.focus, 2)
	if root != top {
		return 0
	}
	return info.focus
}

var errSwitchedWindow = errors.New("你切到了另一个窗口，已停止输入。")

func (n *native) checkRecovery(top uintptr, pid uint32, active uintptr) error {
	if n.selected != 0 && (top != n.selected || pid != n.pid) {
		return errSwitchedWindow
	}
	if active != top && active != n.handle {
		return errSwitchedWindow
	}
	return nil
}

// The first nonzero HWND can still be the old control while Windows
// processes the click. Bind only after consecutive matching samples.
// With a previous binding, wait exclusively for that exact child.
func awaitFocus(ctx context.Context, expected uintptr, interval time.Duration, read func() (uintptr, error)) (uintptr, error) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var last uintptr
	streak := 0
	for range 20 {
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-ticker.C:
		}
		h, err := read()
		if err != nil {
			return 0, err
		}
		if h == 0 || (expected != 0 && h != expected) {
			last, streak = 0, 0
			continue
		}
		if last != h {
			last, streak = h, 0
		}
		streak++
		if streak == 3 {
			return h, ctx.Err()
		}
	}
	return 0, agent.ErrInputFocus
}

// Check the expected top-level window immediately before and after moving.
func (n *native) pointer(ctx context.Context, b image.Rectangle, a agent.Action, handle uintptr, pid uint32) error {
	if err := n.idle(ctx, b); err != nil {
		return err
	}
	if a.Point == nil || handle == 0 || pid == 0 || handle == n.handle || rootAt(*a.Point) != handle || owner(handle) != pid {
		return agent.ErrStale
	}
	p := *a.Point
	if err := dispatchInput(position(p, b)); err != nil {
		return err
	}
	if err := n.idle(ctx, b); err != nil {
		return err
	}
	var cursor struct{ X, Y int32 }
	ok, _, _ := cursorPosition.Call(uintptr(unsafe.Pointer(&cursor)))
	actual := agent.Point{X: int(cursor.X), Y: int(cursor.Y)}
	if ok == 0 || !nearPoint(actual, p) || rootAt(actual) != handle || owner(handle) != pid {
		return agent.ErrStale
	}
	switch a.Op {
	case "move":
		return nil
	case "scroll":
		if a.Delta == nil {
			return agent.ErrSyntax
		}
		var wheel []inputRecord
		if a.Delta.X != 0 {
			wheel = append(wheel, mouse(0, 0, 0x1000, a.Delta.X))
		}
		if a.Delta.Y != 0 {
			wheel = append(wheel, mouse(0, 0, 0x0800, -a.Delta.Y))
		}
		return dispatchInput(wheel...)
	case "click", "right_click", "double_click", "middle_click":
		if n.refocus {
			active, _, _ := foreground.Call()
			if err := n.checkRecovery(handle, pid, active); err != nil {
				return err
			}
		}
		down, up := uint32(2), uint32(4)
		if a.Op == "middle_click" {
			down, up = 32, 64
		}
		if a.Op == "right_click" {
			down, up = 8, 16
		}
		events := []inputRecord{mouse(0, 0, down, 0), mouse(0, 0, up, 0)}
		if a.Op == "double_click" {
			events = append(events, events...)
		}
		if err := dispatchInput(events...); err != nil {
			_ = dispatchInput(mouse(0, 0, up, 0))
			return err
		}
		if a.Op != "right_click" && a.Op != "middle_click" {
			n.selected = handle
			n.pid = pid
			n.refocus = false
			// A completed click can also open a new window or have no focus
			// at all. Do not report the click as failed or send it twice.
			n.focus, _ = awaitFocus(ctx, 0, 25*time.Millisecond, func() (uintptr, error) {
				if owner(handle) != pid {
					return 0, errSwitchedWindow
				}
				return focusedChild(handle), nil
			})
			return ctx.Err()
		}
		return nil
	case "drag", "stroke":
		if a.End == nil {
			return agent.ErrSyntax
		}
		if err := dispatchInput(mouse(0, 0, 2, 0)); err != nil {
			return err
		}
		return n.drag(ctx, b, p, *a.End, a.Path, handle, pid)
	}
	return agent.ErrSyntax
}

func nearPoint(a, b agent.Point) bool {
	return a.X >= b.X-2 && a.X <= b.X+2 && a.Y >= b.Y-2 && a.Y <= b.Y+2
}

func (n *native) drag(ctx context.Context, b image.Rectangle, start, end agent.Point, path []agent.Point, handle uintptr, pid uint32) (err error) {
	defer func() {
		if e := dispatchInput(mouse(0, 0, 4, 0)); err == nil {
			err = e
		}
	}()
	count := 16
	if len(path) > 1 {
		count = len(path) - 1
	}
	for i := 1; i <= count; i++ {
		if e := n.guard(ctx, b); e != nil {
			return e
		}
		current := agent.Point{X: start.X + (end.X-start.X)*i/16, Y: start.Y + (end.Y-start.Y)*i/16}
		if len(path) > 1 {
			current = path[i]
			if rootAt(current) != handle || owner(handle) != pid {
				return agent.ErrStale
			}
		}
		if rootAt(current) == n.handle {
			return agent.ErrDenied
		}
		if e := dispatchInput(position(current, b)); e != nil {
			return e
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(9 * time.Millisecond):
		}
	}
	return nil
}

func keySequence(a agent.Action) ([]inputRecord, error) {
	var records []inputRecord
	if a.Op == "type" {
		if a.Target != 0 || a.Value == "" {
			return nil, agent.ErrSyntax
		}
		for _, unit := range utf16.Encode([]rune(a.Value)) {
			records = append(records, key(0, unit, 4), key(0, unit, 6))
		}
		return records, nil
	}
	if a.Op != "press" && a.Op != "hotkey" {
		return nil, agent.ErrDenied
	}
	var mod uint16
	vk := map[string]uint16{"enter": 13, "tab": 9, "backspace": 8, "space": 32, "left": 37, "up": 38, "right": 39, "down": 40, "home": 36, "end": 35, "pageup": 33, "pagedown": 34}[a.Value]
	switch a.Value {
	case "ctrl+a":
		mod = 17
		vk = 65
	case "shift+tab":
		mod = 16
		vk = 9
	}
	if vk == 0 {
		return nil, agent.ErrDenied
	}
	if mod != 0 {
		records = append(records, key(mod, 0, 0))
	}
	ext := uint32(0)
	if vk >= 33 && vk <= 40 {
		ext = 1
	}
	records = append(records, key(vk, 0, ext), key(vk, 0, ext|2))
	if mod != 0 {
		records = append(records, key(mod, 0, 2))
	}
	return records, nil
}

func (n *native) keyboard(ctx context.Context, b image.Rectangle, a agent.Action) error {
	records, err := keySequence(a)
	if err != nil {
		return err
	}
	if n.selected == 0 {
		n.refocus = true
		return agent.ErrInputFocus
	}
	if n.pid == 0 || n.pid != owner(n.selected) {
		return errSwitchedWindow
	}
	current, _, _ := foreground.Call()
	if current != n.selected {
		if current != n.handle {
			return errSwitchedWindow
		}
		focusWindow.Call(n.selected)
	}
	check := func() (uintptr, error) {
		if err := n.idle(ctx, b); err != nil {
			return 0, err
		}
		top, _, _ := foreground.Call()
		if owner(n.selected) != n.pid || (top != n.selected && top != n.handle && top != 0) {
			return 0, errSwitchedWindow
		}
		if top != n.selected {
			return 0, nil
		}
		return focusedChild(top), nil
	}
	// Activation is asynchronous. Never adopt a different field during
	// restoration and never call SendInput again after a partial dispatch.
	if n.focus != 0 {
		_, err = awaitFocus(ctx, n.focus, 15*time.Millisecond, check)
		if err != nil && !errors.Is(err, agent.ErrInputFocus) {
			return err
		}
		if err == nil {
			h, err := check()
			if err != nil {
				return err
			}
			if h == n.focus {
				return dispatchInput(records...)
			}
		}
	}
	n.focus = 0
	n.refocus = true
	return agent.ErrInputFocus
}
