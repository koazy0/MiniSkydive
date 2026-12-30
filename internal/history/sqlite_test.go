package history

import (
	"path/filepath"
	"testing"
	"time"

	"miniskydive-go/agent"
)

func TestArchiveScopeAndRawFrame(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	if err = db.Append(ctx, agent.Record{ID: 1, At: time.Now(), Frame: agent.Frame{JPEG: []byte("jpeg"), Revision: "private"}}); err != nil {
		t.Fatal(err)
	}
	got, err := db.Recall(ctx, agent.Query{})
	if err != nil || len(got) != 1 || got[0].Frame.Revision != "" || string(got[0].Frame.JPEG) != "jpeg" {
		t.Fatal(got, err)
	}
	other, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if got, err = other.Recall(ctx, agent.Query{}); len(got) != 0 || err != nil {
		t.Fatal(got, err)
	}
}
