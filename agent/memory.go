// SPDX-License-Identifier: Apache-2.0
// Adapted from context/memory.py. See NOTICE.
package agent

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"miniskydive-go/internal/prompts"
)

type Exchange struct {
	Query, Reply             string
	Images                   [][]byte
	At, Finished             time.Time
	Initial                  bool
	First, Last, ImageTokens int
}

type memory struct {
	pairs                      []Exchange
	budget, used, bytes, epoch int
	system, summary            string
	keepInitial                bool
	pinTokens, pinned          int
	pending                    bool
}

func textTokens(text string) int {
	if text == "" {
		return 0
	}
	n, cjk := 0, 0
	for _, ch := range text {
		n++
		if ch >= 0x4e00 && ch <= 0x9fff {
			cjk++
		}
	}
	return int(math.Ceil(float64(cjk)*1.2+float64(n-cjk)/4)) + 4
}
func estimate(p Exchange) int {
	images := p.ImageTokens
	if images == 0 {
		images = 900 * len(p.Images)
	}
	return textTokens(p.Query) + textTokens(p.Reply) + images
}

func size(p Exchange) int {
	v := len(p.Query) + len(p.Reply)
	for _, b := range p.Images {
		v += len(b)
	}
	return v
}

func short(text string, n int) string {
	if utf8.RuneCountInString(text) <= n {
		return text
	}
	return string([]rune(text)[:n])
}

func (m *memory) append(p Exchange) {
	m.used += estimate(p)
	m.bytes += size(p)
	m.pairs = append(m.pairs, p)
}

func (m *memory) pinEnd() int {
	limit := min(m.pinTokens, m.budget*45/100)
	acc := textTokens(m.system)
	i := 0
	for i < len(m.pairs)-1 {
		if m.summary != "" && i >= m.pinned {
			break
		}
		p := m.pairs[i]
		acc += estimate(p)
		if !(m.keepInitial && p.Initial) && acc > limit {
			break
		}
		i++
	}
	return i
}

func snippet(role string, at time.Time, body, img string) string {
	var lines []string
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "Emit the next") || strings.HasPrefix(line, "Return strict JSON") || strings.HasPrefix(line, "Completed step:") || strings.HasPrefix(line, "Timestamp:") {
			continue
		}
		lines = append(lines, line)
	}
	body = strings.Join(strings.Fields(strings.Join(lines, " | ")), " ")
	if utf8.RuneCountInString(body) > 160 {
		body = short(body, 157) + "..."
	}
	return fmt.Sprintf("- [%s] (%s)%s: %s", prompts.Timestamp(at), role, img, body)
}

func (m *memory) summaryPair() Exchange {
	if m.summary == "" {
		return Exchange{}
	}
	return Exchange{Query: "[ARCHIVED MEMORY SUMMARY — older middle turns compacted to preserve KV-cache window budget; full verbatim log & screenshot paths are persisted in history.txt]\n" + m.summary, Reply: "Acknowledged archived summary. Continuing with full awareness of earlier context and history.txt."}
}

func (m *memory) total() int { return textTokens(m.system) + m.used + estimate(m.summaryPair()) }

// Evict only complete middle exchanges. Keep the summary immediately after the pinned zone.
func (m *memory) compact(high, extra int) bool {
	if (m.total()+extra)*100 < m.budget*high && m.bytes < 32<<20 {
		return false
	}
	start := m.pinEnd()
	i := start
	notes := strings.Split(m.summary, "\n")
	if m.summary == "" {
		notes = nil
	}
	for i < len(m.pairs)-1 && ((m.total()+extra)*2 > m.budget || m.bytes > 16<<20) {
		p := m.pairs[i]
		img := ""
		if len(p.Images) > 0 {
			seq := fmt.Sprint(p.First)
			if p.Last != p.First {
				seq += fmt.Sprintf("..%d", p.Last)
			}
			img = " [img seq=" + seq + "]"
		}
		notes = append(notes, snippet("user", p.At, p.Query, img), snippet("assistant", p.Finished, p.Reply, ""))
		m.used -= estimate(p)
		m.bytes -= size(p)
		i++
	}
	if start == i {
		return false
	}
	m.pairs = append(slices.Clone(m.pairs[:start:start]), m.pairs[i:]...)
	m.pinned = start
	n := 0
	begin := len(notes)
	for begin > 0 {
		ln := utf8.RuneCountInString(notes[begin-1]) + 1
		if n+ln > 3200 && n > 0 {
			break
		}
		begin--
		n += ln
	}
	m.summary = strings.Join(notes[begin:], "\n")
	for m.total()+extra > m.budget && m.summary != "" {
		_, m.summary, _ = strings.Cut(m.summary, "\n")
	}
	m.epoch++
	m.pending = true
	return true
}

func (m *memory) prefix() []Exchange {
	out := make([]Exchange, 0, len(m.pairs)+1)
	out = append(out, m.pairs[:m.pinned]...)
	if m.summary != "" {
		out = append(out, m.summaryPair())
	}
	return append(out, m.pairs[m.pinned:]...)
}

func (s *Session) prepare(st State, phase string, preview bool) (State, error) {
	p := s.exchange(st, phase)
	m := &s.mem
	if preview {
		tmp := *m
		m = &tmp
	}
	extra := estimate(p)
	m.compact(90, extra)
	if m.total()+extra > m.budget || size(p) > 16<<20 {
		return st, fmt.Errorf("系统提示词、当前画面或保留历史超出上下文预算，请提高输入上限")
	}
	st.System = m.system
	st.Media = s.media
	st.Prefix = m.prefix()
	st.Current = p
	return st, nil
}
func (s *Session) commit(st State, reply string) {
	ex := st.Current
	ex.Reply = reply
	ex.Finished = time.Now()
	if ex.Initial {
		s.initialRecorded = true
	}
	s.mem.append(ex)
	s.mem.compact(90, 0)
}
func (s *Session) rememberStop() {
	now := time.Now()
	s.mem.append(Exchange{At: now, Finished: now, Query: now.Format(time.RFC3339) + " Task stopped by user. Do not resume.", Reply: "Stopped."})
	s.mem.compact(90, 0)
}

// Cache warming is advisory. A new task or Stop cancels the request. No target,
// archive handle or model response is used by the background goroutine.
func (s *Session) warm(m Model, ctx context.Context) {
	client, ok := m.(Prefiller)
	if !ok || !s.mem.pending || s.config.DisablePrefill {
		return
	}
	st := State{Media: s.media, System: s.mem.system, Prefix: s.mem.prefix(), Current: Exchange{Query: "[PREFILL]"}}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	s.mem.pending = false
	job, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	s.warmCancel = cancel
	s.warmGeneration++
	token := s.warmGeneration
	s.warmJobs.Go(func() {
		defer cancel()
		_ = client.Prefill(job, st)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.warmGeneration == token {
			s.warmCancel = nil
		}
	})
}
