// SPDX-License-Identifier: Apache-2.0
// SQLite adaptation of MiniSkydive's low-water frame pruning. See NOTICE.
package history

import (
	"context"
	"database/sql"
	"time"
)

type Retention struct {
	MaxFiles, MinKeep int
	MaxBytes          int64
	MaxAge            time.Duration
}

func (*Store) DetailedHistory() {}

// Maintain counters in the writing transaction. The image list is scanned
// only at startup, on overflow, or during an age sweep.
const statsSchema = `
CREATE TABLE IF NOT EXISTS frame_totals(singleton INTEGER PRIMARY KEY CHECK(singleton=1), files INTEGER, bytes INTEGER);
INSERT OR REPLACE INTO frame_totals SELECT 1,count(*),coalesce(sum(length(image)),0) FROM timeline WHERE image IS NOT NULL;
CREATE TRIGGER IF NOT EXISTS frame_add AFTER INSERT ON timeline WHEN NEW.image IS NOT NULL BEGIN
 UPDATE frame_totals SET files=files+1,bytes=bytes+length(NEW.image);END;
CREATE TRIGGER IF NOT EXISTS frame_drop AFTER DELETE ON timeline WHEN OLD.image IS NOT NULL BEGIN
 UPDATE frame_totals SET files=files-1,bytes=bytes-length(OLD.image);END;
CREATE TRIGGER IF NOT EXISTS frame_prune AFTER UPDATE OF image ON timeline WHEN OLD.image IS NOT NULL AND NEW.image IS NULL BEGIN
 UPDATE frame_totals SET files=files-1,bytes=bytes-length(OLD.image);END;`

func (s *Store) prune(ctx context.Context, tx *sql.Tx, now time.Time) error {
	policy := s.policy
	sweep := now.Sub(s.lastSweep) >= time.Minute
	// Keep the previous Go edition's separate seven-day privacy ceiling.
	if sweep {
		if _, err := tx.ExecContext(ctx, "DELETE FROM timeline WHERE stamp<?", now.Add(-7*24*time.Hour).Unix()); err != nil {
			return err
		}
		s.lastSweep = now
	}
	var files int
	var size int64
	if err := tx.QueryRowContext(ctx, "SELECT files,bytes FROM frame_totals").Scan(&files, &size); err != nil {
		return err
	}
	floor := max(1, policy.MinKeep)
	if files <= floor {
		return nil
	}
	countOver := policy.MaxFiles > 0 && files > policy.MaxFiles
	bytesOver := policy.MaxBytes > 0 && size > policy.MaxBytes
	if !countOver && !bytesOver && !(sweep && policy.MaxAge > 0) {
		return nil
	}
	countLimit, byteLimit, old := files, size, int64(0)
	if countOver {
		countLimit = policy.MaxFiles * 85 / 100
	}
	if bytesOver {
		byteLimit = policy.MaxBytes * 85 / 100
	}
	if policy.MaxAge > 0 {
		old = now.Add(-policy.MaxAge).Unix()
	}
	_, err := tx.ExecContext(ctx, `UPDATE timeline SET image=NULL WHERE id IN (
 SELECT id FROM (SELECT id,stamp,row_number() OVER (ORDER BY id DESC) AS n,
 sum(length(image)) OVER (ORDER BY id DESC) AS b FROM timeline WHERE image IS NOT NULL)
 WHERE n>? AND (n>? OR b>? OR stamp<?))`, floor, countLimit, byteLimit, old)
	return err
}
