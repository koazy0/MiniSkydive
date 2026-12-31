// SPDX-License-Identifier: Apache-2.0
// Go adaptation of MiG-NJU/MiniSkydive agent/runtime.py. See NOTICE.

package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"miniskydive-go/agent/vision"
	"miniskydive-go/internal/prompts"
)

// Run is the one-shot convenience entry point. Applications retain a Session
// per conversation so fast actions and the slow verifier can reuse the prefix.
func Run(ctx context.Context, goal string, m Model, t Target, h Hooks) (string, error) {
	s := NewSession(Config{})
	defer s.Close()
	return s.Submit(ctx, goal, Text, m, t, h)
}

type instantModel string

func (m instantModel) Stream(ctx context.Context, _ State, emit func(string) error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return emit(string(m))
}

type burst struct {
	steps, waits int
	signatures   []string
}

type result struct {
	motion                                   bool
	pointer                                  *Point
	executed                                 []string
	stateNote                                string
	overlay                                  bool
	lines                                    []string
	answer                                   string
	changed, waiting, ended, escalated, noop bool
}

func (b *burst) reason(r result, step int, c Config) string {
	b.steps++
	switch {
	case r.escalated:
		return "快模型请求规划"
	case r.ended:
		return "快模型报告完成"
	case r.noop || len(r.lines) == 0:
		return "未给出可执行动作"
	case !r.changed:
		return "核对回复"
	case step >= c.MaxSteps:
		return "步数上限"
	}
	if r.waiting {
		b.waits++
		cap := 8
		if r.motion {
			cap = 16
		}
		if b.waits >= cap {
			return "连续等待"
		}
		if r.motion && b.steps >= c.Burst-1 {
			b.steps = max(1, c.Burst-2)
		}
		if b.steps >= c.Burst {
			return "连续执行达到上限"
		}
		return ""
	}
	if b.steps >= c.Burst {
		return "连续执行达到上限"
	}
	b.waits = 0
	b.signatures = append(b.signatures, strings.ToLower(strings.Join(r.lines, "|")))
	n := len(b.signatures)
	for k := 1; k <= 3 && 2*k <= n; k++ {
		if slices.Equal(b.signatures[n-k:], b.signatures[n-2*k:n-k]) {
			return fmt.Sprintf("检测到长度为 %d 的动作循环，检查原因并改用其他方法", k)
		}
	}
	return ""
}

func (s *Session) run(ctx context.Context, goal string, source Source, m Model, w *watcher, h Hooks) (string, error) {
	st := State{Goal: goal, Source: source}
	if source == Text || source == Voice {
		st.flow.replaced = s.interrupted
		s.interrupted = false
	}
	st.flow.ratio = h.ChangeRatio
	st.flow.toolEnabled = h.Tool != nil && source != Partial && source != Watch
	archive := map[int]Frame{}
	var block burst
	var answer string
	var hadGUI bool
	var triedFocusRecovery bool
	_, realtime := m.(interface{ RealtimeTurn() })
	probe := source == Partial || source == Watch
	for step := 1; step <= s.config.MaxSteps; step++ {
		if err := s.ready(ctx); err != nil {
			return "", err
		}
		f, err := w.next(ctx)
		if err != nil {
			return "", err
		}
		if st.flow.pointer != nil && st.Page.Seq != f.Seq {
			st.flow.pointer = nil
			if index := strings.Index(st.flow.previous, " (red crosshair"); index >= 0 {
				st.flow.previous = st.flow.previous[:index]
			}
			if st.Page.Seq > 0 && f.Seq > st.Page.Seq {
				st.Motion = append(st.Motion, st.Page)
			}
		}
		st.Page = f
		st.Step = step
		st.flow.burst = block.steps + 1
		fresh := w.drain(f.Seq, 5)
		if len(fresh) > 0 {
			st.Motion = append(st.Motion, fresh...)
		}
		if len(st.Motion) > 4 {
			var selected []Frame
			for _, idx := range vision.Picks(len(st.Motion), 4) {
				selected = append(selected, st.Motion[idx])
			}
			st.Motion = selected
		}
		if h.Event != nil {
			h.Event(Event{Type: "frame.captured", Step: step, Time: f.At, Seq: f.Seq})
		}
		var in State
		var fast FastModel = m
		instant := ""
		if step == 1 && source != Watch && !realtime {
			op, value := prompts.Instant(goal, s.config.TargetPlatform, source == Partial)
			if source == Text && f.Origin == "windows-desktop" && f.AllowLaunch {
				browser, site := prompts.DirectOpen(goal)
				if site != "" && WebURL(site) {
					op, value = "open_url", site
				} else if browser != "" {
					op, value = "open_app", browser
				}
			}
			action := Action{Op: op, Value: value}
			canClear := op == "clear"
			canLaunch := (op == "open_app" || op == "open_url") && action.Validate(f) == nil
			if canClear || canLaunch {
				instant = action.String()
				if source == Partial && s.lastInstant[instant] {
					return "", nil
				}
				fast = instantModel(instant)
				q := fmt.Sprintf("[MODE: FAST_ACTION]\nUser request (%s): %s", source, goal)
				if source == Partial {
					q = "[MODE: FAST_ACTION]\nTrigger: partial_speech (instant action)\nPartial user speech: " + goal
				}
				in.Current = Exchange{At: time.Now(), Query: q}
			}
		}
		if instant == "" {
			if !probe {
				if len(f.JPEG) > 0 {
					h.report(fmt.Sprintf("第 %d 步 · 正在查看屏幕", step))
				} else {
					h.report(fmt.Sprintf("第 %d 步 · 正在查看网页", step))
				}
			}
			s.negotiate(ctx, m, f)
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			in, err = s.prepare(st, "FAST_ACTION", probe)
			if err != nil {
				return "", err
			}
		} else {
			in.Page = f
			in.Source = source
			in.Goal = goal
			in.Step = step
		}
		r, err := s.fast(ctx, in, fast, w, h)
		if err == nil && instant != "" && source == Partial {
			if s.lastInstant == nil {
				s.lastInstant = map[string]bool{}
			}
			s.lastInstant[instant] = true
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if errors.Is(err, ErrOutputLimit) && !probe && !realtime {
			switch {
			case len(r.lines) == 0 && !st.flow.shortResponse && step < s.config.MaxSteps:
				// Discard the partial command. The next step observes the target
				// again and uses a new decoder with the same configured cap.
				st.flow.shortResponse = true
				st.Motion = nil
				h.report("模型回复太长，正在重试")
				continue
			case r.changed || r.overlay:
				// Complete commands can execute before SSE finishes. Commit them
				// once, then review the post-action frame instead of replaying.
				r.stateNote = "# state: Output truncated after execution. Check the current result. Do not repeat the action."
				r.escalated = true
				h.report("已操作，正在核对结果")
				err = nil
			}
		}
		if errors.Is(err, ErrInputFocus) && f.Origin == "windows-desktop" && !probe && !triedFocusRecovery && step < s.config.MaxSteps {
			// No input was sent. Discard the failed stream and request one new
			// observation. Never replay the previous click, text or Enter.
			triedFocusRecovery = true
			// Clicking the same field after focus loss is not an action
			// loop. Keep the burst and overall task limits intact.
			block.signatures = nil
			st.flow.refocus = true
			st.flow.pointer = nil
			st.flow.previous = "Keyboard input blocked. No keys sent."
			st.Motion = nil
			h.report("正在重新找输入框")
			continue
		}
		if errors.Is(err, ErrStale) {
			st.flow.pointer = nil
			st.flow.warning = "The screen changed. Check the latest frame before acting. Do not blindly repeat a toggle or submission.\n"
			h.report("页面已变化，丢弃旧动作并重新观察")
			st.Plan = "使用最新画面重新定位，避免重复提交"
			continue
		}
		if err != nil {
			// Never discard already-executed lines on interruption or transport failure.
			if len(r.lines) > 0 {
				s.commit(in, strings.Join(r.lines, "\n")+"\n[interrupted]")
				s.round++
				s.archiveTurn(context.WithoutCancel(ctx), st, Turn{s.round, r.lines, "中断，结果未确认"}, h)
			}
			return "", err
		}
		if probe && (r.noop || len(r.lines) == 0 || !r.changed && !r.overlay && r.answer == "") {
			return "", nil
		}
		if source == Watch {
			h.notify("task.started", step, goal)
		}
		if r.answer != "" {
			answer = r.answer
		}
		if r.changed {
			if !r.waiting {
				hadGUI = true
			}
			if !r.waiting && s.config.Settle > 0 {
				if err = sleep(ctx, s.config.Settle); err != nil {
					s.commit(in, strings.Join(r.lines, "\n"))
					s.round++
					s.archiveTurn(context.WithoutCancel(ctx), st, Turn{s.round, r.lines, "已执行，尚未复核"}, h)
					return "", err
				}
			}
		}
		reply := strings.Join(r.lines, "\n")
		if r.stateNote != "" {
			reply = r.stateNote + "\n" + reply
		}
		s.commit(in, reply)
		st.flow.fromPlanner = false
		st.flow.refocus = false
		st.flow.shortResponse = false
		st.flow.warning = ""
		st.flow.recall = false
		st.flow.actions = append(st.flow.actions, r.executed...)
		st.flow.previous = strings.Join(r.lines, " -> OK; ") + " -> OK"
		if r.stateNote != "" {
			st.flow.previous += " " + r.stateNote
		}
		st.flow.pointer = r.pointer
		if r.pointer != nil {
			st.flow.previous += fmt.Sprintf(" (red crosshair marks exact landing point %d, %d)", r.pointer.X, r.pointer.Y)
		}
		after, err := w.after(ctx, r.changed && !r.waiting)
		if err != nil {
			if r.changed && !r.waiting {
				s.round++
				s.archiveTurn(context.WithoutCancel(ctx), st, Turn{s.round, r.lines, "操作已发送，未取得确认画面，不要重复执行"}, h)
			}
			return "", err
		}
		st.Page = after
		archive[step] = after
		r.motion = len(st.Motion) > 0
		st.Motion = w.drain(after.Seq, 5)
		r.motion = r.motion || len(st.Motion) > 0
		if after.Width != f.Width || after.Height != f.Height {
			st.flow.pointer = nil
		}
		st.Recall = nil
		st.Retrieved = nil
		s.round++
		turn := Turn{s.round, r.lines, after.Title + " " + after.Status}
		s.archiveTurn(ctx, st, turn, h)
		st.History = append(st.History, turn)
		if len(st.History) > RecentTurns {
			st.History = slices.Clone(st.History[len(st.History)-RecentTurns:])
		}
		if source == Watch && r.answer != "" && (s.initialRecorded || s.watchGoal != "" || len(s.activeWatches) > 0) {
			if err := s.cleanup(ctx, st, r.answer, m, h); err != nil {
				return answer, err
			}
		}
		if source == Partial || source == Watch {
			return answer, nil
		}
		if realtime && !r.changed && !r.escalated && (r.ended || r.noop || r.answer != "") {
			return answer, nil
		}
		if r.overlay && !r.escalated && !r.changed {
			if answer == "" {
				answer = "标注已显示"
			}
			return answer, nil
		}
		st.Reason = block.reason(r, step, s.config)
		if st.Reason == "" {
			w.pending = &after
			continue
		}
		if s.config.Smart && !hadGUI && !r.escalated && !r.noop && answer != "" {
			return answer, nil
		}
		w.phase(vision.Thinking)
		d, err := s.reflect(ctx, &st, m, h)
		w.phase(vision.Active)
		if err != nil {
			return "", err
		}
		for _, f := range w.thinkingFrames(after.Seq) {
			s.archiveTurn(ctx, State{Page: f, Goal: goal, Step: step}, Turn{Result: "during_think"}, h)
		}
		h.notify("context.stats", step, fmt.Sprintf("tokens≈%d epoch=%d", s.mem.used, s.mem.epoch))
		if d.Complete {
			if a, e := Parse(d.Plan); e == nil && a.Op == "say" {
				h.notify("assistant.reply", step, a.Value)
				return a.Value, nil
			}
			if d.Answer != "" {
				return d.Answer, nil
			}
			if answer != "" {
				return answer, nil
			}
			return "已核对，任务完成", nil
		}
		if !d.Continue {
			if d.Answer != "" {
				return "", errors.New(d.Answer)
			}
			if d.Plan != "" {
				return "", errors.New(d.Plan)
			}
			return "", errors.New("未确认任务完成，已停止")
		}
		if d.Recall != 0 {
			old, ok := archive[d.Recall]
			if !ok {
				return "", errRecall
			}
			st.Recall = &old
		}
		block = burst{}
		answer = ""
		st.Plan = d.Plan
		st.flow = turnContext{fromPlanner: true, toolEnabled: h.Tool != nil}
		st.Motion = nil
		st.Reason = ""
	}
	return "", ErrLimit
}

func (s *Session) fast(ctx context.Context, in State, m FastModel, w *watcher, h Hooks) (result, error) {
	var r result
	var decoder Decoder
	_, realtime := m.(interface{ RealtimeTurn() })
	emit := func(a Action) error {
		if err := s.ready(ctx); err != nil {
			return err
		}
		if len(r.lines) >= 256 {
			return ErrSyntax
		}
		if in.flow.refocus && !r.changed && a.Op != "click" {
			return ErrInputFocus
		}
		if r.ended || r.noop || r.escalated || (r.changed || r.overlay && a.Ink == nil) && a.Op != "done" && a.Op != "say" {
			if realtime {
				// Drain trailing deltas to the provider's turn boundary before the next request.
				if !r.ended && !r.noop {
					r.escalated = true
				}
				return nil
			}
			return errReview
		}
		if in.Source == Watch && a.Op != "noop" && a.Op != "say" && !(a.Op == "done" && r.answer != "") {
			return ErrDenied
		}
		if in.Source == Partial {
			if a.Op != "noop" && a.Op != "say" && a.Op != "clear" && prompts.Destructive(in.Goal) {
				return ErrDenied
			}
			if len(r.lines) > 0 {
				return errReview
			}
			switch a.Op {
			case "say", "noop", "move", "wait", "scroll", "click", "double_click", "open_app", "open_url", "pen", "marker", "label", "caption", "clear":
			default:
				return ErrDenied
			}
		}
		raw := a.String()
		if s.config.Normalized {
			var err error
			a, err = pixels(a, in.Page)
			if err != nil {
				return err
			}
		}
		start := time.Now()
		h.notify("action.emit", in.Step, a.String())
		switch a.Op {
		case "noop":
			r.noop = true
		case "escalate":
			r.escalated = true
		case "say":
			h.report(a.Value)
			h.notify("assistant.reply", in.Step, a.Value)
			r.answer = a.Value
		case "done":
			r.ended = true
			if r.answer == "" {
				r.answer = a.Value
			}
		case "wait":
			r.changed = true
			r.waiting = true
			if err := w.wait(ctx, time.Duration(a.Target)*time.Millisecond); err != nil {
				return err
			}
		default:
			if err := a.Validate(in.Page); err != nil {
				return err
			}
			if w.stale(in.Page) {
				return ErrStale
			}
			if h.Approve == nil {
				return ErrDenied
			}
			if err := h.Approve(ctx, in.Page, a); err != nil {
				return err
			}
			if err := s.ready(ctx); err != nil {
				return err
			}
			if err := w.perform(ctx, in.Page, a); err != nil {
				return err
			}
			if a.Ink != nil {
				r.overlay = true
			} else {
				r.changed = true
				r.pointer = a.Point
				if a.End != nil {
					r.pointer = a.End
				}
			}
			h.report(actionProgress(a, in.Page))
		}
		s.detail(ctx, "action", raw, Frame{}, h)
		r.lines = append(r.lines, raw)
		r.executed = append(r.executed, fmt.Sprintf("- [%s] %s -> ok", prompts.Timestamp(time.Now()), raw))
		if h.Event != nil {
			h.Event(Event{Type: "action.result", Step: in.Step, Time: time.Now(), Text: a.Op, ElapsedMS: time.Since(start).Milliseconds()})
		}
		return nil
	}
	err := m.Stream(ctx, in, func(chunk string) error { return decoder.Feed(chunk, emit) })
	if err == nil {
		err = decoder.Finish(emit)
	}
	r.stateNote = decoder.stateNote
	if errors.Is(err, errReview) {
		r.escalated = true
		err = nil
	}
	return r, err
}
