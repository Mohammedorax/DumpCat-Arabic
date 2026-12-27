package update

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUpdatePrunePreservesRollback(t *testing.T) {
	srv := releaseServer(t, "1.1.0", []byte("new binary"), "")
	for _, mode := range []string{"online", "offline", "pending-failed"} {
		t.Run(mode, func(t *testing.T) {
			e := newEnv(t, "1.0.0", srv.URL+"/rel")
			dir := Dir(e.data)
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			// A clock correction makes all existing snapshots look newer.
			stamp := time.Now().Add(24 * time.Hour)
			if mode == "pending-failed" {
				stamp = time.Now().Add(-24 * time.Hour)
			}
			for _, name := range []string{"dumpcat-a.db", "dumpcat-b.db", "dumpcat-c.db"} {
				path := filepath.Join(dir, name)
				if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, stamp, stamp); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "pending-failed" {
				if err := os.Mkdir(filepath.Join(dir, "pending.json.tmp"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			ctx := context.Background()
			if mode == "offline" {
				o := &Offline{Version: e.m.Version, DataDir: e.data, DBPath: e.db, Exe: e.exe, Snapshot: e.m.Snapshot}
				rel, err := o.Check(ctx, srv.URL+"/rel")
				if err != nil {
					t.Fatal(err)
				}
				if err := o.Install(ctx, rel, "admin", nil); err != nil {
					t.Fatal(err)
				}
			} else {
				e.m.runInstall(ctx, srv.URL+"/rel", false, "admin", 0)
			}
			p, err := LoadPending(e.data)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "pending-failed" {
				if p != nil || len(e.restarts) > 0 || e.m.Status().State.Phase != "failed" {
					t.Fatal("unexpected restart after failed pending write")
				}
				for _, name := range []string{"dumpcat-a.db", "dumpcat-b.db", "dumpcat-c.db"} {
					if read(t, filepath.Join(dir, name)) != "old" {
						t.Fatal("pruned before recording pending update")
					}
				}
				return
			}
			if p == nil || read(t, p.Snapshot) != "db v1" {
				t.Fatal("pending update lost its database snapshot")
			}
			if files, err := filepath.Glob(filepath.Join(dir, "dumpcat-*.db")); err != nil || len(files) != 3 {
				t.Fatalf("expected 3 snapshots including the active one, got %v: %v", files, err)
			}
		})
	}
}
