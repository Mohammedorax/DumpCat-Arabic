package store

import (
	"database/sql"
	"time"
)

// JobRunMetrics holds only the run fields used by a Prometheus scrape.
type JobRunMetrics struct {
	Method                string
	SuccessAt             *time.Time
	SizeBytes, RawBytes   int64
	StartedAt, FinishedAt *time.Time
	Status                string
	VerifiedAt            *time.Time
	VerifyStatus          string
}

// LatestJobMetrics mirrors LastSuccessfulRun, LastFinishedRun and LastVerifiedRun
// in one statement. Keep their independent filters and ID tie-breaks. Selecting
// only these columns avoids reading file manifests, credentials and locations.
func (s *Store) LatestJobMetrics() (map[int64]JobRunMetrics, error) {
	rows, err := s.db.Query(`SELECT j.id,j.method,
  good.started_at,good.size_bytes,good.raw_bytes,
  last.started_at,last.finished_at,last.status,
  verified.verified_at,verified.verify_status
 FROM jobs j
 LEFT JOIN runs good ON good.id=(
  SELECT id FROM runs WHERE job_id=j.id AND method=j.method AND status IN ('success','partial')
  ORDER BY started_at DESC,id DESC LIMIT 1)
 LEFT JOIN runs last ON last.id=(
  SELECT id FROM runs WHERE job_id=j.id AND status NOT IN ('queued','running')
  ORDER BY started_at DESC,id DESC LIMIT 1)
 LEFT JOIN runs verified ON verified.id=(
  SELECT id FROM runs WHERE job_id=j.id AND verify_status IN ('ok','failed') AND verified_at IS NOT NULL
  ORDER BY verified_at DESC,id DESC LIMIT 1)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[int64]JobRunMetrics)
	for rows.Next() {
		var id int64
		var m JobRunMetrics
		var success, size, raw, start, finish, verified sql.NullInt64
		var status, verification sql.NullString
		if err := rows.Scan(&id, &m.Method, &success, &size, &raw, &start, &finish, &status, &verified, &verification); err != nil {
			return nil, err
		}
		m.SuccessAt, m.SizeBytes, m.RawBytes = fromNullTS(success), size.Int64, raw.Int64
		m.StartedAt, m.FinishedAt, m.Status = fromNullTS(start), fromNullTS(finish), status.String
		m.VerifiedAt, m.VerifyStatus = fromNullTS(verified), verification.String
		out[id] = m
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
