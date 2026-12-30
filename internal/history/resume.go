// SPDX-License-Identifier: Apache-2.0
// Opt-in persistence inspired by MiniSkydive's unified desktop history.
package history

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"miniskydive-go/agent"
	"slices"
	"time"
)

// Bind a user-specified conversation to an origin and provider, independently
// of transient CDP tab IDs. The default Open() never resumes older sessions.
func (s *Store) Resume(ctx context.Context, identity []string) (agent.ResumeState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var saved agent.ResumeState
	if len(identity) == 0 || identity[0] == "" {
		return saved, errors.New("missing conversation key")
	}
	buf, e := json.Marshal(identity)
	if e != nil {
		return saved, e
	}
	key := sha256.Sum256(buf)
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return saved, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS conversations (key BLOB PRIMARY KEY, session TEXT NOT NULL)"); e != nil {
		return saved, e
	}
	if _, e = tx.ExecContext(ctx, "INSERT OR IGNORE INTO conversations(key,session) VALUES(?,?)", key[:], s.scope); e != nil {
		return saved, e
	}
	var scope string
	if e = tx.QueryRowContext(ctx, "SELECT session FROM conversations WHERE key=?", key[:]).Scan(&scope); e != nil {
		return saved, e
	}
	var first sql.NullInt64
	if e = tx.QueryRowContext(ctx, `SELECT min(stamp),coalesce(max(entry),0),coalesce(max(json_extract(CAST(data AS TEXT),'$.frame.seq')),0),coalesce(max(json_extract(CAST(data AS TEXT),'$.turn.round')),0) FROM timeline WHERE session=?`, scope).Scan(&first, &saved.Entry, &saved.Seq, &saved.Round); e != nil {
		return saved, e
	}
	if first.Valid {
		saved.First = time.Unix(first.Int64, 0)
	}
	rows, e := tx.QueryContext(ctx, `SELECT data FROM timeline WHERE session=? AND json_extract(CAST(data AS TEXT),'$.kind') IN ('input.text','input.voice','task.completed','task.stopped') ORDER BY id DESC LIMIT 12`, scope)
	if e != nil {
		return saved, e
	}
	defer rows.Close()
	for rows.Next() {
		var item agent.Record
		var raw []byte
		if e = rows.Scan(&raw); e != nil {
			return saved, e
		}
		if e = json.Unmarshal(raw, &item); e != nil {
			return saved, e
		}
		saved.Recent = append(saved.Recent, item)
	}
	if e = rows.Err(); e != nil {
		return saved, e
	}
	rows.Close()
	slices.Reverse(saved.Recent)
	if e = tx.Commit(); e != nil {
		return saved, e
	}
	s.scope = scope
	s.linked = true
	return saved, nil
}
func (s *Store) Detach() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.linked {
		return nil
	}
	_, err := s.db.Exec("DELETE FROM conversations WHERE session=?", s.scope)
	return err
}
