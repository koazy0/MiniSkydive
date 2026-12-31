//go:build !windows

package settings

func held(uint32) (bool, bool) { return false, false }
