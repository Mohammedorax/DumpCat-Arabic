package store

import "database/sql"

// SchedulerLastRun only needs the latest nonqueued start time for catch-up.
func (s *Store) SchedulerLastRun(jobID int64) *Run {
	var started int64
	err := s.db.QueryRow("SELECT started_at FROM runs WHERE job_id=? AND status NOT IN ('queued') ORDER BY started_at DESC,id DESC LIMIT 1", jobID).Scan(&started)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return s.LastRun(jobID)
	}
	return &Run{StartedAt: fromTS(started)}
}

// SchedulerLastSuccess returns only the fields used to schedule verification.
func (s *Store) SchedulerLastSuccess(jobID int64, method string) *Run {
	r, err := s.verificationSummary("WHERE job_id=? AND method=? AND status IN ('success','partial') ORDER BY started_at DESC,id DESC LIMIT 1", jobID, method)
	if err != nil && err != sql.ErrNoRows {
		return s.LastSuccessfulRun(jobID, method)
	}
	return r
}

// SchedulerLastCheck includes failed checks and excludes unfinished checks.
func (s *Store) SchedulerLastCheck(jobID int64) *Run {
	r, err := s.verificationSummary("WHERE job_id=? AND verify_status IN ('ok','failed') AND verified_at IS NOT NULL ORDER BY verified_at DESC,id DESC LIMIT 1", jobID)
	if err != nil && err != sql.ErrNoRows {
		return s.LastVerifiedRun(jobID)
	}
	return r
}

func (s *Store) verificationSummary(filter string, args ...any) (*Run, error) {
	var r Run
	var sid, verified sql.NullInt64
	if err := s.db.QueryRow("SELECT id,server_id,method,verify_status,verified_at FROM runs "+filter, args...).Scan(&r.ID, &sid, &r.Method, &r.VerifyStatus, &verified); err != nil {
		return nil, err
	}
	r.ServerID, r.VerifiedAt = fromNullID(sid), fromNullTS(verified)
	return &r, nil
}
