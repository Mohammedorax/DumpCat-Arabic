package store

import (
	"context"
	"errors"
	"fmt"
)

// Only runs explicitly armed by this version are eligible. Older catalogs,
// deliberately canceled runs and restores are never automatically replayed.
type SQLRestart struct {
	ID       int64
	Plan     string
	Attempts int
}

// DisarmSQLRestart fences stale restart claims before an explicit
// cancellation is acknowledged. The worker owns final status and cleanup.
func (s *Store) DisarmSQLRestart(ctx context.Context, id int64) error {
	err := s.durableSQL(ctx, `UPDATE runs SET sql_plan='' WHERE id=? AND method=? AND sql_plan<>''`, id, MethodMSSQL)
	if errors.Is(err, ErrNotFound) {
		return nil // Non-SQL backup, already disarmed or sealed.
	}
	return err
}

func (s *Store) StopSQLRestart(p SQLRestart, msg string) error {
	return updatedCatalogRow(s.db.Exec(`UPDATE runs SET status=`+interruptedRunStatus+`,
 finished_at=?,error=?,sql_plan='',verify_status='',verified_at=NULL,verify_msg=''
 WHERE id=? AND sql_plan=? AND sql_plan<>'' AND sql_attempts=? AND status IN ('queued','running')`, now(), msg, p.ID, p.Plan, p.Attempts))
}

func (s *Store) InterruptedSQL() ([]SQLRestart, error) {
	rows, err := s.db.Query("SELECT id,sql_plan,sql_attempts FROM runs WHERE method=? AND sql_plan<>'' AND status IN ('queued','running') ORDER BY id", MethodMSSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SQLRestart
	for rows.Next() {
		var p SQLRestart
		if err := rows.Scan(&p.ID, &p.Plan, &p.Attempts); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Run this statement on the same connection with FULL durability, then
// restore the normal WAL policy. This flushes prior WAL frames as well.
func (s *Store) durableSQL(ctx context.Context, q string, args ...any) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "PRAGMA synchronous=FULL"); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), "PRAGMA synchronous=NORMAL")
	return updatedCatalogRow(conn.ExecContext(ctx, q, args...))
}

func (s *Store) SaveSQLPart(ctx context.Context, id int64, db, part string) error {
	return s.durableSQL(ctx, `INSERT INTO sql_backup_parts(run_id,dbname,part)
 SELECT id,?,? FROM runs WHERE id=? AND status='running' AND sql_plan<>''
 ON CONFLICT(run_id,dbname) DO UPDATE SET part=excluded.part`, db, part, id)
}

func (s *Store) SQLParts(id int64) (map[string]string, error) {
	rows, err := s.db.Query("SELECT dbname,part FROM sql_backup_parts WHERE run_id=?", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var db, part string
		if err := rows.Scan(&db, &part); err != nil {
			return nil, err
		}
		out[db] = part
	}
	return out, rows.Err()
}

// Forget only the provisional catalog rows. A previous destination may
// contain a complete archive or unrelated files, so never remove its bytes.
func (s *Store) ClaimSQLRestart(p SQLRestart) error {
	if p.Plan == "" {
		return ErrNotFound
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = updatedCatalogRow(tx.Exec(`UPDATE runs SET sql_attempts=sql_attempts+1,status='queued',
 finished_at=NULL,verify_status='',verified_at=NULL,verify_msg='',error=''
 WHERE id=? AND sql_attempts=? AND sql_plan=? AND method=? AND status IN ('queued','running')`, p.ID, p.Attempts, p.Plan, MethodMSSQL)); err != nil {
		return err
	}
	if _, err = tx.Exec("DELETE FROM run_locations WHERE run_id=?", p.ID); err != nil {
		return err
	}
	return tx.Commit()
}

// Do not authorize any native cleanup until the success record and the
// per-destination verification results are durable.
func (s *Store) SealSQL(ctx context.Context, id int64, expected int) error {
	if expected < 1 {
		return errors.New("no SQL backup destination")
	}
	err := s.durableSQL(ctx, `UPDATE runs SET sql_plan='' WHERE id=? AND method=? AND sql_plan<>''
 AND status='success' AND verify_status='ok'
 AND (SELECT count(*) FROM run_locations WHERE run_id=runs.id)=?
 AND NOT EXISTS(SELECT 1 FROM run_locations WHERE run_id=runs.id AND (storage_id IS NULL OR status<>'ok' OR verification<>'ok'))`, id, MethodMSSQL, expected)
	if err != nil {
		return fmt.Errorf("cannot seal verified SQL backup: %w", err)
	}
	return nil
}

func (s *Store) ClearSQLParts(id int64) error {
	_, err := s.db.Exec("DELETE FROM sql_backup_parts WHERE run_id=? AND EXISTS(SELECT 1 FROM runs WHERE id=? AND status NOT IN ('queued','running'))", id, id)
	return err
}
