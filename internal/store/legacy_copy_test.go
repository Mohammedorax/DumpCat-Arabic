package store

import (
	"database/sql"
	"path/filepath"
	"testing"

	"dumpcat/internal/secret"
)

func TestLegacyCopyMigration(t *testing.T) {
	dir := t.TempDir()
	key, err := secret.Load(filepath.Join(dir, "master.key"), "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range migrations[:11] {
		if _, err = db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Exec(`PRAGMA user_version=11;
 INSERT INTO runs(id,uuid,method,status,started_at,verify_status,verified_at) VALUES
  (1,'single','mssql_native','success',1,'ok',9),
  (2,'multi','mssql_native','success',2,'ok',10),
  (3,'bad','mssql_native','success',3,'failed',11);
 INSERT INTO run_locations(run_id,path,status,created_at,updated_at) VALUES
  (1,'one','ok',1,1),(2,'two','ok',2,2),(2,'secondary','ok',2,2),(3,'bad','ok',3,3);`)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		s, e := Open(path, key)
		if e != nil {
			t.Fatal(e)
		}
		for id, want := range map[int64]string{1: "ok", 2: "partial", 3: "failed"} {
			run, e := s.GetRun(id)
			if e != nil || run.VerifyStatus != want || len(run.Locations) == 0 {
				t.Fatalf("run %d, want %s (%v)", id, want, e)
			}
			for _, loc := range run.Locations {
				if id == 1 && (loc.Verification != "ok" || loc.CheckedAt != 9) {
					t.Error("lost single-copy proof")
				}
				if id != 1 && (loc.Verification == "ok" || loc.CheckedAt != 0) {
					t.Error("inferred an unproven verification")
				}
			}
		}
		if err = s.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
