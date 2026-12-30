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
	purpose := "处理任务"
	if source == agent.Partial {
		purpose = "在说话期间尝试一步准备，实际动作仍需确认"
	}
	if source == agent.Watch {
		purpose = "只读观察变化并提醒，最长 4 分钟"
	}
	info := "本次指令、站点、控件与提示文字，以及同一会话历史。"
	if vision {
		info += "包括当前标签页可见区域截图，可能含有敏感内容。"
	}
	if native {
		info = "将连续采集所有显示器的可见画面，包括其他应用。截图、指令和同会话历史将发送至模型。请先关闭敏感内容。"
		if source == agent.Watch {
			info += "本次只读，不操作系统鼠标。"
		} else {
			info += "逐次确认后可临时标注、操作鼠标及键盘、打开 HTTP(S) 网页或启动白名单内应用（如浏览器、记事本和画图）。按 Esc 停止。"
		}
	}
	if archive {
		info += "本次操作、复核和页面记录将以明文存入本机 history.db。"
		if strings.TrimSpace(os.Getenv("MINISKYDIVE_HISTORY_KEY")) != "" {
			info += "已启用记忆恢复。允许向模型发送同一记忆名称、站点和模型配置下的历史内容，可能包含上次会话的截图。"
		}
	}
	useLive := s.live != nil && vision && (source == agent.Text || r.voice != nil)
	if useLive {
		info += " 实时模型 " + s.live.Host() + " 将接收任务和连续画面。"
		if r.voice != nil {
			info += " 同时发送这次语音。"
		}
	}
	question := fmt.Sprintf("%s\n允许发送到 %s（%s）以%s？\n%s", tab.Origin, s.client.Host, s.name, purpose, info)
	if err := s.confirm(ctx, r, question); err != nil {
		return Reply{}, err
	}
	var target agent.Target
	if native {
		screen, err := desktop.Open(s.window(), source != agent.Watch && tab.ID == desktop.DriveID)
		if err != nil {
			return Reply{}, err
		}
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
