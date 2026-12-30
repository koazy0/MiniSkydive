package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type approvedTool struct{}

func (approvedTool) RunApproved(ctx context.Context, v string) (ToolResult, error) {
	if v != "show-status" {
		return ToolResult{}, ErrDenied
	}
	return ToolResult{Stdout: "healthy"}, nil
}
func TestSlowToolNeedsExplicitHost(t *testing.T) {
	f := &fake{}
	f.stream = func(ctx context.Context, in State, y func(string) error) error { return y("escalate") }
	f.review = func(in State) Decision {
		if strings.Contains(in.Current.Query, "[BASH TOOL RESULT]") {
			if len(in.Current.Images) != 0 || !strings.Contains(in.Current.Query, "healthy") {
				t.Fatal(in.Current.Query)
			}
			return Decision{Complete: true, Plan: "say \"ok\""}
		}
		return Decision{Continue: true, Plan: "run_bash show-status"}
	}
	if _, err := Run(t.Context(), "status", f, f, Hooks{}); !errors.Is(err, ErrDenied) {
		t.Fatal(err)
	}
	if answer, err := Run(t.Context(), "status", f, f, Hooks{Tool: approvedTool{}}); err != nil || answer != "ok" {
		t.Fatal(err, answer)
	}
}

type prefillModel struct {
	*fake
	started, stopped chan struct{}
}

func (m *prefillModel) Prefill(ctx context.Context, state State) error {
	if len(state.Prefix) == 0 || state.Current.Query != "[PREFILL]" {
		return errors.New("unexpected prefix")
	}
	close(m.started)
	<-ctx.Done()
	close(m.stopped)
	return ctx.Err()
}
func TestRolloverPrefillCancelled(t *testing.T) {
	s := NewSession(Config{InputTokens: 12000})
	for range 12 {
		s.mem.append(Exchange{Query: strings.Repeat("中", 800), Reply: "ok"})
	}
	m := &prefillModel{&fake{}, make(chan struct{}), make(chan struct{})}
	m.stream = func(ctx context.Context, in State, y func(string) error) error { return y("done") }
	if _, err := s.Submit(t.Context(), "check", Text, m, m, Hooks{}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-m.started:
	case <-time.After(time.Second):
		t.Fatal("prefill never started")
	}
	s.Stop()
	select {
	case <-m.stopped:
	case <-time.After(time.Second):
		t.Fatal("stop did not cancel prefill")
	}
}
