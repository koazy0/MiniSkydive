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

func TestAutomaticRespectsCancellationAndTurn(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	r := &request{id: "auto", automatic: true, cancel: cancel}
	s := &Service{active: r, emit: func(Update) { t.Fatal("prompt in automatic mode") }}
	if err := s.confirm(ctx, r, "share"); err != nil {
		t.Fatal(err)
	}
	if err := s.confirm(ctx, r, "action"); err != nil {
		t.Fatal(err)
	}
	if r.ticket != 0 || r.response != nil || s.Answer(r.id, 0, true) {
		t.Fatal("auto mode created an approval ticket")
	}
	if err := s.confirm(ctx, &request{automatic: true}, "stale"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	s.Stop(r.id)
	if err := s.confirm(ctx, r, "cancelled"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestTrayStopsTaskAndPreservesConversation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	session := agent.NewSession(agent.Config{})
	defer session.Close()
	s := &Service{session: session, pendingVoice: &voiceInput{id: "speech"}, active: &request{id: "task", cancel: cancel}}
	s.StopForTray()
	s.StopForTray()
	if ctx.Err() != context.Canceled || s.pendingVoice != nil || s.session != session || s.closing {
		t.Fatal("hiding must stop input and keep the session available")
	}
}
