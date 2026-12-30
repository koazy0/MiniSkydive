package assistant

import (
	"context"
	"errors"
	"testing"
	"time"

	"miniskydive-go/agent"
	"miniskydive-go/internal/browser"
)

func TestNoModelOrTab(t *testing.T) {
	t.Setenv("MINISKYDIVE_BASE_URL", "")
	s := New(func(Update) {})
	for _, text := range []string{"打开网页", "查看页面概况"} {
		reply, err := s.Ask(t.Context(), "session", text, 0, browser.Tab{})
		if err != nil || reply.Message == "" || reply.Summary != nil {
			t.Fatal(reply, err)
		}
	}
}

func TestApprovalAndStop(t *testing.T) {
	updates := make(chan Update, 1)
	s := New(func(u Update) { updates <- u })
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	r := &request{id: "now", cancel: cancel}
	s.active = r
	result := make(chan error, 1)
	go func() { result <- s.confirm(ctx, r, "first") }()
	first := <-updates
	if s.Answer("old", first.Ticket, true) || !s.Answer("now", first.Ticket, false) || s.Answer("now", first.Ticket, true) {
		t.Fatal("invalid token lifetime")
	}
	if !errors.Is(<-result, agent.ErrDenied) {
		t.Fatal("denial ignored")
	}
	go func() { result <- s.confirm(ctx, r, "second") }()
	<-updates
	if s.Answer("now", first.Ticket, true) {
		t.Fatal("stale approval consumed")
	}
	s.Stop("old")
	if ctx.Err() != nil {
		t.Fatal("wrong run stopped")
	}
	s.Stop("now")
	if !errors.Is(<-result, context.Canceled) {
		t.Fatal("pending request not interrupted")
	}
}
