package store

// MayNeedFastRecovery is a negative check only. On any query error the
// caller must still do the original per-server recovery scan.
func (s *Store) MayNeedFastRecovery() bool {
	var found bool
	err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM settings WHERE key GLOB 'fastmode:*' AND value<>'')").Scan(&found)
	return err != nil || found
}
