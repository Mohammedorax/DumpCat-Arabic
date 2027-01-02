package update

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

func restoreFixture(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}
func makeRestoreDB(t *testing.T, path, value string) {
	t.Helper()
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	db := restoreFixture(t, path)
	if _, err := db.Exec("CREATE TABLE users(id INTEGER PRIMARY KEY); CREATE TABLE jobs(id INTEGER PRIMARY KEY); CREATE TABLE runs(id INTEGER PRIMARY KEY,uuid TEXT); INSERT INTO runs(uuid) VALUES (?)", value); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func restoreValue(t *testing.T, path string) string {
	t.Helper()
	db := restoreFixture(t, path)
	defer db.Close()
	var v, check string
	if err := db.QueryRow("PRAGMA integrity_check").Scan(&check); err != nil || check != "ok" {
		t.Fatal(check, err)
	}
	if err := db.QueryRow("SELECT uuid FROM runs").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestRestoreDBLockedWAL(t *testing.T) {
	dir := t.TempDir()
	live, snap := filepath.Join(dir, "live.db"), filepath.Join(dir, "قبل التحديث.db")
	makeRestoreDB(t, live, "v2")
	makeRestoreDB(t, snap, "v1")
	db := restoreFixture(t, live)
	if _, err := db.Exec("PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0; UPDATE runs SET uuid='committed'; BEGIN IMMEDIATE; UPDATE runs SET uuid='active'"); err != nil {
		t.Fatal(err)
	}
	if err := RestoreDB(live, snap); err == nil {
		t.Fatal("replaced active database")
	}
	if _, err := db.Exec("ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if got := restoreValue(t, live); got != "committed" {
		t.Fatal(got)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := RestoreDB(live, snap); err != nil {
			t.Fatal(err)
		}
		if got := restoreValue(t, live); got != "v1" {
			t.Fatal(got)
		}
	}
}

func TestRestoreDBInvalid(t *testing.T) {
	dir := t.TempDir()
	live, snap := filepath.Join(dir, "live.db"), filepath.Join(dir, "snap.db")
	makeRestoreDB(t, live, "v2")
	for _, data := range []string{"", "bad", "SQLite format 3\x00"} {
		if err := os.WriteFile(snap, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if err := RestoreDB(live, snap); err == nil {
			t.Fatal("accepted bad snapshot")
		}
		if got := restoreValue(t, live); got != "v2" {
			t.Fatal(got)
		}
	}
	if err := os.Remove(snap); err != nil {
		t.Fatal(err)
	}
	other := restoreFixture(t, snap)
	if _, err := other.Exec("CREATE TABLE runs(id INTEGER)"); err != nil {
		t.Fatal(err)
	}
	other.Close()
	if err := RestoreDB(live, snap); err == nil {
		t.Fatal("accepted unrelated database")
	}
	if got := restoreValue(t, live); got != "v2" {
		t.Fatal(got)
	}
}

func TestRestoreDBMissingOrDamaged(t *testing.T) {
	dir := t.TempDir()
	live, snap := filepath.Join(dir, "live.db"), filepath.Join(dir, "snap.db")
	makeRestoreDB(t, snap, "v1")
	if err := RestoreDB(live, snap); err != nil {
		t.Fatal(err)
	}
	if got := restoreValue(t, live); got != "v1" {
		t.Fatal(got)
	}
	if err := os.WriteFile(live, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RestoreDB(live, snap); err == nil {
		t.Fatal("replaced damaged destination")
	}
	if read(t, live) != "damaged" {
		t.Fatal("changed damaged file")
	}
}

func TestRestoreDBFullRollback(t *testing.T) {
	dir := t.TempDir()
	live, snap := filepath.Join(dir, "live.db"), filepath.Join(dir, "snap.db")
	makeRestoreDB(t, live, "v2")
	makeRestoreDB(t, snap, "v1")
	src := restoreFixture(t, snap)
	if _, err := src.Exec("CREATE TABLE large(x); INSERT INTO large VALUES(zeroblob(1048576))"); err != nil {
		t.Fatal(err)
	}
	src.Close()
	db := restoreFixture(t, live)
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "PRAGMA max_page_count=5"); err != nil {
		t.Fatal(err)
	}
	if err := restorePages(conn, snap); err == nil {
		t.Fatal("unexpected success")
	} else {
		var sqliteErr *sqlite.Error
		if !errors.As(err, &sqliteErr) || sqliteErr.Code() != sqlite3.SQLITE_FULL {
			t.Fatalf("expected SQLITE_FULL, got %v", err)
		}
	}
	conn.Close()
	db.Close()
	if got := restoreValue(t, live); got != "v2" {
		t.Fatal(got)
	}
	if err := RestoreDB(live, snap); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreDBCrashWAL(t *testing.T) {
	if os.Getenv("ORAX_UPDATE_TEST_WAL_CHILD") == "1" {
		db := restoreFixture(t, "live.db")
		if _, err := db.Exec("PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0; UPDATE runs SET uuid='committed'"); err != nil {
			t.Fatal(err)
		}
		os.Exit(0) // leave committed frames in WAL without normal shutdown
	}
	dir := t.TempDir()
	live, snap := filepath.Join(dir, "live.db"), filepath.Join(dir, "snap.db")
	makeRestoreDB(t, live, "v2")
	makeRestoreDB(t, snap, "v1")
	cmd := exec.Command(os.Args[0], "-test.run=^TestRestoreDBCrashWAL$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "ORAX_UPDATE_TEST_WAL_CHILD=1")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(string(b), err)
	}
	if fi, err := os.Stat(live + "-wal"); err != nil || fi.Size() == 0 {
		t.Fatal("missing WAL", err)
	}
	if err := RestoreDB(live, snap); err != nil {
		t.Fatal(err)
	}
	if got := restoreValue(t, live); got != "v1" {
		t.Fatal(got)
	}
}
func TestRestoreDBOrphanWAL(t *testing.T) {
	dir := t.TempDir()
	live, snap := filepath.Join(dir, "live.db"), filepath.Join(dir, "snap.db")
	makeRestoreDB(t, snap, "v1")
	if err := os.WriteFile(live+"-wal", []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RestoreDB(live, snap); err == nil {
		t.Fatal("ignored orphan WAL")
	}
	if _, err := os.Stat(live); !os.IsNotExist(err) || read(t, live+"-wal") != "preserve" {
		t.Fatal("modified destination")
	}
}
