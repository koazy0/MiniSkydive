// SPDX-License-Identifier: Apache-2.0
// Regression cases adapted from MiniSkydive's time-window and action tests.
package agent

import (
	"context"
	"testing"
	"time"
)

func TestRecordedClockWindows(t *testing.T) {
	parse := func(s string) time.Time {
		d, err := time.Parse("2006-01-02 15:04", s)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	var list []Record
	for i, stamp := range []string{"2026-12-17 08:00", "2026-12-19 08:10", "2026-12-23 23:55", "2026-12-23 23:58", "2026-12-24 00:05"} {
		list = append(list, Record{ID: i + 1, At: parse(stamp), Frame: Frame{Seq: i + 1}})
	}
	for text, want := range map[string][]int{"23:50..00:10": {3, 4, 5}, "08:00 08:20": {2}, "23:52-23:59": {3, 4}, "23:55": {3, 4, 5}, "last 5m": {5}, "2026-12-23 23:56:00 2026-12-23 23:59:00": {4}, "03:00 04:00": {}, "frames 5 to 4": {4, 5}} {
		q, ok, err := ParseRecall("recall_history "+text, parse("2026-12-30 22:00"))
		got := Select(list, q)
		if !ok || err != nil || len(got) != len(want) {
			t.Fatal(text, err, len(got))
		}
		for i, n := range want {
			if got[i].ID != n {
				t.Fatal(text, got[i].ID, n)
			}
		}
	}
}
func TestAtomicStroke(t *testing.T) {
	f := Frame{Width: 101, Height: 201, JPEG: []byte{1}}
	for _, line := range []string{"stroke (1,2) (3,4)", "polyline 0 0 10 10", "circle 50 50 10 12", "ellipse 50 50 10 30 45 30"} {
		a, e := Parse(line)
		if e != nil || a.Ink != nil || a.Op != "stroke" || a.Validate(f) != nil {
			t.Fatal(line, a, e)
		}
		if line[0] == 'c' && (len(a.Path) != 13 || *a.Point != *a.End) {
			t.Fatal("unclosed circle")
		}
	}
	a, e := Parse("circle 50 50 30 ttl=800")
	if e != nil || a.Ink == nil {
		t.Fatal("styled shape was a physical action")
	}
	var d Decoder
	calls := 0
	emit := func(a Action) error {
		calls++
		v, err := pixels(a, f)
		if err != nil || len(v.Path) != 3 || v.Path[1] != (Point{50, 100}) || a.Path[1].X != 500 || v.Validate(f) != nil {
			t.Fatal(v, err)
		}
		return nil
	}
	if d.Feed("mouse_down 1 2\nmove 500 500\nmouse_", emit) != nil || calls != 0 {
		t.Fatal("partial action")
	}
	if d.Feed("up 1000 1000", emit) != nil || d.Finish(emit) != nil || calls != 1 {
		t.Fatal("unpaired stroke")
	}
	d = Decoder{}
	if d.Feed("mouse_down 10 15\n", emit) != nil || d.Finish(emit) == nil || calls != 1 {
		t.Fatal("dangling press")
	}
	a, _ = Parse("stroke 1 2 111 300 3 4")
	if a.Validate(f) == nil {
		t.Fatal("outside")
	}
	a, e = Parse("click 10 15 middle")
	if e != nil || a.Op != "middle_click" || a.Validate(f) != nil {
		t.Fatal("middle")
	}
}

type remoteFixture struct {
	Model
	key string
	ids []string
}

func (f *remoteFixture) CacheScope() string                        { return f.key }
func (f *remoteFixture) ReleaseMedia(_ context.Context, id string) { f.ids = append(f.ids, id) }
func (f *remoteFixture) ContextLimit(context.Context) int          { return 8192 }
func (f *remoteFixture) ImageDedup(context.Context) bool           { return true }
func TestCacheLifecycle(t *testing.T) {
	a, b := &remoteFixture{key: "a"}, &remoteFixture{key: "b"}
	s := NewSession(Config{})
	frame := Frame{JPEG: []byte{1}}
	s.negotiate(t.Context(), a, frame)
	first := s.media.ID
	s.Stop()
	if len(a.ids) > 0 {
		t.Fatal("interrupt released media")
	}
	s.negotiate(t.Context(), b, frame)
	if s.media.ID == first || len(a.ids) != 1 || a.ids[0] != first {
		t.Fatal("cross endpoint cache")
	}
	second := s.media.ID
	s.Close()
	s.Close()
	if len(b.ids) != 1 || b.ids[0] != second {
		t.Fatal("close failed")
	}
}
