//go:build windows

package settings

import "golang.org/x/sys/windows"

var asyncState = windows.NewLazySystemDLL("user32.dll").NewProc("GetAsyncKeyState")

func pressed(k uint32) bool {
	v, _, _ := asyncState.Call(uintptr(k))
	return v&0x8000 != 0
}

// Sample only the chosen key and conflicting modifiers during a hold. The
// system retains normal key behaviour, including Alt+Tab and AltGr.
func held(key uint32) (bool, bool) {
	if key == 0 || !pressed(key) {
		return false, false
	}
	chord := pressed(0x1b) || pressed(0x09) || pressed(0x10) || pressed(0x5b) || pressed(0x5c) ||
		key != 0xa3 && pressed(0x11) || key != 0xa5 && pressed(0x12)
	return true, chord
}
