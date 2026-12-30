package store

// PreferredVerifyLocation selects the first available local copy or the
// first available copy in location order. Use the current storage type,
// not the historical label recorded when the copy was created.
// Zero lets the caller fall back to checking all available copies.
func (s *Store) PreferredVerifyLocation(runID int64) int64 {
	var id int64
	err := s.db.QueryRow(`SELECT l.id FROM run_locations l
 JOIN runs r ON r.id=l.run_id
 LEFT JOIN storages s ON s.id=l.storage_id
 WHERE l.run_id=? AND l.status=? AND l.storage_id IS NOT NULL
 ORDER BY CASE WHEN s.type='local' THEN 0 ELSE 1 END, l.id
 LIMIT 1`, runID, LocOK).Scan(&id)
	if err != nil {
		return 0
	}
	return id
}
