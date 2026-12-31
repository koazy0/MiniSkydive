// SPDX-License-Identifier: Apache-2.0
package agent

import (
	"context"
	"errors"
	"miniskydive-go/internal/prompts"
	"strings"
	"testing"
)

func TestDirectOpeningClause(t *testing.T) {
	const youtube = "https://www.youtube.com"
	for _, tc := range []struct{ text, browser, site string }{
		{"打开youtube 帮我看看第一位歌手最近在干什么", "", youtube},
		{"打开chrome  在youtube 看看 最新动态", "Google Chrome", youtube},
		{"请用 Edge 打开 GitHub", "Microsoft Edge", "https://github.com"},
		{"打开浏览器", "Browser", ""},
		{"启动火狐浏览器", "Firefox", ""},
		{"帮我打开浏览器，去油管搜视频", "Browser", youtube},
		{"打开 chrome.example.org/search?q=recent", "", "https://chrome.example.org/search?q=recent"},
		{"open https://example.org/path?x=1&y=2", "", "https://example.org/path?x=1&y=2"},
		{"告诉我如何打开 YouTube", "", ""},
		{"不要打开 Chrome", "", ""},
		{"打开 https://user@host/", "", ""},
		{"打开 youtube@evil.invalid", "", ""},
		{"打开 YouTube 并发送消息", "", ""},
		{"算了，还是看看另一个人吧", "", ""},
	} {
		b, u := prompts.DirectOpen(tc.text)
		if b != tc.browser || u != tc.site {
			t.Errorf("%q => %q, %q", tc.text, b, u)
		}
	}
	if canonicalApp("浏览器") != "Browser" || canonicalApp("browser") != "Browser" {
		t.Fatal("forced a specific browser")
	}
	if got := actionProgress(Action{Op: "open_url", Value: "https://www.example.com/search?q=private"}, Frame{}); got != "已打开 example.com" {
		t.Fatal(got)
	}
}

func TestChangeSubjectAfterOpeningWebsite(t *testing.T) {
	const first = "打开youtube 帮我看看第一位歌手最近在干什么"
	const next = "算了 还是看看第二位歌手在干什么吧"
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := NewSession(Config{Settle: -1})
	defer s.Close()
	m := instantTarget{&fake{}}
	var actions []Action
	h := Hooks{Approve: func(ctx context.Context, f Frame, a Action) error { actions = append(actions, a); return ctx.Err() }}
	m.stream = func(ctx context.Context, st State, emit func(string) error) error {
		if st.Step != 2 || st.Goal != first || len(st.Prefix) == 0 {
			t.Fatal("lost the original task", st.Step, st.Goal)
		}
		s.Pause(true)
		cancel()
		return emit("click 1\n")
	}
	if _, err := s.Submit(ctx, first, Text, m, m, h); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(actions) != 1 || actions[0].Op != "open_url" || actions[0].Value != "https://www.youtube.com" {
		t.Fatal(actions)
	}
	called := false
	m.stream = func(_ context.Context, st State, emit func(string) error) error {
		called = true
		if st.Step != 1 || st.Goal != next || !strings.Contains(st.Current.Query, "interrupted the previous task") {
			t.Fatal("missing new task context", st.Step, st.Goal)
		}
		keptSite := false
		for _, p := range st.Prefix {
			keptSite = keptSite || strings.Contains(p.Reply, "youtube.com")
		}
		if !keptSite {
			t.Fatal("lost active website")
		}
		return emit("done \"已换搜索目标\"\n")
	}
	if _, err := s.Submit(t.Context(), next, Text, m, m, h); err != nil {
		t.Fatal(err)
	}
	if !called || m.clicks.Load() != 1 || len(actions) != 1 {
		t.Fatal("unexpected old click or relaunch", actions)
	}
}

func TestDirectOpenStillNeedsPermission(t *testing.T) {
	m := instantTarget{&fake{}}
	m.stream = func(context.Context, State, func(string) error) error { t.Fatal("unexpected model call"); return nil }
	s := NewSession(Config{Settle: -1})
	defer s.Close()
	_, err := s.Submit(t.Context(), "打开浏览器", Text, m, m, Hooks{Approve: func(_ context.Context, _ Frame, a Action) error {
		if a.Op != "open_app" || a.Value != "Browser" {
			t.Fatal(a)
		}
		return ErrDenied
	}})
	if !errors.Is(err, ErrDenied) || m.clicks.Load() != 0 {
		t.Fatal("approval bypass", err)
	}
}
