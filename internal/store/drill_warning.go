package store

import "database/sql"

// LastDrillForWarning loads just the latest run fields the dashboard uses
// for failed drills and leftover sandbox databases. LastDrillRun orders
// by ID, even if two runs started together or the system clock moved back.
func (s *Store) LastDrillForWarning(drillID int64) *DrillRun {
	var x DrillRun
	var leftover string
	err := s.db.QueryRow(`SELECT status,error,target_server_name,leftover
 FROM drill_runs WHERE drill_id=? ORDER BY id DESC LIMIT 1`, drillID).Scan(
		&x.Status, &x.Error, &x.TargetServerName, &leftover)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return s.LastDrillRun(drillID)
	}
	fromJSON(leftover, &x.Leftover)
	x.Leftover = nonNil(x.Leftover)
	return &x
}
