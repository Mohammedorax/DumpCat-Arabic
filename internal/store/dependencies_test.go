package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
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

func BenchmarkInsertDependencyCatalog(b *testing.B) {
	s := openDependencyBench(b)
	for b.Loop() {
		if _, err := s.db.Exec(seedRuns, 10000); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		if _, err := s.db.Exec("DELETE FROM runs"); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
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
