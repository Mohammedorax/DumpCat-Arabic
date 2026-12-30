package store

import (
	"strings"
	"time"
)

// VolumeGrowthLookup is local to one sequential disk sweep. Defer work
// until a disk is reachable and keep the single-volume path for small
// configurations. All grouped totals use one seven-day cutoff.
func (s *Store) VolumeGrowthLookup(storages []Storage) func(int64) int64 {
	local := 0
	for i := range storages {
		path := strings.TrimSpace(storages[i].Config["path"])
		if storages[i].Type == "local" && path != "" && !strings.HasPrefix(path, "\\\\") {
			local++
		}
	}
	if local < 4 {
		return s.VolumeGrowth
	}
	var totals map[int64]int64
	var loaded bool
	return func(id int64) int64 {
		if !loaded {
			totals = s.recentVolumeTotals(time.Now().AddDate(0, 0, -7).Unix())
			loaded = true
		}
		if totals == nil {
			return s.VolumeGrowth(id)
		}
		return totals[id]
	}
}

// Return nil on any error (including SUM overflow) so the caller can
// fall back to independent per-storage reads, never partial totals.
func (s *Store) recentVolumeTotals(cutoff int64) map[int64]int64 {
	rows, err := s.db.Query("SELECT storage_id, COALESCE(SUM(size_bytes),0) FROM run_locations WHERE storage_id IS NOT NULL AND status='ok' AND created_at>=? GROUP BY storage_id", cutoff)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := make(map[int64]int64)
	for rows.Next() {
		var id, size int64
		if err := rows.Scan(&id, &size); err != nil {
			return nil
		}
		out[id] = size
	}
	if rows.Err() != nil {
		return nil
	}
	return out
}
