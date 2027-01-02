package store

// BinlogStartRuns reads only the fields used by the MySQL archiver to
// locate the oldest required log. Only individual mysqldump snapshots
// can carry per-database positions. Preserve RetentionCandidates ordering.
func (s *Store) BinlogStartRuns(jobID int64) ([]Run, error) {
	rows, err := s.db.Query("SELECT method,meta,databases FROM runs WHERE job_id=? AND status IN ('success','partial') ORDER BY started_at DESC,id DESC", jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		var r Run
		var meta, databases string
		if err := rows.Scan(&r.Method, &meta, &databases); err != nil {
			return nil, err
		}
		fromJSON(meta, &r.Meta)
		if r.Method == MethodMysqldump && r.Meta["single_file"] != true {
			fromJSON(databases, &r.Databases)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
