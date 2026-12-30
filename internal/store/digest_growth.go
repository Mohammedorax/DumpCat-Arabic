package store

import (
	"database/sql"
	"time"
)

// DigestGrowth projects the three independent lookups for a job. Freshness
// follows the current method. Size history includes retained and deleted
// full backups across methods, strictly before each reporting boundary.
func (s *Store) DigestGrowth(jobID int64, method string, from, to time.Time) (latest *time.Time, size, previous int64) {
	const full = `(SELECT size_bytes FROM runs WHERE job_id=? AND type='full' AND started_at<? AND size_bytes>0 AND status IN ('success','partial','deleted') ORDER BY started_at DESC,id DESC LIMIT 1)`
	var success, current, prev sql.NullInt64
	err := s.db.QueryRow(`SELECT
 (SELECT started_at FROM runs WHERE job_id=? AND method=? AND status IN ('success','partial') ORDER BY started_at DESC,id DESC LIMIT 1),`+full+","+full,
		jobID, method, jobID, to.Unix(), jobID, from.Unix()).Scan(&success, &current, &prev)
	if err == nil {
		return fromNullTS(success), current.Int64, prev.Int64
	}
	// Keep the independent lookups available if the projection fails.
	if r := s.LastSuccessfulRun(jobID, method); r != nil {
		latest = &r.StartedAt
	}
	if r := s.LastFullBefore(jobID, to); r != nil {
		size = r.SizeBytes
	}
	if r := s.LastFullBefore(jobID, from); r != nil {
		previous = r.SizeBytes
	}
	return
}
