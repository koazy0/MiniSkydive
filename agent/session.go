// SPDX-License-Identifier: Apache-2.0
// Go adaptation of MiG-NJU/MiniSkydive agent/runtime.py. See NOTICE.

package agent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"miniskydive-go/agent/vision"
)

// Session owns one shared dialogue and one writer. A replacement cancels the
// previous generation and waits for its observer to exit before touching the target.
type Session struct {
	closed                     bool
	warmJobs                   sync.WaitGroup
	mediaOwner                 cacheOwner
	clearPending               bool
	media                      *MediaCache
	limitChecked, mediaChecked bool
	initialRecorded            bool
	lastInstant                map[string]bool
	interrupted                bool
	activeWatches              []string
	watchGoal                  string
	archiveMu                  sync.Mutex
	firstRecord                time.Time
	warmCancel                 context.CancelFunc
	warmGeneration             uint64
	gate                       vision.Gate
	config                     Config
	archive                    Archive
	mem                        memory
	seq, entry, round          int
	serial                     sync.Mutex
	mu                         sync.Mutex
	active                     context.CancelFunc
	generation                 uint64
	resume                     chan struct{}
}

func NewSession(config Config) *Session {
	c := config.defaults()
	archive := c.Archive
	if archive == nil {
		archive = &Ring{}
	}
	return &Session{config: c, archive: archive, mem: memory{budget: c.InputTokens, system: systemFor(c), pinTokens: c.PinPrefixTokens, keepInitial: c.KeepInitialFrame}}
}

func (s *Session) Stop() {
	s.mu.Lock()
	s.clearPending = true
	defer s.mu.Unlock()
	if s.warmCancel != nil {
		s.warmCancel()
	}
	if s.active != nil {
		s.active()
	}
}

func (s *Session) Pause(pause bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil {
		return
	}
	if pause && s.resume == nil {
		s.resume = make(chan struct{})
	}
	if !pause && s.resume != nil {
		close(s.resume)
		s.resume = nil
	}
}

func (s *Session) ready(ctx context.Context) error {
	for {
		s.mu.Lock()
		resume := s.resume
		s.mu.Unlock()
		if resume == nil {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-resume:
		}
	}
}

func (s *Session) Submit(parent context.Context, goal string, source Source, m Model, t Target, h Hooks) (answer string, err error) {
	goal = strings.TrimSpace(goal)
	if goal == "" || len(goal) > 4096 {
		return "", errors.New("任务为空或过长")
	}
	if source != Text && source != Voice && source != Watch && source != Partial && source != Probe {
		return "", errors.New("未知输入来源")
	}
	if parent.Err() != nil {
		return "", parent.Err()
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return "", context.Canceled
	}
	if err := parent.Err(); err != nil {
		s.mu.Unlock()
		return "", err
	}
	if s.warmCancel != nil {
		s.warmCancel()
	}
	if s.active != nil {
		if source == Watch || source == Partial || source == Probe {
			s.mu.Unlock()
			return "", nil
		}
		s.active()
	}
	ctx, cancel := context.WithCancel(parent)
	reset := s.clearPending
	s.clearPending = false
	s.active = cancel
	s.resume = nil
	s.generation++
	gen := s.generation
	s.mu.Unlock()
	s.serial.Lock()
	defer s.serial.Unlock()
	defer func() {
		cancel()
		s.mu.Lock()
		if s.generation == gen {
			s.active = nil
			s.resume = nil
		}
		s.mu.Unlock()
	}()
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if reset {
		s.activeWatches = nil
		s.lastInstant = nil
		s.interrupted = false
	}
	h.notify("input.accepted", 0, string(source))
	if source != Watch && source != Partial && source != Probe {
		s.detail(ctx, "input."+string(source), goal, Frame{}, h)
		h.notify("task.started", 0, goal)
	}
	defer func() {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrDenied) {
			if source != Partial {
				s.interrupted = errors.Is(err, context.Canceled) && (source == Text || source == Voice)
				s.rememberStop()
				s.detail(context.WithoutCancel(ctx), "task.stopped", err.Error(), Frame{}, h)
			}
			h.notify("task.stopped", 0, err.Error())
		} else if err != nil {
			h.notify("error", 0, err.Error())
		} else if answer != "" {
			s.detail(ctx, "task.completed", answer, Frame{}, h)
			h.notify("task.completed", 0, answer)
		}
		if source == Partial || err != nil {
			return
		}
		if s.mem.compact(85, 0) {
			h.notify("context.compacted", 0, "idle")
		}
		s.warm(m, ctx)
	}()
	if source != Partial {
		s.lastInstant = nil
	}
	s.gate.MinInterval = s.config.WatchInterval
	s.gate.Wake()
	w := &watcher{target: t, session: s, changed: make(chan struct{}, 1), switches: make(chan struct{}, 1)}

	w.sink, _ = m.(interface{ ObserveFrame(Frame) })
	if source == Watch {
		s.watchGoal = goal
		s.activeWatches = []string{goal}
		defer func() { s.activeWatches = nil; s.watchGoal = "" }()
		return s.watch(ctx, goal, m, w, h)
	}
	if source == Probe {
		return s.run(ctx, goal, Watch, m, w, h)
	}
	stop := w.start(ctx)
	defer stop()
	return s.run(ctx, goal, source, m, w, h)
}

// Monitor observation, triggering and archival are three different operations.
// Never add a silent probe to the message prefix.
func (s *Session) watch(ctx context.Context, goal string, m Model, w *watcher, h Hooks) (string, error) {
	h.report("正在观察变化，可随时停止。")
	w.phase(vision.Idle)
	delay := vision.Schedule(s.config.Profile, vision.Idle).Interval
	if s.config.WatchInterval < 600*time.Millisecond {
		delay = s.config.WatchInterval
	}
	var baseline Frame
	for {
		if err := s.ready(ctx); err != nil {
			return "", err
		}
		started := time.Now()
		frame, err := w.sample(ctx)
		if err != nil {
			return "", err
		}
		if frame.Seq != 0 {
			ratio := 1.0
			if baseline.Seq != 0 {
				ratio = VisualDelta(baseline, frame)
			}
			switch s.gate.Next(time.Now(), ratio, false) {
			case vision.Archive:
				baseline = frame
				s.archiveTurn(ctx, State{Page: frame, Goal: goal}, Turn{Result: "background_observe"}, h)
				h.notify("history.background", 0, frame.Title)
			case vision.Probe:
				baseline = frame
				w.pending = &frame
				h.ChangeRatio = ratio
				answer, err := s.run(ctx, goal, Watch, m, w, h)
				if err != nil {
					return "", err
				}
				s.gate.Result(answer == "")
				if answer != "" && len(s.activeWatches) > 0 {
					h.notify("watch.continuing", 0, answer)
				}
				if answer != "" && len(s.activeWatches) == 0 {
					return answer, nil
				}
				switch s.gate.Noops {
				case 3:
					h.report("已连续 3 次无提醒。现在仅在明显变化时复查，间隔至少 6 秒。")
				case 6:
					h.report("已连续 6 次无提醒，已暂停模型调用，仅归档显著变化。发送新任务可重新唤醒。")
				}
			}
		}
		if err := sleep(ctx, max(time.Millisecond, delay-time.Since(started))); err != nil {
			return "", err
		}
	}
}

// ArchiveBackground shares recall storage, but never preempts a foreground turn.
func (s *Session) ArchiveBackground(ctx context.Context, f Frame) {
	if len(f.JPEG) == 0 || ctx.Err() != nil || !s.serial.TryLock() {
		return
	}
	defer s.serial.Unlock()
	s.seq++
	f.Seq = s.seq
	s.archiveTurn(ctx, State{Page: f, Source: Watch}, Turn{Result: "background_observe"}, Hooks{})
}
