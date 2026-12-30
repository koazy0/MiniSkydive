// SPDX-License-Identifier: Apache-2.0
package history

import (
	"miniskydive-go/agent"
	"path/filepath"
	"testing"
	"time"
)

func TestExplicitRestartScopeAndDetach(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	ctx := t.Context()
	resume := func(origin string) (*Store, agent.ResumeState) {
		s, e := Open(path)
		if e != nil {
			t.Fatal(e)
		}
		init, e := s.Resume(ctx, []string{"study", origin})
		if e != nil {
			t.Fatal(e)
		}
		return s, init
	}
	s, _ := resume("a")
	if e := s.Append(ctx, agent.Record{ID: 3, Kind: "input.text", At: time.Now(), Turn: agent.Turn{Round: 2, Result: "remember 9443"}, Frame: agent.Frame{Seq: 42, JPEG: []byte("raw")}}); e != nil {
		t.Fatal(e)
	}
	s.Close()
	other, o := resume("b")
	if o.Entry != 0 {
		t.Fatal("origin leak")
	}
	other.Close()
	restored, h := resume("a")
	if h.Entry != 3 || h.Round != 2 || h.Seq != 42 || len(h.Recent) != 1 || h.Recent[0].Frame.JPEG != nil {
		t.Fatal(h)
	}
	got, e := restored.Recall(ctx, agent.Query{Keyword: "9443"})
	if e != nil || len(got) != 1 || string(got[0].Frame.JPEG) != "raw" {
		t.Fatal(got, e)
	}
	if e = restored.Detach(); e != nil {
		t.Fatal(e)
	}
	restored.Close()
	clean, c := resume("a")
	defer clean.Close()
	if c.Entry != 0 {
		t.Fatal("reset did not detach")
	}
}
