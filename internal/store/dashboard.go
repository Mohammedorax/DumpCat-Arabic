package store

import "database/sql"

// DashboardRuns returns partial records only for dashboard health and
// RecoveryCoverage. Match LastRun and LastSuccessfulRun independently,
// without loading file manifests, credentials, metadata or locations.
func (s *Store) DashboardRuns(jobID int64, method string) (latest, success *Run) {
	var last Run
	var started int64
	var goodID, goodStarted, server sql.NullInt64
	var status, verification, databases sql.NullString
	err := s.db.QueryRow(`SELECT l.status,l.started_at,l.size_bytes,l.error,
 g.id,g.started_at,g.server_id,g.status,g.verify_status,g.databases
 FROM runs l LEFT JOIN runs g ON g.id=(
   SELECT id FROM runs WHERE job_id=? AND method=? AND status IN ('success','partial')
   ORDER BY started_at DESC,id DESC LIMIT 1)
 WHERE l.job_id=? AND l.status NOT IN ('queued')
 ORDER BY l.started_at DESC,l.id DESC LIMIT 1`, jobID, method, jobID).
		Scan(&last.Status, &started, &last.SizeBytes, &last.Error,
			&goodID, &goodStarted, &server, &status, &verification, &databases)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		// A projection error should not hide both independent histories.
		return s.LastRun(jobID), s.LastSuccessfulRun(jobID, method)
	}
	last.StartedAt = fromTS(started)
	if !goodID.Valid {
		return &last, nil
	}
	good := &Run{ID: goodID.Int64, StartedAt: fromTS(goodStarted.Int64), ServerID: fromNullID(server),
		Status: status.String, VerifyStatus: verification.String, Method: method}
	fromJSON(databases.String, &good.Databases)
	if good.Databases == nil {
		good.Databases = []DBEntry{}
	}
	return &last, good
}
