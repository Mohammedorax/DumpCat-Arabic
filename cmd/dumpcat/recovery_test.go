package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dumpcat/internal/config"
	"dumpcat/internal/store"
	"dumpcat/internal/update"
)

func TestRecoveryBeforeStoreOpen(t *testing.T) {
	t.Setenv("DUMPCAT_UPDATE_PUBLIC_KEY", "")
	for _, mode := range []string{"offline-rollback", "offline-install", "broken-pending", "wrong-database"} {
		t.Run(mode, func(t *testing.T) {
			cfg := &config.Config{DataDir: t.TempDir()}
			dir := update.Dir(cfg.DataDir)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			pending := filepath.Join(dir, "pending.json")
			var err error
			switch mode {
			case "offline-rollback":
				err = offlineUpdate(context.Background(), cfg, false, true, false, true, "")
				if err == nil || !strings.Contains(err.Error(), "rollback is not possible") {
					t.Fatalf("rollback: %v", err)
				}
			case "offline-install":
				if err = update.SavePending(cfg.DataDir, &update.Pending{Restoring: true}); err != nil {
					t.Fatal(err)
				}
				err = offlineUpdate(context.Background(), cfg, false, true, false, false, "")
				if err == nil || !strings.Contains(err.Error(), "pending") {
					t.Fatalf("install: %v", err)
				}
			default:
				if mode == "broken-pending" {
					err = os.WriteFile(pending, []byte("{"), 0600)
				} else {
					exe := executablePath()
					err = update.SavePending(cfg.DataDir, &update.Pending{Kind: "update", FromVersion: "1", ToVersion: version, Exe: exe, NewExe: update.NewPath(exe), Previous: update.PreviousExe(cfg.DataDir), Snapshot: filepath.Join(dir, "dumpcat-test.db"), DBPath: cfg.Path("other.db"), Restoring: true})
				}
				if err != nil {
					t.Fatal(err)
				}
				stop := make(chan struct{})
				close(stop)
				err = serveMain(cfg, stop, false)
				if err == nil || !strings.Contains(err.Error(), "update state") {
					t.Fatalf("startup: %v", err)
				}
				if _, err = os.Stat(pending); err != nil {
					t.Fatal(err)
				}
			}
			if _, err = os.Stat(cfg.Path("dumpcat.db")); !os.IsNotExist(err) {
				t.Fatalf("unexpected database access: %v", err)
			}
		})
	}
}

// Exercise the real catalog and updater together. A conflicting custom index
// makes startup fail. A live writer then blocks the first rollback attempt.
func TestRecoveryMigrationAndBusyRetry(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dumpcat.db")
	exe := filepath.Join(dir, "fixture.exe")
	prev := update.PreviousExe(dir)
	snap := filepath.Join(update.Dir(dir), "dumpcat-before.db")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Dir(prev), 0700))
	for file, value := range map[string]string{exe: "new", prev: "old", filepath.Join(filepath.Dir(prev), "VERSION"): "1.0.0"} {
		must(os.WriteFile(file, []byte(value), 0700))
	}
	st, err := store.Open(path, nil)
	must(err)
	must(st.Close())
	db, err := sql.Open("sqlite", path)
	must(err)
	defer db.Close()
	_, err = db.Exec("CREATE TABLE recovery_fixture(id INTEGER PRIMARY KEY, memo TEXT); INSERT INTO recovery_fixture VALUES(1,'سجل محفوظ');")
	must(err)
	must(db.Close())
	st, err = store.Open(path, nil)
	must(err)
	must(st.Snapshot(snap))
	must(st.Close())
	db, err = sql.Open("sqlite", path)
	must(err)
	defer db.Close()
	_, err = db.Exec("DROP INDEX runs_job; CREATE UNIQUE INDEX runs_job ON recovery_fixture(memo); PRAGMA user_version=15;")
	must(err)
	p := &update.Pending{Kind: "update", FromVersion: "1.0.0", ToVersion: "2.0.0", DBPath: path, Snapshot: snap, Previous: prev, Exe: exe, NewExe: update.NewPath(exe)}
	must(update.SavePending(dir, p))
	b := update.StartBoot(dir, p.ToVersion, exe, path)
	must(b.Err())
	st, err = store.Open(path, nil)
	if err == nil {
		st.Close()
		t.Fatal("expected migration error")
	}
	if !strings.Contains(err.Error(), "migration 16") {
		t.Fatal(err)
	}
	_, err = db.Exec("BEGIN IMMEDIATE")
	must(err)
	if again, err := b.Fail("migration 16"); again || err == nil {
		t.Fatalf("busy rollback: %v %v", again, err)
	}
	_, err = db.Exec("ROLLBACK")
	must(err)
	must(db.Close())
	b = update.StartBoot(dir, p.ToVersion, exe, path)
	must(b.Err())
	if !b.GaveUp() {
		t.Fatal("retry not scheduled")
	}
	again, err := b.Fail("retry")
	must(err)
	if !again {
		t.Fatal("relaunch not requested")
	}
	data, err := os.ReadFile(exe)
	must(err)
	if string(data) != "old" {
		t.Fatal("wrong executable")
	}
	pending, err := update.LoadPending(dir)
	must(err)
	if pending != nil {
		t.Fatal("pending after success")
	}
	st, err = store.Open(path, nil)
	must(err)
	must(st.Close())
	db, err = sql.Open("sqlite", path)
	must(err)
	defer db.Close()
	var memo, integrity string
	must(db.QueryRow("SELECT memo FROM recovery_fixture WHERE id=1").Scan(&memo))
	must(db.QueryRow("PRAGMA integrity_check").Scan(&integrity))
	if memo != "سجل محفوظ" || integrity != "ok" {
		t.Fatalf("content %q integrity %q", memo, integrity)
	}
}
