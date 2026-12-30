package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBurstBreakAndRecallBeforeNextAction(t *testing.T) {
	s := NewSession(Config{Settle: -1})
	f := &fake{}
	var order []string
	f.stream = func(ctx context.Context, st State, y func(string) error) error {
		order = append(order, "F")
		if st.Page.Title != fmt.Sprint(st.Step-1) {
			t.Fatalf("wrong observation %v", st.Page)
		}
		if st.Step > 1 && len(st.Prefix) == 0 {
			t.Fatal("no fast prefix")
		}
		if st.Step <= 2 {
			return y("click 1\n")
		}
		if st.Plan != "new plan" {
			t.Fatal(st.Plan)
		}
		return y("done \"now\"")
	}
	n := 0
	f.review = func(st State) Decision {
		order = append(order, "S")
		n++
		switch n {
		case 1:
			if !strings.Contains(st.Reason, "循环") || len(st.Prefix) != 2 {
				t.Fatal(st.Reason, len(st.Prefix))
			}
			return Decision{Continue: true, Plan: "recall_history turns 1-2"}
		case 2:
			if len(st.Retrieved) != 2 || st.Retrieved[0].Frame.Title != "1" || st.Retrieved[1].Frame.Title != "2" {
				t.Fatal(st.Retrieved)
			}
			return Decision{Continue: true, Plan: "new plan"}
		}
		return Decision{Complete: true, Plan: "say \"finished\""}
	}
	ans, err := s.Submit(t.Context(), "goal", Text, f, f, Hooks{Approve: allow})
	if err != nil || ans != "finished" || strings.Join(order, "") != "FFSSFS" {
		t.Fatal(ans, err, order)
	}
}

func TestTaskReplacementWaitsForOldStream(t *testing.T) {
	s := NewSession(Config{})
	f := &fake{}
	entered, exited := make(chan struct{}), make(chan struct{})
	f.stream = func(ctx context.Context, st State, y func(string) error) error {
		if st.Goal == "old" {
			close(entered)
			<-ctx.Done()
			close(exited)
			return ctx.Err()
		}
		select {
		case <-exited:
		default:
			t.Fatal("overlap")
		}
		return y("done")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := s.Submit(ctx, "old", Text, f, f, Hooks{}); result <- err }()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := s.Submit(ctx, "replacement", Voice, f, f, Hooks{}); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(<-result, context.Canceled) {
		t.Fatal("not interrupted")
	}
}

func TestWatchNoopDoesNotPolluteAndPartialRequiresApproval(t *testing.T) {
	s := NewSession(Config{WatchInterval: time.Millisecond})
	f := &fake{}
	f.review = func(State) Decision { t.Fatal("unexpected reflection"); return Decision{} }
	count := 0
	f.stream = func(ctx context.Context, st State, y func(string) error) error {
		if st.Source == Partial {
			return y("click 1\n")
		}
		if len(st.Prefix) != 0 {
			t.Fatal("silent watch polluted context")
		}
		count++
		if count == 1 {
			f.revision.Add(1)
			return y("noop\n")
		}
		return y("say \"changed\"\n")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	answer, err := s.Submit(ctx, "watch", Watch, f, f, Hooks{Approve: allow})
	if err != nil || answer != "changed" || len(s.mem.pairs) != 1 {
		t.Fatal(answer, err)
	}
	_, err = s.Submit(ctx, "incomplete", Partial, f, f, Hooks{})
	if !errors.Is(err, ErrDenied) || f.clicks.Load() != 0 {
		t.Fatal(err)
	}
}

func TestCancelReleasesPausedApproval(t *testing.T) {
	s := NewSession(Config{})
	f := &fake{}
	f.stream = func(ctx context.Context, st State, y func(string) error) error { return y("click 1\n") }
	ready := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		_, err := s.Submit(t.Context(), "click", Text, f, f, Hooks{Approve: func(context.Context, Frame, Action) error {
			s.Pause(true)
			close(ready)
			return nil
		}})
		result <- err
	}()
	select {
	case <-ready:
	case <-time.After(time.Second):
		t.Fatal("no request")
	}
	s.Stop()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) || f.clicks.Load() != 0 {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("deadlock")
	}
}

func TestWaitWakesOnLiveChange(t *testing.T) {
	f := &fake{}
	var n atomic.Int32
	f.stream = func(ctx context.Context, s State, y func(string) error) error {
		if n.Add(1) == 1 {
			f.revision.Add(1)
			return y("wait 3000\n")
		}
		return y("done")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, err := NewSession(Config{Sample: time.Millisecond * 10}).Submit(ctx, "wait", Text, f, f, Hooks{}); err != nil {
		t.Fatal(err)
	}
}

func TestCommitInterruptedInput(t *testing.T) {
	s := NewSession(Config{})
	f := &fake{}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.stream = func(ctx context.Context, st State, y func(string) error) error {
		if err := y("click 1\n"); err != nil {
			return err
		}
		cancel()
		return ctx.Err()
	}
	_, err := s.Submit(ctx, "test", Text, f, f, Hooks{Approve: allow})
	if !errors.Is(err, context.Canceled) || len(s.mem.pairs) != 2 || !strings.Contains(s.mem.pairs[0].Reply, "click 1") {
		t.Fatal(err, s.mem.pairs)
	}
}

func TestIntervalRecallAndCompaction(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 1, 0, 0, time.UTC)
	items := []Record{}
	for n := 1; n <= 9; n++ {
		items = append(items, Record{ID: n, At: now.Add(-time.Duration(9-n) * time.Minute), Goal: "pdf", Turn: Turn{Round: n}, Frame: Frame{Seq: n + 10}})
	}
	for text, want := range map[string]int{"recall_history turns 1-9": 4, "recall_history seq 12..13": 2, "recall_history last 2m": 3, "recall_history 23:59 00:00": 2, "search_history \"PDF\"": 4, "search_history other": 0} {
		q, ok, e := ParseRecall(text, now)
		if !ok || e != nil || len(Select(items, q)) != want {
			t.Fatal(text, q, e, len(Select(items, q)))
		}
	}
	m := memory{budget: 2048}
	for i := 0; i < 9; i++ {
		m.append(Exchange{Query: strings.Repeat("x", 1000), Reply: fmt.Sprintf("turn-%d", i)})
	}
	prefix := m.prefix()
	if !m.compact(90, 0) || m.used > 1024 || m.summary == "" || len(prefix) != 9 || m.pairs[len(m.pairs)-1].Reply != "turn-8" {
		t.Fatal(m.used, m.summary)
	}
}

func TestSpatialCommands(t *testing.T) {
	f := Frame{Width: 100, Height: 80, JPEG: []byte{1}}
	for _, line := range []string{"click 12 14", "drag 0 0 90 79", "press tab", "scroll 80 30 0 -20", "right_click 0 0", "hotkey ctrl+a", "type \"hi\""} {
		a, err := Parse(line)
		if err != nil || a.Validate(f) != nil || a.String() != line {
			t.Fatal(line, a, err)
		}
	}
	for _, line := range []string{"click 100 20", "drag 1 2 500 40", "press win", "hotkey alt+f4", "run_bash test", "scroll 20 20 9000 8"} {
		a, err := Parse(line)
		if err == nil && a.Validate(f) == nil {
			t.Fatal(line)
		}
	}
}
