// SPDX-License-Identifier: Apache-2.0
// Adapted from agent/reflector.py and agent/runtime.py. See NOTICE.
package agent

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
)

func (s *Session) cleanup(ctx context.Context, st State, alert string, m Model, h Hooks) error {
	cleaner, ok := m.(WatchCleaner)
	if !ok {
		// A bare fast/reflect test double does not implement the optional cleanup protocol.
		s.activeWatches = nil
		return nil
	}
	st.flow.alert = alert
	in, err := s.prepare(st, "LOW_THINK_STATE_CLEANUP", false)
	if err != nil {
		return err
	}
	result, err := cleaner.CleanupWatches(ctx, in)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		h.notify("watch.cleanup_failed", st.Step, err.Error())
		result = Cleanup{Resolved: []string{}, Remaining: slices.Clone(s.activeWatches), Keep: len(s.activeWatches) > 0}
	}
	if !result.Keep {
		result.Remaining = []string{}
	}
	if result.Keep && len(result.Remaining) == 0 {
		result.Remaining = slices.Clone(s.activeWatches)
	}
	s.activeWatches = slices.Clone(result.Remaining)
	b, _ := json.Marshal(result)
	s.commit(in, string(b))
	h.notify("watch.cleanup", st.Step, string(b))
	if len(s.activeWatches) > 0 {
		h.report("继续观察 · " + strings.Join(s.activeWatches, "、"))
	}
	return nil
}
