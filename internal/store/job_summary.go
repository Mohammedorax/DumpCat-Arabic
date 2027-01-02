package store

import (
	"database/sql"
	"time"
)

// JobRunSummary contains only the fields exposed by the job view.
type JobRunSummary struct {
	ID           int64
	Status, Type string
	StartedAt    time.Time
	FinishedAt   *time.Time
	SizeBytes    int64
	Error        string
}

// LastRunSummary follows LastRun ordering, without loading large manifests,
// decrypting credentials or fetching locations that the job view discards.
func (s *Store) LastRunSummary(jobID int64) *JobRunSummary {
	var r JobRunSummary
	var started int64
	var finished sql.NullInt64
	err := s.db.QueryRow(`SELECT id,status,type,started_at,finished_at,size_bytes,error FROM runs
 WHERE job_id=? AND status NOT IN ('queued')
 ORDER BY started_at DESC,id DESC LIMIT 1`, jobID).Scan(&r.ID, &r.Status, &r.Type, &started, &finished, &r.SizeBytes, &r.Error)
	if err != nil {
		return nil
	}
	r.StartedAt = fromTS(started)
	r.FinishedAt = fromNullTS(finished)
	return &r
}
