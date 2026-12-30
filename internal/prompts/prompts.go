// SPDX-License-Identifier: Apache-2.0
// Go port of MiG-NJU/MiniSkydive's prompt builders. See NOTICE.
// Package prompts renders validated, pinned upstream literals without executing Python.
package prompts

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

//go:embed system.txt
var template string

//go:embed realtime.txt
var realtime string

//go:embed templates.json
var raw []byte

var data struct {
	Profiles                                                        map[string]map[string]string
	Coord                                                           [2]map[string]string
	Hint, FastOutput, Partial, Watch, Initial, Next, Follow, Resume string
	Review, Recall, Shell, Cleanup, Rescue                          string
}

func init() {
	if err := json.Unmarshal(raw, &data); err != nil {
		panic(err)
	}
}

func Realtime() string { return realtime }

func System(target string, normalized, windowsHost bool) string {
	profile := data.Profiles[target]
	if profile == nil {
		profile = data.Profiles["macos"]
	}
	i := 0
	if normalized {
		i = 1
	}
	hint := ""
	if windowsHost {
		hint = data.Hint
	}
	replacements := []string{"__RUN_BASH_SHELL_HINT__", hint}
	for _, values := range []map[string]string{profile, data.Coord[i]} {
		for key, val := range values {
			replacements = append(replacements, key, val)
		}
	}
	return strings.NewReplacer(replacements...).Replace(template)
}

func Timestamp(t time.Time) string { return t.Format("2006-01-02 15:04:05.000") }
func list(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return "- " + strings.Join(items, "\n- ")
}

type Turn struct {
	Time                                                                      time.Time
	Goal, Source, Archive                                                     string
	Step, Limit, Burst, BurstLimit                                            int
	Initial, FromPlanner, Normalized                                          bool
	Resolution, FrameInfo, Previous, Motion, Warning, Updates, Plan, Recalled string
	Ratio                                                                     float64
	Watches                                                                   []string
	Executed, FrameNote, Bounds, Loop, ToolResult, Alert                      string
}

func (t Turn) render(body string, pairs ...string) string {
	pairs = append(pairs, "{format_ts()}", Timestamp(t.Time), "{goal}", t.Goal, "{source}", t.Source, "{step}", fmt.Sprint(t.Step), "{self.cfg.agent.max_steps_per_task}", fmt.Sprint(t.Limit), "{history_path}", t.Archive)
	// User input is inserted after selecting the template. Never expand it recursively.
	return strings.NewReplacer(pairs...).Replace(body)
}

func (t Turn) Fast() string {
	body := data.Follow
	watch, plan, recall := "", "", "\n"
	if t.Plan != "" {
		plan = "Active plan from planner: " + t.Plan + "\n"
	}
	if t.Recalled != "" {
		recall = "\nRecalled excerpts from " + t.Archive + ":\n" + t.Recalled + "\n"
	}
	switch {
	case t.Step == 1 && t.Source == "voice_partial":
		return t.render(data.Partial, "{_res_note(attach_frame)}", t.Resolution)
	case t.Step == 1 && t.Source == "screen_watch":
		if len(t.Watches) > 0 {
			watch = "Active pending watches/tasks (keep monitoring these; do NOT repeat already-resolved alerts):\n" + list(t.Watches) + "\n"
		}
		return t.render(data.Watch, "{change_ratio * 100:.1f}", fmt.Sprintf("%.1f", t.Ratio*100), "{active_watch_block}", watch, "{_res_note(attach_frame)}", t.Resolution)
	case t.Step == 1 && t.Initial:
		body = data.Initial
	case t.Step == 1:
		body = data.Next
	case t.FromPlanner:
		body = data.Resume
	}
	return t.render(body, "{_res_note(attach_frame)}", t.Resolution, "{_res_note(res_frame)}", t.Resolution,
		"{frame_info}", t.FrameInfo, "{burst_steps}", fmt.Sprint(t.Burst), "{self.cfg.agent.fast_burst_max_steps}", fmt.Sprint(t.BurstLimit),
		"{pending_fast_summary}", t.Previous, "{motion_note}", t.Motion, "{think_update_note}", t.Motion,
		"{post_action_stale_note}", t.Warning, "{stream_notes}", t.Updates, "{plan_line}", plan,
		"{active_plan}", t.Plan, "{recall_block}", recall) + data.FastOutput
}
func (t Turn) Review() string {
	plan := "exact pixel coordinates"
	if t.Normalized {
		plan = "normalized coordinates (0..1000 on each axis)"
	}
	loop := "\n"
	if t.Loop != "" {
		loop = "\nWARNING: " + t.Loop + "\n"
	}
	executed := t.Executed
	if executed == "" {
		executed = "- (no commands executed)"
	}
	return t.render(data.Review, "{executed}", executed, "{frame_note}", t.FrameNote, "{bounds_note}", t.Bounds, "{loop_block}", loop, "{plan_coords}", plan)
}
func (t Turn) Recall() string { return t.render(data.Recall, "{recalled.format_text()}", t.ToolResult) }
func (t Turn) Shell() string {
	return t.render(data.Shell, "{bash_result.format_text()}", t.ToolResult)
}
func (t Turn) Cleanup() string {
	watches := list(t.Watches)
	if watches == "" {
		watches = "(infer active monitoring/nested tasks from conversation)"
	}
	return t.render(data.Cleanup, "{spoken_summary}", t.Alert, "{watch_block}", watches)
}
func Rescue(reasoning string) string {
	r := []rune(reasoning)
	return strings.ReplaceAll(data.Rescue, "{reasoning[-2000:]}", string(r[max(0, len(r)-2000):]))
}
