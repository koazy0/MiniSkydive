// SPDX-License-Identifier: Apache-2.0
// SQLite adaptation of MiG-NJU/MiniSkydive context/history_store.py. See NOTICE.
// Package history implements an opt-in, bounded session archive.
// The app restores a named conversation only after explicit opt-in.
package history

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"miniskydive-go/agent"
)

type Store struct {
	linked    bool
	db        *sql.DB
	scope     string
	mu        sync.Mutex
	policy    Retention
	lastSweep time.Time
}

func Open(path string) (*Store, error) {
	return OpenWithRetention(path, Retention{MaxFiles: 4000, MaxBytes: 1 << 30, MinKeep: 64})
}
func OpenWithRetention(path string, policy Retention) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA busy_timeout=2000;
 CREATE TABLE IF NOT EXISTS timeline (
   id INTEGER PRIMARY KEY, session TEXT NOT NULL, entry INTEGER NOT NULL,
   stamp INTEGER NOT NULL, data BLOB NOT NULL, image BLOB,
   UNIQUE(session,entry)
 );
 CREATE INDEX IF NOT EXISTS by_session ON timeline(session,id);CREATE INDEX IF NOT EXISTS by_age ON timeline(stamp);` + statsSchema)
	if err != nil {
		db.Close()
		return nil, err
	}
	store := &Store{db: db, scope: rand.Text(), policy: policy}
	tx, err := db.Begin()
	if err == nil {
		defer tx.Rollback()
		err = store.prune(context.Background(), tx, time.Now())
		if err == nil {
			err = tx.Commit()
		}
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) Close() error { return s.db.Close() }
func (s *Store) Append(ctx context.Context, r agent.Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO timeline(session,entry,stamp,data,image) VALUES(?,?,?,?,?)`, s.scope, r.ID, r.At.Unix(), data, r.Frame.JPEG)
	if err != nil {
		return err
	}
	if err = s.prune(ctx, tx, time.Now()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Recall(ctx context.Context, q agent.Query) ([]agent.Record, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT data FROM timeline WHERE session=? ORDER BY id", s.scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []agent.Record
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var r agent.Record
		if err := json.Unmarshal(raw, &r); err != nil {
			return nil, err
		}
		items = append(items, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	result := agent.Select(items, q)
	for i := range result {
		if err := s.db.QueryRowContext(ctx, "SELECT image FROM timeline WHERE session=? AND entry=?", s.scope, result[i].ID).Scan(&result[i].Frame.JPEG); err != nil {
			return nil, err
		}
	}
	return result, nil
}
