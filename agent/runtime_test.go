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

func TestDecoderBoundaries(t *testing.T) {
	var d Decoder
	var got []Action
	emit := func(a Action) error { got = append(got, a); return nil }
	if err := d.Feed("ty", emit); err != nil || len(got) != 0 {
		t.Fatal(err, got)
	}
	if err := d.Feed("pe 1 \"中文\"\r\nsay \"ok\"\nclick ", emit); err != nil || len(got) != 2 {
		t.Fatal(err, got)
	}
	if err := d.Feed("2", emit); err != nil || len(got) != 2 {
		t.Fatal(err, got)
	}
	if err := d.Finish(emit); err != nil || len(got) != 3 || got[0].Value != "中文" || got[2].Target != 2 {
		t.Fatal(err, got)
	}
	for _, bad := range []string{"click -1", "scroll 5000", "wait 3001", "type 2 unquoted", "open_url foo", "run exec", "type 1 \"a\" click 2", "click 3 garbage", strings.Repeat("x", 4097)} {
		if _, err := Parse(bad); !errors.Is(err, ErrSyntax) {
			t.Fatal(bad)
		}
	}
}

type fake struct {
	stream   func(context.Context, State, func(string) error) error
	review   func(State) Decision
	revision atomic.Int32
	reads    atomic.Int32
	clicks   atomic.Int32
}

func (f *fake) Stream(c context.Context, s State, y func(string) error) error {
	return f.stream(c, s, y)
}

func (f *fake) Review(_ context.Context, s State) (Decision, error) {
	if f.review != nil {
		return f.review(s), nil
	}
	return Decision{Complete: true, Answer: "ok"}, nil
}

func (f *fake) Observe(ctx context.Context) (Frame, error) {
	f.reads.Add(1)
	v := fmt.Sprint(f.revision.Load())
	return Frame{Title: v, Revision: v, Controls: []Control{{1, "button", "Next"}}}, ctx.Err()
}

func (f *fake) Execute(ctx context.Context, _ Frame, _ Action) error {
	f.clicks.Add(1)
	f.revision.Add(1)
	return ctx.Err()
}

func allow(ctx context.Context, f Frame, a Action) error { return ctx.Err() }

func TestExecuteBeforeStreamEndAndReview(t *testing.T) {
	f := &fake{}
	f.stream = func(ctx context.Context, s State, y func(string) error) error {
		if err := y("cli"); err != nil {
			return err
		}
		if f.clicks.Load() != 0 {
			t.Fatal("partial command")
		}
		if err := y("ck 1\n"); err != nil {
			return err
		}
		if f.clicks.Load() != 1 {
			t.Fatal("runtime waited for EOF")
		}
		return y("click 1\n")
	}
	f.review = func(s State) Decision {
		if s.Page.Title != "1" || len(s.History) != 1 || len(s.History[0].Actions) != 1 {
			t.Fatal(s)
		}
		return Decision{Complete: true, Answer: "confirmed"}
	}
	msg, err := Run(t.Context(), "go", f, f, Hooks{Approve: allow})
	if msg != "confirmed" || err != nil || f.clicks.Load() != 1 {
		t.Fatal(msg, err)
	}
}

func TestPageChangesDuringApproval(t *testing.T) {
	f := &fake{}
	f.stream = func(ctx context.Context, s State, y func(string) error) error {
		if s.Page.Title == "0" {
			return y("click 1\n")
		}
		return y("done")
	}
	_, err := Run(t.Context(), "go", f, f, Hooks{Approve: func(context.Context, Frame, Action) error { f.revision.Add(1); return nil }})
	if err != nil || f.clicks.Load() != 0 {
		t.Fatal("stale action reached target", err)
	}
}

func TestCancelDropsUnconsumedActions(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f := &fake{}
	f.stream = func(ctx context.Context, s State, y func(string) error) error { return y("click 1\nclick 1\n") }
	_, err := Run(ctx, "go", f, f, Hooks{Approve: func(context.Context, Frame, Action) error { cancel(); return nil }})
	if !errors.Is(err, context.Canceled) || f.clicks.Load() != 0 {
		t.Fatal(err)
	}
	_, err = Run(t.Context(), "go", f, f, Hooks{})
	if !errors.Is(err, ErrDenied) || f.clicks.Load() != 0 {
		t.Fatal(err)
	}
}

func TestWindowAndRecall(t *testing.T) {
	f := &fake{}
	calls := 0
	f.stream = func(ctx context.Context, s State, y func(string) error) error {
		calls++
		if s.Goal != "remember" || len(s.History) > RecentTurns {
			t.Fatal(s)
		}
		if calls == 7 && (s.Recall == nil || s.Recall.Title != "1" || s.Plan != "read again") {
			t.Fatal("missing recall", s)
		}
		f.revision.Add(1)
		return y("done")
	}
	f.review = func(s State) Decision {
		switch calls {
		case 6:
			return Decision{Continue: true, Recall: 1, Plan: "read again"}
		case 7:
			return Decision{Complete: true}
		}
		return Decision{Continue: true}
	}
	if _, err := Run(t.Context(), "remember", f, f, Hooks{}); err != nil || calls != 7 {
		t.Fatal(calls, err)
	}
	f.review = func(State) Decision { return Decision{Continue: true} }
	if _, err := Run(t.Context(), "remember", f, f, Hooks{}); !errors.Is(err, ErrLimit) {
		t.Fatal(err)
	}
}

func TestObservationContinuesWhileWaiting(t *testing.T) {
	f := &fake{}
	f.stream = func(ctx context.Context, s State, y func(string) error) error {
		timer := time.NewTimer(3 * time.Second)
		defer timer.Stop()
		for f.reads.Load() < 2 {
			select {
			case <-timer.C:
				t.Fatal("observation stalled")
			case <-time.After(25 * time.Millisecond):
			}
		}
		return y("done")
	}
	if _, err := Run(t.Context(), "observe", f, f, Hooks{}); err != nil {
		t.Fatal(err)
	}
}

func TestRecallAfterTwoActions(t *testing.T) {
	d := &recallFixture{}
	msg, err := Run(t.Context(), "verify", d, d, Hooks{Approve: allow})
	if err != nil || !strings.Contains(msg, "检查通过") {
		t.Fatal(msg, err)
	}
}
