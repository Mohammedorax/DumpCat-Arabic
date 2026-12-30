package runner

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dumpcat/internal/store"
)

func drillCatalog(t testing.TB, count int) (*Runner, *sql.DB) {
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
 INSERT INTO jobs(id,uuid,name,server_id,method,created_at,updated_at) VALUES(1,'fixture','fixture',1,'mssql_native',1,1);
 INSERT INTO storages(id,name,type,created_at,updated_at) VALUES(1,'copy','local',1,1)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<?)
 INSERT INTO runs(job_id,server_id,id,uuid,method,type,status,started_at,finished_at)
 SELECT 1,1,i,'run-'||i,'mssql_native','full','success',i,i+1 FROM seq`, count)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO run_locations(run_id,storage_id,path,status,created_at,updated_at) SELECT id,1,uuid,'ok',1,1 FROM runs`)
	if err != nil {
		t.Fatal(err)
	}
	return &Runner{Store: st}, db
}

func BenchmarkDrillCatalog(b *testing.B) {
	for _, count := range []int{1, 10000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			r, _ := drillCatalog(b, count)
			j := &store.Job{ID: 1, ServerID: 1, Method: store.MethodMSSQL}
			for b.Loop() {
				run, err := r.drillCandidate(j)
				if err != nil || run == nil || run.ID != int64(count) {
					b.Fatal(run, err)
				}
			}
		})
	}
}

func TestDrillCatalog(t *testing.T) {
	r, db := drillCatalog(t, 10)
	job := &store.Job{ID: 1, ServerID: 1, Method: store.MethodMSSQL}
	check := func(update string, id int64, reason string) {
		t.Helper()
		if _, err := db.Exec(update); err != nil {
			t.Fatal(err)
		}
		got, err := r.drillCandidate(job)
		if reason != "" {
			if got != nil || err == nil || !strings.Contains(err.Error(), reason) {
				t.Fatalf("expected %q, got %+v %v", reason, got, err)
			}
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		want, err := r.Store.GetRun(id)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("expected #%d, got %+v, err %v", id, got, err)
		}
	}
	check("UPDATE runs SET started_at=10 WHERE id=9;UPDATE runs SET status='partial' WHERE id=10", 10, "")
	check("UPDATE runs SET type='differential',parent_id=4 WHERE id=10", 10, "")
	check("UPDATE runs SET verify_status='failed' WHERE id=4", 9, "")
	check("UPDATE runs SET server_id=NULL WHERE id=10;UPDATE runs SET method='pg_dump' WHERE id=9", 8, "")
	check("UPDATE runs SET encrypted=1 WHERE id=8", 7, "")
	check("DELETE FROM run_locations WHERE run_id=7", 6, "")
	check("UPDATE runs SET meta='{\"single_file\":true}' WHERE id=6", 0, "the newest backup (#8)")
	check("UPDATE runs SET status='deleted' WHERE id<=8", 0, "no successful backup")
	check("UPDATE runs SET server_id=1, type='full', meta='{\"single_file\":true}' WHERE id=10", 0, "single-file")
}
