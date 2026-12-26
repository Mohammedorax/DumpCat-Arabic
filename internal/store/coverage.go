package store

import (
	"encoding/json"
	"time"
)

// DatabaseCoverage keeps file verification separate from an actual restore test.
type DatabaseCoverage struct {
	Name          string     `json:"name"`
	BackupID      int64      `json:"backup_id,omitempty"`
	BackupAt      *time.Time `json:"backup_at,omitempty"`
	Verification  string     `json:"verification,omitempty"`
	Partial       bool       `json:"partial,omitempty"`
	Missing       bool       `json:"missing,omitempty"`
	DrillID       int64      `json:"drill_id,omitempty"`
	DrillAt       *time.Time `json:"drill_at,omitempty"`
	TestedCurrent bool       `json:"tested_current,omitempty"`
	LastFailed    bool       `json:"last_failed,omitempty"`
	GoodID        int64      `json:"good_id,omitempty"`
	GoodAt        *time.Time `json:"good_at,omitempty"`
}

// RecoveryCoverage only credits databases listed in a drill's actual result.
// A job can change server or selection. Never carry a pass across servers.
func (s *Store) RecoveryCoverage(j *Job, latest *Run) ([]DatabaseCoverage, error) {
	var out []DatabaseCoverage
	indexes := make(map[string]int)
	add := func(name string) {
		if _, ok := indexes[name]; ok || name == "" {
			return
		}
		indexes[name] = len(out)
		out = append(out, DatabaseCoverage{Name: name, Missing: true})
	}
	if j.DBMode == "include" {
		for _, name := range j.Databases {
			add(name)
		}
	}
	excluded := make(map[string]bool)
	if j.DBMode == "exclude" {
		for _, name := range j.Databases {
			excluded[name] = true
		}
	}
	if latest != nil && latest.ServerID != nil && *latest.ServerID == j.ServerID && latest.Method == j.Method {
		for _, db := range latest.Databases {
			if excluded[db.Name] {
				continue
			}
			if j.DBMode != "include" {
				add(db.Name)
			}
			if i, ok := indexes[db.Name]; ok {
				out[i].Missing = false
				out[i].BackupID = latest.ID
				out[i].BackupAt = &latest.StartedAt
				out[i].Verification = latest.VerifyStatus
				out[i].Partial = latest.Status == StatusPartial
			}
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	if err := s.lastGoodFull(j, indexes, out); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT d.id,d.run_id,d.status,d.finished_at,d.databases
 FROM drill_runs d JOIN runs r ON r.id=d.run_id
 WHERE d.job_id=? AND r.job_id=? AND r.server_id=? AND r.method=?
 AND d.status IN ('passed','failed') AND d.finished_at IS NOT NULL
 ORDER BY d.finished_at DESC,d.id DESC`, j.ID, j.ID, j.ServerID, j.Method)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := make(map[string]bool)
	for rows.Next() {
		var id, run, ended int64
		var status, raw string
		if err := rows.Scan(&id, &run, &status, &ended, &raw); err != nil {
			return nil, err
		}
		var databases []DrillDB
		if err := json.Unmarshal([]byte(raw), &databases); err != nil {
			return nil, err
		}
		for _, db := range databases {
			i, ok := indexes[db.Name]
			if !ok {
				continue
			}
			entry := &out[i]
			if !seen[db.Name] {
				entry.LastFailed = status == "failed"
				seen[db.Name] = true
			}
			if status == "passed" {
				if entry.DrillID == 0 {
					t := time.Unix(ended, 0)
					entry.DrillID = id
					entry.DrillAt = &t
				}
				if run == entry.BackupID {
					entry.TestedCurrent = true
				}
			}
		}
	}
	return out, rows.Err()
}

// Show an independent, retained full backup even when a newer attempt failed,
// was partial, or omitted this database. Keep drill results separate.
func (s *Store) lastGoodFull(j *Job, indexes map[string]int, out []DatabaseCoverage) error {
	rows, err := s.db.Query(`SELECT id,started_at,databases FROM runs r
 WHERE job_id=? AND server_id=? AND method=? AND type='full' AND status='success'
 AND verify_status='ok' AND EXISTS (SELECT 1 FROM run_locations l WHERE l.run_id=r.id AND l.status='ok')
 ORDER BY started_at DESC,id DESC`, j.ID, j.ServerID, j.Method)
	if err != nil {
		return err
	}
	defer rows.Close()
	remaining := len(out)
	for remaining > 0 && rows.Next() {
		var id, started int64
		var raw string
		if err := rows.Scan(&id, &started, &raw); err != nil {
			return err
		}
		var dbs []DBEntry
		if err := json.Unmarshal([]byte(raw), &dbs); err != nil {
			return err
		}
		for _, db := range dbs {
			if i, ok := indexes[db.Name]; ok && out[i].GoodID == 0 {
				t := time.Unix(started, 0)
				out[i].GoodID, out[i].GoodAt = id, &t
				remaining--
			}
		}
	}
	return rows.Err()
}
