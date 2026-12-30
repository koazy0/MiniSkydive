// SPDX-License-Identifier: Apache-2.0
// Adapted from MiG-NJU/MiniSkydive test_frame_retention.py.
package history

import (
	"miniskydive-go/agent"
	"path/filepath"
	"testing"
	"time"
)

func TestPrunePreservesTimelineAndFloor(t *testing.T) {
	for _, c := range []struct {
		name string
		p    Retention
		keep int
	}{{"count", Retention{MaxFiles: 4}, 3}, {"bytes", Retention{MaxBytes: 9, MinKeep: 2}, 2}, {"age", Retention{MaxAge: time.Hour}, 1}} {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "t.db")
			ctx := t.Context()
			db, e := OpenWithRetention(path, c.p)
			if e != nil {
				t.Fatal(e)
			}
			for i := 1; i <= 5; i++ {
				if e = db.Append(ctx, agent.Record{ID: i, Goal: "saved", At: time.Now().Add(-2 * time.Hour), Frame: agent.Frame{JPEG: []byte("jpeg")}}); e != nil {
					t.Fatal(e)
				}
			}
			scope := db.scope
			db.Close()
			db, e = OpenWithRetention(path, c.p)
			if e != nil {
				t.Fatal(e)
			}
			defer db.Close()
			db.scope = scope
			var files, size int
			if e = db.db.QueryRow("select files,bytes from frame_totals").Scan(&files, &size); e != nil || files != c.keep || size != 4*c.keep {
				t.Fatal(files, size, e)
			}
			got, e := db.Recall(ctx, agent.Query{Keyword: "saved"})
			if e != nil || len(got) != 4 || got[0].Frame.JPEG != nil || string(got[3].Frame.JPEG) != "jpeg" {
				t.Fatal(got, e)
			}
		})
	}
}
