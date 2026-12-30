package settings

import (
	"path/filepath"
	"testing"
)

func TestLastPortAcrossRestarts(t *testing.T) {
	file := filepath.Join(t.TempDir(), "用户数据", "settings.db")
	s, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if p, err := s.LastPort(ctx); err != nil || p != 0 {
		t.Fatal(p, err)
	}
	for _, port := range []int{9222, 9333} {
		if err := s.SavePort(ctx, port); err != nil {
			t.Fatal(err)
		}
	}
	for _, port := range []int{-1, 0, 1023, 65536} {
		if s.SavePort(ctx, port) == nil {
			t.Fatal("invalid port", port)
		}
	}
	if err := s.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer s.ServiceShutdown()
	if port, err := s.LastPort(ctx); err != nil || port != 9333 {
		t.Fatal(port, err)
	}
}
