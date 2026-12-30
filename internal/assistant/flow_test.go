package assistant

import (
	"context"
	"errors"
	"testing"
	"time"

	"miniskydive-go/internal/browser"
)

func TestOfflineTaskCanBeInterrupted(t *testing.T) {
	t.Setenv("MINISKYDIVE_BASE_URL", "")
	steps := make(chan Update, 12)
	s := New(func(u Update) { steps <- u })
	ctx, cancel := context.WithTimeout(t.Context(), time.Second*4)
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := s.Ask(ctx, "one", "演示", 0, browser.Tab{}); result <- err }()
	select {
	case u := <-steps:
		if u.ID != "one" {
			t.Fatal(u)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := s.Ask(ctx, "two", "演示", 0, browser.Tab{}); err == nil {
		t.Fatal("actions could overlap")
	}
	s.Stop("one")
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := s.Ask(ctx, "two", "查看页面概况", 0, browser.Tab{}); err != nil {
		t.Fatal(err)
	}
}
