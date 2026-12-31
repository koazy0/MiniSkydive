// Package assistant connects the desktop shell to the portable agent runtime.
package assistant

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"miniskydive-go/agent"
	"miniskydive-go/internal/browser"
	"miniskydive-go/internal/desktop"
	"miniskydive-go/internal/history"
	"miniskydive-go/internal/wire"
	"miniskydive-go/model"
)

type Update struct {
	Preview string       `json:"preview,omitempty"`
	Event   *agent.Event `json:"event,omitempty"`
	ID      string       `json:"id"`
	Step    string       `json:"step"`
	Ticket  int          `json:"ticket"`
	Confirm string       `json:"confirm"`
}

type Reply struct {
	Message string           `json:"message"`
	Summary *browser.Summary `json:"summary,omitempty"`
}

type request struct {
	automatic bool
	voice     *voiceInput
	session   *agent.Session
	id        string
	cancel    context.CancelFunc
	ticket    int
	response  chan bool
}

type Service struct {
	settings     modelState
	live         *wire.RealtimeConfig
	pendingVoice *voiceInput
	window       func() uintptr
	scope        scope
	session      *agent.Session
	archive      *history.Store
	closing      bool
	emit         func(Update)
	mu           sync.Mutex
	active       *request
	client       *model.Gateway
	name         string
}

func New(emit func(Update)) *Service {
	s := &Service{emit: emit}
	client, err := model.FromEnvironment()
	if err == nil {
		s.client = client
		s.name = client.Label
	}
	s.configureLive()
	return s
}

func WithWindow(emit func(Update), window func() uintptr) *Service {
	s := &Service{emit: emit, window: window}
	s.loadModel()
	s.configureLive()
	return s
}

func (s *Service) ModelName() string { s.mu.Lock(); defer s.mu.Unlock(); return s.name }
func (s *Service) Tabs(ctx context.Context, port int) ([]browser.Tab, error) {
	return browser.List(ctx, port)
}

func (s *Service) confirm(ctx context.Context, r *request, text string, preview ...string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	if s.active != r {
		s.mu.Unlock()
		return context.Canceled
	}
	if r.automatic {
		s.mu.Unlock()
		return ctx.Err()
	}
	ch := make(chan bool, 1)
	r.ticket++
	r.response = ch
	ticket := r.ticket
	s.mu.Unlock()
	u := Update{ID: r.id, Confirm: text, Ticket: ticket}
	if len(preview) > 0 {
		u.Preview = preview[0]
	}
	s.emit(u)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case yes := <-ch:
		if !yes {
			return agent.ErrDenied
		}
		return ctx.Err()
	}
}

// Answer consumes exactly one approval and ignores late UI answers.
func (s *Service) Answer(id string, ticket int, yes bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.active
	if r == nil || r.id != id || r.ticket != ticket || r.response == nil {
		return false
	}
	r.response <- yes
	r.response = nil
	return true
}

func (s *Service) Stop(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.active; r != nil && r.id == id {
		r.cancel()
	}
}

// StopForTray ends screen sharing and input without discarding the session.
// Unlike ServiceShutdown, the next task can start after the window is restored.
func (s *Service) StopForTray() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendingVoice = nil
	if s.active != nil {
		s.active.cancel()
	}
}

func (s *Service) ServiceShutdown() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closing = true
	if s.active != nil {
		s.active.cancel()
	} else {
		s.resetLocked()
	}
	return nil
}

func (s *Service) Ask(parent context.Context, id, text string, port int, tab browser.Tab) (Reply, error) {
	return s.Submit(parent, id, text, port, tab, false, false, "text")
}

func (s *Service) Submit(parent context.Context, id, text string, port int, tab browser.Tab, vision, archive bool, mode string) (Reply, error) {
	return s.SubmitTask(parent, id, text, port, tab, vision, archive, mode, false)
}

// SubmitTask binds the approval choice to this turn. Non-window clients keep
// their own approval flow, even when the caller omits askFirst.
func (s *Service) SubmitTask(parent context.Context, id, text string, port int, tab browser.Tab, vision, archive bool, mode string, askFirst bool) (Reply, error) {
	source := agent.Source(mode)
	if mode == "realtime_voice" {
		if s.RealtimeHost() == "" || !vision || tab.ID == desktop.ReadID {
			return Reply{}, errors.New("实时语音需要启用截图并选择可操作目标")
		}
		source = agent.Voice
	}
	if source != agent.Watch && source != agent.Text && source != agent.Voice && source != agent.Partial {
		return Reply{}, agent.ErrDenied
	}
	text = strings.TrimSpace(text)
	if text == "" || id == "" || len(text) > 4096 {
		return Reply{}, errors.New("请检查任务内容或长度")
	}
	ctx, cancel := context.WithTimeout(parent, 4*time.Minute)
	defer cancel()
	r := &request{id: id, cancel: cancel, automatic: s.window != nil && !askFirst}
	s.mu.Lock()
	if s.active != nil || s.closing {
		s.mu.Unlock()
		return Reply{}, errors.New("上一任务仍在结束，请稍后再试")
	}
	if mode == "realtime_voice" {
		if s.pendingVoice == nil || s.pendingVoice.id != id {
			s.mu.Unlock()
			return Reply{}, errors.New("实时语音输入已失效")
		}
		r.voice = s.pendingVoice
		s.pendingVoice = nil
		text = "实时语音"
	}
	s.active = r
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.active = nil
		if s.closing {
			s.resetLocked()
		}
		s.mu.Unlock()
	}()
	hooks := agent.Hooks{Step: func(step string) {
		if ctx.Err() == nil {
			s.emit(Update{ID: id, Step: step})
		}
	}, Event: func(e agent.Event) {
		if ctx.Err() == nil {
			s.emit(Update{ID: id, Event: &e})
		}
	}}
	if source != agent.Watch && source != agent.Partial {
		switch text {
		case "查看页面概况", "查看页面标题", "统计页面控件":
			if tab.Origin == desktop.Origin {
				return Reply{Message: "桌面模式使用画面分析，请发送具体任务。"}, nil
			}
			if tab.ID == "" {
				return Reply{Message: "请先选一个网页。"}, nil
			}
			read, stop := context.WithTimeout(ctx, 8*time.Second)
			defer stop()
			page, err := browser.Inspect(read, port, tab)
			if err != nil {
				return Reply{}, err
			}
			return Reply{Message: page.Title, Summary: &page}, nil
		}
	}
	if s.client == nil {
		return Reply{Message: "请先点齿轮，填好模型设置。"}, nil
	}
	if tab.ID == "" {
		return Reply{Message: "请先选一个网页。"}, nil
	}
	return s.execute(ctx, r, text, port, tab, hooks, vision, archive, source)
}
