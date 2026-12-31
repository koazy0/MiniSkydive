//go:build windows

package assistant

import (
	"context"
	"errors"

	"miniskydive-go/internal/browser"
	"miniskydive-go/internal/desktop"
	"miniskydive-go/internal/prompts"
)

// SuggestWebsite uses the local site list. No page is opened until the user
// submits the address form.
func (s *Service) SuggestWebsite(task string) string {
	if _, address := prompts.DirectOpen(task); address != "" {
		return address
	}
	return ""
}

func (s *Service) OpenWebsite(ctx context.Context, kind string, port int, address string) (browser.Tab, error) {
	s.mu.Lock()
	blocked := s.closing || s.active != nil || s.window == nil
	s.mu.Unlock()
	if blocked {
		return browser.Tab{}, errors.New("请先停止当前任务。")
	}
	return browser.OpenWebsite(ctx, kind, port, address)
}

func (s *Service) DesktopApps() []string {
	apps := desktop.AvailableApps()
	for i, name := range apps {
		apps[i] = desktop.DisplayName(name)
	}
	return apps
}
