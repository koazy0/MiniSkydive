// Package agent owns the session state machine. UI, models and device drivers are ports.
package agent

import (
	"context"
	"errors"
	"time"

	"miniskydive-go/agent/vision"
)

type Control struct {
	ID   int    `json:"id"`
	Role string `json:"role"`
	Name string `json:"name"`
}

// Frames are immutable after Observe. Only the vision adapter may attach JPEG.
// Revision may contain a private URL, and never belongs on the wire or in the archive.
type Frame struct {
	AllowLaunch bool             `json:"-"`
	LaunchApps  []string         `json:"-"`
	BrowserName string           `json:"-"`
	Grid        *vision.Grid     `json:"-"`
	Mask        vision.Mask      `json:"-"`
	Origin      string           `json:"origin"`
	Title       string           `json:"title"`
	Controls    []Control        `json:"controls,omitempty"`
	Options     map[int][]string `json:"options,omitempty"`
	Scroll      int              `json:"scroll"`
	Status      string           `json:"status,omitempty"`
	Revision    string           `json:"-"`
	Seq         int              `json:"seq,omitempty"`
	At          time.Time        `json:"captured_at"`
	Width       int              `json:"width,omitempty"`
	Height      int              `json:"height,omitempty"`
	JPEG        []byte           `json:"-"`
}

func (f Frame) Control(id int) (Control, bool) {
	for _, c := range f.Controls {
		if c.ID == id {
			return c, true
		}
	}
	return Control{}, false
}

type Turn struct {
	Round   int      `json:"round"`
	Actions []string `json:"actions"`
	Result  string   `json:"result"`
}

type Source string

const (
	Text    Source = "text"
	Voice   Source = "voice"
	Partial Source = "voice_partial"
	Watch   Source = "screen_watch"
	Probe   Source = "screen_probe" // one read-only wakeup for an externally clocked source
)

type State struct {
	Media     *MediaCache `json:"-"`
	System    string      `json:"-"`
	flow      turnContext
	Goal      string   `json:"goal"`
	Source    Source   `json:"source"`
	Page      Frame    `json:"page"`
	History   []Turn   `json:"history,omitempty"`
	Plan      string   `json:"plan,omitempty"`
	Recall    *Frame   `json:"recalled_page,omitempty"`
	Retrieved []Record `json:"retrieved,omitempty"`
	Motion    []Frame  `json:"recent_motion,omitempty"`
	Reason    string   `json:"review_reason,omitempty"`
	Step      int      `json:"step"`
	// Prefix is a sequence of complete user/assistant exchanges, never a mutable message buffer.
	Prefix  []Exchange `json:"-"`
	Current Exchange   `json:"-"`
}

type Decision struct {
	Raw      string `json:"-"`
	Complete bool   `json:"task_completed"`
	Continue bool   `json:"should_continue"`
	Plan     string `json:"next_action_plan"`
	Answer   string `json:"answer,omitempty"`
	Recall   int    `json:"recall_round,omitempty"`
}

type Cleanup struct {
	Resolved  []string `json:"resolved_items"`
	Remaining []string `json:"remaining_active_watches"`
	Keep      bool     `json:"should_keep_watching"`
}
type WatchCleaner interface {
	CleanupWatches(context.Context, State) (Cleanup, error)
}
type Prefiller interface {
	Prefill(context.Context, State) error
}

type FastModel interface {
	Stream(context.Context, State, func(string) error) error
}

type Reflector interface {
	Review(context.Context, State) (Decision, error)
}

type Model interface {
	FastModel
	Reflector
}

type FrameProvider interface {
	Observe(context.Context) (Frame, error)
}

type Executor interface {
	Execute(context.Context, Frame, Action) error
}

type Target interface {
	FrameProvider
	Executor
}

type Event struct {
	Type      string    `json:"type"`
	Time      time.Time `json:"time"`
	Step      int       `json:"step,omitempty"`
	Text      string    `json:"text,omitempty"`
	Seq       int       `json:"seq,omitempty"`
	ElapsedMS int64     `json:"elapsed_ms,omitempty"`
}

// ToolRunner is an optional host-provided, policy-enforcing slow tool.
// The Windows and WebSocket entry points never install a command interpreter.
type ToolRunner interface {
	RunApproved(context.Context, string) (ToolResult, error)
}
type ToolResult struct {
	ExitCode       int
	Stdout, Stderr string
}

type Hooks struct {
	Tool        ToolRunner
	ChangeRatio float64
	Step        func(string)
	Event       func(Event)
	Approve     func(context.Context, Frame, Action) error
}

func (h Hooks) notify(kind string, step int, text string) {
	if h.Event != nil {
		h.Event(Event{Type: kind, Time: time.Now(), Step: step, Text: text})
	}
}

func (h Hooks) report(text string) {
	if h.Step != nil {
		h.Step(text)
	}
}

var (
	ErrOutputLimit = errors.New("模型还没说完就到达了输出上限。可以在高级设置里调高快速执行的上限。")
	// ErrInputFocus is only returned before any keyboard input is dispatched.
	ErrInputFocus = errors.New("没能选中输入框。操作网页时，可以切到「网页」模式再试。")
	ErrStale      = errors.New("页面已变化，请重新观察")
	ErrLimit      = errors.New("达到任务步数或工具调用上限")
	ErrDenied     = errors.New("未授权执行该动作")
	errReview     = errors.New("inspect result before accepting further input")
)

const MaxRounds = 36
const RecentTurns = 4

type Config struct {
	TargetPlatform                               string
	Normalized, KeepInitialFrame, DisablePrefill bool
	PinPrefixTokens                              int
	Profile                                      vision.Profile
	MaxSteps, Burst, ToolRounds                  int
	Settle, Sample, WatchInterval                time.Duration
	InputTokens                                  int
	Smart                                        bool
	Archive                                      Archive
}

func (c Config) defaults() Config {
	if c.TargetPlatform == "" {
		c.TargetPlatform = "windows"
	}
	if c.MaxSteps <= 0 {
		c.MaxSteps = MaxRounds
	}
	if c.Burst <= 0 {
		c.Burst = 12
	}
	if c.ToolRounds <= 0 {
		c.ToolRounds = 12
	}
	if c.Settle == 0 {
		c.Settle = 180 * time.Millisecond
	}
	if c.WatchInterval <= 0 {
		c.WatchInterval = 600 * time.Millisecond
	}
	if c.InputTokens <= 0 {
		c.InputTokens = 131072 - 4096
	}
	return c
}
