package runner

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dumpcat/internal/dbconn"
	"dumpcat/internal/engine"
	"dumpcat/internal/store"
)

func differentialCatalog(t testing.TB, count int) (*Runner, *sql.DB) {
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
 SELECT 1,1,i,'run-'||i,'mssql_native',CASE WHEN i%10=1 THEN 'full' ELSE 'differential' END,'success',i,i+1 FROM seq`, count)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO run_locations(run_id,storage_id,path,status,created_at,updated_at) SELECT id,1,uuid,'ok',1,1 FROM runs`)
	if err != nil {
		t.Fatal(err)
	}
	return &Runner{Store: st}, db
}

func BenchmarkDifferentialCatalog(b *testing.B) {
	for _, count := range []int{1, 10000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			r, _ := differentialCatalog(b, count)
			j := &store.Job{ID: 1, Method: store.MethodMSSQL}
			sv := &store.Server{ID: 1}
			info := &dbconn.ServerInfo{}
			for b.Loop() {
				run, why := r.differentialBase(b.Context(), nil, j, sv, info, nil)
				if run == nil || run.ID != int64((count-1)/10*10+1) || why != "" {
					b.Fatal(run, why)
				}
			}
		})
	}
}

type catalogDiffer struct {
	engine.Driver
	got *store.Run
	err error
}

func (d *catalogDiffer) DifferentialBase(_ context.Context, _ *store.Server, base *store.Run, _ []dbconn.DBInfo) error {
	d.got = base
	return d.err
}

func TestDifferentialCatalog(t *testing.T) {
	r, db := differentialCatalog(t, 20)
	j := &store.Job{ID: 1, Method: store.MethodMSSQL}
	sv := &store.Server{ID: 1}
	info := &dbconn.ServerInfo{Hostname: "fixture"}
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	check := func(id int64, reason string, driverErr error) {
		t.Helper()
		d := &catalogDiffer{err: driverErr}
		got, why := r.differentialBase(t.Context(), d, j, sv, info, nil)
		if !strings.Contains(why, reason) || (reason == "" && why != "") {
			t.Fatalf("reason %q want %q", why, reason)
		}
		if id == 0 {
			if got != nil || d.got != nil {
				t.Fatalf("unexpected base: %+v", got)
			}
			return
		}
		// Legacy selection passes the first full run matching this method to the driver.
		runs, err := r.Store.RetentionCandidates(j.ID)
		if err != nil {
			t.Fatal(err)
		}
		var want *store.Run
		for i := range runs {
			if runs[i].Type == store.TypeFull && runs[i].Method == j.Method {
				want = &runs[i]
				break
			}
		}
		if want == nil || want.ID != id || !reflect.DeepEqual(want, d.got) {
			t.Fatalf("driver got %+v, expected %+v", d.got, want)
		}
		if driverErr != nil {
			if got != nil {
				t.Fatal("accepted rejected base")
			}
		} else if !reflect.DeepEqual(got, want) {
			t.Fatal("base differs")
		}
	}
	check(11, "", nil)
	exec(`UPDATE runs SET type='full',started_at=11,status='partial',meta='{"server_host":"fixture"}' WHERE id=12;
 UPDATE runs SET type='full',status='deleted' WHERE id=13;
 UPDATE runs SET type='full',method='physical' WHERE id=14;
 UPDATE runs SET type='full',job_id=NULL WHERE id=15`)
	check(12, "", nil)
	check(12, "Mismatch", errors.New("mismatch"))
	j.Options.CopyOnly = true
	check(0, "copy-only", nil)
	j.Options.CopyOnly = false
	// Reject an unusable newest candidate without falling back to an older one.
	info.Hostname = "elsewhere"
	check(0, "server is now", nil)
	info.Hostname = "fixture"
	exec("UPDATE run_locations SET verification='failed' WHERE run_id=12")
	check(0, "no longer on any storage", nil)
	exec("UPDATE runs SET server_id=NULL WHERE id=12")
	check(0, "belongs to another server", nil)
	exec("UPDATE runs SET status='failed' WHERE id IN (1,11,12)")
	check(0, "No full backup", nil)
}
