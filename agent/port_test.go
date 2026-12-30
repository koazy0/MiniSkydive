// SPDX-License-Identifier: Apache-2.0
// Go regression scenarios adapted from tests/test_runtime_and_watch.py and
// tests/test_memory_and_history.py. See NOTICE.
package agent

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"strings"
	"testing"
	"time"

	"miniskydive-go/internal/prompts"
)

type cleaningModel struct {
	*fake
	count int
	clean func(State) (Cleanup, error)
}

func (m *cleaningModel) CleanupWatches(_ context.Context, st State) (Cleanup, error) {
	m.count++
	return m.clean(st)
}

func TestNestedWatchCleanup(t *testing.T) {
	m := &cleaningModel{fake: &fake{}}
	m.stream = func(ctx context.Context, st State, y func(string) error) error {
		q := st.Current.Query
		if !strings.Contains(q, "Trigger: proactive_screen_change") || !strings.Contains(q, "changed_area=100.0%") {
			t.Fatal(q)
		}
		if m.count == 0 {
			if !strings.Contains(q, "编译和下载") {
				t.Fatal(q)
			}
			return y("say \"编译完成\"\ndone")
		}
		if m.count != 1 || !strings.Contains(q, "- 等待下载") || strings.Contains(q, "编译") || len(st.Prefix) != 2 {
			t.Fatal(q)
		}
		return y("say \"下载完成\"\ndone")
	}
	m.clean = func(st State) (Cleanup, error) {
		if !strings.HasPrefix(st.Current.Query, "[MODE: LOW_THINK_STATE_CLEANUP]") || len(st.Current.Images) != 0 {
			t.Fatal(st.Current.Query)
		}
		if m.count == 1 {
			m.revision.Add(1)
			return Cleanup{Resolved: []string{"编译"}, Remaining: []string{"等待下载"}, Keep: true}, nil
		}
		return Cleanup{Resolved: []string{"等待下载"}}, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	s := NewSession(Config{WatchInterval: time.Millisecond})
	var alerts []string
	result, err := s.Submit(ctx, "编译和下载分别提醒", Watch, m, m, Hooks{Event: func(e Event) {
		if e.Type == "assistant.reply" {
			alerts = append(alerts, e.Text)
		}
	}})
	if err != nil || result != "下载完成" || strings.Join(alerts, ",") != "编译完成,下载完成" || m.count != 2 || len(s.activeWatches) != 0 || s.mem.epoch != 0 {
		t.Fatal(err, result, m.count, alerts)
	}
}

func TestPartialSafetyAndSilence(t *testing.T) {
	s := NewSession(Config{Settle: -1})
	m := &fake{}
	line := "noop"
	m.stream = func(ctx context.Context, st State, y func(string) error) error {
		if !strings.Contains(st.Current.Query, "Trigger: partial_speech") {
			t.Fatal(st.Current.Query)
		}
		return y(line)
	}
	m.review = func(st State) Decision { t.Fatal("partial entered planner"); return Decision{} }
	send := func(goal string) error {
		_, err := s.Submit(t.Context(), goal, Partial, m, m, Hooks{Approve: allow})
		return err
	}
	for range 30 {
		if err := send("准备打开"); err != nil {
			t.Fatal(err)
		}
	}
	if s.mem.epoch != 0 || len(s.mem.pairs) != 0 {
		t.Fatal("noop polluted history")
	}
	for _, line = range []string{"done", "press enter", "type \"ABC\"", "hotkey ctrl+a", "escalate"} {
		if !errors.Is(send("准备打开"), ErrDenied) {
			t.Fatal(line)
		}
	}
	line = "click 1"
	if !errors.Is(send("删除订单"), ErrDenied) {
		t.Fatal("destructive partial")
	}
	line = "click 1\nclick 1"
	if err := send("选中这里"); err != nil || m.clicks.Load() != 1 {
		t.Fatal(err, m.clicks.Load())
	}
}
func TestReviewThenRecallThenResume(t *testing.T) {
	m := &fake{}
	var system string
	n := 0
	m.stream = func(ctx context.Context, st State, y func(string) error) error {
		q := st.Current.Query
		if st.Step == 1 {
			system = st.System
			if !strings.Contains(q, "User request (text)") || !strings.Contains(system, "Windows desktop") {
				t.Fatal(q)
			}
			return y("escalate \"check history\"")
		}
		if !strings.Contains(q, "Execute the planner's next_action_plan: verify") || st.System != system || len(st.Prefix) != 3 {
			t.Fatal(q)
		}
		return y("done")
	}
	m.review = func(st State) Decision {
		n++
		q := st.Current.Query
		if !strings.HasPrefix(q, "[MODE: LOW_THINK_REFLECT]") || st.System != system {
			t.Fatal(q)
		}
		switch n {
		case 1:
			if !strings.Contains(q, "escalate \"check history\" -> ok") {
				t.Fatal(q)
			}
			return Decision{Continue: true, Plan: "recall_history turns 99"}
		case 2:
			if !strings.Contains(q, "[RECALLED HISTORY") || !strings.Contains(q, "No archived events") {
				t.Fatal(q)
			}
			return Decision{Continue: true, Plan: "verify"}
		}
		return Decision{Complete: true}
	}
	if _, err := Run(t.Context(), "recall", m, m, Hooks{}); err != nil || n != 3 {
		t.Fatal(err, n)
	}
}

func TestRetainInitialAndEstimate(t *testing.T) {
	if textTokens("你好") != 7 || textTokens("test") != 5 || textTokens("") != 0 {
		t.Fatal("estimate")
	}
	m := memory{budget: 4096, keepInitial: true}
	for i := 0; i < 17; i++ {
		m.append(Exchange{Query: strings.Repeat("中", 220), Reply: "OK", Initial: i == 0})
	}
	if !m.compact(90, 0) || !m.pairs[0].Initial || !strings.Contains(m.prefix()[1].Query, "ARCHIVED MEMORY SUMMARY") || !m.pending || m.epoch != 1 {
		t.Fatal(m.used, m.epoch)
	}
	if m.total() > m.budget {
		t.Fatal(m.total())
	}
	before := m.prefix()
	m.append(Exchange{Query: "hello", Reply: "world"})
	if !before[0].Initial || before[len(before)-1].Reply != "OK" {
		t.Fatal("prefix mutated")
	}
}
func TestMarkerAndCoordinates(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 200, 100)), nil); err != nil {
		t.Fatal(err)
	}
	raw := bytes.Clone(buf.Bytes())
	f := Frame{Width: 200, Height: 100, JPEG: buf.Bytes()}
	a, _ := Parse("drag 0 0 1000 1000")
	converted, e := pixels(a, f)
	if e != nil || *converted.End != (Point{199, 99}) || a.End.X != 1000 {
		t.Fatal(converted, e)
	}
	marked := markPointer(f, &Point{100, 50})
	dst, err := jpeg.Decode(bytes.NewReader(marked.JPEG))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := dst.At(100, 50).RGBA()
	if !bytes.Equal(f.JPEG, raw) || r <= g || r <= b {
		t.Fatal("bad marker")
	}
}
func TestMotionWaitCap(t *testing.T) {
	var b burst
	for i := 1; i <= 16; i++ {
		why := b.reason(result{motion: true, changed: true, waiting: true, lines: []string{"wait 400"}}, i, Config{}.defaults())
		if (why != "") != (i == 16) {
			t.Fatal(i, why)
		}
	}
}

type instantTarget struct{ *fake }

func (m instantTarget) Observe(ctx context.Context) (Frame, error) {
	f, e := m.fake.Observe(ctx)
	f.AllowLaunch = true
	f.Origin = "windows-desktop"
	return f, e
}
func TestInstantLaunchAndDedup(t *testing.T) {
	m := instantTarget{&fake{}}
	s := NewSession(Config{Settle: -1})
	m.stream = func(context.Context, State, func(string) error) error { t.Fatal("unnecessary model call"); return nil }
	for range 2 {
		if _, err := s.Submit(t.Context(), "请打开画图", Partial, m, m, Hooks{Approve: allow}); err != nil {
			t.Fatal(err)
		}
	}
	if m.clicks.Load() != 1 || len(s.mem.pairs) != 1 || s.mem.pairs[0].Reply != "open_app \"Paint\"" {
		t.Fatal(m.clicks.Load())
	}
	for _, p := range []string{"file:///abc", "https://a.example/\n", "javascript:data", "https://user@host/", "https://bad\\evil"} {
		if WebURL(p) {
			t.Fatal(p)
		}
	}
	for _, item := range [][3]string{{"windows", "打开微信", "WeChat"}, {"macos", "打开Safari", "Safari"}, {"android", "打开QQ音乐", ""}, {"android", "打开QQ", "QQ"}, {"linux", "打开画图", ""}, {"linux", "打开VS Code", "Visual Studio Code"}, {"android", "打开支付宝", ""}, {"windows", "打开 GitHub", "https://github.com"}} {
		_, v := prompts.Instant(item[1], item[0], true)
		if item[2] != v {
			t.Fatal(item, v)
		}
	}
}
