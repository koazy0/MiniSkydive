// SPDX-License-Identifier: Apache-2.0
// Go adaptation of MiG-NJU/MiniSkydive agent/runtime.py. See NOTICE.

package agent

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"time"

	"miniskydive-go/agent/vision"
)

// PassiveSampler may skip encoding a static sample. Explicit observations
// (initial, pre-action and post-action) always bypass the passive filter.
type PassiveSampler interface {
	Sample(context.Context) (Frame, bool, error)
}

type FreshProvider interface {
	Fresh(context.Context, time.Time) (Frame, error)
}

type watcher struct {
	sink              interface{ ObserveFrame(Frame) }
	target            Target
	session           *Session
	mu                sync.Mutex
	latest            Frame
	pending           *Frame
	motion            []Frame
	changed, switches chan struct{}
	current           vision.Phase
	actionEnd         time.Time
}

func (w *watcher) phase(p vision.Phase) {
	w.mu.Lock()
	w.current = p
	w.mu.Unlock()
	select {
	case w.switches <- struct{}{}:
	default:
	}
}

func (w *watcher) period() time.Duration {
	if w.session.config.Sample > 0 {
		return w.session.config.Sample
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return vision.Schedule(w.session.config.Profile, w.current).Interval
}

func (w *watcher) start(parent context.Context) func() {
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	go func() {
		defer close(done)
		timer := time.NewTimer(w.period())
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-w.switches:
			case <-timer.C:
				if err := w.session.ready(ctx); err != nil {
					return
				}
				started := time.Now()
				_, _ = w.sample(ctx)
				timer.Reset(max(time.Millisecond, w.period()-time.Since(started)))
				continue
			}
			timer.Reset(w.period())
		}
	}()
	return func() { cancel(); <-done }
}

func (w *watcher) next(ctx context.Context) (Frame, error) {
	if w.pending != nil {
		f := *w.pending
		w.pending = nil
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.latest.Seq > f.Seq {
			return w.latest, ctx.Err()
		}
		return f, ctx.Err()
	}
	return w.observe(ctx)
}

func (w *watcher) sample(ctx context.Context) (Frame, error)  { return w.capture(ctx, true, false) }
func (w *watcher) observe(ctx context.Context) (Frame, error) { return w.capture(ctx, false, false) }
func (w *watcher) after(ctx context.Context, fresh bool) (Frame, error) {
	if !fresh {
		return w.observe(ctx)
	}
	// Explicitly request a post-action image. A timeout must not cause another
	// toggle or submission based on a cached pre-action image.
	deadline, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	for {
		f, err := w.capture(deadline, false, true)
		if err == nil {
			return f, nil
		}
		if ctx.Err() != nil {
			return Frame{}, ctx.Err()
		}
		if !errors.Is(err, ErrStale) && !errors.Is(err, context.DeadlineExceeded) {
			return Frame{}, err
		}
		if sleep(deadline, 40*time.Millisecond) != nil {
			return Frame{}, errors.New("未获得操作后的新画面，已停止，避免重复提交")
		}
	}
}

func (w *watcher) capture(ctx context.Context, passive, fresh bool) (Frame, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return Frame{}, err
	}
	var f Frame
	var err error
	sampler, hasSampler := w.target.(PassiveSampler)
	provider, hasFresh := w.target.(FreshProvider)
	switch {
	case passive && hasSampler:
		var ok bool
		f, ok, err = sampler.Sample(ctx)
		if err == nil && !ok {
			return w.latest, nil
		}
	case fresh && hasFresh:
		f, err = provider.Fresh(ctx, w.actionEnd)
	default:
		f, err = w.target.Observe(ctx)
	}
	if err != nil {
		return Frame{}, err
	}
	if err := ctx.Err(); err != nil {
		return Frame{}, err
	}
	if fresh && !f.At.IsZero() && !f.At.After(w.actionEnd) {
		return Frame{}, ErrStale
	}
	now := time.Now()
	if f.At.IsZero() {
		f.At = now
	}
	prev := w.latest
	if prev.Seq > 0 && same(prev, f) && bytes.Equal(prev.JPEG, f.JPEG) && !fresh {
		prev.At = f.At
		w.latest = prev
		return prev, nil
	}
	if f.Grid == nil && len(f.JPEG) > 0 {
		if g, e := vision.JPEG(f.JPEG); e == nil {
			f.Grid = &g
		}
	}
	w.session.seq++
	f.Seq = w.session.seq
	w.latest = f
	if w.sink != nil {
		w.sink.ObserveFrame(f)
	}
	if !fresh && len(f.JPEG) > 0 {
		w.session.detail(ctx, "frame", "", f, Hooks{})
	}
	cadence := vision.Schedule(w.session.config.Profile, w.current)
	if prev.Seq > 0 && VisualDelta(prev, f) >= cadence.Delta {
		w.motion = append(w.motion, f)
		if len(w.motion) > 24 {
			w.motion[0] = Frame{}
			w.motion = w.motion[1:]
		}
		select {
		case w.changed <- struct{}{}:
		default:
		}
	}
	return f, nil
}

// The sampling timer already enforces cadence. Applying the same threshold
// again at completion would discard frames whenever encoding gets faster.
// Snapshot without draining so that the next fast step still sees the motion.
func (w *watcher) thinkingFrames(after int) []Frame {
	w.mu.Lock()
	defer w.mu.Unlock()
	var images []Frame
	for _, f := range w.motion {
		if f.Seq > after && len(f.JPEG) > 0 {
			images = append(images, f)
		}
	}
	var keep []Frame
	for _, i := range vision.Picks(len(images), 5) {
		keep = append(keep, images[i])
	}
	return keep
}

func same(a, b Frame) bool {
	return a.Origin == b.Origin && a.Revision == b.Revision && a.Width == b.Width && a.Height == b.Height
}

func (w *watcher) drain(last, limit int) []Frame {
	w.mu.Lock()
	select {
	case <-w.changed:
	default:
	}
	frames := w.motion
	w.motion = nil
	w.mu.Unlock()
	// Keep the newest frame separately at full size. Sample the trajectory including that endpoint.
	if len(frames) > 0 && frames[len(frames)-1].Seq == last {
		frames = frames[:len(frames)-1]
	}
	var out []Frame
	for _, i := range vision.Picks(len(frames)+1, limit) {
		if i >= len(frames) {
			break
		}
		f := frames[i]
		if len(f.JPEG) > 0 && max(f.Width, f.Height) > 640 {
			if raw, width, height, e := vision.ScaleJPEG(f.JPEG, 640, 50); e == nil {
				f.JPEG, f.Width, f.Height = raw, width, height
			}
		}
		out = append(out, f)
	}
	return out
}

func (w *watcher) wait(ctx context.Context, d time.Duration) error {
	d = min(max(d, 50*time.Millisecond), 2500*time.Millisecond)
	w.mu.Lock()
	moving := len(w.motion) > 0
	w.mu.Unlock()
	if moving {
		return sleep(ctx, min(d, 550*time.Millisecond))
	}
	start := time.Now()
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-w.changed:
		remaining := d - time.Since(start)
		if remaining > 40*time.Millisecond {
			return sleep(ctx, min(remaining, 180*time.Millisecond))
		}
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (w *watcher) stale(f Frame) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return !same(f, w.latest)
}

func (w *watcher) perform(ctx context.Context, f Frame, a Action) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	cur, err := w.target.Observe(ctx)
	if err != nil {
		return err
	}
	if !same(cur, f) || ((a.Point != nil || f.Origin == "windows-desktop") && Difference(cur, f) > 0.012) {
		return ErrStale
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err = w.target.Execute(ctx, f, a); err != nil {
		return err
	}
	w.actionEnd = time.Now()
	w.session.gate.LastAction = w.actionEnd
	return nil
}

// Difference is deliberately unmasked at the point of execution.
func Difference(a, b Frame) float64 {
	if !same(a, b) {
		return 1
	}
	return delta(a, b, vision.Whole)
}

func VisualDelta(a, b Frame) float64 {
	if a.Origin != b.Origin || a.Width != b.Width || a.Height != b.Height {
		return 1
	}
	if len(a.JPEG) == 0 || len(b.JPEG) == 0 {
		if same(a, b) {
			return 0
		}
		return 1
	}
	return delta(a, b, b.Mask)
}

func delta(a, b Frame, mask vision.Mask) float64 {
	if bytes.Equal(a.JPEG, b.JPEG) {
		return 0
	}
	if a.Grid == nil {
		g, e := vision.JPEG(a.JPEG)
		if e != nil {
			return 1
		}
		a.Grid = &g
	}
	if b.Grid == nil {
		g, e := vision.JPEG(b.JPEG)
		if e != nil {
			return 1
		}
		b.Grid = &g
	}
	return vision.Compare(a.Grid, b.Grid, mask, b.Width, b.Height).Ratio
}
