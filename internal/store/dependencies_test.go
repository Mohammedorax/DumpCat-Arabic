package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Every fourth group of 21 has one full backup and 20 incrementals.
// The other groups contain independent full backups.
const seedRuns = `WITH RECURSIVE seq(i) AS (
 VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<?
)
INSERT INTO runs(id,uuid,method,status,started_at,finished_at,parent_id,base_id)
SELECT i,'run-'||i,'physical','success',i,i+1,
 CASE WHEN (i-1)%84 BETWEEN 1 AND 20 THEN i-1 END,
 CASE WHEN (i-1)%84 BETWEEN 1 AND 20 THEN i-(i-1)%84 END
 FROM seq`

func openDependencyBench(b *testing.B) *Store {
	s, err := Open(filepath.Join(b.TempDir(), "catalog.db"), nil)
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { s.Close() })
	return s
}

func BenchmarkDependents(b *testing.B) {
	for _, n := range []int{1000, 100000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			s := openDependencyBench(b)
			if _, err := s.db.Exec(seedRuns, n); err != nil {
				b.Fatal(err)
			}
			for _, tc := range []struct {
				name  string
				id    int64
				count int
			}{{"chain", 1, 20}, {"leaf", 21, 0}} {
				b.Run(tc.name, func(b *testing.B) {
					for b.Loop() {
						runs, err := s.Dependents(tc.id)
						if err != nil || len(runs) != tc.count {
							b.Fatalf("got %d runs, err %v", len(runs), err)
						}
					}
				})
			}
		})
	}
}

const jobFixture = `INSERT INTO servers(id,name,created_at,updated_at) VALUES(1,'fixture',1,1);
INSERT INTO jobs(id,uuid,name,server_id,method,created_at,updated_at) VALUES(1,'fixture','fixture',1,'physical',1,1);`

func BenchmarkInsertDependencyCatalog(b *testing.B) {
	for _, linked := range []bool{false, true} {
		b.Run(fmt.Sprintf("linked=%t", linked), func(b *testing.B) {
			s := openDependencyBench(b)
			if _, err := s.db.Exec(jobFixture); err != nil {
				b.Fatal(err)
			}
			seed := seedRuns
			if linked {
				seed = strings.Replace(seed, "runs(id,", "runs(job_id,id,", 1)
				seed = strings.Replace(seed, "SELECT i,'run-'", "SELECT 1,i,'run-'", 1)
			}
			for b.Loop() {
				if _, err := s.db.Exec(seed, 10000); err != nil {
					b.Fatal(err)
				}
				b.StopTimer()
				if _, err := s.db.Exec("DELETE FROM runs"); err != nil {
					b.Fatal(err)
				}
				b.StartTimer()
			}
		})
	}
}

func TestDependencyIndexUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v14.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, migration := range migrations[:14] {
		if _, err = db.Exec(migration); err != nil {
			t.Fatal(err)
		}
	}
	// A cycle, both links to the same ancestor, parent-only and base-only
	// edges, tied timestamps, and terminal runs that must remain excluded.
	_, err = db.Exec(`PRAGMA user_version=14;
 INSERT INTO runs(id,uuid,method,status,started_at,parent_id,base_id) VALUES
 (1,'root','physical','success',1,3,NULL),
 (2,'both','physical','partial',2,1,1),
 (3,'parent','physical','success',3,2,NULL),
 (4,'base','physical','running',2,NULL,1),
 (5,'old','physical','deleted',3,2,1),
 (6,'failed','physical','failed',3,2,1),
 (7,'stopped','physical','canceled',3,NULL,1);`)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	runs, err := s.Dependents(1)
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for _, run := range runs {
		got = append(got, run.ID)
	}
	if !slices.Equal(got, []int64{2, 4, 3}) {
		t.Fatalf("unexpected dependency order %v", got)
	}
	var count int
	if err = s.db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE type='index' AND name IN ('runs_parent','runs_base')").Scan(&count); err != nil || count != 2 {
		t.Fatalf("got %d indexes, err %v", count, err)
	}
	var result string
	if err = s.db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil || result != "ok" {
		t.Fatalf("integrity check: %q, err %v", result, err)
	}
}

func TestJobIndexUpgradeSnapshot(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "v15.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range migrations[:15] {
		if _, err = db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(jobFixture + "PRAGMA user_version=15;"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(seedRuns, 21); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE runs SET job_id=1 WHERE id IN (1,2)"); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if r := s.LastRun(1); r == nil || r.ID != 2 {
		t.Fatal("linked lookup failed")
	}
	if _, err = s.db.Exec("UPDATE runs SET job_id=1 WHERE id=21"); err != nil {
		t.Fatal(err)
	}
	if r := s.LastRun(1); r == nil || r.ID != 21 {
		t.Fatal("relink failed")
	}
	if _, err = s.db.Exec("DELETE FROM jobs WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	snap := filepath.Join(dir, "snapshot.db")
	if err = s.Snapshot(snap); err != nil {
		t.Fatal(err)
	}
	restored, err := Open(snap, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	var n int
	if err = restored.db.QueryRow("SELECT count(*) FROM runs WHERE job_id IS NULL").Scan(&n); err != nil || n != 21 {
		t.Fatalf("detached %d: %v", n, err)
	}
	if runs, err := restored.Dependents(1); err != nil || len(runs) != 20 {
		t.Fatalf("chain length %d: %v", len(runs), err)
	}
	var result string
	if err = restored.db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil || result != "ok" {
		t.Fatalf("%s %v", result, err)
	}
}

func TestJobIndexUpgradeByLinkage(t *testing.T) {
	for _, tc := range []struct {
		name  string
		links []any
	}{
		{"empty", nil},
		{"all linked", []any{1, 1}},
		{"mixed", []any{1, nil}},
		{"detached", []any{nil, nil}},
		{"missing index", []any{1, nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "upgrade.db")
			db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			for _, stmt := range migrations[:14] {
				if _, err = db.Exec(stmt); err != nil {
					t.Fatal(err)
				}
			}
			if _, err = db.Exec(jobFixture + "PRAGMA user_version=14"); err != nil {
				t.Fatal(err)
			}
			if tc.name == "missing index" {
				if _, err = db.Exec("DROP INDEX runs_job"); err != nil {
					t.Fatal(err)
				}
			}
			for i, link := range tc.links {
				if _, err = db.Exec("INSERT INTO runs(uuid,job_id,method,status,started_at) VALUES (?,?,'physical','success',?)", fmt.Sprint(i), link, i); err != nil {
					t.Fatal(err)
				}
			}
			if err = db.Close(); err != nil {
				t.Fatal(err)
			}
			s, err := Open(path, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			var partial bool
			if err = s.db.QueryRow("SELECT partial FROM pragma_index_list('runs') WHERE name='runs_job'").Scan(&partial); err != nil || !partial {
				t.Fatalf("partial=%v, err %v", partial, err)
			}
			if _, err = s.db.Exec("DELETE FROM jobs WHERE id=1"); err != nil {
				t.Fatal(err)
			}
			if r := s.LastRun(1); r != nil {
				t.Fatal("deleted job still has linked runs")
			}
			var integrity string
			if err = s.db.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
				t.Fatalf("integrity %q: %v", integrity, err)
			}
		})
	}
}

func TestDependencyUpgradeRollback(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, stmt := range migrations[:14] {
		if _, err = db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(seedRuns, 21); err != nil {
		t.Fatal(err)
	}
	// Conflict on the second CREATE INDEX forces a failure after the first.
	if _, err = db.Exec("PRAGMA user_version=14; CREATE INDEX runs_base ON runs(base_id)"); err != nil {
		t.Fatal(err)
	}
	s := &Store{db: db}
	if err = s.migrate(); err == nil || !strings.Contains(err.Error(), "migration 15") {
		t.Fatalf("expected migration 15 failure, got %v", err)
	}
	var version, indexes int
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 14 {
		t.Fatalf("version %d: %v", version, err)
	}
	if err = db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name='runs_parent'").Scan(&indexes); err != nil || indexes != 0 {
		t.Fatalf("partial upgrade %d: %v", indexes, err)
	}
	if _, err = db.Exec("DROP INDEX runs_base"); err != nil {
		t.Fatal(err)
	}
	if err = s.migrate(); err != nil {
		t.Fatal(err)
	}
	if runs, err := s.Dependents(1); err != nil || len(runs) != 20 {
		t.Fatalf("lost descendants after retry: %d, %v", len(runs), err)
	}
}

// The index rebuild drops the old index before creating its replacement.
// Constrain SQLite's page budget to simulate SQLITE_FULL after the DROP.
func TestJobIndexUpgradeFullDiskRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "full.db")
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, stmt := range migrations[:15] {
		if _, err = db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	// Use a smaller legacy index to ensure that its freed pages cannot fit
	// the replacement, regardless of the filesystem's free space.
	if _, err = db.Exec(jobFixture + "PRAGMA user_version=15; DROP INDEX runs_job; CREATE INDEX runs_job ON runs(job_id)"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(seedRuns, 10000); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("UPDATE runs SET job_id=1; VACUUM"); err != nil {
		t.Fatal(err)
	}
	var pages int
	if err = db.QueryRow("PRAGMA page_count").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(fmt.Sprintf("PRAGMA max_page_count=%d", pages)); err != nil {
		t.Fatal(err)
	}
	s := &Store{db: db}
	var sqliteErr interface{ Code() int }
	if err = s.migrate(); err == nil || !strings.Contains(err.Error(), "migration 16") || !strings.Contains(err.Error(), "مساحة") || !errors.As(err, &sqliteErr) || sqliteErr.Code() != 13 {
		t.Fatalf("expected full disk during migration 16, got %v", err)
	}
	var version, n int
	if err = db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 15 {
		t.Fatalf("version %d: %v", version, err)
	}
	if err = db.QueryRow("SELECT count(*) FROM runs INDEXED BY runs_job WHERE job_id=1").Scan(&n); err != nil || n != 10000 {
		t.Fatalf("rows %d: %v", n, err)
	}
	var partial bool
	if err = db.QueryRow("SELECT partial FROM pragma_index_list('runs') WHERE name='runs_job'").Scan(&partial); err != nil || partial {
		t.Fatalf("lost original index: %v, %v", partial, err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	// A fresh connection restores the normal page budget.
	reopened, err := Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err = reopened.db.QueryRow("SELECT partial FROM pragma_index_list('runs') WHERE name='runs_job'").Scan(&partial); err != nil || !partial {
		t.Fatalf("retry failed: %v, %v", partial, err)
	}
	if r := reopened.LastRun(1); r == nil || r.ID != 10000 {
		t.Fatal("latest run missing after retry")
	}
	if runs, err := reopened.Dependents(1); err != nil || len(runs) != 20 {
		t.Fatalf("descendants %d: %v", len(runs), err)
	}
	var result string
	if err = reopened.db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil || result != "ok" {
		t.Fatalf("integrity %q: %v", result, err)
	}
}

// An active writer can prevent either index migration from starting.
// Exercise the real WAL lock with a short timeout, then retry after release.
func TestIndexUpgradeBusyRetry(t *testing.T) {
	for _, version := range []int{14, 15} {
		t.Run(fmt.Sprint(version), func(t *testing.T) {
			dsn := filepath.Join(t.TempDir(), "busy.db") + "?_pragma=busy_timeout(10)&_pragma=journal_mode(WAL)"
			db, err := sql.Open("sqlite", dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			db.SetMaxOpenConns(1)
			for _, stmt := range migrations[:version] {
				if _, err := db.Exec(stmt); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.Exec(seedRuns, 21); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(fmt.Sprintf("PRAGMA user_version=%d", version)); err != nil {
				t.Fatal(err)
			}
			other, err := sql.Open("sqlite", dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer other.Close()
			writer, err := other.Begin()
			if err != nil {
				t.Fatal(err)
			}
			defer writer.Rollback()
			if _, err := writer.Exec("UPDATE runs SET job_name='active' WHERE id=1"); err != nil {
				t.Fatal(err)
			}
			s := &Store{db: db}
			var sqliteErr interface{ Code() int }
			if err := s.migrate(); err == nil || !errors.As(err, &sqliteErr) || sqliteErr.Code()&255 != 5 || !strings.Contains(err.Error(), "انتظر") {
				t.Fatalf("expected SQLITE_BUSY, got %v", err)
			}
			var got int
			if err := db.QueryRow("PRAGMA user_version").Scan(&got); err != nil || got != version {
				t.Fatalf("unexpected version %d: %v", got, err)
			}
			if err := writer.Commit(); err != nil {
				t.Fatal(err)
			}
			if err := s.migrate(); err != nil {
				t.Fatal(err)
			}
			var name string
			if err := db.QueryRow("SELECT job_name FROM runs WHERE id=1").Scan(&name); err != nil || name != "active" {
				t.Fatalf("writer update %q: %v", name, err)
			}
			if deps, err := s.Dependents(1); err != nil || len(deps) != 20 {
				t.Fatalf("descendants %d: %v", len(deps), err)
			}
		})
	}
}

// Simulate stopping after migration 15 commits and before 16 starts.
// A writer opened against version 14 stays connected across that boundary.
func TestIndexUpgradeRestartBetweenVersions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "restart.db")
	dsn := path + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	writer, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	writer.SetMaxOpenConns(1)
	for _, stmt := range migrations[:14] {
		if _, err := writer.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writer.Exec(jobFixture + "PRAGMA user_version=14"); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Exec(seedRuns, 21); err != nil {
		t.Fatal(err)
	}

	upgrader, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer upgrader.Close()
	tx, err := upgrader.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(migrations[14]); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("PRAGMA user_version=15"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := upgrader.Close(); err != nil {
		t.Fatal(err)
	}

	var version int
	if err := writer.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 15 {
		t.Fatalf("intermediate version %d: %v", version, err)
	}
	if _, err := writer.Exec("INSERT INTO runs(id,uuid,job_id,method,status,started_at,parent_id,base_id) VALUES (22,'between',1,'physical','success',22,21,1)"); err != nil {
		t.Fatal(err)
	}

	recovered, err := Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.Close()
	if err := writer.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != len(migrations) {
		t.Fatalf("resumed version %d: %v", version, err)
	}
	if r := recovered.LastRun(1); r == nil || r.ID != 22 || r.UUID != "between" {
		t.Fatal("lost the writer's committed backup")
	}
	if deps, err := recovered.Dependents(1); err != nil || len(deps) != 21 || deps[20].ID != 22 {
		t.Fatalf("descendants after restart %d: %v", len(deps), err)
	}
	var integrity string
	if err := recovered.db.QueryRow("PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity %q: %v", integrity, err)
	}
}

// Index names are case insensitive and shared by every table in a schema.
func TestJobIndexUpgradeNameCollision(t *testing.T) {
	for _, tc := range []struct {
		name, ddl string
	}{
		{"other owner", "CREATE INDEX Runs_Job ON jobs(name)"},
		{"unique", "CREATE UNIQUE INDEX RUNS_JOB ON runs(job_name)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "collision.db")
			db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			for _, stmt := range migrations[:15] {
				if _, err := db.Exec(stmt); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.Exec(jobFixture + "PRAGMA user_version=15; DROP INDEX runs_job;" + tc.ddl); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec("INSERT INTO runs(uuid,job_id,method,status,started_at) VALUES('saved',1,'physical','success',1)"); err != nil {
				t.Fatal(err)
			}
			if s, err := Open(path, nil); err == nil {
				s.Close()
				t.Fatal("unexpectedly replaced a conflicting index")
			} else if !strings.Contains(err.Error(), "migration 16: refusing to replace runs_job") {
				t.Fatal(err)
			}
			var version int
			if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 15 {
				t.Fatalf("version %d: %v", version, err)
			}
			var ddl string
			if err := db.QueryRow("SELECT sql FROM sqlite_schema WHERE name='runs_job' COLLATE NOCASE").Scan(&ddl); err != nil || ddl != tc.ddl {
				t.Fatalf("changed conflicting index %q: %v", ddl, err)
			}
			// Simulate an operator resolving the conflict before restarting.
			if _, err := db.Exec("DROP INDEX runs_job"); err != nil {
				t.Fatal(err)
			}
			s, err := Open(path, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if r := s.LastRun(1); r == nil || r.UUID != "saved" {
				t.Fatal("missing backup after retry")
			}
			var partial bool
			if err := db.QueryRow("SELECT partial FROM pragma_index_list('runs') WHERE name='runs_job'").Scan(&partial); err != nil || !partial {
				t.Fatalf("missing partial index after retry: %v", err)
			}
		})
	}
}

// Let migration 15 build the first index but exhaust the database page
// budget during the second. This exercises SQLITE_FULL without filling a disk.
func TestDependencyIndexFullDiskResume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dependency-full.db")
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, stmt := range migrations[:14] {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(seedRuns, 10000); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version=14; VACUUM; CREATE INDEX runs_parent ON runs(parent_id) WHERE parent_id IS NOT NULL"); err != nil {
		t.Fatal(err)
	}
	var pages int
	if err := db.QueryRow("PRAGMA page_count").Scan(&pages); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DROP INDEX runs_parent"); err != nil {
		t.Fatal(err)
	}
	var budget int
	if err := db.QueryRow(fmt.Sprintf("PRAGMA max_page_count=%d", pages)).Scan(&budget); err != nil || budget != pages {
		t.Fatalf("budget %d: %v", budget, err)
	}
	s := &Store{db: db}
	for attempt := 0; attempt < 2; attempt++ {
		err := s.migrate()
		var sqliteErr interface{ Code() int }
		if !errors.As(err, &sqliteErr) || sqliteErr.Code() != 13 || !strings.Contains(err.Error(), "migration 15") || !strings.Contains(err.Error(), "مساحة") {
			t.Fatalf("expected actionable migration 15 SQLITE_FULL, got %v", err)
		}
		var version, indices, rows int
		if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != 14 {
			t.Fatalf("version %d: %v", version, err)
		}
		if err := db.QueryRow("SELECT count(*) FROM sqlite_schema WHERE name IN ('runs_parent','runs_base')").Scan(&indices); err != nil || indices != 0 {
			t.Fatalf("partial index count %d: %v", indices, err)
		}
		if err := db.QueryRow("SELECT count(*) FROM runs").Scan(&rows); err != nil || rows != 10000 {
			t.Fatalf("rows %d: %v", rows, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	var version int
	if err := reopened.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil || version != len(migrations) {
		t.Fatalf("version %d: %v", version, err)
	}
	if deps, err := reopened.Dependents(1); err != nil || len(deps) != 20 {
		t.Fatalf("descendants %d: %v", len(deps), err)
	}
	var result string
	if err := reopened.db.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil || result != "ok" {
		t.Fatalf("integrity %q: %v", result, err)
	}
}
