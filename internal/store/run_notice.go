package store

// RunNotice reads just the verification state and current copies for
// post-backup notifications after retention and verification finish.
func (s *Store) RunNotice(id int64) (*Run, error) {
	r := &Run{ID: id, Locations: []RunLocation{}}
	if err := s.db.QueryRow("SELECT verify_status,verify_msg FROM runs WHERE id=?", id).Scan(&r.VerifyStatus, &r.VerifyMsg); err != nil {
		return nil, notFound(err)
	}
	return r, s.loadLocations([]*Run{r})
}
