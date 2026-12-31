//go:build windows

// SPDX-License-Identifier: Apache-2.0
package desktop

import (
	"context"
	"errors"
	"testing"
	"time"

	"miniskydive-go/agent"
)

// These checks cannot read or inject input on the user's desktop.
func TestFocusSamples(t *testing.T) {
	for _, tc := range []struct {
		name     string
		expected uintptr
		samples  []uintptr
		result   uintptr
		polls    int
	}{
		{"old focus followed by new", 0, []uintptr{40, 40, 41, 41, 41}, 41, 5},
		{"briefly missing", 0, []uintptr{0, 4, 0, 4, 4, 4}, 4, 6},
		{"restore original only", 4, []uintptr{0, 5, 5, 5, 4, 4, 4}, 4, 7},
		{"never bind unexpected field", 4, []uintptr{5}, 0, 20},
		{"no focus", 0, []uintptr{0}, 0, 20},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			got, err := awaitFocus(t.Context(), tc.expected, time.Microsecond, func() (uintptr, error) {
				h := tc.samples[min(calls, len(tc.samples)-1)]
				calls++
				return h, nil
			})
			if got != tc.result || calls != tc.polls || tc.result == 0 && !errors.Is(err, agent.ErrInputFocus) || tc.result != 0 && err != nil {
				t.Fatalf("child %d calls %d err %v", got, calls, err)
			}
		})
	}
}

func TestFocusCancelAndWindowSwitch(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := awaitFocus(ctx, 4, time.Microsecond, func() (uintptr, error) { cancel(); return 4, nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	_, err = awaitFocus(t.Context(), 4, time.Microsecond, func() (uintptr, error) { return 0, errSwitchedWindow })
	if !errors.Is(err, errSwitchedWindow) || errors.Is(err, agent.ErrInputFocus) {
		t.Fatal(err)
	}
	n := native{selected: 8, pid: 11, handle: 7}
	for _, c := range []struct {
		top    uintptr
		pid    uint32
		active uintptr
		ok     bool
	}{
		{8, 11, 8, true}, {8, 11, 7, true}, {8, 11, 13, false}, {8, 25, 8, false}, {7, 11, 7, false}, {9, 11, 9, false}, {8, 11, 0, false},
	} {
		if (n.checkRecovery(c.top, c.pid, c.active) == nil) != c.ok {
			t.Fatal(c)
		}
	}
}
