//go:build windows

package desktop

import (
	"testing"
	"unsafe"

	"miniskydive-go/agent"
)

// Pure packet checks. There is deliberately no call to dispatchInput.
func TestInputPacketLayout(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) == 8 && (unsafe.Sizeof(guiThreadInfo{}) != 72 || unsafe.Sizeof(inputRecord{}) != 40 || unsafe.Offsetof(inputRecord{}.Payload) != 8 || unsafe.Sizeof(bitmapInfo{}) != 40) {
		t.Fatal("Win64 ABI mismatch")
	}
	if abs(-1920, -1920, 3840) != 0 || abs(1919, -1920, 3840) != 65535 {
		t.Fatal("absolute map")
	}
	events, e := keySequence(agent.Action{Op: "type", Value: "汉🙂"})
	if e != nil || len(events) != 6 {
		t.Fatal(e, len(events))
	}
	if _, e = keySequence(agent.Action{Op: "hotkey", Value: "alt+f4"}); e == nil {
		t.Fatal("unlisted key")
	}
	if _, e = keySequence(agent.Action{Op: "press", Value: "escape"}); e == nil {
		t.Fatal("escape is reserved")
	}
}

func TestPointerDrift(t *testing.T) {
	want := agent.Point{X: -500, Y: 24}
	if !nearPoint(want, agent.Point{X: -498, Y: 23}) || nearPoint(want, agent.Point{X: -497, Y: 24}) {
		t.Fatal("pointer drift check")
	}
}
