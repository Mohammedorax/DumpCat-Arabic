package runner

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"dumpcat/internal/store"
)

func pitrCatalog(t testing.TB, count int) (*Runner, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "catalog.db")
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
 INSERT INTO jobs(id,uuid,name,server_id,method,created_at,updated_at) VALUES(1,'fixture','fixture',1,'physical',1,1);
 INSERT INTO storages(id,name,type,created_at,updated_at) VALUES(1,'copy','local',1,1)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<?)
 INSERT INTO runs(job_id,server_id,id,uuid,method,type,status,started_at,finished_at)
 SELECT 1,1,i,'run-'||i,'physical','full','success',i,i+1 FROM seq`, count)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO run_locations(run_id,storage_id,path,status,created_at,updated_at) SELECT id,1,uuid,'ok',1,1 FROM runs`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`UPDATE runs SET job_uuid='fixture',meta='{"binlog_file":"mysql-bin.000001","binlog_pos":123}'; UPDATE runs SET type='incremental',parent_id=id-1,base_id=1 WHERE id>1`)
	if err != nil {
		t.Fatal(err)
	}
	log := bf(1, "mysql-bin.000001", 1)
	log.JobUUID = "fixture"
	if err = st.AddLogFile(&log); err != nil {
		t.Fatal(err)
	}
	return &Runner{Store: st}, db
}

func BenchmarkPITRCatalog(b *testing.B) {
	for _, n := range []int{1, 100} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			r, _ := pitrCatalog(b, n)
			for b.Loop() {
				p, err := r.PlanPITR(1, 0, PITRTarget{Type: "latest"})
				if err != nil || !p.OK || p.Base.ID != int64(n) || p.Files != 1 {
					b.Fatalf("%+v %v", p, err)
				}
			}
		})
	}
}

func TestPITRCatalog(t *testing.T) {
	r, db := pitrCatalog(t, 6)
	check := func(q string, id int64) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
		p, err := r.PlanPITR(1, 0, PITRTarget{Type: "latest"})
		if err != nil || !p.OK || p.Base.ID != id || p.Files != 1 {
			t.Fatalf("want #%d, got %+v %v", id, p, err)
		}
	}
	check("UPDATE runs SET verify_status='failed' WHERE id=5", 4)
	check("UPDATE runs SET finished_at=50 WHERE id=2", 2)
	check("UPDATE runs SET finished_at=50 WHERE id=3", 3)
	check("DELETE FROM run_locations WHERE run_id=2", 1)
}
