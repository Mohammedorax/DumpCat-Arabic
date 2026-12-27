package store

import (
	"fmt"
	"time"
)

// Revisit only unresolved links. Match the originating job and driver; do
// not rewrite unrelated run metadata or a link that was already resolved.
func (s *Store) ReconcileImportedChains() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, field := range []string{"parent", "base"} {
		selectID := `SELECT p.id FROM runs p WHERE p.uuid=c.` + field + `_uuid AND p.id<>c.id
    AND p.job_uuid=c.job_uuid AND p.method=c.method AND p.status IN ('success','partial')
    AND p.started_at<=c.started_at`
		if field == "base" {
			selectID += " AND p.type='full'"
		} else {
			selectID += " AND (c.type<>'differential' OR p.type='full')"
		}
		if _, err = tx.Exec(`UPDATE runs AS c SET ` + field + `_id=(` + selectID + `)
   WHERE c.trigger='import' AND c.type IN ('differential','incremental') AND c.status IN ('success','partial')
     AND c.` + field + `_id IS NULL AND c.` + field + `_uuid<>''`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) RecordCopyCheck(id int64, problem string) error {
	status := "ok"
	if problem != "" {
		status = "failed"
	}
	return updatedCatalogRow(s.db.Exec("UPDATE run_locations SET verification=?, checked_at=?, check_error=? WHERE id=?", status, now(), problem, id))
}

// Only a pass on every registered destination merits a green run badge.
const refreshCopyChecksSQL = `UPDATE runs SET
 verify_status=CASE WHEN EXISTS(SELECT 1 FROM run_locations WHERE run_id=?1 AND verification='failed') THEN 'failed'
 WHEN NOT EXISTS(SELECT 1 FROM run_locations WHERE run_id=?1 AND verification='ok') THEN ''
 WHEN EXISTS(SELECT 1 FROM run_locations WHERE run_id=?1 AND (status<>'ok' OR verification<>'ok')) THEN 'partial' ELSE 'ok' END,
 verified_at=(SELECT NULLIF(MAX(checked_at),0) FROM run_locations WHERE run_id=?1),
 verify_msg='' WHERE id=?1`

func (s *Store) RefreshCopyChecks(id int64) error {
	_, err := s.db.Exec(refreshCopyChecksSQL, id)
	return err
}

func (s *Store) MaintenanceUntil() int64 {
	var until int64
	if v, ok := s.GetKV("maintenance_until"); ok {
		fmt.Sscan(v, &until)
	}
	return until
}
func (s *Store) MaintenanceActive() bool { return time.Now().Unix() < s.MaintenanceUntil() }
