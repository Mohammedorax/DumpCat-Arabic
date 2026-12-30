package runner

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"

	"dumpcat/internal/store"
)

func verifySourceFixture(t testing.TB, n int) (*Runner, *sql.DB) {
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
	run := &store.Run{UUID: "fixture", Method: store.MethodMSSQL, Type: store.TypeFull, Status: store.StatusRunning}
	for i := 0; i < n; i++ {
		dbname := fmt.Sprintf("fixture_%d", i)
		name := dbname + ".bak.zst"
		run.Files = append(run.Files, store.BackupFile{Name: name, Size: 16384, SHA256: fmt.Sprintf("%064x", i)})
		run.Databases = append(run.Databases, store.DBEntry{Name: dbname, File: name})
	}
	if err = st.CreateRun(run); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO storages(id,name,type,created_at,updated_at) VALUES(1,'remote','s3',1,1),(2,'disk','local',1,1),(3,'other','local',1,1);
 INSERT INTO run_locations(id,run_id,storage_id,storage_type,path,status,created_at,updated_at) VALUES
 (10,1,1,'local','remote','ok',1,1),(11,1,2,'s3','disk','ok',1,1),(12,1,3,'local','other','ok',1,1)`)
	if err != nil {
		t.Fatal(err)
	}
	return &Runner{Store: st}, db
}

func BenchmarkVerifySource(b *testing.B) {
	for _, n := range []int{1, 1000, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			r, _ := verifySourceFixture(b, n)
			for b.Loop() {
				if id := r.cheapestCopy(1); id != 11 {
					b.Fatal(id)
				}
			}
		})
	}
}

func TestVerifySource(t *testing.T) {
	r, db := verifySourceFixture(t, 4)
	check := func(q string, want int64) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
		if got := r.cheapestCopy(1); got != want {
			t.Fatalf("%s selected %d, want %d", q, got, want)
		}
	}
	check("UPDATE run_locations SET verification='failed' WHERE id=11", 11)
	check("UPDATE run_locations SET status='failed' WHERE id=11", 12)
	check("UPDATE storages SET type='s3' WHERE id=3", 10)
	check("UPDATE run_locations SET storage_id=NULL WHERE id=10", 12)
	check("UPDATE run_locations SET status='failed'", 0)
	if r.cheapestCopy(2) != 0 {
		t.Fatal("nonexistent backup")
	}
}
