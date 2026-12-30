// SPDX-License-Identifier: Apache-2.0
// Go adaptation of MiG-NJU/MiniSkydive agent/reflector.py and context/history_store.py. See NOTICE.

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Record struct {
	Kind  string    `json:"kind,omitempty"`
	ID    int       `json:"entry"`
	At    time.Time `json:"time"`
	Goal  string    `json:"goal,omitempty"`
	Turn  Turn      `json:"turn"`
	Frame Frame     `json:"frame"`
}

type Archive interface {
	Append(context.Context, Record) error
	Recall(context.Context, Query) ([]Record, error)
}

type Ring struct {
	entries []Record
	bytes   int
}

func (r *Ring) Append(ctx context.Context, item Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	item.Frame.Revision = ""
	r.entries = append(r.entries, item)
	r.bytes += len(item.Frame.JPEG)
	for len(r.entries) > 512 || r.bytes > 32<<20 {
		r.bytes -= len(r.entries[0].Frame.JPEG)
		r.entries[0] = Record{}
		r.entries = r.entries[1:]
	}
	return nil
}

func (r *Ring) Recall(ctx context.Context, q Query) ([]Record, error) {
	return Select(r.entries, q), ctx.Err()
}

type Query struct {
	last        time.Duration
	wall        bool
	Range       string
	Start, End  int
	From, Until time.Time
	Keyword     string
}

var span = regexp.MustCompile(`(?i)^(turns?|entry|entries|steps?|seq|frames)\s+(\d+)(?:\s*(?:-|\.\.|~|to|\s)\s*(\d+))?(?:\s+(.+))?$`)
var clock = regexp.MustCompile(`^(\d\d?:\d\d(?::\d\d)?)(?:(?:[ -]+|\.\.)(\d\d?:\d\d(?::\d\d)?))?(?:\s+(.+))?$`)
var errRecall = errors.New("历史查询格式错误")

func ParseRecall(plan string, now time.Time) (Query, bool, error) {
	var q Query
	text, _, _ := strings.Cut(strings.TrimSpace(plan), "\n")
	head, rest, _ := strings.Cut(text, " ")
	switch strings.ToLower(head) {
	case "recall_history", "search_history":
	default:
		return q, false, nil
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		rest = "last 5m"
	}
	if m := span.FindStringSubmatch(rest); m != nil {
		switch strings.ToLower(m[1]) {
		case "frames", "seq":
			q.Range = "seq"
		case "turn", "turns":
			q.Range = "turns"
		default:
			q.Range = "entries"
		}
		q.Start, _ = strconv.Atoi(m[2])
		q.End = q.Start
		if m[3] != "" {
			q.End, _ = strconv.Atoi(m[3])
		}
		if q.End < q.Start {
			q.Start, q.End = q.End, q.Start
		}
		if q.Start <= 0 {
			return q, true, errRecall
		}
		q.Keyword = m[4]
	} else if strings.HasPrefix(rest, "last ") {
		duration, word, _ := strings.Cut(strings.TrimSpace(rest[5:]), " ")
		d, err := time.ParseDuration(duration)
		if err != nil || d <= 0 {
			return q, true, errRecall
		}
		q.last = d
		q.From = now.Add(-d)
		q.Until = now
		q.Keyword = word
	} else if m := dated.FindStringSubmatch(rest); m != nil {
		a, e := dateAndClock(m[1], now.Location(), false)
		b, err := dateAndClock(m[2], now.Location(), true)
		if e != nil || err != nil || a.After(b) {
			return q, true, errRecall
		}
		q.From = a
		q.Until = b
		q.Keyword = m[3]
	} else if m := clock.FindStringSubmatch(rest); m != nil {
		q.wall = true
		parse := func(v string) (time.Time, error) {
			layout := "15:04"
			if strings.Count(v, ":") == 2 {
				layout += ":05"
			}
			t, err := time.ParseInLocation(layout, v, now.Location())
			return time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), t.Second(), 0, now.Location()), err
		}
		a, err := parse(m[1])
		end := m[2]
		if end == "" {
			end = m[1]
		}
		b, e := parse(end)
		if err != nil || e != nil {
			return q, true, errRecall
		}
		if a.After(b) {
			a = a.AddDate(0, 0, -1)
		}
		unit := time.Second
		if strings.Count(m[2], ":") == 1 {
			unit = time.Minute
		}
		q.From = a
		if m[2] != "" {
			q.Until = b.Add(unit - time.Nanosecond)
		}
		q.Keyword = m[3]
	} else {
		q.Keyword = rest
	}
	q.Keyword = strings.ToLower(strings.Trim(strings.TrimSpace(q.Keyword), "\"'"))
	return q, true, nil
}

func (q Query) matches(r Record) bool {
	if !q.From.IsZero() && r.At.Before(q.From) || !q.Until.IsZero() && r.At.After(q.Until) {
		return false
	}
	if q.Range != "" {
		n := r.ID
		if q.Range == "seq" {
			n = r.Frame.Seq
		} else if q.Range == "turns" {
			n = r.Turn.Round
		}
		if n < q.Start || n > q.End {
			return false
		}
	}
	if q.Keyword == "" {
		return true
	}
	b, _ := json.Marshal(r)
	return strings.Contains(strings.ToLower(string(b)), q.Keyword)
}

// Select evenly spaced samples including the endpoints. Retrieval is chronologically ordered.
func Select(list []Record, q Query) []Record {
	q = q.resolve(list)
	var matches []Record
	for _, r := range list {
		if q.matches(r) {
			matches = append(matches, r)
		}
	}
	if len(matches) <= 4 {
		return matches
	}
	result := make([]Record, 4)
	for i := range result {
		result[i] = matches[i*(len(matches)-1)/3]
	}
	return result
}

func (s *Session) archiveTurn(ctx context.Context, st State, t Turn, h Hooks) {
	s.storeRecord(ctx, Record{Kind: "turn", Goal: st.Goal, Turn: t, Frame: st.Page}, st.Step, h)
}
func (s *Session) detail(ctx context.Context, kind, text string, f Frame, h Hooks) {
	if _, ok := s.archive.(interface{ DetailedHistory() }); !ok {
		return
	}
	s.storeRecord(ctx, Record{Kind: kind, Turn: Turn{Result: text}, Frame: f}, 0, h)
}
func (s *Session) storeRecord(ctx context.Context, r Record, step int, h Hooks) {
	s.archiveMu.Lock()
	s.entry++
	r.ID = s.entry
	r.At = time.Now()
	r.Frame.Revision = ""
	if s.firstRecord.IsZero() {
		s.firstRecord = r.At
	}
	err := s.archive.Append(ctx, r)
	s.archiveMu.Unlock()
	if err != nil {
		h.notify("history.error", step, err.Error())
		h.report("历史写入失败，当前任务仍可继续")
	}
}

func (s *Session) reflect(ctx context.Context, st *State, m Reflector, h Hooks) (Decision, error) {
	h.report("慢速复核 · " + st.Reason)
	h.notify("reflection.started", st.Step, st.Reason)
	st.Retrieved = nil
	st.flow.recall = false
	st.flow.shell = ""
	for n := 0; ; n++ {
		in, err := s.prepare(*st, "LOW_THINK_REFLECT", false)
		if err != nil {
			return Decision{}, err
		}
		d, err := m.Review(ctx, in)
		if err != nil {
			return Decision{}, err
		}
		if err = ctx.Err(); err != nil {
			return Decision{}, err
		}
		if d.Complete && d.Continue {
			return Decision{}, errors.New("复核结果矛盾")
		}
		b, _ := json.Marshal(d)
		reply := d.Raw
		if reply == "" {
			reply = string(b)
		}
		s.commit(in, reply)
		s.detail(ctx, "reflection", string(b), Frame{}, h)
		h.notify("reflection.json", st.Step, string(b))
		q, tool, err := ParseRecall(d.Plan, time.Now())
		if err != nil {
			return Decision{}, err
		}
		head, command, _ := strings.Cut(strings.TrimSpace(d.Plan), " ")
		shell := strings.EqualFold(head, "run_bash")
		if !d.Continue || (!tool && !shell) {
			return d, nil
		}
		if n >= s.config.ToolRounds {
			return Decision{}, ErrLimit
		}
		st.flow.shell = ""
		if shell {
			if h.Tool == nil || !st.flow.toolEnabled || strings.TrimSpace(command) == "" || strings.ContainsAny(command, "\r\n\x00") {
				return Decision{}, ErrDenied
			}
			if err := s.ready(ctx); err != nil {
				return Decision{}, err
			}
			job, cancel := context.WithTimeout(ctx, 30*time.Second)
			result, err := h.Tool.RunApproved(job, command)
			if err == nil {
				err = job.Err()
			}
			cancel()
			if err != nil {
				return Decision{}, err
			}
			st.flow.recall = false
			st.Retrieved = nil
			st.flow.shell = fmt.Sprintf("command: %s\nexit_code: %d\nstdout:\n%s\nstderr:\n%s", command, result.ExitCode, short(result.Stdout, 6000), short(result.Stderr, 2000))
			h.notify("tool.completed", st.Step, fmt.Sprint(result.ExitCode))
			continue
		}
		h.notify("history.recalling", st.Step, d.Plan)
		records, err := s.archive.Recall(ctx, q)
		if err != nil {
			return Decision{}, err
		}
		st.Retrieved = slices.Clone(records)
		st.flow.recall = true
		st.Plan = d.Plan
		st.Reason = fmt.Sprintf("历史检索命中 %d 条，请结合检索结果继续复核", len(records))
		h.report(st.Reason)
		h.notify("history.recalled", st.Step, st.Reason)
	}
}
