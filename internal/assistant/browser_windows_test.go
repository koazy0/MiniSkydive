//go:build windows

package assistant

import (
	"testing"
)

func TestWebsiteSuggestionAndDesktopScope(t *testing.T) {
	s := &Service{}
	for _, text := range []string{"帮我打开youtube 看看今天的新闻", "打开 YouTube", "帮我打开油管"} {
		if site := s.SuggestWebsite(text); site != "https://www.youtube.com" {
			t.Errorf("%q suggested %q", text, site)
		}
	}
	for _, text := range []string{"今天有什么新闻", "关闭 YouTube", "打开记事本"} {
		if site := s.SuggestWebsite(text); site != "" {
			t.Fatalf("unexpected suggestion: %q", site)
		}
	}
	if _, err := s.OpenWebsite(t.Context(), "chrome", 9222, "https://example.invalid"); err == nil {
		t.Fatal("non-window client allowed")
	}
	s.window = func() uintptr { return 0 }
	s.active = &request{id: "busy"}
	if _, err := s.OpenWebsite(t.Context(), "chrome", 9222, "https://example.invalid"); err == nil {
		t.Fatal("cannot change tabs during a task")
	}
}
