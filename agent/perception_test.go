package agent

import (
	"context"
	"errors"
	"testing"
	"time"
)

type staleSource struct {
	*fake
	tries int
}

func (s *staleSource) Fresh(ctx context.Context, after time.Time) (Frame, error) {
	s.tries++
	ts := after
	if s.tries >= 3 {
		ts = after.Add(time.Millisecond)
	}
	return Frame{Title: "current", At: ts, Revision: "same"}, nil
}

func TestPostActionRetriesOldTimeEvenWithIdenticalPixels(t *testing.T) {
	src := &staleSource{fake: &fake{}}
	w := watcher{target: src, session: NewSession(Config{}), actionEnd: time.Now()}
	got, e := w.after(t.Context(), true)
	if e != nil || src.tries != 3 || !got.At.After(w.actionEnd) {
		t.Fatal(src.tries, e)
	}
}

func TestStaleTimeoutCannotRepeatInput(t *testing.T) {
	src := &staleSource{fake: &fake{}, tries: -100}
	src.stream = func(ctx context.Context, state State, emit func(string) error) error { return emit("click 1\n") }
	_, e := NewSession(Config{Settle: -1}).Submit(t.Context(), "verify once", Text, src, src, Hooks{Approve: allow})
	if e == nil || errors.Is(e, ErrStale) || src.clicks.Load() != 1 {
		t.Fatal(src.clicks.Load(), e)
	}
}

func TestWaitCoalescesMotionButCancellationWins(t *testing.T) {
	w := watcher{changed: make(chan struct{}, 1)}
	ctx, cancel := context.WithCancel(t.Context())
	w.changed <- struct{}{}
	timer := time.AfterFunc(25*time.Millisecond, cancel)
	defer timer.Stop()
	if e := w.wait(ctx, time.Second); !errors.Is(e, context.Canceled) {
		t.Fatal("returned on first pixel change")
	}
}

func TestThinkingArchiveRetainsFastPathTrajectory(t *testing.T) {
	var w watcher
	for i := 1; i <= 12; i++ {
		w.motion = append(w.motion, Frame{Seq: i, JPEG: []byte{byte(i)}})
	}
	kept := w.thinkingFrames(4)
	if len(kept) != 5 || kept[0].Seq != 5 || kept[4].Seq != 12 {
		t.Fatal(kept)
	}
	if out := w.drain(12, 5); len(out) != 4 || out[0].Seq != 1 {
		t.Fatal("thinking archive consumed next step's motion")
	}
}
