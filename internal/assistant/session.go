package assistant

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"miniskydive-go/agent"
	"miniskydive-go/agent/vision"
	"miniskydive-go/internal/browser"
	"miniskydive-go/internal/desktop"
	"miniskydive-go/internal/history"
)

type scope struct {
	Port            int
	Tab, Origin     string
	Vision, Archive bool
}

func (s *Service) resetLocked() {
	if s.session != nil {
		s.session.Close()
	}
	if s.archive != nil {
		_ = s.archive.Close()
		s.archive = nil
	}
	s.session = nil
	s.scope = scope{}
}

func (s *Service) ResetConversation() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active != nil {
		return false
	}
	if s.archive != nil && s.archive.Detach() != nil {
		return false
	}
	s.resetLocked()
	return true
}

func (s *Service) conversation(key scope) (*agent.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != nil && s.scope == key {
		return s.session, nil
	}
	s.resetLocked()
	cfg := agent.Config{Smart: os.Getenv("MINISKYDIVE_REFLECT_MODE") == "smart", Profile: vision.Profile(os.Getenv("MINISKYDIVE_PROFILE"))}

	cfg = agent.Environment(cfg)
	if s.live != nil && key.Vision {
		cfg.Normalized = true
	}
	var saved agent.ResumeState
	if key.Archive {
		root, err := os.UserCacheDir()
		if err != nil {
			return nil, err
		}
		db, err := history.Open(filepath.Join(root, "MiniSkydive-Go", "history.db"))
		if err != nil {
			return nil, err
		}
		if name := strings.TrimSpace(os.Getenv("MINISKYDIVE_HISTORY_KEY")); name != "" && s.client != nil {
			saved, err = db.Resume(context.Background(), []string{name, key.Origin, fmt.Sprint(key.Port), fmt.Sprint(key.Vision), s.client.CacheScope(), s.name, s.live.Host()})
			if err != nil {
				db.Close()
				return nil, err
			}
		}
		s.archive = db
		cfg.Archive = db
	}
	s.session = agent.NewResumedSession(cfg, saved)
	s.scope = key
	return s.session, nil
}

func (s *Service) Pause(id string, pause bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active == nil || s.active.id != id || s.active.session == nil {
		return false
	}
	s.active.session.Pause(pause)
	return true
}

func (s *Service) execute(ctx context.Context, r *request, goal string, port int, tab browser.Tab, h agent.Hooks, vision, archive bool, source agent.Source) (Reply, error) {
	native := tab.Origin == desktop.Origin
	if native && (archive || port != 0 || s.window == nil || !vision || (tab.ID != desktop.ReadID && tab.ID != desktop.DriveID)) {
		return Reply{}, agent.ErrDenied
	}
	if native && tab.ID == desktop.ReadID {
		if source == agent.Partial {
			return Reply{}, agent.ErrDenied
		}
		source = agent.Watch
	}
	scope := scope{port, tab.ID, tab.Origin, vision, archive}
	task := "可以开始吗？"
	if source == agent.Partial {
		task = "你说话时，我可以先准备下一步吗？操作前还会问你。"
	}
	if source == agent.Watch {
		task = "要我帮你留意变化吗？最多看 4 分钟。"
	}
	location := tab.Origin
	info := "我会把你的要求、这段对话、网址、网页标题、按钮和输入框等信息发给 AI。"
	if vision {
		info += "还会发送这个网页的截图。"
	}
	if native {
		location = "Windows 桌面"
		info = "我会把你的要求、这段对话和所有屏幕的连续截图发给 AI。请先藏好私人信息。"
		if source == agent.Watch {
			info += "我只看，不操作。"
		} else {
			info += "点击、输入、画标记、打开网页或应用前，都会先问你。按 Esc 可停止。"
		}
	}
	if archive {
		info += "操作和网页记录会保存在这台电脑上，不加密。"
		if strings.TrimSpace(os.Getenv("MINISKYDIVE_HISTORY_KEY")) != "" {
			info += "AI 也能看到之前保存的对话和截图。"
		}
	}
	useLive := s.live != nil && vision && (source == agent.Text || r.voice != nil)
	if useLive {
		info += " 实时服务 " + s.live.Host() + " 也会收到任务和连续截图。"
		if r.voice != nil {
			info += "还会收到这次语音。"
		}
	}
	if strings.HasPrefix(s.client.Host, "http://") {
		info += "当前连接未加密。"
	}
	question := fmt.Sprintf("%s\n%s\n%s\n%s · %s", task, location, info, s.name, s.client.Host)
	if err := s.confirm(ctx, r, question); err != nil {
		return Reply{}, err
	}
	var target agent.Target
	if native {
		screen, err := desktop.Open(s.window(), source != agent.Watch && tab.ID == desktop.DriveID)
		if err != nil {
			return Reply{}, err
		}
		screen.PrepareLaunch(goal)
		stop := screen.WatchEscape(ctx, r.cancel)
		defer stop()
		target = screen
	} else {
		page, err := browser.Open(ctx, port, tab)
		if err != nil {
			return Reply{}, err
		}
		defer page.Close()
		if vision {
			page.EnableVision()
		}
		target = page
	}
	session, err := s.conversation(scope)
	if err != nil {
		return Reply{}, err
	}
	s.mu.Lock()
	r.session = session
	s.mu.Unlock()
	h.Approve = func(ctx context.Context, f agent.Frame, a agent.Action) error {
		if r.automatic {
			if err := a.Validate(f); err != nil {
				return err
			}
			return s.confirm(ctx, r, "")
		}
		if native {
			if a.Ink != nil {
				return s.confirm(ctx, r, "Windows 临时标注 · "+a.String(), desktop.Preview(f, a))
			}
			return s.confirm(ctx, r, "Windows 真实输入 · "+a.String()+"\n请核对目标，Esc 可停止。", desktop.Preview(f, a))
		}
		action, err := describe(f, a)
		if err != nil {
			return err
		}
		return s.confirm(ctx, r, fmt.Sprintf("%s · %s\n%s", f.Origin, f.Title, action))
	}
	var mdl agent.Model = s.client
	if useLive {
		var pcm chan []byte
		if r.voice != nil {
			pcm = r.voice.pcm
		}
		turn := s.live.Desktop(s.client, pcm, func(text string, final bool) {
			if ctx.Err() == nil && final {
				s.emit(Update{ID: r.id, Step: "语音 · " + text})
			}
		})
		defer turn.Close()
		mdl = turn
	}
	answer, err := session.Submit(ctx, goal, source, mdl, target, h)
	return Reply{Message: answer}, err
}

func describe(f agent.Frame, a agent.Action) (string, error) {
	if err := a.Validate(f); err != nil {
		return "", err
	}
	if a.Ink != nil {
		return "网页临时标注 · " + a.String(), nil
	}
	if a.Point != nil {
		return fmt.Sprintf("在 %d × %d 的网页截图上执行 %s", f.Width, f.Height, a.String()), nil
	}
	if a.Op == "scroll" {
		return fmt.Sprintf("滚动 %d 像素", a.Target), nil
	}
	if a.Op == "press" || a.Op == "hotkey" {
		return "按键 " + a.Value, nil
	}
	if a.Op == "type" && a.Target == 0 {
		return fmt.Sprintf("在当前输入框键入 %q", a.Value), nil
	}
	c, ok := f.Control(a.Target)
	if !ok {
		return "", agent.ErrStale
	}
	if a.Op == "select" {
		return fmt.Sprintf("在下拉框 #%d「%s」选择 %q", c.ID, c.Name, a.Value), nil
	}
	verb := map[string]string{"click": "点击", "move": "移动到", "type": "点击并输入到", "double_click": "双击", "right_click": "右键点击"}[a.Op]
	action := fmt.Sprintf("%s #%d「%s」", verb, c.ID, strings.TrimSpace(c.Name))
	if a.Op == "type" {
		action += fmt.Sprintf("，内容为 %q", a.Value)
	}
	return action, nil
}
