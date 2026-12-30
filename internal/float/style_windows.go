//go:build windows

package float

import (
	"errors"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

var (
	user32       = windows.NewLazySystemDLL("user32.dll")
	getStyle     = user32.NewProc("GetWindowLongW")
	setStyle     = user32.NewProc("SetWindowLongW")
	refreshFrame = user32.NewProc("SetWindowPos")
)

// A non-resizable WS_OVERLAPPEDWINDOW can retain SM_CXMIN even without a
// visible caption. Use WS_POPUP only for compact modes, restoring exactly
// the previous decoration flags for the panel. Never replace live state bits.
const (
	decorations uint32 = 0x00cf0000 // WS_OVERLAPPEDWINDOW
	popup       uint32 = 0x80000000
	styleIndex         = ^uintptr(15) // GWL_STYLE
)

type compactStyle struct {
	active bool
	saved  uint32
}

func (s *compactStyle) value(current uint32, compact bool) uint32 {
	if compact {
		if !s.active {
			s.saved = current & (decorations | popup)
		}
		return current&^decorations | popup
	}
	return current&^(decorations|popup) | s.saved
}

func (s *compactStyle) apply(w Window, compact bool) error {
	win, ok := w.(*application.WebviewWindow)
	if !ok || s.active == compact {
		return nil
	}
	var failure error
	application.InvokeSync(func() {
		handle := uintptr(win.NativeWindow())
		if handle == 0 {
			failure = errors.New("窗口还未就绪")
			return
		}
		cur, _, err := getStyle.Call(handle, styleIndex)
		if cur == 0 {
			failure = err
			return
		}
		desired := s.value(uint32(cur), compact)
		if prev, _, e := setStyle.Call(handle, styleIndex, uintptr(desired)); prev == 0 {
			failure = e
			return
		}
		// Keep z-order, activation, position and dimensions during the style change.
		if ok, _, e := refreshFrame.Call(handle, 0, 0, 0, 0, 0, 0x37); ok == 0 {
			setStyle.Call(handle, styleIndex, cur)
			failure = e
			return
		}
		s.active = compact
	})
	return failure
}
