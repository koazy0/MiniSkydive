package assistant

import (
	"context"
	"errors"
	"testing"
	"time"

	"miniskydive-go/internal/browser"
)

func TestPendingApprovalCanBeInterrupted(t *testing.T) {
	t.Setenv("MINISKYDIVE_BASE_URL", "https://example.invalid/v1")
	t.Setenv("MINISKYDIVE_MODEL", "test")
	t.Setenv("MINISKYDIVE_API_KEY", "")
	t.Setenv("MINISKYDIVE_PROTOCOL", "chat_completions")
	tab := browser.Tab{ID: "local-test", Origin: "https://example.invalid"}
	steps := make(chan Update, 12)
	s := New(func(u Update) { steps <- u })
	ctx, cancel := context.WithTimeout(t.Context(), time.Second*4)
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := s.Ask(ctx, "one", "查看订单", 9222, tab); result <- err }()
	select {
	case u := <-steps:
		if u.ID != "one" || u.Confirm == "" {
			t.Fatal(u)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := s.Ask(ctx, "two", "查看订单", 9222, tab); err == nil {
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
