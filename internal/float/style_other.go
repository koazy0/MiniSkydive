//go:build !windows

package float

type compactStyle struct{}

func (*compactStyle) apply(Window, bool) error { return nil }
