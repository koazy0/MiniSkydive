//go:build windows

package float

import "testing"

func TestDecorationRoundTrip(t *testing.T) {
	var s compactStyle
	const visible = 0x10000000
	const disabled = 0x08000000
	start := uint32(visible|decorations) &^ 0x40000
	small := s.value(start, true)
	if small != visible|popup {
		t.Fatalf("compact style %08x", small)
	}
	s.active = true
	if again := s.value(small, true); again != small {
		t.Fatal(again)
	}
	if restored := s.value(small|disabled, false); restored != start|disabled {
		t.Fatalf("panel style %08x", restored)
	}
}
