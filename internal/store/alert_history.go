package store

import "database/sql"

// LastSuccessForAlert reads only the ID and start time used by the periodic
// freshness check and its recovery notification. Match LastSuccessfulRun,
// including partial backups and the ID tie-breaker.
func (s *Store) LastSuccessForAlert(jobID int64, method string) *Run {
	var id, started int64
	err := s.db.QueryRow(`SELECT id,started_at FROM runs
 WHERE job_id=? AND method=? AND status IN ('success','partial')
 ORDER BY started_at DESC,id DESC LIMIT 1`, jobID, method).Scan(&id, &started)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return s.LastSuccessfulRun(jobID, method)
	}
	return &Run{ID: id, StartedAt: fromTS(started)}
}
