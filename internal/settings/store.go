// Package settings 只存储桌面偏好，不保存对话、网址或页面内容。
package settings

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

type Store struct{ db *sql.DB }

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`PRAGMA busy_timeout = 3000;
 CREATE TABLE IF NOT EXISTS shortcuts (
 id INTEGER PRIMARY KEY CHECK (id=1), wake TEXT NOT NULL, talk TEXT NOT NULL,
 send INTEGER NOT NULL, address TEXT NOT NULL, model TEXT NOT NULL, protected BLOB
 );
 CREATE TABLE IF NOT EXISTS preferences (
  id INTEGER PRIMARY KEY CHECK (id=1),
  cdp_port INTEGER NOT NULL CHECK (cdp_port BETWEEN 1024 AND 65535)
 )`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

// LastPort 返回零表示用户还没有选择调试端口。
func (s *Store) LastPort(ctx context.Context) (int, error) {
	var port int
	err := s.db.QueryRowContext(ctx, "SELECT cdp_port FROM preferences WHERE id=1").Scan(&port)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return port, err
}

func (s *Store) SavePort(ctx context.Context, port int) error {
	if port < 1024 || port > 65535 {
		return errors.New("端口范围为 1024 到 65535")
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO preferences(id,cdp_port) VALUES (1,?)
 ON CONFLICT(id) DO UPDATE SET cdp_port=excluded.cdp_port`, port)
	return err
}

// ServiceShutdown 由 Wails 在退出时调用。
func (s *Store) ServiceShutdown() error { return s.db.Close() }
