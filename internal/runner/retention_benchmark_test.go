package runner

import (
	"database/sql"
	"path/filepath"
	"testing"

	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
)

func BenchmarkDisabledRetention(b *testing.B) {
	path := filepath.Join(b.TempDir(), "catalog.db")
	st, err := store.Open(path, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`INSERT INTO servers(id,name,created_at,updated_at) VALUES(1,'fixture',1,1);
 INSERT INTO jobs(id,uuid,name,server_id,method,created_at,updated_at) VALUES(1,'fixture','fixture',1,'physical',1,1);
 WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<10000)
 INSERT INTO runs(job_id,id,uuid,method,status,started_at,finished_at)
 SELECT 1,i,'run-'||i,'physical','success',i,i+1 FROM seq`); err != nil {
		b.Fatal(err)
	}

	r := &Runner{Store: st}
	job := &store.Job{ID: 1, Targets: []store.JobTarget{{StorageID: 1}}}
	if rows, err := st.RetentionCandidates(1); err != nil || len(rows) != 10000 {
		b.Fatal(len(rows), err)
	}
	lg := tasklog.Discard()
	for b.Loop() {
		r.applyRetention(b.Context(), job, lg)
	}
}
