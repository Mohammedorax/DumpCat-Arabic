package runner

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
)

func retainedArchive(t testing.TB, n int) (*Runner, *store.Job, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "archive.db")
	st, err := store.Open(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`INSERT INTO servers(id,name,created_at,updated_at) VALUES(1,'fixture',1,1);
 INSERT INTO jobs(id,uuid,name,server_id,method,created_at,updated_at) VALUES(1,'job','fixture',1,'mssql_native',1,1);
 INSERT INTO storages(id,name,type,created_at,updated_at) VALUES(1,'disk','local',1,1);
 INSERT INTO runs(id,uuid,job_id,method,status,started_at) VALUES(1,'run1',1,'mssql_native','success',100),(2,'run2',1,'mssql_native','partial',200);
 INSERT INTO run_locations(run_id,storage_id,path,status,created_at,updated_at) SELECT id,1,uuid,'ok',1,1 FROM runs;`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<?)
 INSERT INTO binlog_files(job_uuid,file_name,path,seq,last_ts,created_at,meta)
 SELECT 'job','log-'||i,'path-'||i,i,50+i,99+i,'{"database":"orders","type":"log","last_lsn":"100"}' FROM seq`, n)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO binlog_locations(binlog_id,storage_id,status,updated_at) SELECT id,1,'ok',1 FROM binlog_files`); err != nil {
		t.Fatal(err)
	}
	return &Runner{Store: st}, &store.Job{ID: 1, UUID: "job", Method: store.MethodMSSQL, Targets: []store.JobTarget{{StorageID: 1}}}, db
}
func BenchmarkRetainedArchive(b *testing.B) {
	for _, n := range []int{1, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			r, j, _ := retainedArchive(b, n)
			lg := tasklog.Discard()
			for b.Loop() {
				r.applyLogRetention(b.Context(), j, lg)
			}
		})
	}
}

func TestLogRetentionGuard(t *testing.T) {
	r, j, db := retainedArchive(t, 20)
	check := func(q string, possible, expires bool) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
		files, err := r.Store.ListLogFiles(j.UUID)
		if err != nil {
			t.Fatal(err)
		}
		runs, err := r.Store.RetentionCandidates(j.ID)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, target := range j.Targets {
			var here []store.LogFile
			var kept []store.Run
			for _, f := range files {
				if f.OKOn(target.StorageID) != nil {
					here = append(here, f)
				}
			}
			for _, run := range runs {
				if hasOKLocation(&run, target.StorageID) != nil {
					kept = append(kept, run)
				}
			}
			if len(expiredLogFiles(here, kept)) > 0 {
				found = true
			}
		}
		got := r.Store.MayExpireLogs(j)
		if got != possible || found != expires || found && !got {
			t.Fatalf("%s: possible=%v, expires=%v", q, got, found)
		}
	}
	check("UPDATE binlog_files SET last_ts=1", false, false) // archive and backup same second
	check("UPDATE binlog_files SET created_at=99 WHERE id=1", true, true)
	check(`UPDATE binlog_files SET meta='{"pinned":true}' WHERE id=1`, true, false)
	check("UPDATE binlog_files SET created_at=100,meta='' WHERE id=1", false, false)
	check("UPDATE run_locations SET status='failed' WHERE run_id=1", true, true)
	check("UPDATE runs SET status='deleted' WHERE id=2", false, false)
	check("UPDATE runs SET status='partial' WHERE id=2; UPDATE run_locations SET status='ok' WHERE run_id=1", false, false)
	j.Targets = append(j.Targets, store.JobTarget{StorageID: 2})
	check(`INSERT INTO storages(id,name,type,created_at,updated_at) VALUES(2,'copy','local',1,1);
 INSERT INTO run_locations(run_id,storage_id,path,status,created_at,updated_at) VALUES(2,2,'copy','ok',1,1);
 INSERT INTO binlog_locations(binlog_id,storage_id,status,updated_at) VALUES(1,2,'ok',1)`, true, true)
	check("UPDATE binlog_files SET job_uuid='other'", false, false)
	if _, err := db.Exec("DROP TABLE binlog_files"); err != nil {
		t.Fatal(err)
	}
	if !r.Store.MayExpireLogs(j) {
		t.Fatal("query failure must fall back")
	}
}
