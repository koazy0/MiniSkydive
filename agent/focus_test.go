// SPDX-License-Identifier: Apache-2.0
package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type focusTarget struct {
	instantTarget
	fail           int
	requests, sent []string
}

func (f *focusTarget) Execute(_ context.Context, _ Frame, a Action) error {
	f.requests = append(f.requests, a.Op)
	if (a.Op == "type" || a.Op == "press") && f.fail > 0 {
		f.fail--
		return ErrInputFocus
	}
	f.sent = append(f.sent, a.Op)
	f.revision.Add(1)
	return nil
}

func TestFocusRecovery(t *testing.T) {
	for _, tc := range []struct {
		name     string
		steps    []string
		fail     int
		sent     string
		requests string
		want     error
	}{
		{"relocate once", []string{"click 1", "type \"新词\"", "click 1", "type \"新词\"", "press enter", "done"}, 1, "click click type press", "click type click type press", nil},
		{"no replay on rejected Enter", []string{"press enter", "press enter"}, 1, "", "press", ErrInputFocus},
		{"stop on persistent loss", []string{"type \"新词\"", "click 1", "type \"新词\""}, 2, "click", "type click type", ErrInputFocus},
		{"no unrelated launch", []string{"type \"新词\"", "open_app \"Browser\""}, 1, "", "type", ErrInputFocus},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := &focusTarget{instantTarget: instantTarget{&fake{}}, fail: tc.fail}
			s := NewSession(Config{Settle: -1, Burst: 12})
			defer s.Close()
			observations := int32(0)
			warnings := 0
			target.stream = func(_ context.Context, st State, yield func(string) error) error {
				if st.Step > len(tc.steps) {
					t.Fatal("unexpected extra step", st.Step)
				}
				if strings.Contains(st.Current.Query, "blocked before any key was sent") {
					warnings++
					if target.reads.Load() <= observations {
						t.Fatal("no fresh observation")
					}
				}
				observations = target.reads.Load()
				return yield(tc.steps[st.Step-1] + "\n")
			}
			reports := 0
			h := Hooks{Approve: allow, Step: func(text string) {
				if strings.Contains(text, "重新找输入框") {
					reports++
				}
			}}
			_, err := s.Submit(t.Context(), "查询近期更新", Text, target, target, h)
			if !errors.Is(err, tc.want) || warnings != 1 || reports != 1 || strings.Join(target.sent, " ") != tc.sent || strings.Join(target.requests, " ") != tc.requests {
				t.Fatalf("err=%v warnings=%d reports=%d requests=%v sent=%v", err, warnings, reports, target.requests, target.sent)
			}
		})
	}
}
