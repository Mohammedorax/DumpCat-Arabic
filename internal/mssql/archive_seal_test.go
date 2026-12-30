package mssql

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"dumpcat/internal/engine"
	"dumpcat/internal/store"
)

const sealName = "00020000-accounts.trn"

func sealFixture(t testing.TB, n int) (*logStream, *sql.DB) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "catalog.db")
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
	if _, err = db.Exec(`WITH RECURSIVE seq(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM seq WHERE i<?)
 INSERT INTO binlog_files(job_uuid,file_name,path,seq,last_ts,created_at,meta)
 SELECT 'job','log-'||i,'path-'||i,i,100+i,i,
 CASE WHEN i%10=0 THEN '{"database":"accounts","type":"log","last_lsn":"100"}' ELSE '{"database":"sales","type":"log","last_lsn":"300"}' END FROM seq`, n); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO binlog_locations(binlog_id,status,updated_at) SELECT id,'ok',1 FROM binlog_files`); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, sealName)
	if err = os.WriteFile(p, []byte("log"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(p+".json", []byte(`{"database":"accounts","start":"2026-01-01T00:00:00Z","type":"log","last_lsn":"110"}`), 0600); err != nil {
		t.Fatal(err)
	}
	return &logStream{h: &engine.LogHost{Store: st, Dir: dir}}, db
}

func BenchmarkArchiveSeal(b *testing.B) {
	for _, n := range []int{10, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			s, _ := sealFixture(b, n)
			job := &store.Job{UUID: "job"}
			for b.Loop() {
				f, err := s.Seal(b.Context(), job, sealName)
				if err != nil || f.First.Unix() != int64(100+n) || f.Seq != 20000 || f.Size != 3 {
					b.Fatalf("%+v %v", f, err)
				}
			}
		})
	}
}

func TestArchiveSealHistory(t *testing.T) {
	s, db := sealFixture(t, 20)
	job := &store.Job{UUID: "job"}
	check := func(q string, want int64) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
		f, err := s.Seal(t.Context(), job, sealName)
		if err != nil || f.First.Unix() != want || f.Last.Unix() != 1767225600 || f.Seq != 20000 || f.Size != 3 || f.Meta["database"] != "accounts" {
			t.Fatalf("want %d, got %+v, %v", want, f, err)
		}
	}
	// Equal sequences use the lowest archive ID, not the latest timestamp.
	check("UPDATE binlog_files SET seq=20 WHERE id=10", 110)
	check("UPDATE binlog_files SET seq=20000 WHERE id=10", 120)
	check("UPDATE binlog_files SET seq=20001 WHERE id=10", 120)
	check("UPDATE binlog_files SET seq=50,job_uuid='other' WHERE id=10", 120)
	check(`UPDATE binlog_files SET seq=60,meta='{"database":"Accounts"}' WHERE id=17`, 120)
	check("UPDATE binlog_files SET meta='broken' WHERE id=17", 120)
	check("UPDATE binlog_files SET seq=10,job_uuid='job' WHERE id=10; UPDATE binlog_files SET last_ts=0 WHERE id=20", 1767225600)
	check("DELETE FROM binlog_files WHERE id IN (10,20)", 1767225600)
}
