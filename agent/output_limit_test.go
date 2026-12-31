// SPDX-License-Identifier: Apache-2.0
package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestOutputLimitRecovery(t *testing.T) {
	for _, tc := range []struct {
		name, line              string
		always                  bool
		calls, actions, reviews int
		want                    error
	}{
		{"no visible output", "", false, 2, 1, 1, nil},
		{"discard incomplete command", "cli", false, 2, 1, 1, nil},
		{"retry only once", "cli", true, 2, 0, 0, ErrOutputLimit},
		{"click already sent", "click 1\n", false, 1, 1, 1, nil},
		{"text already sent", "type \"关键词\"\npress ent", false, 1, 1, 1, nil},
		{"enter already sent", "press enter\n", false, 1, 1, 1, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fake{}
			calls, reviews := 0, 0
			seen := int32(0)
			f.stream = func(_ context.Context, st State, yield func(string) error) error {
				calls++
				if calls == 1 {
					seen = f.reads.Load()
				} else if !strings.Contains(st.Current.Query, "one short, complete command") || f.reads.Load() <= seen {
					t.Fatal("missing fresh retry")
				}
				if calls == 1 || tc.always {
					if err := yield(tc.line); err != nil {
						return err
					}
					return ErrOutputLimit
				}
				return yield("click 1\ndone\n")
			}
			f.review = func(st State) Decision {
				reviews++
				if f.clicks.Load() != 1 || st.Page.Revision != "1" {
					t.Fatal("expected post-action observation")
				}
				return Decision{Complete: true, Answer: "ok"}
			}
			s := NewSession(Config{Settle: -1})
			defer s.Close()
			_, err := s.Submit(t.Context(), "search", Text, f, f, Hooks{Approve: allow})
			if !errors.Is(err, tc.want) || calls != tc.calls || int(f.clicks.Load()) != tc.actions || reviews != tc.reviews {
				t.Fatal(err, calls, f.clicks.Load(), reviews)
			}
		})
	}
}
func TestCanceledOutputLimitDoesNotRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	f := &fake{}
	f.stream = func(context.Context, State, func(string) error) error { calls++; cancel(); return ErrOutputLimit }
	if _, err := Run(ctx, "lookup", f, f, Hooks{Approve: allow}); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatal(err, calls)
	}
}
